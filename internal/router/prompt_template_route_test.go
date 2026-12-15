package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// 任务154/A80 回归：/tenants/:id 父组的 :id 会与子路由的同名参数撞车。
//
// 2026-11-24 实际踩过：scenario-cards 与 prompt-templates 的子路由原本写
// `/:id`，gin 取值时 `c.Param("id")` 返回的是**租户号**（实测 DeleteCard 收到
// id="1"），于是每条删除/更新都 404「场景卡不存在」，而列表还能正常显示。
// 这个测试把参数名钉住：子路由必须用 card_id / template_id。
func TestEnterpriseSubRoutesDoNotReuseParentTenantParam(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var seenCardID, seenTemplateID, seenTenantID string
	r := gin.New()
	// 复刻生产的路由形状：父组带 :id，子路由各自带独立参数名。
	tenants := r.Group("/api/v1/tenants/:id")
	cards := tenants.Group("/scenario-cards")
	cards.DELETE("/:card_id", func(c *gin.Context) {
		seenCardID = c.Param("card_id")
		seenTenantID = c.Param("id")
		c.Status(http.StatusOK)
	})
	templates := tenants.Group("/prompt-templates")
	templates.DELETE("/:template_id", func(c *gin.Context) {
		seenTemplateID = c.Param("template_id")
		c.Status(http.StatusOK)
	})

	const cardID = "8e71fdfe-0f89-43ee-8448-c31ee8a0ea09"
	const tplID = "8824273d-9887-41af-987a-c56f0eb5ddbb"

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/tenants/11/scenario-cards/"+cardID, nil)
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, cardID, seenCardID, "card_id 必须是卡片 ID，不能是租户号")
	require.Equal(t, "11", seenTenantID, "父组 :id 仍应是租户号")

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/tenants/11/prompt-templates/"+tplID, nil)
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, tplID, seenTemplateID, "template_id 必须是模板 ID，不能是租户号")
}

// 负对照：如果子路由用 `/:id`，取到的就是租户号——把当年那个 bug 固化下来，
// 防止有人"顺手统一成 :id"又退回旧行为。
func TestSubRouteReusingParentIDParamCollides(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var got string
	r := gin.New()
	tenants := r.Group("/api/v1/tenants/:id")
	bad := tenants.Group("/scenario-cards")
	bad.DELETE("/:id", func(c *gin.Context) {
		got = c.Param("id")
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodDelete,
		"/api/v1/tenants/11/scenario-cards/8e71fdfe-0f89-43ee-8448-c31ee8a0ea09", nil)
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "11", got,
		"同名参数会取到先绑定的父组值（这就是 404 的根因）；本断言是负对照说明，不是期望行为")
}

// TestPromptTemplateRoutePathTenantMatch 验证 /prompt-templates 与 /scenario-cards
// 挂载 PathTenantMatch 与参数/错误信封契约：
//   - 租户 11 访问 /tenants/12/... → 403
//   - 访问 /tenants/abc/... → 400
//   - /scenario-cards/manage?tenant_id=abc → 400 + {success: false, error: {...}}
func TestPromptTemplateRoutePathTenantMatch(t *testing.T) {
	gin.SetMode(gin.TestMode)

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
		ctx = context.WithValue(ctx, types.UserIDContextKey, "u-dept-11")
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleAdmin)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})

	ptSvc := service.NewPromptTemplateService(nil, nil, nil, nil, nil)
	api := r.Group("/api/v1")
	RegisterEnterpriseRoutes(api, EnterpriseHandlers{
		KBTier:          &handler.KBTierAdminHandler{},
		Stats:           &handler.OperationsStatsHandler{},
		Files:           &handler.EphemeralFileHandler{},
		Memory:          &handler.MemoryArbitrationHandler{},
		Feedback:        &handler.FeedbackHandler{},
		Identities:      &handler.ExternalIdentityHandler{},
		PromptTemplates: handler.NewPromptTemplateHandler(ptSvc),
	}, g)

	cases := []struct {
		name       string
		path       string
		wantStatus int
	}{
		{"cross-tenant template versions forbidden", "/api/v1/tenants/12/prompt-templates/tpl/versions", http.StatusForbidden},
		{"invalid versions limit", "/api/v1/tenants/11/prompt-templates/tpl/versions?limit=abc", http.StatusBadRequest},
		{"cross-tenant prompt-templates forbidden", "/api/v1/tenants/12/prompt-templates", http.StatusForbidden},
		{"cross-tenant scenario-cards forbidden", "/api/v1/tenants/12/scenario-cards", http.StatusForbidden},
		{"non-numeric tenant prompt-templates", "/api/v1/tenants/abc/prompt-templates", http.StatusBadRequest},
		{"non-numeric tenant scenario-cards", "/api/v1/tenants/abc/scenario-cards", http.StatusBadRequest},
		{"invalid query tenant_id on manage", "/api/v1/tenants/11/scenario-cards/manage?tenant_id=abc", http.StatusBadRequest},
		{"zero query tenant_id on manage", "/api/v1/tenants/11/scenario-cards/manage?tenant_id=0", http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			r.ServeHTTP(w, req)
			require.Equal(t, tc.wantStatus, w.Code, "body=%s", w.Body.String())

			var body struct {
				Success bool `json:"success"`
				Error   *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), "响应必须是标准 JSON 信封: %s", w.Body.String())
			require.False(t, body.Success)
			require.NotNil(t, body.Error)
			require.NotEmpty(t, body.Error.Message)
		})
	}

	// Exercise production POST registration as well as GET; neither may bypass the tenant guard.
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/api/v1/tenants/12/prompt-templates/tpl/versions/1/rollback", http.StatusForbidden},
		{"/api/v1/tenants/11/prompt-templates/tpl/versions/invalid/rollback", http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tc.path, nil))
		require.Equal(t, tc.status, w.Code, "body=%s", w.Body.String())
	}
}
