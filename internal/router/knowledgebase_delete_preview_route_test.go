package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// The preview must expose no wider API-key surface than DELETE itself.
func TestKnowledgeBaseDeletePreviewRouteAPIKeyPolicyMatchesDelete(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := &rbacGuards{}
	RegisterKnowledgeBaseRoutes(gin.New().Group("/api/v1"), &handler.KnowledgeBaseHandler{}, g)

	preview := mustLookupAPIKeyPolicy(t, g, http.MethodGet, "/api/v1/knowledge-bases/:id/delete-preview")
	deletion := mustLookupAPIKeyPolicy(t, g, http.MethodDelete, "/api/v1/knowledge-bases/:id")
	require.Equal(t, deletion, preview)
	require.True(t, preview.RequireFullAccess)
	require.True(t, policyHasCapability(preview, types.APIKeyCapabilityManageKnowledgeBases))
	require.False(t, policyHasCapability(preview, types.APIKeyCapabilityRetrieve))
	require.False(t, policyHasCapability(preview, types.APIKeyCapabilityIngest))
}

// Guard rejections happen before the handler runs, so the route itself must
// still mark the response as non-cacheable, and must reject like DELETE.
func TestKnowledgeBaseDeletePreviewRouteGuardDenialIsNoStore(t *testing.T) {
	kbLookup := &stubWikiKBLookup{kbs: map[string]*types.KnowledgeBase{
		"kb-victim": {ID: "kb-victim", TenantID: 999},
	}}
	engine := newKBRouteTestEngine(t, 1, kbLookup, nil, func(r *gin.RouterGroup, guards *rbacGuards) {
		// Production creator lookup is tenant-scoped: a foreign KB resolves to
		// NotFound, so OwnedKBOrAdmin defers and KBAccessWrite rejects.
		guards.kbCreator = func(*gin.Context) (string, error) { return "", middleware.ErrResourceNotFound }
		RegisterKnowledgeBaseRoutes(r, &handler.KnowledgeBaseHandler{}, guards)
	})

	preview := httptest.NewRecorder()
	engine.ServeHTTP(preview, httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases/kb-victim/delete-preview", nil))
	require.Equal(t, http.StatusForbidden, preview.Code, preview.Body.String())
	require.Equal(t, "no-store", preview.Header().Get("Cache-Control"))

	deletion := httptest.NewRecorder()
	engine.ServeHTTP(deletion, httptest.NewRequest(http.MethodDelete, "/api/v1/knowledge-bases/kb-victim", nil))
	require.Equal(t, deletion.Code, preview.Code)
}
