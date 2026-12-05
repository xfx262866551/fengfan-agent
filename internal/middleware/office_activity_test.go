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

func TestOfficeActivityDoesNotPreRefreshBeforeHandlerOrOnDelegatedOrFailedRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tracker := &officeActivityTrackerStub{}
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		acting := c.Query("acting_via")
		ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 11, UserID: "u-1", Role: types.TenantRoleViewer})
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "u-1", ActingVia: acting})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	engine.Use(OfficeActivity(tracker))
	var callsInsideHandler int
	engine.POST("/confirm", func(c *gin.Context) {
		callsInsideHandler = tracker.calls
		c.Status(http.StatusConflict)
	})
	engine.GET("/ok", func(c *gin.Context) {
		callsInsideHandler = tracker.calls
		c.Status(http.StatusOK)
	})
	engine.POST("/confirm-cerr", func(c *gin.Context) {
		_ = c.Error(http.ErrAbortHandler)
	})

	// 1) Offline /confirm returning 409 must see 0 calls inside handler AND 0 calls after.
	w1 := httptest.NewRecorder()
	engine.ServeHTTP(w1, httptest.NewRequest(http.MethodPost, "/confirm", nil))
	assert.Equal(t, http.StatusConflict, w1.Code)
	assert.Zero(t, callsInsideHandler)
	assert.Zero(t, tracker.calls)

	// 1b) Handler reporting error via c.Error(...) before outer error middleware flushes status must ALSO skip TouchUserActivity.
	w1b := httptest.NewRecorder()
	engine.ServeHTTP(w1b, httptest.NewRequest(http.MethodPost, "/confirm-cerr", nil))
	assert.Zero(t, tracker.calls)

	// 2) Delegated ActingVia must not refresh human online state even on 200.
	w2 := httptest.NewRecorder()
	engine.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/ok?acting_via=automation", nil))
	assert.Equal(t, http.StatusOK, w2.Code)
	assert.Zero(t, tracker.calls)
}
