package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newRecordingHarness(t *testing.T) (*ChatRecordingService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.LLMUsage{}, &types.NoAnswerRecord{}))
	return NewChatRecordingService(
		repository.NewLLMUsageRepository(db),
		repository.NewNoAnswerRecordRepository(db),
		nil, // audit：本文件只测计量/无答案；问答审计见 handler/session/qa_audit_test.go
	), db
}

// A9 正例：BuildUsageFromResponse 从 usage JSON 构造记录并落库
func TestRecordLLMUsage(t *testing.T) {
	svc, db := newRecordingHarness(t)
	usage := BuildUsageFromResponse(100, "user-1", "deepseek", "deepseek-flash", "chat", "sess-1",
		map[string]interface{}{
			"input_tokens":                9078.0,
			"output_tokens":               1686.0,
			"cache_read_input_tokens":     4096.0,
			"cache_creation_input_tokens": 0.0,
			"server_tool_use":             map[string]interface{}{"web_search_requests": 2.0},
		})
	svc.RecordLLMUsage(context.Background(), usage)
	var row types.LLMUsage
	require.NoError(t, db.Where("tenant_id = ?", 100).First(&row).Error)
	assert.Equal(t, int64(9078), row.InputTokens)
	assert.Equal(t, int64(1686), row.OutputTokens)
	assert.Equal(t, 2, row.WebSearchRequests)
	assert.Equal(t, "chat", row.Scene)
}

// A11 正例：无答案登记
func TestRecordNoAnswer(t *testing.T) {
	svc, db := newRecordingHarness(t)
	svc.RecordNoAnswer(context.Background(), 100, "user-1", "公司年假几天", "sess-1", "dingtalk", types.NoAnswerReasonNoResults)
	var row types.NoAnswerRecord
	require.NoError(t, db.Where("tenant_id = ?", 100).First(&row).Error)
	assert.Equal(t, "公司年假几天", row.Question)
	assert.Equal(t, types.NoAnswerReasonNoResults, row.Reason)
}

// 记录失败不阻塞问答（best-effort）
func TestRecordingBestEffort(t *testing.T) {
	svc, _ := newRecordingHarness(t)
	// nil usage → repo returns error → logger only, no panic
	svc.RecordLLMUsage(context.Background(), nil)
	// nil repo → no panic (nil check)
	svc.RecordNoAnswer(context.Background(), 0, "", "", "", "", "")
}
