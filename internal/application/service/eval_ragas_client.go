package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// RAGASEvalItem is one sample sent to the Python services/eval-ragas microservice.
type RAGASEvalItem struct {
	Question    string   `json:"question"`
	Answer      string   `json:"answer"`
	Contexts    []string `json:"contexts"`
	GroundTruth string   `json:"ground_truth"`
}

// RAGASItemScores holds the 4 RAGAS metrics (0.0-1.0) returned per item.
type RAGASItemScores struct {
	Faithfulness     float64 `json:"faithfulness"`
	AnswerRelevancy  float64 `json:"answer_relevancy"`
	ContextPrecision float64 `json:"context_precision"`
	ContextRecall    float64 `json:"context_recall"`
}

// RAGASEvalResponse mirrors POST /v1/evaluate response from services/eval-ragas.
type RAGASEvalResponse struct {
	Engine  string            `json:"engine"`
	Summary RAGASItemScores   `json:"summary"`
	Items   []RAGASItemScores `json:"items"`
}

// RAGASHealthStatus describes the live health probe result for the Python RAGAS sidecar.
type RAGASHealthStatus struct {
	Available bool   `json:"available"`
	URL       string `json:"url"`
	Engine    string `json:"engine"`
	Service   string `json:"service,omitempty"`
	Error     string `json:"error,omitempty"`
}

// RAGASClient calls the Python eval-ragas sidecar (S2-c).
type RAGASClient struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// NewRAGASClientFromEnv constructs a RAGASClient from EVAL_RAGAS_URL / EVAL_RAGAS_API_KEY.
func NewRAGASClientFromEnv() *RAGASClient {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("EVAL_RAGAS_URL")), "/")
	if base == "" {
		base = "http://127.0.0.1:8022"
	}
	return &RAGASClient{
		BaseURL: base,
		APIKey:  strings.TrimSpace(os.Getenv("EVAL_RAGAS_API_KEY")),
		HTTP:    &http.Client{Timeout: 30 * time.Second},
	}
}

// Health probes GET /healthz on the eval-ragas sidecar.
func (c *RAGASClient) Health(ctx context.Context) RAGASHealthStatus {
	st := RAGASHealthStatus{URL: c.BaseURL, Engine: "go_fallback"}
	if c == nil || c.BaseURL == "" {
		st.Error = "EVAL_RAGAS_URL is not configured"
		return st
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, c.BaseURL+"/healthz", nil)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		st.Error = fmt.Sprintf("healthz status %d", resp.StatusCode)
		return st
	}
	var body struct {
		Status         string `json:"status"`
		Service        string `json:"service"`
		Engine         string `json:"engine"`
		AuthConfigured *bool  `json:"auth_configured"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		st.Error = err.Error()
		return st
	}
	authReady := body.AuthConfigured == nil || *body.AuthConfigured
	st.Available = strings.EqualFold(body.Status, "ok") && authReady && strings.TrimSpace(c.APIKey) != ""
	if !authReady || strings.TrimSpace(c.APIKey) == "" {
		st.Error = "EVAL_RAGAS_API_KEY is not configured"
	}
	st.Service = body.Service
	if body.Engine != "" {
		st.Engine = body.Engine
	}
	return st
}

// Evaluate posts RAG samples to POST /v1/evaluate on the Python eval-ragas sidecar.
func (c *RAGASClient) Evaluate(ctx context.Context, items []RAGASEvalItem) (*RAGASEvalResponse, error) {
	if c == nil || c.BaseURL == "" {
		return nil, fmt.Errorf("ragas client: base URL not configured")
	}
	payload, err := json.Marshal(map[string]any{"items": items})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/evaluate", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("ragas service unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("ragas service status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out RAGASEvalResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("ragas decode response: %w", err)
	}
	return &out, nil
}

func (c *RAGASClient) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// EvaluateRAGASFallback computes deterministic RAGAS-aligned metrics natively in Go
// when the optional Python eval-ragas sidecar is offline or unconfigured.
func EvaluateRAGASFallback(items []RAGASEvalItem) *RAGASEvalResponse {
	res := &RAGASEvalResponse{
		Engine: "go_fallback",
		Items:  make([]RAGASItemScores, 0, len(items)),
	}
	if len(items) == 0 {
		return res
	}
	var sumF, sumAR, sumCP, sumCR float64
	for _, it := range items {
		joinedCtx := strings.Join(it.Contexts, "\n")
		// 1. Faithfulness: claim/token support of answer by contexts.
		faith := tokenOverlapRatio(it.Answer, joinedCtx)
		if len(it.Contexts) == 0 {
			faith = 0
		}
		// 2. Answer Relevancy: alignment between question tokens and answer.
		relev := tokenOverlapRatio(it.Question, it.Answer)
		// 3. Context Precision: RAGAS rank-weighted Average Precision@K against ground truth / question.
		ref := it.GroundTruth
		if strings.TrimSpace(ref) == "" {
			ref = it.Question
		}
		cp := computeContextPrecisionAP(it.Contexts, ref)
		// 4. Context Recall: ground-truth fact coverage inside retrieved contexts.
		cr := tokenOverlapRatio(ref, joinedCtx)
		if len(it.Contexts) == 0 {
			cr = 0
		}
		sc := RAGASItemScores{
			Faithfulness:     roundMetric(faith),
			AnswerRelevancy:  roundMetric(relev),
			ContextPrecision: roundMetric(cp),
			ContextRecall:    roundMetric(cr),
		}
		res.Items = append(res.Items, sc)
		sumF += faith
		sumAR += relev
		sumCP += cp
		sumCR += cr
	}
	n := float64(len(items))
	res.Summary = RAGASItemScores{
		Faithfulness:     roundMetric(sumF / n),
		AnswerRelevancy:  roundMetric(sumAR / n),
		ContextPrecision: roundMetric(sumCP / n),
		ContextRecall:    roundMetric(sumCR / n),
	}
	return res
}

// computeContextPrecisionAP computes rank-weighted Average Precision@K as defined by RAGAS.
func computeContextPrecisionAP(contexts []string, reference string) float64 {
	if len(contexts) == 0 {
		return 0
	}
	relevantCount := 0
	weightedSum := 0.0
	for i, ctx := range contexts {
		if tokenOverlapRatio(reference, ctx) >= 0.25 {
			relevantCount++
			weightedSum += float64(relevantCount) / float64(i+1)
		}
	}
	if relevantCount == 0 {
		return 0
	}
	return clampUnit(weightedSum / float64(relevantCount))
}
