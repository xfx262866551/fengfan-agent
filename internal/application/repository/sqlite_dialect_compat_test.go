package repository

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openRepoSQLite(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	if len(models) > 0 {
		require.NoError(t, db.AutoMigrate(models...))
	}
	return db
}

// P2-04 (1/4): wiki_page.go must execute source_refs lookups and orphan link predicates on SQLite
// without PostgreSQL @>, ::jsonb, or ::text syntax errors or empty-string json_array_length crashes.
func TestWikiPageRepositorySQLiteDialectCompatibility(t *testing.T) {
	db := openRepoSQLite(t, &types.KnowledgeBase{}, &types.WikiPage{})
	repo := NewWikiPageRepository(db)
	ctx := context.Background()

	require.NoError(t, db.Create(&types.KnowledgeBase{
		ID:       "kb-wiki-sqlite",
		TenantID: 1,
		Name:     "Wiki SQLite KB",
	}).Error)

	pExact := &types.WikiPage{
		ID:              "wp-1",
		TenantID:        1,
		KnowledgeBaseID: "kb-wiki-sqlite",
		Slug:            "page-exact",
		Title:           "Exact Source Page",
		Content:         "Summary for kid-1",
		PageType:        types.WikiPageTypeSummary,
		Status:          types.WikiPageStatusPublished,
		SourceRefs:      types.StringArray{"kid-1", "other-kid"},
		InLinks:         types.StringArray{},
	}
	pTitled := &types.WikiPage{
		ID:              "wp-2",
		TenantID:        1,
		KnowledgeBaseID: "kb-wiki-sqlite",
		Slug:            "page-titled",
		Title:           "Titled Source Page",
		Content:         "Summary for kid-2",
		PageType:        types.WikiPageTypeSummary,
		Status:          types.WikiPageStatusPublished,
		SourceRefs:      types.StringArray{"kid-2|Architecture Spec"},
		InLinks:         types.StringArray{"page-exact"},
	}
	require.NoError(t, repo.Create(ctx, pExact))
	require.NoError(t, repo.Create(ctx, pTitled))

	// Also insert a row with empty-string in_links to verify CountOrphanPages doesn't crash on malformed JSON ''.
	require.NoError(t, db.Exec(`
		INSERT INTO wiki_pages (id, tenant_id, knowledge_base_id, slug, title, content, page_type, status, in_links)
		VALUES ('wp-empty-inlinks', 1, 'kb-wiki-sqlite', 'page-empty', 'Empty InLinks', 'body', 'entity', 'published', '')
	`).Error)

	pages1, err := repo.ListBySourceRef(ctx, "kb-wiki-sqlite", "kid-1")
	require.NoError(t, err)
	require.Len(t, pages1, 1)
	assert.Equal(t, "page-exact", pages1[0].Slug)

	slugs2, err := repo.ListSlugsBySourceRef(ctx, "kb-wiki-sqlite", "kid-2")
	require.NoError(t, err)
	assert.Equal(t, []string{"page-titled"}, slugs2)

	summaries, err := repo.ListSummariesByKnowledgeIDs(ctx, "kb-wiki-sqlite", []string{"kid-1", "kid-2"})
	require.NoError(t, err)
	assert.Equal(t, "Summary for kid-1", summaries["kid-1"])
	assert.Equal(t, "Summary for kid-2", summaries["kid-2"])

	orphans, err := repo.CountOrphans(ctx, "kb-wiki-sqlite")
	require.NoError(t, err)
	assert.Equal(t, int64(2), orphans, "wp-1 ([]) and wp-empty-inlinks ('') are orphan pages; wp-2 has in_links")
}

// P2-04 (2/4): knowledge.go metadata JSON queries must work on SQLite (where types.JSON binds as BLOB).
func TestKnowledgeRepositorySQLiteMetadataQueries(t *testing.T) {
	db := openRepoSQLite(t, &types.Knowledge{})
	repo := NewKnowledgeRepository(db)
	ctx := context.Background()

	k1 := &types.Knowledge{
		ID:              "k-meta-1",
		TenantID:        1,
		KnowledgeBaseID: "kb-1",
		Type:            "file",
		Title:           "Synced Doc",
		ParseStatus:     "completed",
		FileHash:        "hash-abc",
		FileType:        "md",
		Metadata:        types.JSON(`{"datasource_id":"ds-1","external_id":"node_100"}`),
	}
	k2 := &types.Knowledge{
		ID:              "k-meta-2",
		TenantID:        1,
		KnowledgeBaseID: "kb-1",
		Type:            "file",
		Title:           "Synced Attachment",
		ParseStatus:     "completed",
		Metadata:        types.JSON(`{"datasource_id":"ds-1","external_id":"node_100:att_1"}`),
	}
	require.NoError(t, db.Create(k1).Error)
	require.NoError(t, db.Create(k2).Error)

	foundByKey, err := repo.FindByMetadataKey(ctx, 1, "kb-1", "external_id", "node_100")
	require.NoError(t, err)
	require.NotNil(t, foundByKey)
	assert.Equal(t, "k-meta-1", foundByKey.ID)

	foundPrefix, err := repo.FindByMetadataKeyPrefix(ctx, 1, "kb-1", "external_id", "node_100:")
	require.NoError(t, err)
	require.Len(t, foundPrefix, 1)
	assert.Equal(t, "k-meta-2", foundPrefix[0].ID)

	foundDS, err := repo.FindByDataSourceExternalID(ctx, 1, "kb-1", "ds-1", "node_100")
	require.NoError(t, err)
	require.NotNil(t, foundDS)
	assert.Equal(t, "k-meta-1", foundDS.ID)

	dup, matched, err := repo.CheckKnowledgeExists(ctx, 1, "kb-1", &types.KnowledgeCheckParams{
		Type:         "file",
		DataSourceID: "ds-1",
		ExternalID:   "node_100",
		FileHash:     "hash-abc",
		FileType:     "md",
	})
	require.NoError(t, err)
	assert.True(t, dup)
	require.NotNil(t, matched)
	assert.Equal(t, "k-meta-1", matched.ID)
}

// P2-04 (3/4): organization.go ListSearchable must execute cleanly on SQLite without ILIKE or id::text.
func TestOrganizationRepositoryListSearchableSQLite(t *testing.T) {
	db := openRepoSQLite(t, &types.Organization{})
	repo := NewOrganizationRepository(db)
	ctx := context.Background()

	require.NoError(t, db.Create(&types.Organization{
		ID:          "org-alpha-01",
		Name:        "Platform Engineering",
		Description: "Core 100% Reliability Team",
		OwnerID:     "u-1",
		Searchable:  true,
	}).Error)

	byName, err := repo.ListSearchable(ctx, "platform", 10)
	require.NoError(t, err)
	require.Len(t, byName, 1)

	byEscapedDesc, err := repo.ListSearchable(ctx, "100%", 10)
	require.NoError(t, err)
	require.Len(t, byEscapedDesc, 1)

	byID, err := repo.ListSearchable(ctx, "ALPHA-01", 10)
	require.NoError(t, err)
	require.Len(t, byID, 1)
}

// P2-04 (4/4): chunk.go FAQ search & chunk_image_assets.go keyword search on SQLite.
func TestChunkFAQAndImageAssetsSQLiteCompatibility(t *testing.T) {
	db := setupChunkTestDB(t)
	applyChunkImagesMigration(t, db)
	repo := NewChunkRepository(db)
	ctx := context.Background()

	faqChunk := &types.Chunk{
		ID:              "faq-sqlite-1",
		TenantID:        1,
		KnowledgeBaseID: "kb-faq",
		KnowledgeID:     "doc-faq",
		Content:         "报销标准说明",
		ChunkType:       types.ChunkTypeFAQ,
		IsEnabled:       true,
		Status:          int(types.ChunkStatusIndexed),
		Metadata: types.JSON(`{"standard_question":"差旅报销上限是多少",` +
			`"similar_questions":["出差补贴标准"],"answers":["一线城市500元/天"]}`),
	}
	require.NoError(t, db.Create(faqChunk).Error)

	for _, field := range []string{"standard_question", "similar_questions", "answers", ""} {
		kw := "报销"
		switch field {
		case "similar_questions":
			kw = "出差补贴"
		case "answers":
			kw = "500元"
		}
		chunks, total, err := repo.ListPagedChunksByKnowledgeID(
			ctx, 1, "doc-faq",
			&types.Pagination{Page: 1, PageSize: 10},
			[]types.ChunkType{types.ChunkTypeFAQ},
			nil, kw, field, "", types.KnowledgeTypeFAQ, nil,
		)
		require.NoError(t, err, "ListPagedChunks FAQ searchField=%q must succeed on SQLite", field)
		assert.Equal(t, int64(1), total, "ListPagedChunks FAQ searchField=%q must match", field)
		require.Len(t, chunks, 1)
	}

	fx := newImageFixture(t, db)
	fx.add(types.ChunkTypeText, 1, fixtureImage{
		URL:     "local://img-arch.png",
		Caption: "System Architecture 100% Overview",
		OCRText: "Gateway -> Service",
	})
	rows, total := fx.list(types.ImageAssetQuery{
		Keyword:      "architecture 100%",
		SearchFields: []types.ImageAssetField{fieldCaption},
	})
	assert.Equal(t, int64(1), total)
	require.Len(t, rows, 1)
}
