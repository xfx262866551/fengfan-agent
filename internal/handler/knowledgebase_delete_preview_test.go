package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type deletePreviewKBStub struct {
	interfaces.KnowledgeBaseService
	kb      *types.KnowledgeBase
	err     error
	deletes int
}

func (s *deletePreviewKBStub) GetKnowledgeBaseByIDTrusted(context.Context, string, string) (*types.KnowledgeBase, error) {
	return s.kb, s.err
}
func (s *deletePreviewKBStub) DeleteKnowledgeBase(context.Context, string) error {
	s.deletes++
	return nil
}

type deletePreviewShareStub struct {
	interfaces.KBShareService
	permission types.OrgMemberRole
}

func (s *deletePreviewShareStub) CheckTenantKBPermission(context.Context, string, uint64, types.TenantRole) (types.OrgMemberRole, bool, error) {
	return s.permission, s.permission != "", nil
}

type deletePreviewReaderStub struct {
	calls int
	err   error
}

func (s *deletePreviewReaderStub) PreviewKnowledgeBaseDelete(_ context.Context, kb *types.KnowledgeBase) (*types.KnowledgeBaseDeletePreview, error) {
	s.calls++
	return &types.KnowledgeBaseDeletePreview{KnowledgeBaseID: kb.ID, Name: kb.Name, Type: kb.Type, KnowledgeCount: 3, VectorIndexCleanup: true, Irreversible: true}, s.err
}

func deletePreviewRouter(svc *deletePreviewKBStub, shares interfaces.KBShareService, reader KnowledgeBaseDeletePreviewer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), uint64(1))
		c.Set(types.UserIDContextKey.String(), "owner")
		c.Next()
	})
	h := &KnowledgeBaseHandler{service: svc, kbShareService: shares}
	h.SetDeletePreviewService(reader)
	r.GET("/api/v1/knowledge-bases/:id/delete-preview", h.GetKnowledgeBaseDeletePreview)
	r.DELETE("/api/v1/knowledge-bases/:id", h.DeleteKnowledgeBase)
	return r
}

func TestKnowledgeBaseDeletePreviewPermissionParity(t *testing.T) {
	for _, tc := range []struct {
		name       string
		tenant     uint64
		permission types.OrgMemberRole
		err        error
		want       int
	}{
		{name: "owner", tenant: 1, want: 200},
		{name: "non-owner shared editor", tenant: 2, permission: types.OrgRoleEditor, want: 403},
		{name: "non-owner shared viewer", tenant: 2, permission: types.OrgRoleViewer, want: 403},
		{name: "cross-tenant shared admin", tenant: 2, permission: types.OrgRoleAdmin, want: 403},
		{name: "cross-tenant unshared", tenant: 2, want: 403},
		{name: "missing", err: repository.ErrKnowledgeBaseNotFound, want: 404},
		{name: "wrapped missing", err: fmt.Errorf("lookup: %w", repository.ErrKnowledgeBaseNotFound), want: 404},
		{name: "lookup error", err: errors.New("database unavailable"), want: 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &deletePreviewKBStub{kb: &types.KnowledgeBase{ID: "kb", TenantID: tc.tenant, Name: "Test", Type: "document"}, err: tc.err}
			reader := &deletePreviewReaderStub{}
			router := deletePreviewRouter(svc, &deletePreviewShareStub{permission: tc.permission}, reader)
			preview := httptest.NewRecorder()
			router.ServeHTTP(preview, httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases/kb/delete-preview", nil))
			require.Equal(t, tc.want, preview.Code, preview.Body.String())
			require.Equal(t, "no-store", preview.Header().Get("Cache-Control"))
			require.Zero(t, svc.deletes, "preview must not call DELETE")
			if tc.want == 200 {
				require.Equal(t, 1, reader.calls)
				var body struct {
					Success bool                             `json:"success"`
					Data    types.KnowledgeBaseDeletePreview `json:"data"`
				}
				require.NoError(t, json.Unmarshal(preview.Body.Bytes(), &body))
				require.True(t, body.Success)
				require.Equal(t, "kb", body.Data.KnowledgeBaseID)
				require.Equal(t, int64(3), body.Data.KnowledgeCount)
				require.True(t, body.Data.VectorIndexCleanup)
				require.True(t, body.Data.Irreversible)
			} else {
				require.Zero(t, reader.calls)
			}
			deletion := httptest.NewRecorder()
			router.ServeHTTP(deletion, httptest.NewRequest(http.MethodDelete, "/api/v1/knowledge-bases/kb", nil))
			require.Equal(t, deletion.Code, preview.Code, "preview and delete must authorize identically")
		})
	}
}

func TestKnowledgeBaseDeletePreviewReaderFailures(t *testing.T) {
	for _, reader := range []KnowledgeBaseDeletePreviewer{nil, &deletePreviewReaderStub{err: apperrors.NewInternalServerError("aggregate failed")}} {
		svc := &deletePreviewKBStub{kb: &types.KnowledgeBase{ID: "kb", TenantID: 1}}
		w := httptest.NewRecorder()
		deletePreviewRouter(svc, nil, reader).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/knowledge-bases/kb/delete-preview", nil))
		require.Equal(t, http.StatusInternalServerError, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.Zero(t, svc.deletes)
	}
}
