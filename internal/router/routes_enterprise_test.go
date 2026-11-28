package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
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
		&types.MessageFeedback{}, &types.ExternalIdentity{}, &types.ExternalOrgNode{},
	))
	require.NoError(t, db.Exec(`INSERT INTO enterprise_platform_settings (id) VALUES (1)`).Error)
	audit := &memoryAdminAudit{}
	auditService := interfaces.AuditLogService(audit)
	svc := service.NewKBTierAdminService(db, repository.NewKBAccessRequestRepository(db), auditService)
	stats := handler.NewOperationsStatsHandler(
		repository.NewLLMUsageRepository(db), repository.NewNoAnswerRecordRepository(db),
		service.NewUsageDepartmentService(
			repository.NewLLMUsageRepository(db), repository.NewExternalOrgNodeRepository(db)))
	ephemeral := service.NewEphemeralFileService(
		repository.NewEphemeralFileStore(db), echoTextParser{})
	files := handler.NewEphemeralFileHandler(ephemeral)
	mem := handler.NewMemoryArbitrationHandler(service.NewMemoryArbitrationService(db))
	feedback := handler.NewFeedbackHandler(service.NewFeedbackService(
		repository.NewMessageFeedbackRepository(db)))
	identities := handler.NewExternalIdentityHandler(service.NewExternalIdentityService(
		repository.NewExternalIdentityRepository(db)))
	sessionHistory := handler.NewSessionHistoryHandler(service.NewSessionHistoryService(db))
	// sessions/messages：导出按真实 schema 查询（000000_init + 000039）
	require.NoError(t, db.Exec(`
		CREATE TABLE IF NOT EXISTS sessions (
			id VARCHAR(64) PRIMARY KEY, tenant_id INTEGER NOT NULL DEFAULT 0,
			title VARCHAR(255), user_id VARCHAR(36),
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
		CREATE TABLE IF NOT EXISTS messages (
			id VARCHAR(64) PRIMARY KEY, request_id VARCHAR(36),
			session_id VARCHAR(64), role VARCHAR(16), content TEXT,
			is_completed BOOLEAN DEFAULT 0,
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
		);
	`).Error)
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
	RegisterMyExternalIdentityRoutes(api, identities)
	RegisterEnterpriseRoutes(api, EnterpriseHandlers{
		KBTier:         handler.NewKBTierAdminHandler(svc, nil),
		Stats:          stats,
		Files:          files,
		Memory:         mem,
		Feedback:       feedback,
		Identities:     identities,
		SessionHistory: sessionHistory,
		ToolTiers:      handler.NewToolTierHandler(),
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

// 任务10/16/132：外部身份映射（飞书/企微/钉钉），严格 1 对 1（冲突 409），支持解绑后再改绑与用户自查解绑
func TestExternalIdentityMapping(t *testing.T) {
	h := newEnterpriseHarness(t)
	admin := enterpriseCtx(t, 100, "admin-100", types.TenantRoleAdmin)
	member := enterpriseCtx(t, 100, "user-1", types.TenantRoleContributor)

	wPut := h.do(admin, t, "PUT", "/tenants/100/external-identities",
		`{"source":"feishu","external_user_id":"ou_abc","external_union_id":"union_abc","user_id":"user-feishu-1"}`, 200)
	var putResp struct {
		Success  bool `json:"success"`
		Identity struct {
			ID string `json:"id"`
		} `json:"identity"`
	}
	require.NoError(t, json.Unmarshal(wPut.Body.Bytes(), &putResp))
	require.NotEmpty(t, putResp.Identity.ID)

	// 严格 1 对 1（任务132）：同一外部账号不可直接抢绑到另一个平台用户 → 409 Conflict
	h.do(admin, t, "PUT", "/tenants/100/external-identities",
		`{"source":"feishu","external_user_id":"ou_abc","user_id":"user-feishu-2"}`, 409)
	// 先由管理员解绑 → 200
	h.do(admin, t, "DELETE", "/tenants/100/external-identities/"+putResp.Identity.ID, "", 200)
	// 解绑后可重新绑定到 user-feishu-2 → 200
	h.do(admin, t, "PUT", "/tenants/100/external-identities",
		`{"source":"feishu","external_user_id":"ou_abc","external_union_id":"union_abc","user_id":"user-feishu-2"}`, 200)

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

	// 仓储解析：桥按 (source, external_user_id) 取到解绑再绑后的 user-feishu-2
	repo := repository.NewExternalIdentityRepository(h.db)
	identity, err := repo.FindByExternalUserID(t.Context(), "feishu", "ou_abc")
	require.NoError(t, err)
	assert.Equal(t, "user-feishu-2", identity.UserID)

	// 自助查询与自助解绑路由（/auth/external-identities/mine*）
	selfUser := enterpriseCtx(t, 100, "user-feishu-2", types.TenantRoleContributor)
	wMine := h.do(selfUser, t, "GET", "/auth/external-identities/mine", "", 200)
	assert.Contains(t, wMine.Body.String(), "ou_abc")
	h.do(selfUser, t, "DELETE", "/auth/external-identities/mine/feishu", "", 200)
	wMineAfter := h.do(selfUser, t, "GET", "/auth/external-identities/mine", "", 200)
	assert.NotContains(t, wMineAfter.Body.String(), "ou_abc")
}

// 任务25/A15：会话历史自助导出（owner 可导出 JSON/Markdown；非 owner 404）
func TestSessionHistoryExport(t *testing.T) {
	h := newEnterpriseHarness(t)
	owner := enterpriseCtx(t, 100, "user-1", types.TenantRoleContributor)
	other := enterpriseCtx(t, 100, "user-2", types.TenantRoleContributor)

	require.NoError(t, h.db.Exec(
		`INSERT INTO sessions (id, tenant_id, title, user_id, created_at)
		 VALUES ('s1', 100, '报销咨询', 'user-1', datetime('now'))`).Error)
	require.NoError(t, h.db.Exec(
		`INSERT INTO messages (id, session_id, role, content, created_at)
		 VALUES ('m1', 's1', 'user', '报销标准是什么？', datetime('now'))`).Error)
	require.NoError(t, h.db.Exec(
		`INSERT INTO messages (id, session_id, role, content, created_at)
		 VALUES ('m2', 's1', 'assistant', '一线城市 500 元/晚。', datetime('now'))`).Error)

	// owner 导出 JSON
	w := h.do(owner, t, "GET", "/tenants/100/sessions/s1/export", "", 200)
	assert.Contains(t, w.Body.String(), "报销标准是什么")

	// owner 导出 Markdown（下载头 + 标题）
	w2 := h.do(owner, t, "GET", "/tenants/100/sessions/s1/export?format=markdown", "", 200)
	assert.Contains(t, w2.Header().Get("Content-Disposition"), "session-s1.md")
	assert.Contains(t, w2.Body.String(), "# 报销咨询")
	assert.Contains(t, w2.Body.String(), "## assistant")

	// 非 owner → 404（不泄露会话存在性）
	h.do(other, t, "GET", "/tenants/100/sessions/s1/export", "", 404)
}

// 任务19：部门维度用量报表（根部门置顶、无用量部门补 0、非管理员 403）
func TestDepartmentUsageReport(t *testing.T) {
	h := newEnterpriseHarness(t)

	// 部门映射：根(100) + 研发(101) + 市场(102)；103 已映射但窗口内无用量
	for _, node := range []*types.ExternalOrgNode{
		{ID: "n1", Source: "dingtalk", ExternalDeptID: "1", Name: "总公司", TenantID: 100, IsRoot: true},
		{ID: "n2", Source: "dingtalk", ExternalDeptID: "10", Name: "研发部", TenantID: 101},
		{ID: "n3", Source: "dingtalk", ExternalDeptID: "20", Name: "市场部", TenantID: 102},
		{ID: "n4", Source: "dingtalk", ExternalDeptID: "30", Name: "财务部", TenantID: 103},
	} {
		require.NoError(t, h.db.Create(node).Error)
	}
	require.NoError(t, h.db.Create(&types.LLMUsage{
		ID: "u-100", TenantID: 100, Provider: "deepseek", InputTokens: 10, OutputTokens: 5,
	}).Error)
	require.NoError(t, h.db.Create(&types.LLMUsage{
		ID: "u-101", TenantID: 101, Provider: "deepseek", InputTokens: 200, OutputTokens: 100,
		WebSearchRequests: 3,
	}).Error)
	require.NoError(t, h.db.Create(&types.LLMUsage{
		ID: "u-102", TenantID: 102, Provider: "deepseek", InputTokens: 50, OutputTokens: 25,
	}).Error)

	admin := enterpriseCtx(t, 100, "admin-100", types.TenantRoleAdmin)
	w := h.do(admin, t, "GET", "/tenants/100/operations/departments", "", 200)

	var resp struct {
		Success bool `json:"success"`
		Report  struct {
			Period       string `json:"period"`
			InputTokens  int64  `json:"input_tokens"`
			OutputTokens int64  `json:"output_tokens"`
			WebSearches  int64  `json:"web_search_requests"`
			Departments  []struct {
				TenantID          uint64 `json:"tenant_id"`
				DepartmentName    string `json:"department_name"`
				IsRoot            bool   `json:"is_root"`
				InputTokens       int64  `json:"input_tokens"`
				OutputTokens      int64  `json:"output_tokens"`
				WebSearchRequests int64  `json:"web_search_requests"`
			} `json:"departments"`
		} `json:"report"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.Success)
	assert.Equal(t, int64(260), resp.Report.InputTokens)
	assert.Equal(t, int64(130), resp.Report.OutputTokens)
	assert.Equal(t, int64(3), resp.Report.WebSearches)
	require.Len(t, resp.Report.Departments, 4)
	// 根部门置顶
	assert.True(t, resp.Report.Departments[0].IsRoot)
	assert.Equal(t, uint64(100), resp.Report.Departments[0].TenantID)
	// 其余按 token 总量降序：研发(300) > 市场(75) > 财务(0)
	assert.Equal(t, "研发部", resp.Report.Departments[1].DepartmentName)
	assert.Equal(t, "市场部", resp.Report.Departments[2].DepartmentName)
	assert.Equal(t, "财务部", resp.Report.Departments[3].DepartmentName)
	assert.Equal(t, int64(0), resp.Report.Departments[3].InputTokens, "无用量部门必须补 0 行")

	// 非管理员 403
	h.do(enterpriseCtx(t, 100, "user-1", types.TenantRoleContributor),
		t, "GET", "/tenants/100/operations/departments", "", 403)
}

// 任务22/A13：工具分级目录（read/write 两级，成员可读）
func TestToolTierCatalogEndpoint(t *testing.T) {
	h := newEnterpriseHarness(t)
	member := enterpriseCtx(t, 100, "user-1", types.TenantRoleContributor)
	w := h.do(member, t, "GET", "/tool-tiers", "", 200)
	assert.Contains(t, w.Body.String(), `"tier":"read"`)
	assert.Contains(t, w.Body.String(), `"tier":"write"`)
	assert.Contains(t, w.Body.String(), "search_knowledge")
	assert.Contains(t, w.Body.String(), "wiki_delete_page")
	assert.Contains(t, w.Body.String(), `"default_tier":"write"`)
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

// 任务156 审计 P2-4：/feedback 与 /analytics 路由组必须挂 PathTenantMatch()，
// 跨租户访问直接被路由守卫 403 拦截。
func TestFeedbackAndAnalyticsPathTenantMatch(t *testing.T) {
	previousMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(previousMode) })

	enforceRBAC := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforceRBAC}}
	g := &rbacGuards{
		cfg:              cfg,
		apiKeyAuthorizer: middleware.NewAPIKeyRouteAuthorizer(),
	}

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(11))
		ctx = context.WithValue(ctx, types.UserIDContextKey, "admin-11")
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleAdmin)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	api := r.Group("/api/v1")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	feedbackHandler := handler.NewFeedbackHandler(service.NewFeedbackService(nil))
	qualityHandler := handler.NewKnowledgeQualityHandler(service.NewKnowledgeQualityService(nil, nil))
	tenants := api.Group("/tenants/:id")
	feedback := tenants.Group("/feedback", g.PathTenantMatch())
	feedback.POST("", feedbackHandler.Submit)
	feedback.GET("/pending", g.AdminOrSystemAdmin(), feedbackHandler.Pending)
	analytics := tenants.Group("/analytics", g.PathTenantMatch())
	analytics.GET("/zero-hit-docs", g.AdminOrSystemAdmin(), qualityHandler.ZeroHitDocs)
	analytics.POST("/expiry-scan", g.AdminOrSystemAdmin(), qualityHandler.TriggerExpiryScan)

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/tenants/12/feedback", `{"question":"q","rating":"down"}`},
		{http.MethodGet, "/api/v1/tenants/12/feedback/pending", ""},
		{http.MethodGet, "/api/v1/tenants/12/analytics/zero-hit-docs", ""},
		{http.MethodPost, "/api/v1/tenants/12/analytics/expiry-scan", ""},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		r.ServeHTTP(w, req)
		assert.Equal(t, http.StatusForbidden, w.Code, "%s %s 跨租户必须被 PathTenantMatch 拦成 403", tc.method, tc.path)
	}
}

func TestOperationsPathTenantMatch(t *testing.T) {
	previousMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(previousMode) })

	enforceRBAC := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforceRBAC}}
	g := &rbacGuards{
		cfg:              cfg,
		apiKeyAuthorizer: middleware.NewAPIKeyRouteAuthorizer(),
	}

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 200,
			UserID:   "dept-admin-200",
			Role:     types.TenantRoleAdmin,
		})
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(200))
		ctx = context.WithValue(ctx, types.UserIDContextKey, "dept-admin-200")
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleAdmin)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	api := r.Group("/api/v1")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	stats := handler.NewOperationsStatsHandler(
		repository.NewLLMUsageRepository(db), repository.NewNoAnswerRecordRepository(db),
		service.NewUsageDepartmentService(
			repository.NewLLMUsageRepository(db), repository.NewExternalOrgNodeRepository(db)))
	RegisterEnterpriseRoutes(api, EnterpriseHandlers{
		KBTier:         handler.NewKBTierAdminHandler(service.NewKBTierAdminService(db, repository.NewKBAccessRequestRepository(db), &memoryAdminAudit{}), nil),
		Stats:          stats,
		Ops:            handler.NewOpsHandler(nil),
		Files:          handler.NewEphemeralFileHandler(service.NewEphemeralFileService(repository.NewEphemeralFileStore(db), echoTextParser{})),
		Memory:         handler.NewMemoryArbitrationHandler(service.NewMemoryArbitrationService(db)),
		Feedback:       handler.NewFeedbackHandler(service.NewFeedbackService(repository.NewMessageFeedbackRepository(db))),
		Identities:     handler.NewExternalIdentityHandler(service.NewExternalIdentityService(repository.NewExternalIdentityRepository(db))),
		SessionHistory: handler.NewSessionHistoryHandler(service.NewSessionHistoryService(db)),
		ToolTiers:      handler.NewToolTierHandler(),
	}, g)

	for _, path := range []string{
		"/api/v1/tenants/100/operations/stats",
		"/api/v1/tenants/100/operations/departments",
		"/api/v1/tenants/100/operations/overview",
		"/api/v1/tenants/100/operations/users",
		"/api/v1/tenants/100/operations/models",
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(w, req)
		assert.Equal(t, http.StatusForbidden, w.Code, "GET %s 跨租户必须被 PathTenantMatch 拦成 403: %s", path, w.Body.String())
	}

	wBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodGet, "/api/v1/tenants/abc/operations/stats", nil)
	r.ServeHTTP(wBad, reqBad)
	assert.Equal(t, http.StatusBadRequest, wBad.Code)
}
