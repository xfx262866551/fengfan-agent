package langfuse

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ScoreInput represents a single evaluation score posted to Langfuse POST /api/public/scores.
type ScoreInput struct {
	TraceID       string  `json:"traceId"`
	ObservationID string  `json:"observationId,omitempty"`
	Name          string  `json:"name"`
	Value         float64 `json:"value"`
	DataType      string  `json:"dataType,omitempty"`
	Comment       string  `json:"comment,omitempty"`
}

// JudgeTemplate describes a Langfuse LLM-as-Judge evaluator configuration template
// ready to import or apply in Langfuse UI / API (S2-a).
type JudgeTemplate struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	ScoreName     string   `json:"score_name"`
	Description   string   `json:"description"`
	ScaleMin      float64  `json:"scale_min"`
	ScaleMax      float64  `json:"scale_max"`
	Variables     []string `json:"variables"`
	SystemPrompt  string   `json:"system_prompt"`
	UserPromptTpl string   `json:"user_prompt_template"`
}

// Host returns the configured Langfuse base URL (empty if manager is nil).
func (m *Manager) Host() string {
	if m == nil {
		return ""
	}
	return strings.TrimRight(m.cfg.Host, "/")
}

// ReportScore sends a numerical evaluation score to Langfuse REST API (POST /api/public/scores).
// Safe to call when Manager is nil or disabled (returns nil as a no-op).
func (m *Manager) ReportScore(ctx context.Context, sc ScoreInput) error {
	if m == nil || !m.Enabled() {
		return nil
	}
	if strings.TrimSpace(sc.TraceID) == "" || strings.TrimSpace(sc.Name) == "" {
		return nil
	}
	if sc.DataType == "" {
		sc.DataType = "NUMERIC"
	}
	payload, err := json.Marshal(sc)
	if err != nil {
		return fmt.Errorf("langfuse: marshal score: %w", err)
	}
	endpoint := strings.TrimRight(m.cfg.Host, "/") + "/api/public/scores"
	timeout := m.cfg.RequestTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	creds := m.cfg.PublicKey + ":" + m.cfg.SecretKey
	authHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte(creds))

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt*150) * time.Millisecond):
			}
		}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if reqErr != nil {
			return fmt.Errorf("langfuse: build score request: %w", reqErr)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", authHeader)

		resp, doErr := client.Do(req)
		if doErr != nil {
			lastErr = fmt.Errorf("langfuse: post score %q: %w", sc.Name, doErr)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		lastErr = fmt.Errorf("langfuse: post score %q status=%d body=%s", sc.Name, resp.StatusCode, strings.TrimSpace(string(body)))
		if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return lastErr
		}
	}
	return lastErr
}

// DefaultJudgeTemplates returns the four standard S2-a LLM-as-Judge evaluator templates
// (Correctness, Completeness, Groundedness, Relevancy) aligned with Langfuse Evaluators.
func DefaultJudgeTemplates() []JudgeTemplate {
	return []JudgeTemplate{
		{
			ID:          "s2-judge-correctness",
			Name:        "Correctness（事实正确性）",
			ScoreName:   "correctness",
			Description: "评估回答相对标准事实或制度条款的准确性，识别数字、日期、规则误差。",
			ScaleMin:    0,
			ScaleMax:    1,
			Variables:   []string{"input", "output", "ground_truth"},
			SystemPrompt: "You are a strict enterprise QA evaluator. Score factual correctness from 0.0 to 1.0 " +
				"comparing the candidate answer against the reference facts. Return JSON: {\"score\": 0.0-1.0, \"reasoning\": \"...\"}.",
			UserPromptTpl: "Question: {{input}}\nReference Facts: {{ground_truth}}\nCandidate Answer: {{output}}",
		},
		{
			ID:          "s2-judge-completeness",
			Name:        "Completeness（要点完整性）",
			ScoreName:   "completeness",
			Description: "评估回答是否覆盖标准答案要求的所有关键条件、例外情形与步骤要点。",
			ScaleMin:    0,
			ScaleMax:    1,
			Variables:   []string{"input", "output", "ground_truth"},
			SystemPrompt: "You evaluate answer completeness from 0.0 to 1.0 based on coverage of all required key points. " +
				"Return JSON: {\"score\": 0.0-1.0, \"reasoning\": \"...\"}.",
			UserPromptTpl: "Question: {{input}}\nRequired Key Points: {{ground_truth}}\nCandidate Answer: {{output}}",
		},
		{
			ID:          "s2-judge-groundedness",
			Name:        "Groundedness（依据忠实度）",
			ScoreName:   "groundedness",
			Description: "评估回答中的每条陈述是否严格来源于检索上下文，识别幻觉或越界编造。",
			ScaleMin:    0,
			ScaleMax:    1,
			Variables:   []string{"input", "context", "output"},
			SystemPrompt: "You evaluate groundedness/faithfulness from 0.0 to 1.0: every factual claim in the output must be " +
				"supported by the provided context. Penalize hallucinations heavily. Return JSON: {\"score\": 0.0-1.0, \"reasoning\": \"...\"}.",
			UserPromptTpl: "Question: {{input}}\nRetrieved Context: {{context}}\nCandidate Answer: {{output}}",
		},
		{
			ID:          "s2-judge-relevancy",
			Name:        "Relevancy（问题相关性）",
			ScoreName:   "relevancy",
			Description: "评估回答是否直接聚焦并解决用户提问，无冗余跑题或答非所问。",
			ScaleMin:    0,
			ScaleMax:    1,
			Variables:   []string{"input", "output"},
			SystemPrompt: "You evaluate answer relevancy from 0.0 to 1.0: measure how directly and concisely the output " +
				"answers the user question. Return JSON: {\"score\": 0.0-1.0, \"reasoning\": \"...\"}.",
			UserPromptTpl: "Question: {{input}}\nCandidate Answer: {{output}}",
		},
	}
}
