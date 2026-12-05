package types

import "time"

// APIKeyUsageRecord 记录单次 API Key 调用的 token 用量。
// 异步写入，不阻塞请求关键路径。
type APIKeyUsageRecord struct {
	ID           int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	APIKeyID     int64     `json:"api_key_id" gorm:"not null;index:idx_api_key_usage_key_time"`
	TenantID     uint64    `json:"tenant_id" gorm:"not null;index:idx_api_key_usage_tenant_time"`
	AgentID      string    `json:"agent_id" gorm:"type:varchar(128);not null;default:''"`
	SessionID    string    `json:"session_id,omitempty" gorm:"type:varchar(64);not null;default:''"`
	RequestID    string    `json:"request_id,omitempty" gorm:"type:varchar(64);not null;default:'';index"`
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

// OpenAIChatMessage mirrors one message item in POST /v1/chat/completions.
type OpenAIChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// OpenAIChatResult holds the real agent response text and token usage for S3 completions.
type OpenAIChatResult struct {
	Content      string
	InputTokens  int
	OutputTokens int
	TotalTokens  int
	IsEstimated  bool
	SessionID    string
	AgentName    string
}
