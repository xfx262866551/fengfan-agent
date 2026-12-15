package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type slugCreateErrorService struct {
	interfaces.WikiPageService
	err error
}

func (s slugCreateErrorService) CreatePage(context.Context, *types.WikiPage) (*types.WikiPage, error) {
	return nil, s.err
}
func slugCreateRouter(svc interfaces.WikiPageService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(types.TenantIDContextKey.String(), uint64(1)); c.Next() })
	h := &WikiPageHandler{wikiService: svc, kbService: &stubWikiKBService{}}
	r.POST("/knowledgebase/:kb_id/wiki/pages", h.CreatePage)
	return r
}
func slugCreateRequest(r *gin.Engine, kb string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/knowledgebase/"+kb+"/wiki/pages", strings.NewReader(`{"slug":"concept/shared","title":"original","content":"original body\r\n","page_type":"concept"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	return rec
}
func TestWikiPageSlugHTTPErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"slug", fmt.Errorf("create: %w", repository.ErrWikiPageSlugConflict), 409},
		{"version conflict is not slug conflict", repository.ErrWikiPageConflict, 500},
		{"primary key", errors.New("UNIQUE constraint failed: wiki_pages.id"), 500},
		{"locked", errors.New("database is locked"), 500},
		{"connection", errors.New("connection refused"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := slugCreateRequest(slugCreateRouter(slugCreateErrorService{err: tc.err}), "kb")
			require.Equal(t, tc.status, rec.Code)
			if tc.status == 409 {
				require.JSONEq(t, `{"error":"Wiki page slug already exists"}`, rec.Body.String())
			}
		})
	}
}

func TestWikiPageSlugHTTPCreateScopeAndNoMutation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}, &types.WikiPage{}, &types.WikiPageRevision{}))
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX idx_wiki_pages_kb_slug ON wiki_pages(knowledge_base_id,slug) WHERE deleted_at IS NULL`).Error)
	for _, id := range []string{"kb-a", "kb-b"} {
		require.NoError(t, db.Create(&types.KnowledgeBase{ID: id, TenantID: 1}).Error)
	}
	repo := repository.NewWikiPageRepository(db)
	r := slugCreateRouter(service.NewWikiPageService(repo, nil, nil, nil, nil, nil))
	require.Equal(t, 201, slugCreateRequest(r, "kb-a").Code)
	original, err := repo.GetBySlug(context.Background(), "kb-a", "concept/shared")
	require.NoError(t, err)
	require.NoError(t, db.Create(&types.WikiPageRevision{ID: "rev", TenantID: 1, KnowledgeBaseID: "kb-a", PageID: original.ID, Slug: original.Slug, Version: 1, Content: "historical body\r\n"}).Error)
	var before []types.WikiPageRevision
	require.NoError(t, db.Find(&before).Error)
	require.Equal(t, 409, slugCreateRequest(r, "kb-a").Code)
	after, err := repo.GetBySlug(context.Background(), "kb-a", original.Slug)
	require.NoError(t, err)
	require.Equal(t, original, after)
	var revisions []types.WikiPageRevision
	require.NoError(t, db.Find(&revisions).Error)
	require.Equal(t, before, revisions)
	require.Equal(t, 201, slugCreateRequest(r, "kb-b").Code)
	require.NoError(t, db.Delete(original).Error)
	require.Equal(t, 201, slugCreateRequest(r, "kb-a").Code)
}
