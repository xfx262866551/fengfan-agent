package tools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type renameSlugRaceService struct {
	interfaces.WikiPageService
	creates, mutations int
}

func (s *renameSlugRaceService) CreatePage(context.Context, *types.WikiPage) (*types.WikiPage, error) {
	s.creates++
	return nil, fmt.Errorf("race: %w", repository.ErrWikiPageSlugConflict)
}
func (s *renameSlugRaceService) DeletePage(context.Context, string, string) error {
	s.mutations++
	return nil
}
func (s *renameSlugRaceService) UpdateAutoLinkedContent(context.Context, *types.WikiPage) error {
	s.mutations++
	return nil
}

func TestWikiPageSlugRenameConflictLeavesAllPagesAndRevisionsUnchanged(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}, &types.WikiPage{}, &types.WikiPageRevision{}))
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX idx_wiki_pages_kb_slug ON wiki_pages(knowledge_base_id,slug) WHERE deleted_at IS NULL`).Error)
	require.NoError(t, db.Create(&types.KnowledgeBase{ID: "kb", TenantID: 1}).Error)
	for _, slug := range []string{"concept/old", "concept/new", "concept/ref"} {
		page := &types.WikiPage{ID: slug, TenantID: 1, KnowledgeBaseID: "kb", Slug: slug, Title: slug, Content: "body\r\n[[concept/old]]\n", InLinks: types.StringArray{"concept/ref"}, Version: 7}
		require.NoError(t, db.Create(page).Error)
		require.NoError(t, db.Create(&types.WikiPageRevision{ID: slug, TenantID: 1, KnowledgeBaseID: "kb", PageID: page.ID, Slug: slug, Version: 6, Content: "historical " + slug}).Error)
	}
	svc := service.NewWikiPageService(repository.NewWikiPageRepository(db), nil, nil, nil, nil, nil)
	var before []types.WikiPage
	var beforeRevs []types.WikiPageRevision
	require.NoError(t, db.Order("id").Find(&before).Error)
	require.NoError(t, db.Order("id").Find(&beforeRevs).Error)
	raceSvc := &renameSlugRaceService{WikiPageService: svc}
	for _, variant := range []struct {
		name string
		svc  interfaces.WikiPageService
	}{{"precheck", svc}, {"wrapped race", raceSvc}} {
		t.Run(variant.name, func(t *testing.T) {
			result, err := tools.NewWikiRenamePageTool(variant.svc, []string{"kb"}).Execute(context.Background(), json.RawMessage(`{"slug":"concept/old","new_slug":"concept/new"}`))
			require.NoError(t, err)
			require.False(t, result.Success)
			require.Contains(t, result.Error, `target slug "concept/new" already exists`)
			var after []types.WikiPage
			var afterRevs []types.WikiPageRevision
			require.NoError(t, db.Order("id").Find(&after).Error)
			require.NoError(t, db.Order("id").Find(&afterRevs).Error)
			require.Equal(t, before, after)
			require.Equal(t, beforeRevs, afterRevs)
		})
	}
	require.Equal(t, 1, raceSvc.creates)
	require.Zero(t, raceSvc.mutations)
}
