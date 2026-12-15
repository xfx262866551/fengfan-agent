package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type tagDeleteServiceSpy struct {
	interfaces.KnowledgeTagService
	calls    int
	excluded []string
}

func (s *tagDeleteServiceSpy) DeleteTag(_ context.Context, _ string, _, _ bool, excluded []string) error {
	s.calls++
	s.excluded = excluded
	return nil
}

type tagDeleteChunks struct {
	interfaces.ChunkRepository
	chunks []*types.Chunk
	err    error
}

func (s *tagDeleteChunks) ListChunksBySeqID(context.Context, uint64, []int64) ([]*types.Chunk, error) {
	return s.chunks, s.err
}

func TestTagDeletionNeverIgnoresInvalidExclusions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tt := range []struct {
		name, body string
		chunks     []*types.Chunk
		err        error
		status     int
	}{
		{name: "invalid JSON", body: `{`, status: 400},
		{name: "missing exclusion", body: `{"exclude_ids":[1]}`, status: 404},
		{name: "lookup failure", body: `{"exclude_ids":[1]}`, err: errors.New("database unavailable"), status: 500},
		{
			name: "foreign exclusion",
			body: `{"exclude_ids":[1]}`,
			chunks: []*types.Chunk{{
				ID:              "one",
				SeqID:           1,
				TenantID:        7,
				KnowledgeBaseID: "other",
				ChunkType:       types.ChunkTypeFAQ,
			}},
			status: 403,
		},

		{
			name: "valid exclusion",
			body: `{"exclude_ids":[1]}`,
			chunks: []*types.Chunk{{
				ID:              "one",
				SeqID:           1,
				TenantID:        7,
				KnowledgeBaseID: "kb",
				ChunkType:       types.ChunkTypeFAQ,
			}},
			status: 200,
		},

		{name: "optional empty body", status: 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			svc := &tagDeleteServiceSpy{}
			h := &TagHandler{tagService: svc, chunkRepo: &tagDeleteChunks{chunks: tt.chunks, err: tt.err}}
			router := gin.New()
			router.Use(middleware.ErrorHandler(), func(c *gin.Context) {
				c.Request = c.Request.WithContext(
					context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(7)),
				)
				c.Next()
			})
			router.DELETE("/knowledge-bases/:id/tags/:tag_id", h.DeleteTag)
			w := httptest.NewRecorder()
			req := httptest.NewRequest(
				http.MethodDelete,
				"/knowledge-bases/kb/tags/tag?force=true",
				strings.NewReader(tt.body),
			)
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(w, req)
			require.Equal(t, tt.status, w.Code, w.Body.String())
			if tt.status == 200 {
				require.Equal(t, 1, svc.calls)
				if tt.body != "" {
					require.Equal(t, []string{"one"}, svc.excluded)
				}
			} else {
				require.Zero(t, svc.calls)
			}
		})
	}
}

// tagLifecycleKBService supplies only the already-authorized KB metadata.
// These tests exercise the real service/repository and ErrorHandler, not the
// production router's independent permission guards.
type tagLifecycleKBService struct {
	interfaces.KnowledgeBaseService
	kb *types.KnowledgeBase
}

func (s *tagLifecycleKBService) GetKnowledgeBaseByIDTrusted(
	context.Context, string, string,
) (*types.KnowledgeBase, error) {
	return s.kb, nil
}

type tagLifecycleLookupErrorRepo struct {
	interfaces.KnowledgeTagRepository
	err error
}

func (r *tagLifecycleLookupErrorRepo) GetByID(context.Context, uint64, string) (*types.KnowledgeTag, error) {
	return nil, r.err
}

func (r *tagLifecycleLookupErrorRepo) GetBySeqID(context.Context, uint64, int64) (*types.KnowledgeTag, error) {
	return nil, r.err
}

func newTagLifecycleRouter(t *testing.T, lookupErr error) (*gorm.DB, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&types.KnowledgeTag{}))
	// Only the columns read by CountReferences are needed here.
	for _, schema := range []string{
		"CREATE TABLE knowledges (id TEXT PRIMARY KEY, tenant_id INTEGER, knowledge_base_id TEXT, deleted_at DATETIME)",
		"CREATE TABLE knowledge_tag_relations (knowledge_id TEXT, tag_id TEXT)",
		"CREATE TABLE chunks (id TEXT PRIMARY KEY, tenant_id INTEGER, " +
			"knowledge_base_id TEXT, tag_id TEXT, deleted_at DATETIME)",
	} {
		require.NoError(t, db.Exec(schema).Error)
	}
	repo := repository.NewKnowledgeTagRepository(db)
	if lookupErr != nil {
		repo = &tagLifecycleLookupErrorRepo{KnowledgeTagRepository: repo, err: lookupErr}
	}
	kb := &types.KnowledgeBase{ID: "kb", TenantID: 7, Type: types.KnowledgeBaseTypeDocument}
	svc, err := service.NewKnowledgeTagService(
		&tagLifecycleKBService{kb: kb}, repo, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	require.NoError(t, err)
	h := NewTagHandler(svc, repo, nil)
	ctx, err := access.WithKBTaskWrite(context.Background(), kb, kb.TenantID)
	require.NoError(t, err)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, &types.Tenant{ID: kb.TenantID})
	router := gin.New()
	router.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	router.DELETE("/knowledge-bases/:id/tags/:tag_id", h.DeleteTag)
	router.PUT("/knowledge-bases/:id/tags/:tag_id", h.UpdateTag)
	return db, router
}

func tagLifecycleRequest(router *gin.Engine, method, tagID string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/knowledge-bases/kb/tags/"+tagID, strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	return w
}

func requireTagLifecycleError(
	t *testing.T, w *httptest.ResponseRecorder, status int, code apperrors.ErrorCode,
) {
	t.Helper()
	require.Equal(t, status, w.Code, w.Body.String())
	var response struct {
		Success bool `json:"success"`
		Error   struct {
			Code    apperrors.ErrorCode `json:"code"`
			Message string              `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.False(t, response.Success)
	require.Equal(t, code, response.Error.Code)
	if status == http.StatusNotFound {
		require.Equal(t, "标签不存在", response.Error.Message)
	}
	for _, detail := range []string{"SQLSTATE", "SELECT", "knowledge_tags", "no such table", "record not found"} {
		require.NotContains(t, w.Body.String(), detail)
	}
}

func TestTagLifecycleMissingReturns404(t *testing.T) {
	for _, method := range []string{http.MethodDelete, http.MethodPut} {
		for _, tagID := range []string{"00000000-0000-0000-0000-000000000001", "42"} {
			t.Run(method+"/"+tagID, func(t *testing.T) {
				_, router := newTagLifecycleRouter(t, nil)
				requireTagLifecycleError(t, tagLifecycleRequest(router, method, tagID), 404, apperrors.ErrNotFound)
			})
		}
	}
}

func TestTagLifecycleRepeatedDeleteReturns404(t *testing.T) {
	for _, tagID := range []string{"00000000-0000-0000-0000-000000000001", "42"} {
		t.Run(tagID, func(t *testing.T) {
			db, router := newTagLifecycleRouter(t, nil)
			tag := &types.KnowledgeTag{
				ID: "00000000-0000-0000-0000-000000000001", SeqID: 42, TenantID: 7, KnowledgeBaseID: "kb", Name: "tag",
			}
			require.NoError(t, db.Create(tag).Error)
			w := tagLifecycleRequest(router, http.MethodDelete, tagID)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.JSONEq(t, `{"success":true}`, w.Body.String())
			requireTagLifecycleError(
				t, tagLifecycleRequest(router, http.MethodDelete, tagID), 404, apperrors.ErrNotFound,
			)
			requireTagLifecycleError(t, tagLifecycleRequest(router, http.MethodPut, tagID), 404, apperrors.ErrNotFound)
			var remaining int64
			require.NoError(t, db.Model(&types.KnowledgeTag{}).Count(&remaining).Error)
			require.Zero(t, remaining)
		})
	}
}

func TestTagLifecycleDatabaseFailureReturns500(t *testing.T) {
	for _, method := range []string{http.MethodDelete, http.MethodPut} {
		for _, tagID := range []string{"00000000-0000-0000-0000-000000000001", "42"} {
			t.Run(method+"/"+tagID, func(t *testing.T) {
				db, router := newTagLifecycleRouter(t, nil)
				// A real SQL query failure must not be mistaken for a missing tag.
				require.NoError(t, db.Migrator().DropTable(&types.KnowledgeTag{}))
				requireTagLifecycleError(
					t, tagLifecycleRequest(router, method, tagID), 500, apperrors.ErrInternalServer,
				)
			})
		}
	}
}

func TestTagLifecycleWrappedNotFoundReturns404(t *testing.T) {
	for _, method := range []string{http.MethodDelete, http.MethodPut} {
		for _, tagID := range []string{"00000000-0000-0000-0000-000000000001", "42"} {
			t.Run(method+"/"+tagID, func(t *testing.T) {
				_, router := newTagLifecycleRouter(t, fmt.Errorf("lookup: %w", gorm.ErrRecordNotFound))
				requireTagLifecycleError(t, tagLifecycleRequest(router, method, tagID), 404, apperrors.ErrNotFound)
			})
		}
	}
}
