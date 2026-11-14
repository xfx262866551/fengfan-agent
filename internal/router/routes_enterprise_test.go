package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// enterpriseHarness 集成测试底座（对齐 memoryAdmin 范式）：
// gin TestMode + sqlite 内存库 + 真实 service/仓储 + stub 审计。
type enterpriseHarness struct {
	db    *gorm.DB
	r     *gin.Engine
	audit *memoryAdminAudit
}

func newEnterpriseHarness(t *testing.T) *enterpriseHarness {
	t.Helper()
	previousMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(previousMode) })
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())),
		&gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(
		&types.EnterprisePlatformSettings{}, &types.EnterpriseKBColumns{},
		&types.KBAccessRequest{}, &types.AuditLog{},
		&types.LLMUsage{}, &types.NoAnswerRecord{}, &types.EphemeralSessionFile{},
		&types.MessageFeedback{}, &types.ExternalIdentity{},
	))
	require.NoError(t, db.Exec(`INSERT INTO enterprise_platform_settings (id) VALUES (1)`).Error)
	audit := &memoryAdminAudit{}
	auditService := interfaces.AuditLogService(audit)
	svc := service.NewKBTierAdminService(db, repository.NewKBAccessRequestRepository(db), auditService)
	stats := handler.NewOperationsStatsHandler(
		repository.NewLLMUsageRepository(db), repository.NewNoAnswerRecordRepository(db))
	ephemeral := service.NewEphemeralFileService(
		repository.NewEphemeralFileStore(db), echoTextParser{})
	files := handler.NewEphemeralFileHandler(ephemeral)
	mem := handler.NewMemoryArbitrationHandler(service.NewMemoryArbitrationService(db))
	feedback := handler.NewFeedbackHandler(service.NewFeedbackService(
		repository.NewMessageFeedbackRepository(db)))
	identities := handler.NewExternalIdentityHandler(service.NewExternalIdentityService(
		repository.NewExternalIdentityRepository(db)))
	// user_memory_entries 的模型未导出（service 包私有），按 000141 建表
	require.NoError(t, db.Exec(`CREATE TABLE IF NOT EXISTS user_memory_entries (
		id VARCHAR(36) PRIMARY KEY, user_id VARCHAR(36) NOT NULL,
		key VARCHAR(128) NOT NULL, value TEXT NOT NULL,
		source VARCHAR(32) NOT NULL DEFAULT 'conversation',
		confirmed BOOLEAN NOT NULL DEFAULT 0,
		created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
	)`).Error)
	r := gin.New()
	r.Use(middleware.ErrorHandler(), middleware.AuditServiceProvider(auditService))
	cfg := &config.Config{Tenant: &config.TenantConfig{}}
	g := &rbacGuards{cfg: cfg, apiKeyAuthorizer: middleware.NewAPIKeyRouteAuthorizer()}
	api := r.Group("/api/v1", g.apiKeyAuthorizer.Middleware())
	RegisterEnterpriseRoutes(api, EnterpriseHandlers{
		KBTier:     handler.NewKBTierAdminHandler(svc),
		Stats:      stats,
		Files:      files,
		Memory:     mem,
		Feedback:   feedback,
		Identities: identities,
	}, g)
	return &enterpriseHarness{db: db, r: r, audit: audit}
}

// enterpriseCtx 注入调用者身份（对齐 memoryAdminContext 范式）。
func enterpriseCtx(t *testing.T, tenant uint64, userID string, role types.TenantRole) context.Context {
	t.Helper()
	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, tenant)
	ctx = context.WithValue(ctx, types.UserIDContextKey, userID)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: userID})
	return types.WithCaller(ctx, types.Caller{TenantID: tenant, UserID: userID, Role: role})
}

func (h *enterpriseHarness) do(
	ctx context.Context, t *testing.T, method, path, body string, code int,
) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body)).WithContext(ctx)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	h.r.ServeHTTP(w, req)
	require.Equal(t, code, w.Code, "%s %s: %s", method, path, w.Body.String())
	return w
}

// A1 集成：建库 → 管理员设层级 → 非库主租户管理员 403
func TestEnterpriseSetTierIntegration(t *testing.T) {
	h := newEnterpriseHarness(t)
	require.NoError(t, h.db.Create(&types.EnterpriseKBColumns{
		ID: "kb-1", TenantID: 100, CreatorID: "creator-1",
	}).Error)
	admin := enterpriseCtx(t, 100, "admin-100", types.TenantRoleAdmin)
	h.do(admin, t, "PATCH", "/tenants/100/kbs/kb-1/tier",
		`{"hierarchy":"enterprise","data_level":"normal"}`, 200)
	var kb types.EnterpriseKBColumns
	require.NoError(t, h.db.Where("id = ?", "kb-1").First(&kb).Error)
	assert.Equal(t, string(types.KBHierarchyEnterprise), kb.Hierarchy)

	foreign := enterpriseCtx(t, 200, "admin-200", types.TenantRoleAdmin)
	h.do(foreign, t, "PATCH", "/tenants/200/kbs/kb-1/tier",
		`{"hierarchy":"department","data_level":"normal"}`, 403)
}

// A3/A5 集成：申请 → 去重 → 库主批准 → 协议开关
func TestEnterpriseRequestFlowIntegration(t *testing.T) {
	h := newEnterpriseHarness(t)
	require.NoError(t, h.db.Create(&types.EnterpriseKBColumns{
		ID: "kb-1", TenantID: 100, CreatorID: "creator-1",
	}).Error)
	requester := enterpriseCtx(t, 200, "user-1", types.TenantRoleContributor)
	ownerAdmin := enterpriseCtx(t, 100, "admin-100", types.TenantRoleAdmin)

	// 发起申请（成员即可）
	h.do(requester, t, "POST", "/tenants/200/kb-access-requests",
		`{"kb_id":"kb-1","reason":"跨部门协作"}`, 200)
	// 重复申请 → 400
	h.do(requester, t, "POST", "/tenants/200/kb-access-requests",
		`{"kb_id":"kb-1","reason":"再来"}`, 400)
	// 库主租户管理员查待审队列
	h.do(ownerAdmin, t, "GET", "/tenants/100/kb-access-requests", "", 200)
	// 非库主管理员待审队列是自己的空集
	h.do(enterpriseCtx(t, 200, "admin-200", types.TenantRoleAdmin),
		t, "GET", "/tenants/200/kb-access-requests", "", 200)

	// 拿到申请 ID（走 DB 断言，避免解析 JSON 顺序）
	var req types.KBAccessRequest
	require.NoError(t, h.db.Where("requester_user_id = ?", "user-1").First(&req).Error)
	// 审批人非库主租户 → 403
	h.do(enterpriseCtx(t, 200, "admin-200", types.TenantRoleAdmin),
		t, "POST", fmt.Sprintf("/tenants/200/kb-access-requests/%s/approve", req.ID),
		`{"review_message":""}`, 403)
	// 库主租户管理员批准 → 200
	h.do(ownerAdmin, t, "POST", fmt.Sprintf("/tenants/100/kb-access-requests/%s/approve", req.ID),
		`{"review_message":"同意"}`, 200)

	// A5 协议开关：默认未签 → 管理员签妥 → 非管理员 403
	h.do(ownerAdmin, t, "GET", "/tenants/100/settings/enterprise-agreement", "", 200)
	h.do(ownerAdmin, t, "PUT", "/tenants/100/settings/enterprise-agreement", `{"signed":true}`, 200)
	h.do(enterpriseCtx(t, 100, "user-2", types.TenantRoleContributor),
		t, "PUT", "/tenants/100/settings/enterprise-agreement", `{"signed":false}`, 403)
}

// echoTextParser 测试用解析器：把原文包一层，验证「解析→存文本」链路。
type echoTextParser struct{}

func (echoTextParser) ParseText(
	_ context.Context, _ string, raw []byte,
) (string, error) {
	return "parsed:" + string(raw), nil
}

// A14 集成：记忆写入→冲突 409→确认覆盖→列表→删除。
func TestMemoryArbitrationFlow(t *testing.T) {
	h := newEnterpriseHarness(t)
	caller := enterpriseCtx(t, 100, "user-1", types.TenantRoleContributor)

	// 首次写入（无冲突）
	h.do(caller, t, "PUT", "/tenants/100/memories/dept",
		`{"value":"我在研发部"}`, 200)
	// 同值重放（无冲突）
	h.do(caller, t, "PUT", "/tenants/100/memories/dept",
		`{"value":"我在研发部"}`, 200)
	// 不同值未确认 → 409 + 冲突详情
	w := h.do(caller, t, "PUT", "/tenants/100/memories/dept",
		`{"value":"我调到市场部了"}`, 409)
	assert.Contains(t, w.Body.String(), `"conflict"`)
	// 确认后覆盖 → 200
	h.do(caller, t, "PUT", "/tenants/100/memories/dept",
		`{"value":"我调到市场部了","confirmed":true}`, 200)
	w2 := h.do(caller, t, "GET", "/tenants/100/memories", "", 200)
	assert.Contains(t, w2.Body.String(), "我调到市场部了")
	// 删除后不可见
	h.do(caller, t, "DELETE", "/tenants/100/memories/dept", "", 200)
	w3 := h.do(caller, t, "GET", "/tenants/100/memories", "", 200)
	assert.NotContains(t, w3.Body.String(), "我调到市场部了")
}

// A16 任务27：点踩问题进入黄金集候选（成员提交；仅 Admin 查看候选）
func TestFeedbackGoldenCandidates(t *testing.T) {
	h := newEnterpriseHarness(t)
	member := enterpriseCtx(t, 100, "user-1", types.TenantRoleContributor)
	admin := enterpriseCtx(t, 100, "admin-100", types.TenantRoleAdmin)

	h.do(member, t, "POST", "/tenants/100/feedback",
		`{"question":"年假怎么算？","rating":"down","session_id":"s1"}`, 200)
	// 非法 rating → 400
	h.do(member, t, "POST", "/tenants/100/feedback",
		`{"question":"q","rating":"meh"}`, 400)
	// 成员不可查候选（Admin 专属）
	h.do(member, t, "GET", "/tenants/100/feedback/golden-candidates", "", 403)
	w := h.do(admin, t, "GET", "/tenants/100/feedback/golden-candidates", "", 200)
	assert.Contains(t, w.Body.String(), "年假怎么算")
}

// 任务10/16：外部身份映射（飞书/企微/钉钉），Admin 管理、幂等覆盖
func TestExternalIdentityMapping(t *testing.T) {
	h := newEnterpriseHarness(t)
	admin := enterpriseCtx(t, 100, "admin-100", types.TenantRoleAdmin)
	member := enterpriseCtx(t, 100, "user-1", types.TenantRoleContributor)

	h.do(admin, t, "PUT", "/tenants/100/external-identities",
		`{"source":"feishu","external_user_id":"ou_abc","user_id":"user-feishu-1"}`, 200)
	// 幂等覆盖：同一 (source, external_user_id) 更新 user_id
	h.do(admin, t, "PUT", "/tenants/100/external-identities",
		`{"source":"feishu","external_user_id":"ou_abc","user_id":"user-feishu-2"}`, 200)
	// 企微映射
	h.do(admin, t, "PUT", "/tenants/100/external-identities",
		`{"source":"wecom","external_user_id":"wx_userid_1","user_id":"user-wecom-1"}`, 200)
	// 非法 source → 400
	h.do(admin, t, "PUT", "/tenants/100/external-identities",
		`{"source":"slack","external_user_id":"x","user_id":"y"}`, 400)
	// 成员不可管理（Admin 专属）
	h.do(member, t, "PUT", "/tenants/100/external-identities",
		`{"source":"feishu","external_user_id":"ou_m","user_id":"u"}`, 403)

	w := h.do(admin, t, "GET", "/tenants/100/external-identities?source=feishu", "", 200)
	assert.Contains(t, w.Body.String(), "user-feishu-2")
	w2 := h.do(admin, t, "GET", "/tenants/100/external-identities?source=wecom", "", 200)
	assert.Contains(t, w2.Body.String(), "wx_userid_1")

	// 仓储解析：桥按 (source, external_user_id) 取到覆盖后的 user
	repo := repository.NewExternalIdentityRepository(h.db)
	identity, err := repo.FindByExternalUserID(t.Context(), "feishu", "ou_abc")
	require.NoError(t, err)
	assert.Equal(t, "user-feishu-2", identity.UserID)
}

func TestEphemeralFileUploadAndList(t *testing.T) {
	h := newEnterpriseHarness(t)
	caller := enterpriseCtx(t, 100, "user-1", types.TenantRoleContributor)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "合同要点.txt")
	require.NoError(t, err)
	_, err = fw.Write([]byte("付款周期 30 天"))
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/tenants/100/sessions/sess-1/files", &body)
	req = req.WithContext(caller)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	h.r.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"parse_status":"parsed"`)

	var row types.EphemeralSessionFile
	require.NoError(t, h.db.Where("session_id = ?", "sess-1").First(&row).Error)
	assert.Equal(t, "parsed:付款周期 30 天", row.ContentText)
	assert.Equal(t, "合同要点.txt", row.FileName)

	// 列表只返回元数据
	w2 := h.do(caller, t, "GET", "/tenants/100/sessions/sess-1/files", "", 200)
	assert.Contains(t, w2.Body.String(), `"file_name":"合同要点.txt"`)
	assert.NotContains(t, w2.Body.String(), "付款周期")
}
type statsResponse struct {
	Success           bool             `json:"success"`
	Period            string           `json:"period"`
	InputTokens       int64            `json:"input_tokens"`
	OutputTokens      int64            `json:"output_tokens"`
	WebSearchRequests int64            `json:"web_search_requests"`
	NoAnswerCounts    map[string]int64 `json:"no_answer_counts"`
	TotalNoAnswer     int64            `json:"total_no_answer"`
}

// A18 集成：计量与无答案记录按租户聚合，Admin 才可查。
func TestOperationsStatsIntegration(t *testing.T) {
	h := newEnterpriseHarness(t)
	admin := enterpriseCtx(t, 100, "admin-100", types.TenantRoleAdmin)

	require.NoError(t, h.db.Create(&types.LLMUsage{
		ID: "u-1", TenantID: 100, Provider: "deepseek", InputTokens: 100, OutputTokens: 50,
		WebSearchRequests: 2,
	}).Error)
	require.NoError(t, h.db.Create(&types.LLMUsage{
		ID: "u-2", TenantID: 100, Provider: "deepseek", InputTokens: 30, OutputTokens: 10,
		WebSearchRequests: 1,
	}).Error)
	// 邻租户的记录不得混入本租户统计（租户分区）
	require.NoError(t, h.db.Create(&types.LLMUsage{
		ID: "u-3", TenantID: 200, Provider: "deepseek", InputTokens: 999, OutputTokens: 999,
	}).Error)
	require.NoError(t, h.db.Create(&types.NoAnswerRecord{
		ID: "na-1", TenantID: 100, UserID: "user-1", Question: "报销标准？", Reason: "no_results",
	}).Error)
	require.NoError(t, h.db.Create(&types.NoAnswerRecord{
		ID: "na-2", TenantID: 100, UserID: "user-1", Question: "离职流程？", Reason: "gated",
	}).Error)

	w := h.do(admin, t, "GET", "/tenants/100/operations/stats", "", 200)
	var resp statsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Success)
	assert.Equal(t, int64(130), resp.InputTokens)
	assert.Equal(t, int64(60), resp.OutputTokens)
	assert.Equal(t, int64(3), resp.WebSearchRequests)
	assert.Equal(t, map[string]int64{"no_results": 1, "gated": 1}, resp.NoAnswerCounts)
	assert.Equal(t, int64(2), resp.TotalNoAnswer)

	// 非管理员 403（RBAC 双保险）
	h.do(enterpriseCtx(t, 100, "user-1", types.TenantRoleContributor),
		t, "GET", "/tenants/100/operations/stats", "", 403)
	// 邻租户管理员查到的是自己的（999 不在此处）
	foreignAdmin := enterpriseCtx(t, 200, "admin-200", types.TenantRoleAdmin)
	w2 := h.do(foreignAdmin, t, "GET", "/tenants/200/operations/stats", "", 200)
	var resp2 statsResponse
	require.NoError(t, json.Unmarshal(w2.Body.Bytes(), &resp2))
	assert.Equal(t, int64(999), resp2.InputTokens)
	assert.Empty(t, resp2.NoAnswerCounts)
	// 非法 days → 400
	h.do(admin, t, "GET", "/tenants/100/operations/stats?days=0", "", 400)
	h.do(admin, t, "GET", "/tenants/100/operations/stats?days=abc", "", 400)
}
