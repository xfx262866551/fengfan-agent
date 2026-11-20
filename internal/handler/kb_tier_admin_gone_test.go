package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// fakeGoneSettings 只覆盖 GetBool（OrgStructureEnabled 的唯一读取点）。
type fakeGoneSettings struct {
	interfaces.SystemSettingService
	orgOn bool
}

func (f *fakeGoneSettings) GetBool(
	context.Context, string, string, bool,
) bool {
	return f.orgOn
}

func newGoneTestRouter(t *testing.T, orgOn bool) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.KBAccessRequest{}))
	svc := service.NewKBTierAdminService(db, repository.NewKBAccessRequestRepository(db), nil)
	h := NewKBTierAdminHandler(svc, &fakeGoneSettings{orgOn: orgOn})
	r := gin.New()
	r.Use(middleware.ErrorHandler()) // 渲染 c.Error 里的 *AppError（与真实路由一致）
	r.POST("/tenants/:id/kb-access-requests", h.CreateAccessRequest)
	r.POST("/tenants/:id/kb-access-requests/:req_id/approve", h.ApproveAccessRequest)
	r.POST("/tenants/:id/kb-access-requests/:req_id/reject", h.RejectAccessRequest)
	return r
}

// 任务115/A67⑤（PRD 7.2-55）：组织架构开启后，废弃的 kb-access-requests
// 写入口返回 410 Gone（借调功能替代），而不是继续走旧审批流。
func TestAccessRequestWriteEndpointsGoneWhenOrgStructureOn(t *testing.T) {
	r := newGoneTestRouter(t, true)
	body := `{"kb_id":"kb-1","reason":"x"}`
	for _, path := range []string{
		"/tenants/1/kb-access-requests",
		"/tenants/1/kb-access-requests/req-1/approve",
		"/tenants/1/kb-access-requests/req-1/reject",
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		assert.Equal(t, http.StatusGone, w.Code, "path=%s body=%s", path, w.Body.String())
		assert.Contains(t, w.Body.String(), "已停用")
	}
}

// 负对照：开关关闭（旧部署）时不拦——维持既有行为。
func TestAccessRequestWriteEndpointsStayOpenWhenOrgStructureOff(t *testing.T) {
	r := newGoneTestRouter(t, false)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tenants/1/kb-access-requests",
		strings.NewReader(`{"kb_id":"kb-1","reason":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	assert.NotEqual(t, http.StatusGone, w.Code, "开关关闭时不得 410")
}
