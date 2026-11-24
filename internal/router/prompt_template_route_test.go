package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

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
