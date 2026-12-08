package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

func TestFilesRouteBlocksApprovalGatedDocumentWorkflowArtifact(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantInfoContextKey, &types.Tenant{ID: 42, Status: "active"})
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(42))
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.GET("/files", newFileServeHandler(nil, nil, nil))

	req := httptest.NewRequest(
		http.MethodGet,
		"/files?file_path=local://42/docwf_gated_artifact_12345_notice.md",
		nil,
	)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for approval-gated doc workflow blob on /files, got %d (%s)", w.Code, w.Body.String())
	}
}

func TestAuthorizeMessageFileBlocksLegacyDocumentWorkflowHandle(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	msg := &types.Message{
		ID: "msg-1",
		Artifacts: types.MessageArtifacts{{
			URL:        "resource://legacy-docwf-handle",
			FileName:   "notice.md",
			SourcePath: "tool://submit_document_workflow/wf-99.md",
		}},
	}
	_, err := access.AuthorizeMessageFile(ctx, msg, "resource://legacy-docwf-handle", nil, nil, access.MessageKBShareAuthorizer{})
	if err != access.ErrForbidden {
		t.Fatalf("expected ErrForbidden for document workflow handle via message files proxy, got %v", err)
	}
}

func TestBaselineSecurityHeadersMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(baselineSecurityHeaders())
	r.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })

	// Plain HTTP: nosniff + referrer policy, no HSTS
	wHTTP := httptest.NewRecorder()
	r.ServeHTTP(wHTTP, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if wHTTP.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	if wHTTP.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
		t.Fatalf("missing Referrer-Policy header")
	}
	if wHTTP.Header().Get("Strict-Transport-Security") != "" {
		t.Fatalf("unexpected HSTS on plain HTTP")
	}

	// HTTPS behind proxy: includes HSTS
	reqHTTPS := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqHTTPS.Header.Set("X-Forwarded-Proto", "https")
	wHTTPS := httptest.NewRecorder()
	r.ServeHTTP(wHTTPS, reqHTTPS)
	if wHTTPS.Header().Get("Strict-Transport-Security") == "" {
		t.Fatalf("expected HSTS header when X-Forwarded-Proto=https")
	}
}
