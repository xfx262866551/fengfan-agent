package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTask229_RequestIDValidation(t *testing.T) {
	prevMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(prevMode) })

	r := gin.New()
	r.Use(RequestID())
	r.GET("/ping", func(c *gin.Context) {
		rid, _ := types.RequestIDFromContext(c.Request.Context())
		c.String(http.StatusOK, rid)
	})

	t.Run("preserves valid ascii request id up to 128 bytes", func(t *testing.T) {
		validID := "req_2026:trace-01." + strings.Repeat("a", 100)
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.Header.Set("X-Request-ID", validID)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, validID, w.Header().Get("X-Request-ID"))
		assert.Equal(t, validID, w.Body.String())
	})

	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"too long (>128)", strings.Repeat("x", 129)},
		{"contains space", "bad request id"},
		{"contains slash", "bad/request/id"},
		{"contains control char", "bad\nid"},
	} {
		t.Run("replaces invalid request id: "+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/ping", nil)
			if tc.raw != "" {
				req.Header.Set("X-Request-ID", tc.raw)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code)
			got := w.Header().Get("X-Request-ID")
			assert.NotEmpty(t, got)
			assert.NotEqual(t, tc.raw, got)
			assert.LessOrEqual(t, len(got), 128)
			assert.Equal(t, got, w.Body.String())
		})
	}
}

func TestTask229_RecoveryReleaseRedaction(t *testing.T) {
	prevMode := gin.Mode()
	t.Cleanup(func() { gin.SetMode(prevMode) })

	runPanic := func(mode string) map[string]any {
		gin.SetMode(mode)
		r := gin.New()
		r.Use(Recovery())
		r.GET("/boom", func(c *gin.Context) {
			panic("secret-sql-dsn-leaked-in-panic")
		})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/boom", nil))
		require.Equal(t, http.StatusInternalServerError, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return body
	}

	relBody := runPanic(gin.ReleaseMode)
	assert.Equal(t, "Internal server error", relBody["message"])
	assert.NotContains(t, relBody["message"], "secret-sql-dsn")

	dbgBody := runPanic(gin.DebugMode)
	assert.Contains(t, dbgBody["message"], "secret-sql-dsn-leaked-in-panic")
}
