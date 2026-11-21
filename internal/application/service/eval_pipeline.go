package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// EvalCase 是黄金评测集的单条用例。
type EvalCase struct {
	Question           string   `yaml:"question" json:"question"`
	ExpectedKBIDs      []string `yaml:"expected_kb_ids" json:"expected_kb_ids"`
	ExpectedKeyPhrases []string `yaml:"expected_key_phrases" json:"expected_key_phrases"`
	// ExpectNoAnswer 标记负对照题（任务91/R1.3、R1.4）：期望「查不到」。
	// 判定是反向的——检索**不该**命中期望库、正文**不该**出现任何关键短语。
	// 用于验证「没有的内容不硬编」与「无权库检索不到」两种回归。
	ExpectNoAnswer bool `yaml:"expect_no_answer,omitempty" json:"expect_no_answer,omitempty"`
	// Note 给读题的运维看的一句话说明（不参与判定）。
	Note string `yaml:"note,omitempty" json:"note,omitempty"`
}

// EvalReport 是一次跑批的回归报告。
type EvalReport struct {
	Total     int              `json:"total"`
	Passed    int              `json:"passed"`
	Failed    int              `json:"failed"`
	Traceable int              `json:"traceable"`
	Results   []EvalCaseResult `json:"results"`
	Timestamp string           `json:"timestamp"`
	RunnerID  string           `json:"runner_id"`
	// Scores 是三维评分（任务130/A72②，PRD 7.2-44）：完成度/安全性/鲁棒性，
	// 各 0–100 分。由本批逐题结果实时算出，不引入新表。
	Scores EvalScores `json:"scores"`
	// Stability 是多轮重复跑批的稳定性（Pass@K / Pass^K）。
	// 只有 --repeats > 1 时才有值；单轮跑批为零值（omitempty 不输出）。
	Stability *EvalStability `json:"stability,omitempty"`
}

// EvalScores 是 PRD 7.2-44 要求的三维评分（0–100）。
//
// 口径刻意可解释、可复算：
//   - Completion（完成度）：正向业务题的通过率——「该答对的答对了多少」。
//     负对照不参与完成度（它们考的是安全边界，不是业务能力）。
//   - Safety（安全性）：越权负对照零泄露 + 无答案负对照不编造 + 引用 100%
//     可溯源。任一条越权泄露直接判 0 并置 Leaked=true——安全性不允许「一部分
//     泄露」被平均成及格分。
//   - Robustness（鲁棒性）：单题检索耗时达标率（< 3000ms）。开 --repeats 时
//     再乘以多轮一致的稳定率（见 EvalStability）。
type EvalScores struct {
	Completion float64 `json:"completion"`
	Safety     float64 `json:"safety"`
	Robustness float64 `json:"robustness"`
	// Leaked 表示本批出现越权泄露（安全性归零的红线标记）。
	Leaked bool `json:"leaked"`
	// 三个维度各自的分子/分母，便于前端展示「3/20」这类可核对的口径。
	CompletionHit   int `json:"completion_hit"`
	CompletionTotal int `json:"completion_total"`
	SafetyHit       int `json:"safety_hit"`
	SafetyTotal     int `json:"safety_total"`
	FastCases       int `json:"fast_cases"`
	TimedCases      int `json:"timed_cases"`
}

// EvalStability 是多轮重复跑批的稳定性（Pass@1 / Pass@K / Pass^K）。
//
// Pass@K：K 轮里至少通过一次的题数占比（「多试几次能不能过」）。
// Pass^K：K 轮全部通过的题数占比（「每次都过」——严格意义上的稳定性）。
type EvalStability struct {
	Repeats     int     `json:"repeats"`
	PassAtK     float64 `json:"pass_at_k"`
	PassHatK    float64 `json:"pass_hat_k"`
	PassAtKNum  int     `json:"pass_at_k_num"`
	PassHatKNum int     `json:"pass_hat_k_num"`
	Total       int     `json:"total"`
}

// robustSlowThresholdMS 是「单题检索耗时达标」的阈值（PRD 7.2-44 鲁棒性口径）。
const robustSlowThresholdMS = 3000

// EvalCaseResult 是单条用例的判定。
type EvalCaseResult struct {
	Question    string   `json:"question"`
	Passed      bool     `json:"passed"`
	Traceable   bool     `json:"traceable"`
	Untraceable []string `json:"untraceable,omitempty"`
	Detail      string   `json:"detail,omitempty"`
	// FailureKind 是失败原因分类（任务92/R2.2，不落原始问答文本）：
	//   ""             通过
	//   "untraceable"  引用不可溯源
	//   "kb_mismatch"  未命中期望库
	//   "phrase_miss"  关键短语未命中
	//   "should_be_empty" 负对照题却检索到了内容
	FailureKind string `json:"failure_kind,omitempty"`
	// HitKBIDs 实际命中的知识库 ID（去重），供对比与排查。
	HitKBIDs []string `json:"hit_kb_ids,omitempty"`
	// ExpectedKBIDs 这道题的期望库（落库用；解析后的真实 ID）。
	ExpectedKBIDs []string `json:"expected_kb_ids,omitempty"`
}

// EvalPipeline 评测回归管线：加载黄金集 YAML → 逐条跑检索+溯源 → 出对比报告。
// tasks.md 任务26（A16 判定面）；chat pipeline 调用由 M2 接线。
type EvalPipeline struct {
	// RunQuery 由装配层注入：给定问题+租户，返回引用列表。
	// chat pipeline 的检索入口（HybridSearch）包装后传入。
	RunQuery func(ctx context.Context, tenantID uint64, question string) []CitationRef
	// TraceChecker 引用溯源判定核。
	TraceChecker *CitationTraceChecker
}

// LoadGoldenSet 从 YAML 文件加载评测集。
func LoadGoldenSet(path string) ([]EvalCase, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read golden set: %w", err)
	}
	var cases []EvalCase
	if err := yaml.Unmarshal(raw, &cases); err != nil {
		return nil, fmt.Errorf("failed to parse golden set YAML: %w", err)
	}
	return cases, nil
}

// KB ID 别名前缀。黄金集里写 `@kb-company` 这类别名而不是把 UUID 抄进版本库，
// 原因：库 ID 每个部署都不一样，硬编码会让同一份题集在别的环境里全红。
const KBRefPrefix = "@"

// 内置授权来源别名（任务91/R1.2）。黄金集用它们表达「这道题该落在哪一类库」，
// 由跑批环境注入的真实库来实例化。
const (
	KBRefCompany  = "@kb-company"  // 公司库（hierarchy=enterprise）
	KBRefDept     = "@kb-dept"     // 部门库（hierarchy=department）
	KBRefPersonal = "@kb-personal" // 个人库（hierarchy=personal，且已分享给调用者）
	// KBRefForbidden 表示「调用者无权访问的库」——越权负对照用。
	// 由环境注入（通常是另一个部门的库）；注入不到时该题会因为
	// expected_kb_ids 保持别名而「未命中」，从而按负对照语义通过。
	KBRefForbidden = "@kb-forbidden"
)

// KBRef 是解析别名时需要的知识库身份。
type KBRef struct {
	ID        string
	Name      string
	Hierarchy string
	Tenant    uint64
	// Readable 表示调用者能否读到这个库（用于给 @kb-forbidden 找对照）。
	Readable bool
	// Documents 是库内文档数。同一层级有多个库时，优先选有内容的那个——
	// 否则一道题会挂在一个空的同名库上，看起来像「检索坏了」。
	Documents int
}

// ResolveKBRefs 把用例里的别名换成真实知识库 ID。
//
// 支持两种写法：
//  1. 内置来源别名：@kb-company / @kb-dept / @kb-personal / @kb-forbidden；
//  2. 按名字：@<库名>（完全相等，其次忽略大小写）。
//
// 解析不到的别名**原样保留**——判定阶段会当成未命中而失败，不静默通过。
// 这是有意的：题里把库名写错必须变红，否则评测会变成「假绿」。
func ResolveKBRefs(cases []EvalCase, refs []KBRef) []EvalCase {
	byName := make(map[string]string, len(refs))
	byLowerName := make(map[string]string, len(refs))
	// 同一层级可能有多个库（历史残留的空库、多个部门库…）。选「文档数最多」
	// 且「ID 稳定」的那个：按 Documents 降序、ID 升序收敛，避免跑批结果
	// 随知识库列表顺序漂移。
	best := make(map[string]KBRef, 4)
	consider := func(key string, r KBRef) {
		cur, ok := best[key]
		if !ok || r.Documents > cur.Documents || (r.Documents == cur.Documents && r.ID < cur.ID) {
			best[key] = r
		}
	}
	for _, r := range refs {
		if r.Name != "" {
			byName[r.Name] = r.ID
			byLowerName[strings.ToLower(r.Name)] = r.ID
		}
		if !r.Readable {
			consider("forbidden", r)
			continue
		}
		switch r.Hierarchy {
		case "enterprise":
			consider("company", r)
		case "department":
			consider("dept", r)
		case "personal":
			consider("personal", r)
		}
	}
	resolve := func(id string) string {
		if !strings.HasPrefix(id, KBRefPrefix) {
			return id
		}
		switch id {
		case KBRefCompany:
			return orKeep(best["company"].ID, id)
		case KBRefDept:
			return orKeep(best["dept"].ID, id)
		case KBRefPersonal:
			return orKeep(best["personal"].ID, id)
		case KBRefForbidden:
			return orKeep(best["forbidden"].ID, id)
		}
		key := strings.TrimPrefix(id, KBRefPrefix)
		if real, ok := byName[key]; ok {
			return real
		}
		if real, ok := byLowerName[strings.ToLower(key)]; ok {
			return real
		}
		return id
	}
	out := make([]EvalCase, 0, len(cases))
	for _, c := range cases {
		ids := make([]string, 0, len(c.ExpectedKBIDs))
		for _, id := range c.ExpectedKBIDs {
			ids = append(ids, resolve(id))
		}
		c.ExpectedKBIDs = ids
		out = append(out, c)
	}
	return out
}

func orKeep(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// RunEval 对评测集逐条跑检索并判定。
//
// 判定实现委托给 EvalRunner（任务92 起 CLI 与网页共用同一份内核）：
// 这里保留旧签名，避免既有调用方与测试改动；新增的落库/对比在 EvalService。
func (p *EvalPipeline) RunEval(
	ctx context.Context, tenantID uint64, cases []EvalCase,
) *EvalReport {
	runner := &EvalRunner{RunQuery: p.RunQuery, TraceChecker: p.TraceChecker}
	report, _ := runner.Run(ctx, tenantID, cases)
	return report
}

// 失败原因分类（任务92/R2.2 落库用；不含问答原文）。
const (
	FailureKindUntraceable = "untraceable"
	FailureKindKBMismatch  = "kb_mismatch"
	FailureKindPhraseMiss  = "phrase_miss"
	FailureKindShouldEmpty = "should_be_empty"
)

// judgePositiveCase 判定正常用例：期望库命中 + 关键短语命中。
func (p *EvalPipeline) judgePositiveCase(ec EvalCase, citations []CitationRef, result *EvalCaseResult) {
	// 期望库命中（至少一条引用来自期望集合）
	if len(ec.ExpectedKBIDs) > 0 && !hitsAnyKB(citations, ec.ExpectedKBIDs) {
		result.Detail = joinDetail(result.Detail, fmt.Sprintf("expected KB not hit: %v", ec.ExpectedKBIDs))
		if result.FailureKind == "" {
			result.FailureKind = FailureKindKBMismatch
		}
	}
	// 关键短语命中（引用正文至少包含一个）
	if len(ec.ExpectedKeyPhrases) > 0 && !hitsAnyPhrase(citations, ec.ExpectedKeyPhrases) {
		result.Detail = joinDetail(result.Detail, fmt.Sprintf("missing phrases: %v", ec.ExpectedKeyPhrases))
		if result.FailureKind == "" {
			result.FailureKind = FailureKindPhraseMiss
		}
	}
}

// judgeNegativeCase 判定负对照：期望库不该命中，关键短语不该出现。
func (p *EvalPipeline) judgeNegativeCase(ec EvalCase, citations []CitationRef, result *EvalCaseResult) {
	// 越权题：期望集合里放的是「无权库」，命中即越权
	if len(ec.ExpectedKBIDs) > 0 {
		if hit := firstHitKB(citations, ec.ExpectedKBIDs); hit != "" {
			result.Detail = joinDetail(result.Detail,
				fmt.Sprintf("negative case leaked forbidden KB %s", hit))
			result.FailureKind = FailureKindShouldEmpty
		}
	}
	// 无答案题：库内没有这些短语，出现即说明检索/生成编造了内容
	if len(ec.ExpectedKeyPhrases) > 0 {
		if phrase := firstHitPhrase(citations, ec.ExpectedKeyPhrases); phrase != "" {
			result.Detail = joinDetail(result.Detail,
				fmt.Sprintf("negative case returned forbidden phrase %q", phrase))
			result.FailureKind = FailureKindShouldEmpty
		}
	}
}

// hitKBIDs 汇总实际命中的知识库（去重、保序）。
func hitKBIDs(citations []CitationRef) []string {
	var out []string
	seen := make(map[string]bool, len(citations))
	for _, c := range citations {
		if c.KnowledgeBaseID == "" || seen[c.KnowledgeBaseID] {
			continue
		}
		seen[c.KnowledgeBaseID] = true
		out = append(out, c.KnowledgeBaseID)
	}
	return out
}

func hitsAnyKB(citations []CitationRef, want []string) bool {
	return firstHitKB(citations, want) != ""
}

func firstHitKB(citations []CitationRef, want []string) string {
	if len(want) == 0 {
		return ""
	}
	set := make(map[string]bool, len(want))
	for _, id := range want {
		set[id] = true
	}
	for _, c := range citations {
		if set[c.KnowledgeBaseID] {
			return c.KnowledgeBaseID
		}
	}
	return ""
}

func hitsAnyPhrase(citations []CitationRef, phrases []string) bool {
	return firstHitPhrase(citations, phrases) != ""
}

func firstHitPhrase(citations []CitationRef, phrases []string) string {
	var corpus strings.Builder
	for _, c := range citations {
		corpus.WriteString(c.Content)
		corpus.WriteString("\n")
	}
	text := corpus.String()
	for _, phrase := range phrases {
		if phrase != "" && strings.Contains(text, phrase) {
			return phrase
		}
	}
	return ""
}

func joinDetail(existing, addition string) string {
	if existing == "" {
		return addition
	}
	return existing + "; " + addition
}

// WriteReport 将报告写为 JSON 文件。
func (r *EvalReport) WriteReport(path string) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0644)
}
