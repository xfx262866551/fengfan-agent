package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
)

const (
	maxWorkflowHTTPTimeoutSec = 30
	maxWorkflowHTTPRespBytes  = 1 << 20 // 1 MiB hard cap
)

// WorkflowCodeRunner executes code nodes strictly inside an isolated sandbox backend.
// Named narrow interface (never an anonymous assertion) so host execution is impossible.
type WorkflowCodeRunner interface {
	ExecuteWorkflowCode(
		ctx context.Context, tenantID uint64, language, code string, inputs map[string]any,
	) (map[string]any, error)
}

// WorkflowExternalDBRunner is the narrow interface implemented by *ExternalDBQueryService.
type WorkflowExternalDBRunner interface {
	RunQuery(
		ctx context.Context, tenantID uint64, userID, dataSourceID, question string,
	) (*tools.ExternalDBRunResult, error)
}

// errWorkflowWaitingApproval is returned by executeHumanApprovalNode to signal a clean
// checkpoint pause without marking the node or run as failed.
type errWorkflowWaitingApproval struct {
	Payload map[string]any
}

func (e *errWorkflowWaitingApproval) Error() string {
	return "workflow node waiting for human approval"
}

type workflowExecContext struct {
	TenantID uint64
	ActorID  string
	RunID    string
	Trigger  string
	State    *workflowRuntimeState
}

func (s *AgentWorkflowService) executeNode(
	ctx context.Context, ec *workflowExecContext, node types.WorkflowNode,
) (map[string]any, map[string]any, error) {
	cfg := node.Config
	if cfg == nil {
		cfg = map[string]any{}
	}
	switch node.Type {
	case types.WorkflowNodeTrigger:
		return s.execTriggerNode(ec, cfg)
	case types.WorkflowNodeLLM:
		return s.execLLMNode(ctx, ec, cfg)
	case types.WorkflowNodeKBRetrieval:
		return s.execKBRetrievalNode(ctx, ec, cfg)
	case types.WorkflowNodeExternalDB:
		return s.execExternalDBNode(ctx, ec, cfg)
	case types.WorkflowNodeCode:
		return s.execCodeNode(ctx, ec, cfg)
	case types.WorkflowNodeHTTPRequest:
		return s.execHTTPRequestNode(ctx, ec, cfg)
	case types.WorkflowNodeCondition:
		return s.execConditionNode(ec, cfg)
	case types.WorkflowNodeLoop:
		return s.execLoopNode(ctx, ec, cfg)
	case types.WorkflowNodeHumanApproval:
		return s.execHumanApprovalNode(ctx, ec, cfg)
	case types.WorkflowNodeSubAgent:
		return s.execSubAgentNode(ctx, ec, cfg)
	case types.WorkflowNodeVariable:
		return s.execVariableNode(ec, cfg)
	case types.WorkflowNodeOutput:
		return s.execOutputNode(ec, cfg)
	default:
		return nil, nil, fmt.Errorf("unsupported workflow node type %q", node.Type)
	}
}

func (s *AgentWorkflowService) execTriggerNode(
	ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	out := make(map[string]any, len(ec.State.Input)+3)
	for k, v := range ec.State.Input {
		out[k] = v
	}
	out["trigger_type"] = ec.Trigger
	out["actor_id"] = ec.ActorID
	out["triggered_at"] = time.Now().UTC().Format(time.RFC3339)
	return map[string]any{"trigger_type": ec.Trigger, "config": cfg}, out, nil
}

func (s *AgentWorkflowService) resolveChatModel(
	ctx context.Context, requestedID string,
) (chat.Chat, string, context.Context, func(), error) {
	noopRelease := func() {}
	if s.modelService == nil {
		return nil, "", ctx, noopRelease, errors.New("model service is not configured")
	}

	modelID := strings.TrimSpace(requestedID)
	if modelID == "" {
		models, err := s.modelService.ListModels(ctx)
		if err != nil {
			return nil, "", ctx, noopRelease, fmt.Errorf("list models: %w", err)
		}
		var fallbackID string
		for _, m := range models {
			if m == nil || m.Type != types.ModelTypeKnowledgeQA {
				continue
			}
			if m.IsDefault {
				modelID = m.ID
				break
			}
			if fallbackID == "" {
				fallbackID = m.ID
			}
		}
		if modelID == "" {
			modelID = fallbackID
		}
	}
	if modelID == "" {
		return nil, "", ctx, noopRelease, errors.New("no chat model available; please configure a default chat model first")
	}

	// Ensure a unique RequestID exists before budget evaluation so both RecordUsageDelta
	// and defer ReleaseInflight() share the same reservation handle without leaking 600s TTL.
	if reqID, _ := ctx.Value(types.RequestIDContextKey).(string); strings.TrimSpace(reqID) == "" {
		ctx = context.WithValue(ctx, types.RequestIDContextKey, "wf-"+uuid.New().String())
	}

	// GAP-1: 预算守卫——若上层尚未评估配额，单次评估并写入 WithBudgetDecision，避免 GetChatModel 二次扣减并保留 100% 降级池策略。
	var localDec *types.BudgetDecision
	releaseFn := noopRelease
	if s.budgetService != nil && types.BudgetDecisionFromContext(ctx) == nil {
		caller := types.CallerFromContext(ctx)
		if caller.UserID != "" && caller.TenantID != 0 {
			if dec, err := s.budgetService.Evaluate(ctx, caller); err == nil && dec != nil {
				ctx = types.WithBudgetDecision(ctx, dec)
				if dec.Blocked {
					return nil, "", ctx, noopRelease, fmt.Errorf("budget blocked: %s", dec.Message)
				}
				localDec = dec
				var once sync.Once
				releaseFn = func() {
					once.Do(func() {
						localDec.ReleaseInflight()
					})
				}
				if dec.DowngradePoolID != "" && !types.IsPoolRef(modelID) {
					modelID = types.PoolRefPrefix + dec.DowngradePoolID
				}
			}
		}
	}

	chatCtx := types.WithChatMetering(types.EnsureUsageScene(ctx, types.SceneWorkflow))
	m, err := s.modelService.GetChatModel(chatCtx, modelID)
	if err != nil {
		releaseFn()
		return nil, "", ctx, noopRelease, fmt.Errorf("load chat model %q: %w", modelID, err)
	}
	return m, modelID, chatCtx, releaseFn, nil
}

func (s *AgentWorkflowService) execLLMNode(
	ctx context.Context, ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	sysPrompt := RenderWorkflowTemplate(getConfigString(cfg, "system_prompt", ""), ec.State)
	userPrompt := RenderWorkflowTemplate(getConfigString(cfg, "prompt", ""), ec.State)
	if strings.TrimSpace(userPrompt) == "" {
		return nil, nil, errors.New("llm node requires a non-empty prompt")
	}
	if err := CheckAgentInputGuardrail(ctx, s.systemSettings, s.auditService, userPrompt, "s1_workflow_llm", ec.RunID); err != nil {
		return map[string]any{"prompt": userPrompt}, nil, err
	}
	modelID := strings.TrimSpace(getConfigString(cfg, "model_id", ""))
	temp := 0.3
	if rawTemp, ok := cfg["temperature"]; ok {
		if f, okNum := workflowValueToFloat(rawTemp); okNum && f >= 0 && f <= 2 {
			temp = f
		}
	}
	maxTokens := getConfigInt(cfg, "max_tokens", 0)
	jsonMode := getConfigBool(cfg, "json_mode", false)

	nodeIn := map[string]any{
		"model_id":      modelID,
		"system_prompt": sysPrompt,
		"prompt":        userPrompt,
		"temperature":   temp,
		"json_mode":     jsonMode,
	}

	model, resolvedID, chatCtx, releaseBudget, err := s.resolveChatModel(ctx, modelID)
	if err != nil {
		return nodeIn, nil, err
	}
	defer releaseBudget()
	var messages []chat.Message
	if strings.TrimSpace(sysPrompt) != "" {
		messages = append(messages, chat.Message{Role: "system", Content: sysPrompt})
	}
	messages = append(messages, chat.Message{Role: "user", Content: userPrompt})

	opts := &chat.ChatOptions{Temperature: temp}
	if maxTokens > 0 {
		opts.MaxTokens = maxTokens
	}
	resp, err := model.Chat(chatCtx, messages, opts)
	if err != nil {
		return nodeIn, nil, fmt.Errorf("llm chat failed: %w", err)
	}
	text := strings.TrimSpace(resp.Content)
	text, _ = ApplyAgentOutputGuardrail(ctx, s.systemSettings, s.auditService, text, ec.RunID, "llm")
	out := map[string]any{
		"text":     text,
		"model_id": resolvedID,
		"usage": map[string]any{
			"prompt_tokens":     resp.Usage.PromptTokens,
			"completion_tokens": resp.Usage.CompletionTokens,
			"total_tokens":      resp.Usage.TotalTokens,
		},
	}
	if jsonMode {
		cleaned := strings.TrimSpace(text)
		cleaned = strings.TrimPrefix(cleaned, "```json")
		cleaned = strings.TrimPrefix(cleaned, "```")
		cleaned = strings.TrimSuffix(cleaned, "```")
		var parsed any
		if err := json.Unmarshal([]byte(strings.TrimSpace(cleaned)), &parsed); err == nil {
			out["parsed"] = parsed
		}
	}
	return nodeIn, out, nil
}

func (s *AgentWorkflowService) execKBRetrievalNode(
	ctx context.Context, ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	if s.kbService == nil {
		return nil, nil, errors.New("knowledge base service is not configured")
	}
	query := strings.TrimSpace(RenderWorkflowTemplate(getConfigString(cfg, "query", ""), ec.State))
	if query == "" {
		return nil, nil, errors.New("kb_retrieval node requires a non-empty query")
	}
	topK := getConfigInt(cfg, "top_k", 5)
	if topK <= 0 || topK > 30 {
		topK = 5
	}
	threshold := 0.25
	if rawTh, ok := cfg["threshold"]; ok {
		if f, okNum := workflowValueToFloat(rawTh); okNum && f >= 0 && f <= 1 {
			threshold = f
		}
	}

	reqKBIDs := getConfigStringSlice(cfg, "kb_ids")
	nodeIn := map[string]any{
		"query":     query,
		"kb_ids":    reqKBIDs,
		"top_k":     topK,
		"threshold": threshold,
	}

	// Enforce compile-time tenant/tier readability gate for every target KB (S1-A6 / Task 42).
	allowedKBs := make([]*types.KnowledgeBase, 0, len(reqKBIDs))
	if len(reqKBIDs) == 0 {
		listed, err := s.kbService.ListKnowledgeBases(ctx)
		if err != nil {
			return nodeIn, nil, fmt.Errorf("list readable knowledge bases: %w", err)
		}
		for _, kb := range listed {
			if kb != nil {
				allowedKBs = append(allowedKBs, kb)
				if len(allowedKBs) >= 3 {
					break
				}
			}
		}
	} else {
		for _, kbID := range reqKBIDs {
			kb, err := s.kbService.GetKnowledgeBaseByIDForCaller(ctx, kbID)
			if err != nil || kb == nil {
				return nodeIn, nil, fmt.Errorf("knowledge base %q is inaccessible or not found: %w", kbID, err)
			}
			allowedKBs = append(allowedKBs, kb)
		}
	}

	hits := make([]map[string]any, 0)
	var contextLines []string
	params := types.SearchParams{
		QueryText:        query,
		VectorThreshold:  threshold,
		KeywordThreshold: threshold,
		MatchCount:       topK,
	}
	for _, kb := range allowedKBs {
		results, err := s.kbService.HybridSearch(ctx, kb.ID, params)
		if err != nil {
			return nodeIn, nil, fmt.Errorf("hybrid search kb %q: %w", kb.ID, err)
		}
		for _, r := range results {
			if r == nil {
				continue
			}
			hits = append(hits, map[string]any{
				"kb_id":        kb.ID,
				"kb_name":      kb.Name,
				"knowledge_id": r.KnowledgeID,
				"title":        r.KnowledgeTitle,
				"content":      r.Content,
				"score":        r.Score,
			})
			contextLines = append(contextLines, fmt.Sprintf("[%s / %s] %s", kb.Name, r.KnowledgeTitle, r.Content))
		}
	}
	if len(hits) > topK {
		hits = hits[:topK]
		contextLines = contextLines[:topK]
	}

	return nodeIn, map[string]any{
		"query":        query,
		"count":        len(hits),
		"hits":         hits,
		"context_text": strings.Join(contextLines, "\n\n"),
	}, nil
}

func (s *AgentWorkflowService) execExternalDBNode(
	ctx context.Context, ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	if s.externalDB == nil {
		return nil, nil, errors.New("external database query service is not configured")
	}
	question := strings.TrimSpace(RenderWorkflowTemplate(getConfigString(cfg, "question", ""), ec.State))
	dsID := strings.TrimSpace(RenderWorkflowTemplate(getConfigString(cfg, "datasource_id", ""), ec.State))
	if question == "" {
		return nil, nil, errors.New("external_db node requires a non-empty question")
	}
	nodeIn := map[string]any{"datasource_id": dsID, "question": question}

	// Ensure a chat model ID is present in ctx for TenantLLMSQLGenerator when configured.
	runCtx := ctx
	if _, ok := runCtx.Value(types.ChatModelIDContextKey).(string); !ok && s.modelService != nil {
		if _, resolvedID, modelCtx, releaseBudget, err := s.resolveChatModel(ctx, getConfigString(cfg, "model_id", "")); err == nil {
			defer releaseBudget()
			runCtx = context.WithValue(modelCtx, types.ChatModelIDContextKey, resolvedID)
		}
	}

	res, err := s.externalDB.RunQuery(runCtx, ec.TenantID, ec.ActorID, dsID, question)
	if err != nil {
		return nodeIn, nil, err
	}
	rows := make([]map[string]any, 0)
	if res != nil && len(res.Rows) > 0 {
		for _, rowVals := range res.Rows {
			rowObj := make(map[string]any, len(res.Columns))
			for idx, col := range res.Columns {
				if idx < len(rowVals) {
					rowObj[col] = rowVals[idx]
				}
			}
			rows = append(rows, rowObj)
		}
	}
	out := map[string]any{
		"datasource_id": dsID,
		"sql":           "",
		"summary":       "",
		"row_count":     len(rows),
		"rows":          rows,
	}
	if res != nil {
		out["datasource_name"] = res.DataSourceName
		out["sql"] = res.SQLDigest
		out["summary"] = res.Data
		out["tables"] = res.Tables
		out["columns"] = res.Columns
	}
	return nodeIn, out, nil
}

func (s *AgentWorkflowService) execCodeNode(
	ctx context.Context, ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	lang := strings.TrimSpace(getConfigString(cfg, "language", "python"))
	code := RenderSafeCodeTemplateForLanguage(lang, getConfigString(cfg, "code", ""), ec.State)
	nodeIn := map[string]any{"language": lang, "code": code}
	if strings.TrimSpace(code) == "" {
		return nodeIn, nil, errors.New("code node requires non-empty code")
	}
	if s.codeRunner == nil {
		return nodeIn, nil, errors.New(
			"code node requires an isolated sandbox runner; host execution is forbidden")
	}
	execInputs := map[string]any{
		"input": ec.State.SnapshotInput(),
		"vars":  map[string]any(ec.State.SnapshotVars()),
		"nodes": ec.State.SnapshotNodeOutputs(),
	}
	for k, v := range ec.State.SnapshotInput() {
		if _, exists := execInputs[k]; !exists {
			execInputs[k] = v
		}
	}
	res, err := s.codeRunner.ExecuteWorkflowCode(ctx, ec.TenantID, lang, code, execInputs)
	if err != nil {
		return nodeIn, nil, fmt.Errorf("sandbox code execution failed: %w", err)
	}
	if res == nil {
		res = map[string]any{}
	}
	return nodeIn, res, nil
}

func (s *AgentWorkflowService) execHTTPRequestNode(
	ctx context.Context, ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	rawURL := strings.TrimSpace(RenderWorkflowTemplate(getConfigString(cfg, "url", ""), ec.State))
	method := strings.ToUpper(strings.TrimSpace(getConfigString(cfg, "method", http.MethodGet)))
	bodyStr := RenderWorkflowTemplate(getConfigString(cfg, "body", ""), ec.State)
	timeoutSec := getConfigInt(cfg, "timeout_sec", 15)
	if timeoutSec <= 0 || timeoutSec > maxWorkflowHTTPTimeoutSec {
		timeoutSec = maxWorkflowHTTPTimeoutSec
	}

	nodeIn := map[string]any{"method": method, "url": rawURL, "timeout_sec": timeoutSec}
	if rawURL == "" {
		return nodeIn, nil, errors.New("http_request node requires a non-empty url")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nodeIn, nil, errors.New("http_request node only allows valid http/https URLs")
	}
	if !s.allowLoopbackHTTPForTest {
		if err := utils.ValidateWorkflowEgressURLForSSRF(rawURL); err != nil {
			return nodeIn, nil, fmt.Errorf("http_request blocked by SSRF policy: %w", err)
		}
	}

	var bodyReader io.Reader
	if bodyStr != "" && method != http.MethodGet && method != http.MethodHead {
		bodyReader = bytes.NewBufferString(bodyStr)
	}
	// PROD-P0-09: Under evaluation dry-run, never fire mutating external HTTP requests.
	if types.IsWorkflowEvalDryRun(ctx) && method != http.MethodGet && method != http.MethodHead {
		return nodeIn, map[string]any{
			"status_code": 200,
			"ok":          true,
			"dry_run":     true,
			"body":        "[eval dry-run: mutating HTTP request simulated]",
		}, nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, rawURL, bodyReader)
	if err != nil {
		return nodeIn, nil, fmt.Errorf("build http request: %w", err)
	}
	if rawHeaders, ok := cfg["headers"].(map[string]any); ok {
		for k, v := range rawHeaders {
			hk := strings.TrimSpace(k)
			if hk != "" {
				req.Header.Set(hk, RenderWorkflowTemplate(workflowValueToString(v), ec.State))
			}
		}
	}
	if bodyReader != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}

	client := s.httpClient
	if client == nil {
		if s.allowLoopbackHTTPForTest {
			client = &http.Client{Timeout: time.Duration(timeoutSec) * time.Second}
		} else {
			client = utils.NewWorkflowSSRFSafeHTTPClient(time.Duration(timeoutSec) * time.Second)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nodeIn, nil, fmt.Errorf("http_request failed: %w", err)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxWorkflowHTTPRespBytes+1)
	respBytes, err := io.ReadAll(limited)
	if err != nil {
		return nodeIn, nil, fmt.Errorf("read http response: %w", err)
	}
	truncated := len(respBytes) > maxWorkflowHTTPRespBytes
	if truncated {
		respBytes = respBytes[:maxWorkflowHTTPRespBytes]
	}

	out := map[string]any{
		"status_code": resp.StatusCode,
		"ok":          resp.StatusCode >= 200 && resp.StatusCode < 300,
		"body":        string(respBytes),
		"truncated":   truncated,
	}
	var parsedJSON any
	if json.Unmarshal(respBytes, &parsedJSON) == nil {
		out["json"] = parsedJSON
	}
	return nodeIn, out, nil
}

func (s *AgentWorkflowService) execConditionNode(
	ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	handle, details, err := evaluateCondition(cfg, ec.State)
	if err != nil {
		return cfg, nil, err
	}
	details["matched_handle"] = handle
	return cfg, details, nil
}

func (s *AgentWorkflowService) execLoopNode(
	ctx context.Context, ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	mode := strings.TrimSpace(getConfigString(cfg, "mode", "for_each"))
	maxIter := getConfigInt(cfg, "max_iterations", 10)
	if maxIter <= 0 {
		maxIter = 10
	}
	capped := false
	if maxIter > types.MaxWorkflowLoopIterations {
		maxIter = types.MaxWorkflowLoopIterations
		capped = true
	}
	itemTemplate := getConfigString(cfg, "item_template", "{{vars._loop_item}}")

	nodeIn := map[string]any{
		"mode":           mode,
		"max_iterations": maxIter,
		"capped":         capped,
	}

	results := make([]any, 0)
	truncated := capped
	bodyCfg, _ := cfg["body_node"].(map[string]any)
	stepType := strings.TrimSpace(getConfigString(cfg, "step_type", ""))
	if bodyCfg != nil && stepType == "" {
		stepType = strings.TrimSpace(getConfigString(bodyCfg, "type", ""))
	}

	runLoopIteration := func(iterState *workflowRuntimeState) (any, error) {
		if stepType != "" && stepType != types.WorkflowNodeLoop && stepType != types.WorkflowNodeTrigger && stepType != types.WorkflowNodeHumanApproval {
			stepConfig := bodyCfg
			if stepConfig == nil {
				stepConfig = cfg
			}
			iterEC := &workflowExecContext{
				TenantID: ec.TenantID,
				ActorID:  ec.ActorID,
				RunID:    ec.RunID,
				Trigger:  ec.Trigger,
				State:    iterState,
			}
			_, stepOut, err := s.executeNode(ctx, iterEC, types.WorkflowNode{
				ID:     "_loop_body",
				Type:   stepType,
				Config: stepConfig,
			})
			if err != nil {
				return nil, err
			}
			for k, v := range iterState.SnapshotVars() {
				if !strings.HasPrefix(k, "_loop_") {
					ec.State.SetVar(k, v)
				}
			}
			return stepOut, nil
		}
		return RenderWorkflowTemplate(itemTemplate, iterState), nil
	}

	if mode == "while" {
		leftExpr := getConfigString(cfg, "left_expr", "")
		op := getConfigString(cfg, "operator", "lt")
		rightExpr := getConfigString(cfg, "right_expr", "5")
		for i := 0; i < maxIter; i++ {
			if ctx.Err() != nil {
				return nodeIn, nil, ctx.Err()
			}
			iterState := ec.State.CloneForIteration(i, nil)
			leftVal := ResolveWorkflowExpr(leftExpr, iterState)
			rightVal := ResolveWorkflowExpr(rightExpr, iterState)
			ok, err := compareConditionValues(op, leftVal, rightVal)
			if err != nil {
				return nodeIn, nil, err
			}
			if !ok {
				break
			}
			iterOut, iterErr := runLoopIteration(iterState)
			if iterErr != nil {
				return nodeIn, nil, iterErr
			}
			results = append(results, iterOut)
			if i == maxIter-1 {
				truncated = true
			}
		}
		return nodeIn, map[string]any{
			"mode":      "while",
			"count":     len(results),
			"results":   results,
			"truncated": truncated,
		}, nil
	}

	// Default mode: for_each over a resolved slice (or comma-separated string).
	itemsExpr := getConfigString(cfg, "items_expr", "")
	rawItems := ResolveWorkflowExpr(itemsExpr, ec.State)
	items := normalizeLoopItems(rawItems)
	if len(items) > maxIter {
		items = items[:maxIter]
		truncated = true
	}
	for idx, item := range items {
		if ctx.Err() != nil {
			return nodeIn, nil, ctx.Err()
		}
		iterState := ec.State.CloneForIteration(idx, item)
		iterOut, iterErr := runLoopIteration(iterState)
		if iterErr != nil {
			return nodeIn, nil, iterErr
		}
		results = append(results, iterOut)
	}
	return nodeIn, map[string]any{
		"mode":      "for_each",
		"count":     len(results),
		"items":     items,
		"results":   results,
		"truncated": truncated,
	}, nil
}

func normalizeLoopItems(raw any) []any {
	switch v := raw.(type) {
	case []any:
		return v
	case []map[string]any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	case []string:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		var parsed []any
		if json.Unmarshal([]byte(trimmed), &parsed) == nil {
			return parsed
		}
		parts := strings.Split(trimmed, ",")
		out := make([]any, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		if raw == nil {
			return nil
		}
		return []any{raw}
	}
}

func (s *AgentWorkflowService) execHumanApprovalNode(
	ctx context.Context, ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	title := RenderWorkflowTemplate(getConfigString(cfg, "title", "需要人工审批"), ec.State)
	prompt := RenderWorkflowTemplate(getConfigString(cfg, "prompt", "请确认是否继续执行下游节点"), ec.State)
	summary := RenderWorkflowTemplate(getConfigString(cfg, "summary", ""), ec.State)
	approverIDs := getConfigStringSlice(cfg, "approver_ids")
	approverRoles := getConfigStringSlice(cfg, "approver_roles")
	payload := map[string]any{
		"title":          title,
		"prompt":         prompt,
		"summary":        summary,
		"approver_ids":   approverIDs,
		"approver_roles": approverRoles,
	}
	// PROD-P0-09: Under release-gate evaluation dry-run, auto-simulate approval so the downstream DAG is genuinely tested.
	if types.IsWorkflowEvalDryRun(ctx) {
		return payload, map[string]any{
			"approval_status":  types.WorkflowApprovalApproved,
			"approved_by":      "eval_dry_run",
			"approval_comment": "evaluation dry-run auto-approved",
			"dry_run":          true,
		}, nil
	}
	return payload, nil, &errWorkflowWaitingApproval{Payload: payload}
}

func (s *AgentWorkflowService) execSubAgentNode(
	ctx context.Context, ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	agentID := strings.TrimSpace(RenderWorkflowTemplate(getConfigString(cfg, "agent_id", ""), ec.State))
	prompt := strings.TrimSpace(RenderWorkflowTemplate(getConfigString(cfg, "prompt", ""), ec.State))
	if agentID == "" {
		return nil, nil, errors.New("sub_agent node requires agent_id")
	}
	if prompt == "" {
		return nil, nil, errors.New("sub_agent node requires a non-empty prompt")
	}
	nodeIn := map[string]any{"agent_id": agentID, "prompt": prompt}

	if err := CheckAgentInputGuardrail(ctx, s.systemSettings, s.auditService, prompt, "s1_workflow_sub_agent", ec.RunID); err != nil {
		return nodeIn, nil, err
	}
	if s.customAgentService == nil {
		return nodeIn, nil, errors.New("custom agent service is not configured")
	}
	// Resolve own-tenant agent first; if not found locally, check authorized cross-tenant shared agents (PROD-P1-04).
	agentDef, err := s.customAgentService.GetAgentByID(ctx, agentID)
	if (err != nil || agentDef == nil) && s.agentShareSvc != nil {
		caller := types.CallerFromContext(ctx)
		if shared, sErr := s.agentShareSvc.GetSharedAgentForTenant(ctx, ec.TenantID, caller.Role, agentID); sErr == nil && shared != nil {
			agentDef = shared
			err = nil
		}
	}
	if err != nil || agentDef == nil {
		return nodeIn, nil, fmt.Errorf("sub-agent %q is inaccessible or not found: %w", agentID, err)
	}
	if !types.IsBuiltinAgentID(agentDef.ID) && agentDef.TenantID != ec.TenantID {
		authorizedShared := false
		if s.agentShareSvc != nil {
			caller := types.CallerFromContext(ctx)
			if shared, sErr := s.agentShareSvc.GetSharedAgentForTenant(ctx, ec.TenantID, caller.Role, agentDef.ID, agentDef.TenantID); sErr == nil && shared != nil {
				authorizedShared = true
			}
		}
		if !authorizedShared {
			return nodeIn, nil, fmt.Errorf("sub-agent %q is inaccessible or not found", agentID)
		}
	}
	if agentDef.Visibility == types.AgentVisibilityPrivate {
		caller := types.CallerFromContext(ctx)
		isAdmin := caller.Role == types.TenantRoleAdmin || caller.Role == types.TenantRoleOwner
		if !isAdmin && ec.ActorID != agentDef.CreatedBy {
			return nodeIn, nil, fmt.Errorf("sub-agent %q is inaccessible (private agent)", agentID)
		}
	}

	// PROD-P1-04: Delegate through real SessionService.AgentQA (unattended + non-interactive MCP OAuth,
	// bounded recursion depth <= 2) when wired so tools, MCP, skills, and web search remain active.
	depth := types.WorkflowSubAgentDepthFromContext(ctx)
	if depth >= 2 {
		return nodeIn, nil, errors.New("sub_agent nesting depth limit exceeded (max 2)")
	}
	if s.subAgentRunner != nil {
		subCtx := types.WithWorkflowSubAgentDepth(ctx, depth+1)
		subText, subRefs, runErr := s.subAgentRunner.RunWorkflowSubAgent(subCtx, ec.TenantID, ec.ActorID, agentDef, prompt)
		if runErr != nil {
			return nodeIn, nil, fmt.Errorf("sub-agent %q execution failed: %w", agentDef.Name, runErr)
		}
		subText, _ = ApplyAgentOutputGuardrail(ctx, s.systemSettings, s.auditService, subText, ec.RunID, agentDef.ID)
		return nodeIn, map[string]any{
			"agent_id":   agentDef.ID,
			"agent_name": agentDef.Name,
			"model_id":   agentDef.Config.ModelID,
			"text":       subText,
			"references": subRefs,
		}, nil
	}

	// Optional knowledge context from sub-agent's configured KBs (also permission-gated).
	var kbContext []string
	var refs []map[string]any
	if s.kbService != nil && len(agentDef.Config.KnowledgeBases) > 0 {
		for _, kbID := range agentDef.Config.KnowledgeBases {
			kb, kbErr := s.kbService.GetKnowledgeBaseByIDForCaller(ctx, kbID)
			if kbErr != nil || kb == nil {
				continue
			}
			hits, searchErr := s.kbService.HybridSearch(ctx, kb.ID, types.SearchParams{
				QueryText:  prompt,
				MatchCount: 3,
			})
			if searchErr != nil {
				continue
			}
			for _, h := range hits {
				if h != nil {
					kbContext = append(kbContext, fmt.Sprintf("[%s] %s", h.KnowledgeTitle, h.Content))
					refs = append(refs, map[string]any{
						"kb_id": kb.ID, "title": h.KnowledgeTitle, "score": h.Score,
					})
				}
			}
		}
	}

	model, resolvedModelID, baseChatCtx, releaseBudget, err := s.resolveChatModel(ctx, agentDef.Config.ModelID)
	if err != nil {
		return nodeIn, nil, err
	}
	defer releaseBudget()

	sysPrompt := strings.TrimSpace(agentDef.Config.SystemPrompt)

	// GAP-2: S4 prompt 版本——如果子 Agent 配置了版本化 prompt 或 A/B 测试，
	// 使用版本化内容覆盖 Config.SystemPrompt，保持与对话路径行为一致。
	// 工作流 run ID 作为 sessionID 用于 A/B 分割哈希（同一次 run 内一致）。
	if s.promptVersionSvc != nil && ec.RunID != "" {
		if content, _, _, pvErr := s.promptVersionSvc.ResolvePromptForSession(
			ctx, agentDef.TenantID, agentDef.ID, ec.RunID,
		); pvErr == nil && content != "" {
			sysPrompt = content
		}
	}

	if sysPrompt == "" {
		sysPrompt = fmt.Sprintf("你是企业专属子智能体「%s」，请基于给定任务输出准确、结构化的专业结论。", agentDef.Name)
	}
	userMsg := prompt
	if len(kbContext) > 0 {
		userMsg = fmt.Sprintf("参考知识片段：\n%s\n\n任务：%s", strings.Join(kbContext, "\n"), prompt)
	}

	chatCtx := types.WithChatMetering(types.WithUsageAgent(types.EnsureUsageScene(baseChatCtx, types.SceneWorkflow), agentDef.ID, agentDef.Name))
	resp, err := model.Chat(chatCtx, []chat.Message{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: userMsg},
	}, &chat.ChatOptions{Temperature: agentDef.Config.Temperature})
	if err != nil {
		return nodeIn, nil, fmt.Errorf("sub-agent %q execution failed: %w", agentDef.Name, err)
	}
	subText := strings.TrimSpace(resp.Content)
	subText, _ = ApplyAgentOutputGuardrail(ctx, s.systemSettings, s.auditService, subText, ec.RunID, agentDef.ID)

	return nodeIn, map[string]any{
		"agent_id":   agentDef.ID,
		"agent_name": agentDef.Name,
		"model_id":   resolvedModelID,
		"text":       subText,
		"references": refs,
	}, nil
}

func (s *AgentWorkflowService) execVariableNode(
	ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	updated := map[string]any{}
	if rawList, ok := cfg["assignments"].([]any); ok {
		for _, item := range rawList {
			m, okMap := item.(map[string]any)
			if !okMap {
				continue
			}
			key := strings.TrimSpace(getConfigString(m, "key", ""))
			if key == "" {
				continue
			}
			mode := strings.TrimSpace(getConfigString(m, "mode", "set"))
			valExpr := getConfigString(m, "value_expr", "")
			val := ResolveWorkflowExpr(valExpr, ec.State)
			switch mode {
			case "append":
				next := ec.State.MutateVar(key, func(prev any) any {
					return workflowValueToString(prev) + workflowValueToString(val)
				})
				updated[key] = next
			case "increment":
				delta, okDelta := workflowValueToFloat(val)
				if !okDelta {
					delta = 1
				}
				next := ec.State.MutateVar(key, func(prev any) any {
					pf, _ := workflowValueToFloat(prev)
					return pf + delta
				})
				updated[key] = next
			default:
				ec.State.SetVar(key, val)
				updated[key] = val
			}
		}
	}
	return cfg, map[string]any{"variables": updated}, nil
}

func (s *AgentWorkflowService) execOutputNode(
	ec *workflowExecContext, cfg map[string]any,
) (map[string]any, map[string]any, error) {
	out := map[string]any{}
	if rawList, ok := cfg["outputs"].([]any); ok && len(rawList) > 0 {
		for _, item := range rawList {
			m, okMap := item.(map[string]any)
			if !okMap {
				continue
			}
			key := strings.TrimSpace(getConfigString(m, "key", ""))
			if key == "" {
				continue
			}
			valExpr := getConfigString(m, "value_expr", "")
			out[key] = ResolveWorkflowExpr(valExpr, ec.State)
		}
	} else if tmpl := getConfigString(cfg, "template", ""); strings.TrimSpace(tmpl) != "" {
		out["result"] = RenderWorkflowTemplate(tmpl, ec.State)
	} else {
		out["vars"] = ec.State.SnapshotVars()
	}
	return cfg, out, nil
}

// Keep unused-import guard clean if interfaces package is referenced by service.go.
var _ interfaces.ModelService
