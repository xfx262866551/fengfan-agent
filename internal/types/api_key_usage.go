package types

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// APIKeyUsageRecord 记录单次 API Key 调用的 token 用量。
// 异步写入，不阻塞请求关键路径。
type APIKeyUsageRecord struct {
	ID           int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	APIKeyID     int64     `json:"api_key_id" gorm:"not null;index:idx_api_key_usage_key_time"`
	TenantID     uint64    `json:"tenant_id" gorm:"not null;index:idx_api_key_usage_tenant_time"`
	AgentID      string    `json:"agent_id" gorm:"type:varchar(128);not null;default:''"`
	SessionID    string    `json:"session_id,omitempty" gorm:"type:varchar(64);not null;default:''"`
	RequestID    string    `json:"request_id,omitempty" gorm:"type:varchar(128);not null;default:'';index"`
	InputTokens  int       `json:"input_tokens" gorm:"not null;default:0"`
	OutputTokens int       `json:"output_tokens" gorm:"not null;default:0"`
	TotalTokens  int       `json:"total_tokens" gorm:"not null;default:0"`
	IsEstimated  bool      `json:"is_estimated" gorm:"not null;default:false"`
	DurationMs   int       `json:"duration_ms" gorm:"not null;default:0"`
	Status       string    `json:"status" gorm:"type:varchar(16);not null;default:'ok'"`
	ErrorMessage string    `json:"error_message,omitempty" gorm:"type:text;default:''"`
	CreatedAt    time.Time `json:"created_at"`
}

func (APIKeyUsageRecord) TableName() string { return "api_key_usage_records" }

// APIKeyUsageSummary 是按 key 聚合的用量统计。
type APIKeyUsageSummary struct {
	APIKeyID      int64 `json:"api_key_id"`
	TotalCalls    int64 `json:"total_calls"`
	TotalInput    int64 `json:"total_input_tokens"`
	TotalOutput   int64 `json:"total_output_tokens"`
	TotalTokens   int64 `json:"total_tokens"`
	ErrorCount    int64 `json:"error_count"`
	AvgDurationMs int   `json:"avg_duration_ms"`
}

// OpenAIImageURL represents an `image_url` block inside an OpenAI multimodal `content` array.
type OpenAIImageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

// OpenAIContentPart represents one element of an OpenAI multimodal `content` array.
type OpenAIContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *OpenAIImageURL `json:"image_url,omitempty"`
}

// OpenAIToolFunctionDef represents the `function` descriptor inside an OpenAI `tools` spec.
type OpenAIToolFunctionDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// OpenAIToolSpec represents one item in `tools` of POST /v1/chat/completions.
type OpenAIToolSpec struct {
	Type     string                `json:"type"`
	Function OpenAIToolFunctionDef `json:"function"`
}

// OpenAIToolCallFunction represents the `function` call emitted by or replayed to `/v1/chat/completions`.
type OpenAIToolCallFunction struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// OpenAIToolCall mirrors OpenAI `message.tool_calls[i]` and SSE `delta.tool_calls[i]`.
type OpenAIToolCall struct {
	Index    *int                   `json:"index,omitempty"`
	ID       string                 `json:"id,omitempty"`
	Type     string                 `json:"type,omitempty"`
	Function OpenAIToolCallFunction `json:"function"`
}

// OpenAIChatMessage mirrors one message item in POST /v1/chat/completions, supporting both
// plain string `content` and multimodal `[]OpenAIContentPart` arrays, plus `tool_calls` and `tool` turns.
type OpenAIChatMessage struct {
	Role         string              `json:"role"`
	Content      string              `json:"content"`
	ContentParts []OpenAIContentPart `json:"-"`
	ImageURLs    []string            `json:"-"`
	Name         string              `json:"name,omitempty"`
	ToolCallID   string              `json:"tool_call_id,omitempty"`
	ToolCalls    []OpenAIToolCall    `json:"tool_calls,omitempty"`
}

func (m *OpenAIChatMessage) UnmarshalJSON(data []byte) error {
	type wireMsg struct {
		Role       string           `json:"role"`
		Content    json.RawMessage  `json:"content"`
		Name       string           `json:"name,omitempty"`
		ToolCallID string           `json:"tool_call_id,omitempty"`
		ToolCalls  []OpenAIToolCall `json:"tool_calls,omitempty"`
	}
	var w wireMsg
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	m.Role = w.Role
	m.Name = w.Name
	m.ToolCallID = w.ToolCallID
	m.ToolCalls = w.ToolCalls
	m.Content = ""
	m.ContentParts = nil
	m.ImageURLs = nil

	trimmed := bytes.TrimSpace(w.Content)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		m.Content = s
		return nil
	}
	if trimmed[0] == '[' {
		var parts []OpenAIContentPart
		if err := json.Unmarshal(trimmed, &parts); err != nil {
			return fmt.Errorf("invalid multimodal content array: %w", err)
		}
		m.ContentParts = parts
		var texts []string
		for _, p := range parts {
			switch strings.ToLower(strings.TrimSpace(p.Type)) {
			case "text":
				if p.Text != "" {
					texts = append(texts, p.Text)
				}
			case "image_url":
				if p.ImageURL == nil || strings.TrimSpace(p.ImageURL.URL) == "" {
					return fmt.Errorf("image_url.url is required in multimodal content part")
				}
				m.ImageURLs = append(m.ImageURLs, strings.TrimSpace(p.ImageURL.URL))
			default:
				return fmt.Errorf("unsupported content part type %q", p.Type)
			}
		}
		m.Content = strings.Join(texts, "\n")
		return nil
	}
	return fmt.Errorf("message content must be a string, array, or null")
}

// OpenAIChatResult holds the real agent response text, optional tool_calls, and token usage for S3 completions.
type OpenAIChatResult struct {
	Content      string
	ToolCalls    []OpenAIToolCall
	FinishReason string
	InputTokens  int
	OutputTokens int
	TotalTokens  int
	IsEstimated  bool
	SessionID    string
	AgentName    string
}
