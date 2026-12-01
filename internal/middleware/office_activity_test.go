package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

type officeActivityTrackerStub struct {
	calls int
}

func (s *officeActivityTrackerStub) TouchUserActivity(uint64, string) { s.calls++ }

func TestOfficeActivityTracksOnlyHumanWebCaller(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tracker := &officeActivityTrackerStub{}
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 11, UserID: "u-1", Role: types.TenantRoleViewer})
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "u-1"})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	engine.Use(OfficeActivity(tracker))
	engine.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, 1, tracker.calls)
}

func TestOfficeActivitySkipsMachinePrincipal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tracker := &officeActivityTrackerStub{}
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 11, UserID: "api-key", Role: types.TenantRoleViewer})
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalAPITenant, ID: "key-1"})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	engine.Use(OfficeActivity(tracker))
	engine.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.Zero(t, tracker.calls)
}

func TestOfficeActivityNilTrackerIsNoop(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(OfficeActivity(nil))
	engine.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping", nil))
	assert.Equal(t, http.StatusNoContent, w.Code)
}
