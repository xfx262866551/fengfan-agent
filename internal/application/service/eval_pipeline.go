package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

// EvalCase 是黄金评测集的单条用例。
type EvalCase struct {
	Question       string   `yaml:"question" json:"question"`
	ExpectedKBIDs  []string `yaml:"expected_kb_ids" json:"expected_kb_ids"`
	ExpectedKeyPhrases []string `yaml:"expected_key_phrases" json:"expected_key_phrases"`
}

// EvalReport 是一次跑批的回归报告。
type EvalReport struct {
	Total      int               `json:"total"`
	Passed     int               `json:"passed"`
	Failed     int               `json:"failed"`
	Traceable  int               `json:"traceable"`
	Results    []EvalCaseResult  `json:"results"`
	Timestamp  string            `json:"timestamp"`
	RunnerID   string            `json:"runner_id"`
}

// EvalCaseResult 是单条用例的判定。
type EvalCaseResult struct {
	Question    string   `json:"question"`
	Passed      bool     `json:"passed"`
	Traceable   bool     `json:"traceable"`
	Untraceable []string `json:"untraceable,omitempty"`
	Detail      string   `json:"detail,omitempty"`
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

// RunEval 对评测集逐条跑检索并判定：
//  1. 每条引用可溯源（A8：100%）；
//  2. 期望库命中：citations 中至少一条来自 expected_kb_ids（未配置则跳过）；
//  3. 关键短语命中：引用正文中至少出现 expected_key_phrases 的一个（未配置则跳过）。
func (p *EvalPipeline) RunEval(
	ctx context.Context, tenantID uint64, cases []EvalCase,
) *EvalReport {
	report := EvalReport{
		Total:    len(cases),
		RunnerID: uuid.NewString(),
		Timestamp: time.Now().Format(time.RFC3339),
	}
	for _, ec := range cases {
		result := EvalCaseResult{Question: ec.Question}
		citations := p.RunQuery(ctx, tenantID, ec.Question)
		// 溯源判定
		traceReport := p.TraceChecker.CheckTraceability(ctx, citations)
		result.Traceable = traceReport.Traceable == traceReport.Total
		result.Untraceable = traceReport.Untraceable

		var details []string
		// 期望库命中（至少一条引用来自期望集合）
		if len(ec.ExpectedKBIDs) > 0 {
			want := make(map[string]bool, len(ec.ExpectedKBIDs))
			for _, id := range ec.ExpectedKBIDs {
				want[id] = true
			}
			hit := false
			for _, c := range citations {
				if want[c.KnowledgeBaseID] {
					hit = true
					break
				}
			}
			if !hit {
				details = append(details, fmt.Sprintf("expected KB not hit: %v", ec.ExpectedKBIDs))
			}
		}
		// 关键短语命中（引用正文至少包含一个）
		if len(ec.ExpectedKeyPhrases) > 0 {
			var corpus strings.Builder
			for _, c := range citations {
				corpus.WriteString(c.Content)
				corpus.WriteString("\n")
			}
			hit := false
			for _, phrase := range ec.ExpectedKeyPhrases {
				if phrase != "" && strings.Contains(corpus.String(), phrase) {
					hit = true
					break
				}
			}
			if !hit {
				details = append(details, fmt.Sprintf("missing phrases: %v", ec.ExpectedKeyPhrases))
			}
		}
		if !result.Traceable {
			details = append(details, fmt.Sprintf("untraceable: %v", traceReport.Untraceable))
		}
		result.Passed = result.Traceable && len(details) == 0
		result.Detail = strings.Join(details, "; ")
		if result.Passed {
			report.Passed++
		} else {
			report.Failed++
		}
		if result.Traceable {
			report.Traceable++
		}
		report.Results = append(report.Results, result)
	}
	if report.Total > 0 {
		logger.Infof(ctx, "eval pipeline: total=%d passed=%d failed=%d traceable=%d",
			report.Total, report.Passed, report.Failed, report.Traceable)
	}
	return &report
}

// WriteReport 将报告写为 JSON 文件。
func (r *EvalReport) WriteReport(path string) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0644)
}
