package router

import (
	"context"
	"fmt"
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
	))
	require.NoError(t, db.Exec(`INSERT INTO enterprise_platform_settings (id) VALUES (1)`).Error)
	audit := &memoryAdminAudit{}
	auditService := interfaces.AuditLogService(audit)
	svc := service.NewKBTierAdminService(db, repository.NewKBAccessRequestRepository(db), auditService)
	r := gin.New()
	r.Use(middleware.ErrorHandler(), middleware.AuditServiceProvider(auditService))
	cfg := &config.Config{Tenant: &config.TenantConfig{}}
	g := &rbacGuards{cfg: cfg, apiKeyAuthorizer: middleware.NewAPIKeyRouteAuthorizer()}
	api := r.Group("/api/v1", g.apiKeyAuthorizer.Middleware())
	RegisterEnterpriseRoutes(api, handler.NewKBTierAdminHandler(svc), g)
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
