package router

import (
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务34/A21 端到端：走**真实路由**而不是直接调 handler。
//
// 这样能抓到只在端到端路径上暴露的缺陷。两个都实际发生过：
//   - 路由注册 :ds_id 而 handler 用 c.Param("id") → GET/Test/Enable 全 404，
//     但 LIST 正常，排查时极易误判成租户或查询问题
//   - 租户上下文键写成字面量 "tenant_id"，而中间件写的是
//     types.TenantIDContextKey.String() → 所有接口取不到租户

// newExternalDSHarness 在 enterpriseHarness 基础上补外部数据源路由。
func newExternalDSHarness(t *testing.T) (*enterpriseHarness, string) {
	t.Helper()
	// 凭据加密需要 32 字节密钥；缺失时 Create 会正确失败（那条路径另有单测）
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	h := newEnterpriseHarness(t)
	require.NoError(t, h.db.AutoMigrate(
		&types.ExternalDataSource{}, &types.ExternalDBTable{}, &types.ExternalDBColumn{}))

	svc := service.NewExternalDataSourceService(
		repository.NewExternalDataSourceRepository(h.db),
		repository.NewExternalDBSchemaRepository(h.db),
		nil, nil,
	)
	// 追加一个独立分组（路径与生产一致），避免与 harness 既有路由冲突
	g := &rbacGuards{}
	api := h.r.Group("/api/v1/tenants/:id/external-data-sources")
	ext := handler.NewExternalDataSourceHandler(svc, nil)
	api.POST("", ext.Create)
	api.GET("", ext.List)
	api.GET("/:ds_id", ext.Get)
	api.PUT("/:ds_id", ext.Update)
	api.DELETE("/:ds_id", ext.Delete)
	api.POST("/:ds_id/test", ext.Test)
	api.POST("/:ds_id/enable", ext.Enable)
	api.POST("/:ds_id/disable", ext.Disable)
	api.POST("/:ds_id/scan", ext.ScanSchema)
	_ = g
	return h, ""
}

// createExternalDS 建一个数据源并返回 id。
func createExternalDS(t *testing.T, h *enterpriseHarness, tenant uint64, body string) string {
	t.Helper()
	ctx := enterpriseCtx(t, tenant, "admin-1", types.TenantRoleAdmin)
	w := h.do(ctx, t, "POST",
		"/tenants/"+itoa(tenant)+"/external-data-sources", body, 201)
	var created struct {
		Data types.ExternalDataSourceView `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	require.NotEmpty(t, created.Data.ID)
	return created.Data.ID
}

func itoa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// 创建 → 详情 → 列表 → 未测试不许启用。
func TestExternalDSEndToEndCRUD(t *testing.T) {
	h, _ := newExternalDSHarness(t)
	ctx := enterpriseCtx(t, 100, "admin-1", types.TenantRoleAdmin)

	body := `{"name":"OA","driver":"postgres","host":"127.0.0.1",` +
		`"port":5432,"database_name":"db","username":"reader","password":"secret-xyz"}`

	w := h.do(ctx, t, "POST", "/tenants/100/external-data-sources", body, 201)
	var created struct {
		Data types.ExternalDataSourceView `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	assert.False(t, created.Data.Enabled, "新建必须未启用")
	assert.True(t, created.Data.PasswordSet)
	// 响应体绝不能含密码（明文或密文）
	assert.NotContains(t, w.Body.String(), "secret-xyz")
	assert.NotContains(t, w.Body.String(), "enc:v1:")

	id := created.Data.ID

	// 详情：验证路径参数名与 handler 取参一致（曾因 :ds_id vs "id" 而 404）
	w = h.do(ctx, t, "GET", "/tenants/100/external-data-sources/"+id, "", 200)
	assert.Contains(t, w.Body.String(), id)

	// 列表
	w = h.do(ctx, t, "GET", "/tenants/100/external-data-sources", "", 200)
	assert.Contains(t, w.Body.String(), id)

	// 未测试就启用 → 400（A21 强制点）
	h.do(ctx, t, "POST", "/tenants/100/external-data-sources/"+id+"/enable", "", 400)
}

// 跨租户：别家租户按 id 取详情 → 404，不泄露存在性。
func TestExternalDSEndToEndCrossTenant(t *testing.T) {
	h, _ := newExternalDSHarness(t)
	ctxA := enterpriseCtx(t, 100, "admin-1", types.TenantRoleAdmin)
	ctxB := enterpriseCtx(t, 200, "admin-2", types.TenantRoleAdmin)

	id := createExternalDS(t, h,
		100, `{"name":"OA","driver":"postgres","host":"h","port":5432,`+
			`"database_name":"db","username":"reader","password":"pw"}`)

	h.do(ctxB, t, "GET", "/tenants/200/external-data-sources/"+id, "", 404)
	h.do(ctxA, t, "GET", "/tenants/100/external-data-sources/"+id, "", 200)
}

// 入参校验走 HTTP 层。
func TestExternalDSEndToEndValidation(t *testing.T) {
	h, _ := newExternalDSHarness(t)
	ctx := enterpriseCtx(t, 100, "admin-1", types.TenantRoleAdmin)

	// 缺 name
	h.do(ctx, t, "POST", "/tenants/100/external-data-sources",
		`{"driver":"postgres","host":"h","port":1,"database_name":"d","username":"u"}`, 400)
	// 非法驱动
	h.do(ctx, t, "POST", "/tenants/100/external-data-sources",
		`{"name":"x","driver":"oracle","host":"h","port":1,"database_name":"d","username":"u"}`, 400)
}

// 删除后详情 404。
func TestExternalDSEndToEndDelete(t *testing.T) {
	h, _ := newExternalDSHarness(t)
	ctx := enterpriseCtx(t, 100, "admin-1", types.TenantRoleAdmin)
	id := createExternalDS(t, h,
		100, `{"name":"OA","driver":"postgres","host":"h","port":5432,`+
			`"database_name":"db","username":"reader","password":"pw"}`)

	h.do(ctx, t, "DELETE", "/tenants/100/external-data-sources/"+id, "", 200)
	h.do(ctx, t, "GET", "/tenants/100/external-data-sources/"+id, "", 404)
}
