package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	chatpipeline "github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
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

// retrievalAuditRecorder 已移除：改用真实审计仓储断言落库内容
// （只验"不 panic"的测试等于没测）。

// 任务20/A10"检索"类：检索审计必须真的落库，且命中 0 条也记——
// "检索没召回"与"模型没回答"是两种不同故障，只记命中会让排障无法区分。
func TestRecordRetrievalAuditWritesRow(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.AuditLog{}))
	audit := NewAuditLogService(repository.NewAuditLogRepository(db))
	svc := NewChatRecordingService(nil, nil, audit)
	ctx := context.Background()

	svc.RecordRetrievalAudit(ctx, chatpipeline.RetrievalAuditEvent{
		TenantID: 100, UserID: "u-1", SessionID: "s-1",
		KBCount: 2, HitCount: 7, TopScore: 0.87,
	})
	// 命中 0 条同样要记
	svc.RecordRetrievalAudit(ctx, chatpipeline.RetrievalAuditEvent{
		TenantID: 100, UserID: "u-1", SessionID: "s-2", KBCount: 1, HitCount: 0,
	})

	var rows []types.AuditLog
	require.NoError(t, db.Where("action = ?", string(types.AuditActionRetrievalPerformed)).
		Order("id").Find(&rows).Error)
	require.Len(t, rows, 2, "两次检索都应落库")

	assert.Equal(t, uint64(100), rows[0].TenantID)
	assert.Equal(t, "u-1", rows[0].ActorUserID)
	assert.Equal(t, "session", rows[0].ScopeType)
	assert.Equal(t, "s-1", rows[0].ScopeID)
	d := string(rows[0].Details)
	assert.Contains(t, d, `"hit_count":7`)
	assert.Contains(t, d, `"kb_count":2`)
	assert.Contains(t, d, `"top_score":0.87`)
	// 正文绝不入库
	assert.NotContains(t, d, "报销")

	assert.Contains(t, string(rows[1].Details), `"hit_count":0`,
		"命中 0 条也必须记录")
}

// 未接审计（nil）时静默跳过，不 panic。
func TestRecordRetrievalAuditNilAudit(t *testing.T) {
	svc := NewChatRecordingService(nil, nil, nil)
	assert.NotPanics(t, func() {
		svc.RecordRetrievalAudit(context.Background(), chatpipeline.RetrievalAuditEvent{TenantID: 1})
	})
}

type stubDirectPricingSource struct{ m *types.Model }

func (s *stubDirectPricingSource) GetModelByID(_ context.Context, _ string) (*types.Model, error) {
	return s.m, nil
}

func TestChatRecordingRejectsPoolRefAndEnrichesDirectPricing(t *testing.T) {
	svc, db := newRecordingHarness(t)
	svc.SetPricingSource(&stubDirectPricingSource{m: &types.Model{
		ID: "m-ds", Name: "火山-DS",
		Parameters: types.ModelParameters{
			Provider:      "openai",
			UpstreamModel: "deepseek-chat",
			Pricing: &types.ModelPricing{
				InputPerMillion:  2,
				OutputPerMillion: 8,
			},
		},
	}})

	// 1. pool:<id> 路由标识绝不允许写入 llm_usage
	svc.RecordLLMUsage(context.Background(), &types.LLMUsage{
		TenantID: 100, UserID: "user-1", ModelID: "pool:default-chat", InputTokens: 500, OutputTokens: 200,
	})
	var count int64
	require.NoError(t, db.Model(&types.LLMUsage{}).Count(&count).Error)
	assert.Zero(t, count, "pool:<id> 绝不得直接落库")

	// 2. 直连调用补齐真实 Provider / UpstreamModel / 单价冻结成本
	svc.RecordLLMUsage(context.Background(), &types.LLMUsage{
		ID:              "u-direct-1",
		TenantID:        100,
		UserID:          "user-1",
		ModelID:         "m-ds",
		Model:           "火山-DS",
		InputTokens:     1_000_000,
		OutputTokens:    500_000,
		AgentID:         "agent-1",
		AgentName:       "智能助手",
		ReasoningEffort: "high",
		ToolsUsed:       `["search_knowledge"]`,
	})
	var row types.LLMUsage
	require.NoError(t, db.First(&row, "id = ?", "u-direct-1").Error)
	assert.Equal(t, "openai", row.Provider)
	assert.Equal(t, "deepseek-chat", row.Model)
	assert.Equal(t, int64(6_000_000), row.EstimatedCostMicros)
	assert.Equal(t, "智能助手", row.AgentName)
	assert.Equal(t, "high", row.ReasoningEffort)
	assert.Equal(t, `["search_knowledge"]`, row.ToolsUsed)
}
