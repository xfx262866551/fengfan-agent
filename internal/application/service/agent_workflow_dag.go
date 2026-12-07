package service

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Tencent/WeKnora/internal/automation"
	"github.com/Tencent/WeKnora/internal/types"
)

var workflowTemplateRe = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.\-\[\]]+)\s*\}\}`)

// workflowRuntimeState holds thread-safe runtime inputs, shared vars, and per-node outputs
// during a single workflow run (including checkpoint restore on resume).
type workflowRuntimeState struct {
	mu          sync.RWMutex
	Input       map[string]any
	Vars        map[string]any
	NodeOutputs map[string]map[string]any
}

func newWorkflowRuntimeState(input, vars map[string]any) *workflowRuntimeState {
	inCopy := make(map[string]any, len(input))
	for k, v := range input {
		inCopy[k] = v
	}
	varsCopy := make(map[string]any, len(vars))
	for k, v := range vars {
		varsCopy[k] = v
	}
	return &workflowRuntimeState{
		Input:       inCopy,
		Vars:        varsCopy,
		NodeOutputs: make(map[string]map[string]any),
	}
}

func (s *workflowRuntimeState) SetNodeOutput(nodeID string, out map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := make(map[string]any, len(out))
	for k, v := range out {
		copied[k] = v
	}
	s.NodeOutputs[nodeID] = copied
}

func (s *workflowRuntimeState) SetVar(key string, val any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Vars[key] = val
}

func (s *workflowRuntimeState) SnapshotVars() types.WorkflowJSON {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(types.WorkflowJSON, len(s.Vars))
	for k, v := range s.Vars {
		out[k] = v
	}
	return out
}

func (s *workflowRuntimeState) SnapshotInput() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]any, len(s.Input))
	for k, v := range s.Input {
		out[k] = v
	}
	return out
}

func (s *workflowRuntimeState) SnapshotNodeOutputs() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]any, len(s.NodeOutputs))
	for k, v := range s.NodeOutputs {
		inner := make(map[string]any, len(v))
		for ik, iv := range v {
			inner[ik] = iv
		}
		out[k] = inner
	}
	return out
}

// MutateVar performs an atomic read-modify-write on s.Vars under write lock,
// eliminating data races when multiple variable nodes run in the same wave.
func (s *workflowRuntimeState) MutateVar(key string, fn func(prev any) any) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := fn(s.Vars[key])
	s.Vars[key] = next
	return next
}

// CloneForIteration snapshots the current runtime state for a single loop iteration
// so concurrent loop nodes never overwrite each other's _loop_index / _loop_item.
func (s *workflowRuntimeState) CloneForIteration(loopIndex int, loopItem any) *workflowRuntimeState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	inCopy := make(map[string]any, len(s.Input))
	for k, v := range s.Input {
		inCopy[k] = v
	}
	varsCopy := make(map[string]any, len(s.Vars)+2)
	for k, v := range s.Vars {
		varsCopy[k] = v
	}
	varsCopy["_loop_index"] = loopIndex
	if loopItem != nil {
		varsCopy["_loop_item"] = loopItem
	}
	nodesCopy := make(map[string]map[string]any, len(s.NodeOutputs))
	for k, v := range s.NodeOutputs {
		inner := make(map[string]any, len(v))
		for ik, iv := range v {
			inner[ik] = iv
		}
		nodesCopy[k] = inner
	}
	return &workflowRuntimeState{
		Input:       inCopy,
		Vars:        varsCopy,
		NodeOutputs: nodesCopy,
	}
}

func (s *workflowRuntimeState) ResolvePath(path string) (any, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	parts := strings.Split(strings.TrimSpace(path), ".")
	if len(parts) == 0 || parts[0] == "" {
		return nil, false
	}
	var current any
	switch parts[0] {
	case "input":
		current = s.Input
		parts = parts[1:]
	case "vars":
		current = s.Vars
		parts = parts[1:]
	default:
		out, ok := s.NodeOutputs[parts[0]]
		if !ok {
			return nil, false
		}
		current = out
		parts = parts[1:]
	}
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		switch typed := current.(type) {
		case map[string]any:
			next, ok := typed[seg]
			if !ok {
				return nil, false
			}
			current = next
		case types.WorkflowJSON:
			next, ok := typed[seg]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(typed) {
				return nil, false
			}
			current = typed[idx]
		case []map[string]any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(typed) {
				return nil, false
			}
			current = typed[idx]
		default:
			return nil, false
		}
	}
	return current, true
}

// ResolveWorkflowExpr evaluates either an exact "{{path}}" reference (preserving native
// Go types such as slices/numbers/maps) or an interpolated string template.
func ResolveWorkflowExpr(expr string, state *workflowRuntimeState) any {
	trimmed := strings.TrimSpace(expr)
	if state == nil || trimmed == "" {
		return expr
	}
	matches := workflowTemplateRe.FindAllStringSubmatchIndex(trimmed, -1)
	if len(matches) == 1 && matches[0][0] == 0 && matches[0][1] == len(trimmed) {
		path := trimmed[matches[0][2]:matches[0][3]]
		if val, ok := state.ResolvePath(path); ok {
			return val
		}
		return ""
	}
	return RenderWorkflowTemplate(expr, state)
}

// RenderWorkflowTemplate interpolates all "{{path}}" placeholders inside a string.
func RenderWorkflowTemplate(tmpl string, state *workflowRuntimeState) string {
	if state == nil || !strings.Contains(tmpl, "{{") {
		return tmpl
	}
	return workflowTemplateRe.ReplaceAllStringFunc(tmpl, func(match string) string {
		sub := workflowTemplateRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		val, ok := state.ResolvePath(sub[1])
		if !ok || val == nil {
			return ""
		}
		return workflowValueToString(val)
	})
}

// RenderSafeCodeTemplate interpolates "{{path}}" placeholders inside code strings while escaping
// quotes, backslashes, backticks, dollar signs, and line breaks so untrusted input cannot break out of string literals.
func RenderSafeCodeTemplate(tmpl string, state *workflowRuntimeState) string {
	return RenderSafeCodeTemplateForLanguage("python", tmpl, state)
}

// RenderSafeCodeTemplateForLanguage applies language-aware escaping (notably POSIX single-quote escaping
// for bash/sh scripts so neither '$()', '${}', nor single quotes can break out into shell execution — 任务203/R1-#5).
func RenderSafeCodeTemplateForLanguage(lang, tmpl string, state *workflowRuntimeState) string {
	if state == nil || !strings.Contains(tmpl, "{{") {
		return tmpl
	}
	isBash := normalizeWorkflowCodeLang(lang) == "bash"
	locs := workflowTemplateRe.FindAllStringSubmatchIndex(tmpl, -1)
	if len(locs) == 0 {
		return tmpl
	}
	var out strings.Builder
	out.Grow(len(tmpl) + 32)
	cursor := 0
	inSingleQuote := false
	inDoubleQuote := false
	escaped := false

	advanceQuoteState := func(segment string) {
		for i := 0; i < len(segment); i++ {
			ch := segment[i]
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' && !inSingleQuote {
				escaped = true
				continue
			}
			if ch == '\'' && !inDoubleQuote {
				inSingleQuote = !inSingleQuote
			} else if ch == '"' && !inSingleQuote {
				inDoubleQuote = !inDoubleQuote
			}
		}
	}

	for _, loc := range locs {
		prefix := tmpl[cursor:loc[0]]
		advanceQuoteState(prefix)
		out.WriteString(prefix)

		expr := tmpl[loc[2]:loc[3]]
		val, ok := state.ResolvePath(expr)
		if ok && val != nil {
			rawStr := workflowValueToString(val)
			if isBash {
				if inSingleQuote {
					// Inside POSIX single quotes, no character is special except ', which is escaped via '\'' .
					rawStr = strings.ReplaceAll(rawStr, "\x00", "")
					out.WriteString(strings.ReplaceAll(rawStr, `'`, `'\''`))
				} else if inDoubleQuote {
					out.WriteString(escapeBashDoubleQuoted(rawStr))
				} else {
					// Unquoted bash placeholder: wrap as a safe single-quoted POSIX token.
					rawStr = strings.ReplaceAll(rawStr, "\x00", "")
					out.WriteString("'" + strings.ReplaceAll(rawStr, `'`, `'\''`) + "'")
				}
			} else {
				out.WriteString(escapeCodeLiteralInterpolation(rawStr))
			}
		}
		cursor = loc[1]
	}
	out.WriteString(tmpl[cursor:])
	return out.String()
}

func escapeCodeLiteralInterpolation(raw string) string {
	r := strings.NewReplacer(
		`\`, `\\`,
		`'`, `\'`,
		`"`, `\"`,
		"`", "\\`",
		`$`, `\$`,
		"\n", `\n`,
		"\r", `\r`,
		"\x00", "",
	)
	return r.Replace(raw)
}

func escapeBashDoubleQuoted(raw string) string {
	r := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"`", "\\`",
		`$`, `\$`,
		`!`, `\!`,
		"\x00", "",
	)
	return r.Replace(raw)
}

func workflowValueToString(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case fmt.Stringer:
		return val.String()
	case int, int64, float64, bool:
		return fmt.Sprintf("%v", val)
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprintf("%v", val)
		}
		return string(b)
	}
}

func workflowValueToFloat(v any) (float64, bool) {
	switch val := v.(type) {
	case float64:
		return val, true
	case float32:
		return float64(val), true
	case int:
		return float64(val), true
	case int64:
		return float64(val), true
	case json.Number:
		f, err := val.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func workflowValueIsEmpty(v any) bool {
	if v == nil {
		return true
	}
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val) == ""
	case []any:
		return len(val) == 0
	case map[string]any:
		return len(val) == 0
	default:
		return false
	}
}

// ValidateWorkflowGraph performs comprehensive static validation including Kahn's algorithm
// cycle detection, node/edge constraints, and per-node config checks.
func ValidateWorkflowGraph(graph types.WorkflowGraph) types.WorkflowValidationResult {
	var issues []types.WorkflowValidationIssue
	addErr := func(nodeID, edgeID, code, msg string) {
		issues = append(issues, types.WorkflowValidationIssue{
			NodeID:  nodeID,
			EdgeID:  edgeID,
			Code:    code,
			Message: msg,
		})
	}

	if len(graph.Nodes) == 0 {
		addErr("", "", "EMPTY_GRAPH", "工作流至少需要 1 个触发器节点")
		return types.WorkflowValidationResult{Valid: false, Errors: issues}
	}
	if len(graph.Nodes) > types.MaxWorkflowNodes {
		addErr("", "", "TOO_MANY_NODES",
			fmt.Sprintf("节点数量不能超过 %d 个（当前 %d 个）", types.MaxWorkflowNodes, len(graph.Nodes)))
	}
	if len(graph.Edges) > types.MaxWorkflowEdges {
		addErr("", "", "TOO_MANY_EDGES",
			fmt.Sprintf("连线数量不能超过 %d 条（当前 %d 条）", types.MaxWorkflowEdges, len(graph.Edges)))
	}

	nodeByID := make(map[string]types.WorkflowNode, len(graph.Nodes))
	triggerCount := 0
	for _, n := range graph.Nodes {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			addErr("", "", "EMPTY_NODE_ID", "存在空的节点 ID")
			continue
		}
		if _, dup := nodeByID[id]; dup {
			addErr(id, "", "DUPLICATE_NODE_ID", fmt.Sprintf("节点 ID %q 重复", id))
			continue
		}
		nodeByID[id] = n

		if !types.ValidWorkflowNodeTypes[n.Type] {
			addErr(id, "", "INVALID_NODE_TYPE", fmt.Sprintf("不支持的节点类型 %q", n.Type))
			continue
		}
		if n.Type == types.WorkflowNodeTrigger {
			triggerCount++
			validateTriggerNodeConfig(n, addErr)
		}
		if n.Type == types.WorkflowNodeHTTPRequest {
			validateHTTPNodeConfig(n, addErr)
		}
		if n.Type == types.WorkflowNodeLoop {
			validateLoopNodeConfig(n, addErr)
		}
	}

	if triggerCount == 0 {
		addErr("", "", "MISSING_TRIGGER", "工作流必须包含 1 个触发器（trigger）节点")
	} else if triggerCount > 1 {
		addErr("", "", "MULTIPLE_TRIGGERS", fmt.Sprintf("工作流仅允许 1 个触发器节点（当前 %d 个）", triggerCount))
	}

	adj := make(map[string][]string, len(nodeByID))
	inDegree := make(map[string]int, len(nodeByID))
	for id := range nodeByID {
		inDegree[id] = 0
	}

	seenEdges := make(map[string]bool, len(graph.Edges))
	for _, e := range graph.Edges {
		if e.Source == "" || e.Target == "" {
			addErr("", e.ID, "INVALID_EDGE", "连线的起点或终点不能为空")
			continue
		}
		if e.Source == e.Target {
			addErr(e.Source, e.ID, "SELF_LOOP", fmt.Sprintf("节点 %q 不允许自环连线", e.Source))
			continue
		}
		if _, ok := nodeByID[e.Source]; !ok {
			addErr(e.Source, e.ID, "UNKNOWN_SOURCE", fmt.Sprintf("连线起点节点 %q 不存在", e.Source))
			continue
		}
		if _, ok := nodeByID[e.Target]; !ok {
			addErr(e.Target, e.ID, "UNKNOWN_TARGET", fmt.Sprintf("连线终点节点 %q 不存在", e.Target))
			continue
		}
		edgeKey := e.Source + "|" + e.SourceHandle + "->" + e.Target + "|" + e.TargetHandle
		if seenEdges[edgeKey] {
			addErr(e.Source, e.ID, "DUPLICATE_EDGE", fmt.Sprintf("存在重复连线 %s -> %s", e.Source, e.Target))
			continue
		}
		seenEdges[edgeKey] = true
		adj[e.Source] = append(adj[e.Source], e.Target)
		inDegree[e.Target]++
	}

	// Kahn's topological sort with deterministic alphabetical tie-breaking.
	var queue []string
	for id, deg := range inDegree {
		if deg == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)

	order := make([]string, 0, len(nodeByID))
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		order = append(order, curr)

		nexts := append([]string(nil), adj[curr]...)
		sort.Strings(nexts)
		for _, nxt := range nexts {
			inDegree[nxt]--
			if inDegree[nxt] == 0 {
				queue = append(queue, nxt)
				sort.Strings(queue)
			}
		}
	}

	if len(order) != len(nodeByID) {
		var cyclic []string
		for id, deg := range inDegree {
			if deg > 0 {
				cyclic = append(cyclic, id)
			}
		}
		sort.Strings(cyclic)
		addErr("", "", "CYCLE_DETECTED",
			fmt.Sprintf("工作流图存在循环依赖（涉及节点：%s），请移除回边后重试", strings.Join(cyclic, ", ")))
		return types.WorkflowValidationResult{Valid: false, Errors: issues}
	}

	// Reachability check: when exactly 1 trigger exists, every other node must be reachable from it.
	if triggerCount == 1 {
		var triggerID string
		for id, n := range nodeByID {
			if n.Type == types.WorkflowNodeTrigger {
				triggerID = id
				break
			}
		}
		reachable := make(map[string]bool, len(nodeByID))
		bfs := []string{triggerID}
		reachable[triggerID] = true
		for len(bfs) > 0 {
			curr := bfs[0]
			bfs = bfs[1:]
			for _, nxt := range adj[curr] {
				if !reachable[nxt] {
					reachable[nxt] = true
					bfs = append(bfs, nxt)
				}
			}
		}
		var isolated []string
		for id := range nodeByID {
			if !reachable[id] {
				isolated = append(isolated, id)
			}
		}
		if len(isolated) > 0 {
			sort.Strings(isolated)
			for _, id := range isolated {
				addErr(id, "", "UNREACHABLE_NODE", fmt.Sprintf("节点 %q 未从触发器连通（孤立不可达）", id))
			}
		}
	}

	return types.WorkflowValidationResult{
		Valid:            len(issues) == 0,
		TopologicalOrder: order,
		Errors:           issues,
	}
}

func validateTriggerNodeConfig(n types.WorkflowNode, addErr func(string, string, string, string)) {
	tt := strings.TrimSpace(getConfigString(n.Config, "trigger_type", types.WorkflowTriggerManual))
	switch tt {
	case "", types.WorkflowTriggerManual, types.WorkflowTriggerWebhook:
		return
	case types.WorkflowTriggerEvent:
		addErr(n.ID, "", "UNSUPPORTED_TRIGGER_TYPE", "事件触发器（event）暂未开放，请改用手动、定时或 Webhook 触发")
		return
	case types.WorkflowTriggerScheduled:
		expr := strings.TrimSpace(getConfigString(n.Config, "cron", ""))
		tz := strings.TrimSpace(getConfigString(n.Config, "timezone", "Asia/Shanghai"))
		if expr == "" {
			addErr(n.ID, "", "MISSING_CRON", "定时触发器必须填写 Cron 表达式")
			return
		}
		if _, err := automation.Parse(types.AutomationTrigger{
			Type:     types.AutomationTriggerCron,
			Expr:     expr,
			Timezone: tz,
		}); err != nil {
			addErr(n.ID, "", "INVALID_CRON", fmt.Sprintf("定时 Cron 配置无效：%v", err))
		}
	default:
		addErr(n.ID, "", "INVALID_TRIGGER_TYPE", fmt.Sprintf("不支持的触发方式 %q", tt))
	}
}

func validateHTTPNodeConfig(n types.WorkflowNode, addErr func(string, string, string, string)) {
	rawURL := strings.TrimSpace(getConfigString(n.Config, "url", ""))
	if rawURL == "" || strings.Contains(rawURL, "{{") {
		return
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		addErr(n.ID, "", "INVALID_HTTP_URL", "HTTP 请求节点仅支持合法的 http/https 地址")
	}
}

func extractLoopNestedStep(cfg map[string]any) (string, map[string]any) {
	if cfg == nil {
		return "", nil
	}
	bodyCfg, _ := cfg["body_node"].(map[string]any)
	stepType := strings.TrimSpace(getConfigString(cfg, "step_type", ""))
	if bodyCfg != nil && stepType == "" {
		stepType = strings.TrimSpace(getConfigString(bodyCfg, "type", ""))
	}
	stepCfg := bodyCfg
	if stepCfg == nil {
		stepCfg = cfg
	}
	return stepType, stepCfg
}

func collectEffectiveNodeTypes(n types.WorkflowNode) []string {
	res := []string{n.Type}
	if n.Type == types.WorkflowNodeLoop {
		if stepType, _ := extractLoopNestedStep(n.Config); stepType != "" {
			res = append(res, stepType)
		}
	}
	return res
}

func validateLoopNodeConfig(n types.WorkflowNode, addErr func(string, string, string, string)) {
	if raw, ok := n.Config["max_iterations"]; ok {
		if f, okNum := workflowValueToFloat(raw); okNum && f < 0 {
			addErr(n.ID, "", "INVALID_LOOP_LIMIT", "循环节点 max_iterations 不能为负数")
		}
	}
	stepType, stepCfg := extractLoopNestedStep(n.Config)
	if stepType != "" {
		if !types.ValidWorkflowNodeTypes[stepType] ||
			stepType == types.WorkflowNodeLoop ||
			stepType == types.WorkflowNodeTrigger ||
			stepType == types.WorkflowNodeHumanApproval {
			addErr(n.ID, "", "INVALID_LOOP_STEP_TYPE", fmt.Sprintf("循环节点不支持嵌套 %q 类型步骤", stepType))
			return
		}
		if stepType == types.WorkflowNodeHTTPRequest {
			validateHTTPNodeConfig(types.WorkflowNode{ID: n.ID, Type: stepType, Config: stepCfg}, addErr)
		}
	}
}

// extractTriggerMeta extracts trigger_type and trigger_config from a graph's trigger node.
func extractTriggerMeta(graph types.WorkflowGraph) (string, types.WorkflowJSON) {
	for _, n := range graph.Nodes {
		if n.Type == types.WorkflowNodeTrigger {
			tt := strings.TrimSpace(getConfigString(n.Config, "trigger_type", types.WorkflowTriggerManual))
			if tt == "" {
				tt = types.WorkflowTriggerManual
			}
			cfg := types.WorkflowJSON{}
			for k, v := range n.Config {
				cfg[k] = v
			}
			return tt, cfg
		}
	}
	return types.WorkflowTriggerManual, types.WorkflowJSON{}
}

// evaluateCondition evaluates an if_else or switch condition node and returns the matched
// sourceHandle ("true"/"false" or switch case handle/"default") plus evaluation metadata.
func evaluateCondition(cfg map[string]any, state *workflowRuntimeState) (string, map[string]any, error) {
	mode := strings.TrimSpace(getConfigString(cfg, "mode", "if_else"))
	leftExpr := getConfigString(cfg, "left_expr", "")
	leftVal := ResolveWorkflowExpr(leftExpr, state)

	if mode == "switch" {
		leftStr := strings.TrimSpace(workflowValueToString(leftVal))
		if rawCases, ok := cfg["cases"].([]any); ok {
			for _, item := range rawCases {
				caseMap, ok := item.(map[string]any)
				if !ok {
					continue
				}
				caseVal := strings.TrimSpace(RenderWorkflowTemplate(getConfigString(caseMap, "value", ""), state))
				handle := strings.TrimSpace(getConfigString(caseMap, "handle", caseVal))
				if handle == "" {
					handle = caseVal
				}
				if leftStr == caseVal {
					return handle, map[string]any{
						"mode":           "switch",
						"matched_handle": handle,
						"left_value":     leftVal,
					}, nil
				}
			}
		}
		return "default", map[string]any{
			"mode":           "switch",
			"matched_handle": "default",
			"left_value":     leftVal,
		}, nil
	}

	op := strings.TrimSpace(getConfigString(cfg, "operator", "not_empty"))
	rightExpr := getConfigString(cfg, "right_expr", "")
	rightVal := ResolveWorkflowExpr(rightExpr, state)

	matched, err := compareConditionValues(op, leftVal, rightVal)
	if err != nil {
		return "", nil, err
	}
	handle := "false"
	if matched {
		handle = "true"
	}
	return handle, map[string]any{
		"mode":           "if_else",
		"operator":       op,
		"left_value":     leftVal,
		"right_value":    rightVal,
		"result":         matched,
		"matched_handle": handle,
	}, nil
}

func compareConditionValues(op string, leftVal, rightVal any) (bool, error) {
	leftStr := strings.TrimSpace(workflowValueToString(leftVal))
	rightStr := strings.TrimSpace(workflowValueToString(rightVal))
	switch op {
	case "eq", "==":
		if lf, okL := workflowValueToFloat(leftVal); okL {
			if rf, okR := workflowValueToFloat(rightVal); okR {
				return lf == rf, nil
			}
		}
		return leftStr == rightStr, nil
	case "neq", "!=":
		if lf, okL := workflowValueToFloat(leftVal); okL {
			if rf, okR := workflowValueToFloat(rightVal); okR {
				return lf != rf, nil
			}
		}
		return leftStr != rightStr, nil
	case "contains":
		return strings.Contains(strings.ToLower(leftStr), strings.ToLower(rightStr)), nil
	case "not_contains":
		return !strings.Contains(strings.ToLower(leftStr), strings.ToLower(rightStr)), nil
	case "gt", ">":
		lf, okL := workflowValueToFloat(leftVal)
		rf, okR := workflowValueToFloat(rightVal)
		return okL && okR && lf > rf, nil
	case "gte", ">=":
		lf, okL := workflowValueToFloat(leftVal)
		rf, okR := workflowValueToFloat(rightVal)
		return okL && okR && lf >= rf, nil
	case "lt", "<":
		lf, okL := workflowValueToFloat(leftVal)
		rf, okR := workflowValueToFloat(rightVal)
		return okL && okR && lf < rf, nil
	case "lte", "<=":
		lf, okL := workflowValueToFloat(leftVal)
		rf, okR := workflowValueToFloat(rightVal)
		return okL && okR && lf <= rf, nil
	case "is_empty":
		return workflowValueIsEmpty(leftVal), nil
	case "not_empty":
		return !workflowValueIsEmpty(leftVal), nil
	case "regex":
		re, err := regexp.Compile(rightStr)
		if err != nil {
			return false, fmt.Errorf("invalid regex pattern %q: %w", rightStr, err)
		}
		return re.MatchString(leftStr), nil
	default:
		return false, fmt.Errorf("unsupported condition operator %q", op)
	}
}

func getConfigString(cfg map[string]any, key, fallback string) string {
	if cfg == nil {
		return fallback
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return fallback
	}
	switch s := v.(type) {
	case string:
		return s
	default:
		return fmt.Sprintf("%v", s)
	}
}

func getConfigInt(cfg map[string]any, key string, fallback int) int {
	if cfg == nil {
		return fallback
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return fallback
	}
	if f, okNum := workflowValueToFloat(v); okNum {
		return int(f)
	}
	return fallback
}

func getConfigBool(cfg map[string]any, key string, fallback bool) bool {
	if cfg == nil {
		return fallback
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return fallback
	}
	if b, okBool := v.(bool); okBool {
		return b
	}
	if s, okStr := v.(string); okStr {
		parsed, err := strconv.ParseBool(strings.TrimSpace(s))
		if err == nil {
			return parsed
		}
	}
	return fallback
}

func getConfigStringSlice(cfg map[string]any, key string) []string {
	if cfg == nil {
		return nil
	}
	v, ok := cfg[key]
	if !ok || v == nil {
		return nil
	}
	switch arr := v.(type) {
	case []string:
		return arr
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			s := strings.TrimSpace(workflowValueToString(item))
			if s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		parts := strings.Split(arr, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// BuiltinWorkflowTemplates returns curated enterprise starter DAG templates.
func BuiltinWorkflowTemplates() []types.WorkflowTemplate {
	return []types.WorkflowTemplate{
		{
			ID:          "tpl_doc_risk_approval",
			Name:        "智能公文/合同风控审批流",
			Category:    "法务与审批",
			Description: "知识库合规检索 → 条件风险分流 → 人工审批断点 → 输出终审结论",
			TriggerType: types.WorkflowTriggerManual,
			Graph: types.WorkflowGraph{
				Nodes: []types.WorkflowNode{
					{
						ID:       "trigger_1",
						Type:     types.WorkflowNodeTrigger,
						Label:    "提交审查文档",
						Position: types.WorkflowPosition{X: 60, Y: 180},
						Config: map[string]any{
							"trigger_type": types.WorkflowTriggerManual,
							"input_schema": []map[string]any{
								{"key": "title", "label": "文档标题", "default": "采购框架协议"},
								{"key": "risk_score", "label": "预估风险分(0-100)", "default": 75},
								{"key": "content", "label": "文档正文摘要", "default": "供应商付款周期调整为 90 天并附带违约条款。"},
							},
						},
					},
					{
						ID:       "var_1",
						Type:     types.WorkflowNodeVariable,
						Label:    "整理审查上下文",
						Position: types.WorkflowPosition{X: 320, Y: 180},
						Config: map[string]any{
							"assignments": []map[string]any{
								{"key": "review_title", "value_expr": "{{input.title}}", "mode": "set"},
								{"key": "risk_level", "value_expr": "{{input.risk_score}}", "mode": "set"},
							},
						},
					},
					{
						ID:       "cond_1",
						Type:     types.WorkflowNodeCondition,
						Label:    "风险阈值分流",
						Position: types.WorkflowPosition{X: 580, Y: 180},
						Config: map[string]any{
							"mode":       "if_else",
							"left_expr":  "{{vars.risk_level}}",
							"operator":   "gte",
							"right_expr": "60",
						},
					},
					{
						ID:       "approval_1",
						Type:     types.WorkflowNodeHumanApproval,
						Label:    "法务/主管人工审批",
						Position: types.WorkflowPosition{X: 860, Y: 90},
						Config: map[string]any{
							"title":   "高风险文档待审批：{{vars.review_title}}",
							"prompt":  "风险分 {{vars.risk_level}} 超过阈值 60，请核对文档内容后决定批准或驳回。",
							"summary": "{{input.content}}",
						},
					},
					{
						ID:       "output_1",
						Type:     types.WorkflowNodeOutput,
						Label:    "输出审批结果",
						Position: types.WorkflowPosition{X: 1150, Y: 180},
						Config: map[string]any{
							"outputs": []map[string]any{
								{"key": "title", "value_expr": "{{vars.review_title}}"},
								{"key": "risk_score", "value_expr": "{{vars.risk_level}}"},
								{"key": "approval_decision", "value_expr": "{{approval_1.approval_status}}"},
								{"key": "approval_comment", "value_expr": "{{approval_1.approval_comment}}"},
							},
						},
					},
				},
				Edges: []types.WorkflowEdge{
					{ID: "e1", Source: "trigger_1", Target: "var_1"},
					{ID: "e2", Source: "var_1", Target: "cond_1"},
					{ID: "e3", Source: "cond_1", SourceHandle: "true", Target: "approval_1", Label: "高风险需审批"},
					{ID: "e4", Source: "cond_1", SourceHandle: "false", Target: "output_1", Label: "低风险自动放行"},
					{ID: "e5", Source: "approval_1", Target: "output_1"},
				},
			},
		},
		{
			ID:          "tpl_kb_multi_agent_brief",
			Name:        "企业知识库 + 子 Agent 研报协同流",
			Category:    "知识分析",
			Description: "并行检索企业知识库与调用专属子 Agent，汇总后由大模型生成结构化简报",
			TriggerType: types.WorkflowTriggerManual,
			Graph: types.WorkflowGraph{
				Nodes: []types.WorkflowNode{
					{
						ID:       "trigger_1",
						Type:     types.WorkflowNodeTrigger,
						Label:    "输入研报主题",
						Position: types.WorkflowPosition{X: 60, Y: 190},
						Config: map[string]any{
							"trigger_type": types.WorkflowTriggerManual,
							"input_schema": []map[string]any{
								{"key": "topic", "label": "分析主题", "default": "Q4 客户留存与续费策略"},
							},
						},
					},
					{
						ID:       "kb_1",
						Type:     types.WorkflowNodeKBRetrieval,
						Label:    "检索内部知识库",
						Position: types.WorkflowPosition{X: 340, Y: 90},
						Config: map[string]any{
							"query":     "{{input.topic}}",
							"top_k":     5,
							"threshold": 0.3,
						},
					},
					{
						ID:       "sub_agent_1",
						Type:     types.WorkflowNodeSubAgent,
						Label:    "调用专家子 Agent",
						Position: types.WorkflowPosition{X: 340, Y: 290},
						Config: map[string]any{
							"agent_id": "builtin-smart-reasoning",
							"prompt":   "请从商业运营视角给出关于「{{input.topic}}」的三条可执行建议。",
						},
					},
					{
						ID:       "llm_1",
						Type:     types.WorkflowNodeLLM,
						Label:    "综合撰写执行简报",
						Position: types.WorkflowPosition{X: 660, Y: 190},
						Config: map[string]any{
							"system_prompt": "你是企业高级分析师，请结合内部知识库依据与专家意见输出结构化 Markdown 简报。",
							"prompt":        "主题：{{input.topic}}\n\n【知识库参考】\n{{kb_1.context_text}}\n\n【专家子 Agent 建议】\n{{sub_agent_1.text}}",
							"temperature":   0.3,
						},
					},
					{
						ID:       "output_1",
						Type:     types.WorkflowNodeOutput,
						Label:    "输出研报成果",
						Position: types.WorkflowPosition{X: 960, Y: 190},
						Config: map[string]any{
							"outputs": []map[string]any{
								{"key": "topic", "value_expr": "{{input.topic}}"},
								{"key": "brief", "value_expr": "{{llm_1.text}}"},
								{"key": "kb_hits", "value_expr": "{{kb_1.count}}"},
							},
						},
					},
				},
				Edges: []types.WorkflowEdge{
					{ID: "e1", Source: "trigger_1", Target: "kb_1"},
					{ID: "e2", Source: "trigger_1", Target: "sub_agent_1"},
					{ID: "e3", Source: "kb_1", Target: "llm_1"},
					{ID: "e4", Source: "sub_agent_1", Target: "llm_1"},
					{ID: "e5", Source: "llm_1", Target: "output_1"},
				},
			},
		},
		{
			ID:          "tpl_ops_db_alert",
			Name:        "外部库定时巡检与批量分发流",
			Category:    "数据运营",
			Description: "Cron 定时触发 → 外部只读库 NL2SQL 巡检 → 循环整理明细 → 输出日报",
			TriggerType: types.WorkflowTriggerScheduled,
			Graph: types.WorkflowGraph{
				Nodes: []types.WorkflowNode{
					{
						ID:       "trigger_1",
						Type:     types.WorkflowNodeTrigger,
						Label:    "每日早 9 点巡检",
						Position: types.WorkflowPosition{X: 60, Y: 180},
						Config: map[string]any{
							"trigger_type": types.WorkflowTriggerScheduled,
							"cron":         "0 9 * * 1-5",
							"timezone":     "Asia/Shanghai",
						},
					},
					{
						ID:       "db_1",
						Type:     types.WorkflowNodeExternalDB,
						Label:    "查询 OA 业务库",
						Position: types.WorkflowPosition{X: 330, Y: 180},
						Config: map[string]any{
							"question": "统计昨日待处理异常工单数量与前 5 条明细",
						},
					},
					{
						ID:       "loop_1",
						Type:     types.WorkflowNodeLoop,
						Label:    "批量格式化巡检行",
						Position: types.WorkflowPosition{X: 610, Y: 180},
						Config: map[string]any{
							"mode":           "for_each",
							"items_expr":     "{{db_1.rows}}",
							"max_iterations": 20,
							"item_template":  "记录 #{{vars._loop_index}}: {{vars._loop_item}}",
						},
					},
					{
						ID:       "output_1",
						Type:     types.WorkflowNodeOutput,
						Label:    "归档巡检报告",
						Position: types.WorkflowPosition{X: 900, Y: 180},
						Config: map[string]any{
							"outputs": []map[string]any{
								{"key": "sql", "value_expr": "{{db_1.sql}}"},
								{"key": "row_count", "value_expr": "{{db_1.row_count}}"},
								{"key": "formatted_items", "value_expr": "{{loop_1.results}}"},
							},
						},
					},
				},
				Edges: []types.WorkflowEdge{
					{ID: "e1", Source: "trigger_1", Target: "db_1"},
					{ID: "e2", Source: "db_1", Target: "loop_1"},
					{ID: "e3", Source: "loop_1", Target: "output_1"},
				},
			},
		},
	}
}
