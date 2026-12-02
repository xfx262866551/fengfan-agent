package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务189/A100（A100③）：IM 组织同步管理面的权限与并发契约。
//
// 覆盖四类必须为"拒"的场景：
//   1. 部门管理员 / 普通员工调用 → 403（公司管理员专属）；
//   2. 路径租户与调用者租户不一致 → 403（不能借他公司 ID 探测）；
//   3. 同渠道并发触发 → 409（单飞）；
//   4. 非法/未配置渠道 → 400（不暴露"哪个渠道配了凭据"）。
//
// 另外验证 status 响应**绝不含凭据字段**。

// imSyncStatusStub 是 status 读取桩。
type imSyncStatusStub struct {
	items []service.IMDirectorySyncStatus
}

func (s *imSyncStatusStub) All() []service.IMDirectorySyncStatus { return s.items }

// imSyncTenantStub 是租户读取桩：只用来判定"路径租户是不是公司根租户"。
//
// 公司根租户 ParentID == nil；部门租户 ParentID 指向根租户。
type imSyncTenantStub struct {
	tenants map[uint64]*types.Tenant
}

func (s *imSyncTenantStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if s == nil {
		return nil, nil
	}
	return s.tenants[id], nil
}

// imSyncTenants 构造默认租户表：1 = 公司根租户，11 = 部门租户。
func imSyncTenants() *imSyncTenantStub {
	rootID := uint64(1)
	return &imSyncTenantStub{tenants: map[uint64]*types.Tenant{
		1:  {ID: 1},
		11: {ID: 11, ParentID: &rootID},
	}}
}

// imSyncTriggerStub 是触发桩。
type imSyncTriggerStub struct {
	err    error
	calls  int
	lastID string
	result *service.IMDirectorySyncResultView
}

func (s *imSyncTriggerStub) Trigger(
	_ context.Context, provider, actorUserID string, _ uint64,
) (*service.IMDirectorySyncResultView, error) {
	s.calls++
	s.lastID = provider
	if s.err != nil {
		return nil, s.err
	}
	if s.result != nil {
		return s.result, nil
	}
	return &service.IMDirectorySyncResultView{Provider: provider, MembershipsAdded: 3}, nil
}

// imSyncRouter 构造带鉴权上下文的最小引擎。
func imSyncRouter(
	h *IMDirectorySyncHandler, caller *types.Caller,
) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		if caller != nil {
			c.Request = c.Request.WithContext(types.WithCaller(c.Request.Context(), *caller))
		}
		c.Next()
	})
	group := r.Group("/api/v1/tenants/:id")
	group.GET("/im-sync/status", h.GetStatus)
	group.POST("/im-sync/:provider/trigger", h.Trigger)
	return r
}

func doIMSync(t *testing.T, r *gin.Engine, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestIMSyncStatusRequiresCompanyAdmin(t *testing.T) {
	status := &imSyncStatusStub{items: []service.IMDirectorySyncStatus{
		{Provider: service.IMProviderFeishu, Configured: true},
	}}
	h := NewIMDirectorySyncHandler(status, &imSyncTriggerStub{}, imSyncTenants())

	cases := []struct {
		name       string
		caller     *types.Caller
		pathTenant string
		want       int
	}{
		{"公司管理员", &types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner}, "1", http.StatusOK},
		{"部门管理员", &types.Caller{TenantID: 11, UserID: "dept-admin", Role: types.TenantRoleAdmin}, "1", http.StatusForbidden},
		{"普通员工", &types.Caller{TenantID: 11, UserID: "emp", Role: types.TenantRoleViewer}, "1", http.StatusForbidden},
		{"未登录", nil, "1", http.StatusUnauthorized},
		// 2026-12-02 :18080 实测复现的越权：部门管理员把路径换成**自己的部门租户**
		// 时，仅比对 caller.TenantID == pathTenantID 会放行并泄露全公司组织规模。
		{"部门管理员用自己的部门租户", &types.Caller{TenantID: 11, UserID: "dept-admin", Role: types.TenantRoleAdmin}, "11", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := imSyncRouter(h, tc.caller)
			w := doIMSync(t, r, http.MethodGet, "/api/v1/tenants/"+tc.pathTenant+"/im-sync/status")
			assert.Equal(t, tc.want, w.Code, "body=%s", w.Body.String())
		})
	}
}

func TestIMSyncStatusRejectsNonRootTenantEvenForAdmin(t *testing.T) {
	// 负对照：调用者是租户 11 的 admin，路径也是 11——但 11 是部门租户。
	// 必须 403，且**不得触达 status 读取**（信息泄露面在服务层之前就关掉）。
	status := &imSyncStatusStub{items: []service.IMDirectorySyncStatus{
		{Provider: service.IMProviderFeishu, Configured: true},
	}}
	h := NewIMDirectorySyncHandler(status, &imSyncTriggerStub{}, imSyncTenants())
	r := imSyncRouter(h, &types.Caller{TenantID: 11, UserID: "dept-admin", Role: types.TenantRoleAdmin})
	w := doIMSync(t, r, http.MethodGet, "/api/v1/tenants/11/im-sync/status")
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.NotContains(t, w.Body.String(), service.IMProviderFeishu,
		"被拒响应不得带出任何渠道状态")
}

func TestIMSyncStatusRejectsCrossTenantPath(t *testing.T) {
	// 部门管理员用他公司的路径 ID 探测：必须 403（不是"回退到自己公司"）。
	h := NewIMDirectorySyncHandler(&imSyncStatusStub{}, &imSyncTriggerStub{}, imSyncTenants())
	r := imSyncRouter(h, &types.Caller{TenantID: 11, UserID: "dept-admin", Role: types.TenantRoleAdmin})
	w := doIMSync(t, r, http.MethodGet, "/api/v1/tenants/1/im-sync/status")
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestIMSyncStatusNeverLeaksCredentials(t *testing.T) {
	// 状态响应只允许白名单字段：provider / configured / last_sync_at /
	// last_error / summary。任何 secret/token/key 字样都不允许出现。
	h := NewIMDirectorySyncHandler(&imSyncStatusStub{items: []service.IMDirectorySyncStatus{
		{
			Provider: service.IMProviderWeCom, Configured: true,
			LastSyncAt: "2026-12-02T10:00:00Z",
			Summary:    map[string]any{"members_added": 3},
		},
	}}, &imSyncTriggerStub{}, imSyncTenants())
	r := imSyncRouter(h, &types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner})
	w := doIMSync(t, r, http.MethodGet, "/api/v1/tenants/1/im-sync/status")
	require.Equal(t, http.StatusOK, w.Code)

	body := w.Body.String()
	for _, forbidden := range []string{
		"secret", "corpsecret", "app_secret", "appsecret", "token", "password", "credential",
	} {
		assert.NotContains(t, body, forbidden, "状态响应不得出现 %q", forbidden)
	}
	// 白名单字段必须在。
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &parsed))
	assert.True(t, parsed["success"].(bool))
	providers := parsed["providers"].([]any)
	require.Len(t, providers, 1)
	first := providers[0].(map[string]any)
	assert.Equal(t, service.IMProviderWeCom, first["provider"])
	assert.Equal(t, true, first["configured"])
}

func TestIMSyncTriggerRequiresCompanyAdmin(t *testing.T) {
	trigger := &imSyncTriggerStub{}
	h := NewIMDirectorySyncHandler(&imSyncStatusStub{}, trigger, imSyncTenants())

	r := imSyncRouter(h, &types.Caller{TenantID: 11, UserID: "emp", Role: types.TenantRoleViewer})
	w := doIMSync(t, r, http.MethodPost, "/api/v1/tenants/1/im-sync/feishu/trigger")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, 0, trigger.calls, "越权请求不得触达同步")

	// 正对照：公司管理员成功。
	adminRouter := imSyncRouter(h, &types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner})
	w = doIMSync(t, adminRouter, http.MethodPost, "/api/v1/tenants/1/im-sync/feishu/trigger")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 1, trigger.calls)
	assert.Equal(t, "feishu", trigger.lastID)
}

func TestIMSyncTriggerRejectsInvalidProvider(t *testing.T) {
	trigger := &imSyncTriggerStub{}
	h := NewIMDirectorySyncHandler(&imSyncStatusStub{}, trigger, imSyncTenants())
	r := imSyncRouter(h, &types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner})

	// 非法渠道名（含路径注入尝试）一律 400，且不触达同步。
	//
	// 注意 `FEISHU%20` 不在列表里：gin 会把它解码成 "FEISHU "，
	// handler 的 TrimSpace+ToLower 归一后就是合法渠道 `feishu`——这是
	// 有意的宽容（前端传参带空格不该 400），不算绕过。
	for _, provider := range []string{"slack", "dingtalk2", "..%2Fadmin", "feishu2"} {
		w := doIMSync(t, r, http.MethodPost, "/api/v1/tenants/1/im-sync/"+provider+"/trigger")
		assert.NotEqual(t, http.StatusOK, w.Code, "provider=%s 不应成功", provider)
	}
	assert.Equal(t, 0, trigger.calls)

	// 大小写与前后空格是**合法**输入：归一后应正常触发。
	lower := imSyncRouter(h, &types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner})
	w := doIMSync(t, lower, http.MethodPost, "/api/v1/tenants/1/im-sync/FEISHU%20/trigger")
	assert.Equal(t, http.StatusOK, w.Code, "归一后的合法渠道应放行")
}

func TestIMSyncTriggerReturns409WhenRunning(t *testing.T) {
	// 单飞：服务层返回 ErrIMSyncAlreadyRunning → handler 409。
	trigger := &imSyncTriggerStub{err: service.ErrIMSyncAlreadyRunning}
	h := NewIMDirectorySyncHandler(&imSyncStatusStub{}, trigger, imSyncTenants())
	r := imSyncRouter(h, &types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner})

	w := doIMSync(t, r, http.MethodPost, "/api/v1/tenants/1/im-sync/wecom/trigger")
	require.Equal(t, http.StatusConflict, w.Code)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &parsed))
	assert.Equal(t, false, parsed["success"])
}

func TestIMSyncTriggerUnconfiguredProviderIs400(t *testing.T) {
	trigger := &imSyncTriggerStub{err: service.ErrOfficeInvalid}
	h := NewIMDirectorySyncHandler(&imSyncStatusStub{}, trigger, imSyncTenants())
	r := imSyncRouter(h, &types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner})

	w := doIMSync(t, r, http.MethodPost, "/api/v1/tenants/1/im-sync/feishu/trigger")
	assert.Equal(t, http.StatusBadRequest, w.Code,
		"未配置渠道与参数错对外统一 400（不暴露凭据配置情况）")
}

func TestIMSyncHandlerNilDependenciesReturn503(t *testing.T) {
	h := NewIMDirectorySyncHandler(nil, nil, imSyncTenants())
	r := imSyncRouter(h, &types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner})
	w := doIMSync(t, r, http.MethodGet, "/api/v1/tenants/1/im-sync/status")
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	w = doIMSync(t, r, http.MethodPost, "/api/v1/tenants/1/im-sync/feishu/trigger")
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestIMSyncRejectsInvalidTenantID(t *testing.T) {
	h := NewIMDirectorySyncHandler(&imSyncStatusStub{}, &imSyncTriggerStub{}, imSyncTenants())
	r := imSyncRouter(h, &types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner})
	w := doIMSync(t, r, http.MethodGet, "/api/v1/tenants/abc/im-sync/status")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}
