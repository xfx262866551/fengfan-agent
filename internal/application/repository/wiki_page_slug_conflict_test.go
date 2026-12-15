package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestWikiPageSlugErrorClassification(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		conflict bool
	}{
		{"pg index", &pgconn.PgError{Code: "23505", ConstraintName: "idx_wiki_pages_kb_slug"}, true},
		{"pg legacy index", &pgconn.PgError{Code: "23505", ConstraintName: "idx_kb_slug"}, true},
		{"pg slug constraint", &pgconn.PgError{Code: "23505", TableName: "wiki_pages", ConstraintName: "wiki_pages_knowledge_base_id_slug_key"}, true},
		{"pg column", &pgconn.PgError{Code: "23505", ColumnName: "slug"}, true},
		{"pg detail", &pgconn.PgError{Code: "23505", Detail: `Key (knowledge_base_id, slug)=(kb, page) already exists.`}, true},
		{"pq detail", &pq.Error{Code: "23505", Table: "wiki_pages", Detail: `Key (slug)=(page) already exists.`}, true},
		{"sqlite composite", errors.New("UNIQUE constraint failed: wiki_pages.knowledge_base_id, wiki_pages.slug"), true},
		{"sqlite legacy", errors.New("UNIQUE constraint failed: wiki_pages.slug"), true},
		{"pg primary key slug value", &pgconn.PgError{Code: "23505", ConstraintName: "wiki_pages_pkey", Detail: `Key (id)=(slug) already exists.`}, false},
		{"pg other column", &pgconn.PgError{Code: "23505", ConstraintName: "wiki_pages_title_key"}, false},
		{"pg other table", &pgconn.PgError{Code: "23505", TableName: "other_pages", ColumnName: "slug"}, false},
		{"pg not unique", &pgconn.PgError{Code: "08006", ColumnName: "slug"}, false},
		{"sqlite primary key", errors.New("UNIQUE constraint failed: wiki_pages.id"), false},
		{"sqlite other table", errors.New("UNIQUE constraint failed: other_pages.slug"), false},
		{"sqlite extra column", errors.New("UNIQUE constraint failed: wiki_pages.slug, wiki_pages.title"), false},
		{"sqlite lock", errors.New("database is locked"), false},
		{"connection", errors.New("connection refused: slug database"), false},
		{"gorm unspecified duplicate", gorm.ErrDuplicatedKey, false},
	}
	require.NoError(t, classifyWikiPageCreateError(nil))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, original := range []error{tc.err, fmt.Errorf("wrapped: %w", tc.err)} {
				got := classifyWikiPageCreateError(original)
				require.Equal(t, tc.conflict, errors.Is(got, ErrWikiPageSlugConflict))
				require.NotErrorIs(t, got, ErrWikiPageConflict)
				require.ErrorIs(t, got, tc.err)
				if !tc.conflict {
					require.Same(t, original, got)
				}
			}
		})
	}
}

func TestWikiPageSlugCreateConcurrentAndScope(t *testing.T) {
	// A real file-backed database gives each goroutine its own connection.
	// BEGIN IMMEDIATE lets SQLite's busy timeout serialize competing writers,
	// rather than masking uniqueness with a deferred read-to-write lock error.
	file, err := os.CreateTemp(".", "wiki-slug-*.db")
	require.NoError(t, err)
	name := file.Name()
	require.NoError(t, file.Close())
	t.Cleanup(func() {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			_ = os.Remove(name + suffix)
		}
	})
	db, err := gorm.Open(sqlite.Open(name+"?_txlock=immediate&_busy_timeout=5000&_journal_mode=WAL"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(wikiPagesTestDDL).Error)
	require.NoError(t, db.Exec(wikiPageRevisionsTestDDL).Error)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}))
	require.NoError(t, db.Create(&types.KnowledgeBase{ID: "kb-a", TenantID: 1}).Error)
	require.NoError(t, db.Create(&types.KnowledgeBase{ID: "kb-b", TenantID: 1}).Error)
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX idx_wiki_pages_kb_slug ON wiki_pages(knowledge_base_id, slug) WHERE deleted_at IS NULL`).Error)
	repo := NewWikiPageRepository(db)
	ctx := context.Background()
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- repo.Create(ctx, makeWikiPage("kb-a", "concept/shared", types.WikiPageTypeConcept, types.WikiPageStatusPublished))
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	success, conflicts := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else {
			require.ErrorIs(t, err, ErrWikiPageSlugConflict)
			conflicts++
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, conflicts)
	original, err := repo.GetBySlug(ctx, "kb-a", "concept/shared")
	require.NoError(t, err)
	rev := &types.WikiPageRevision{ID: "rev", TenantID: 1, KnowledgeBaseID: "kb-a", PageID: original.ID, Slug: original.Slug, Version: 1, Content: "historical\nbody\r\n"}
	require.NoError(t, db.Create(rev).Error)
	var beforeRevs []types.WikiPageRevision
	require.NoError(t, db.Find(&beforeRevs).Error)
	require.ErrorIs(t, repo.Create(ctx, makeWikiPage("kb-a", original.Slug, types.WikiPageTypeConcept, types.WikiPageStatusPublished)), ErrWikiPageSlugConflict)
	after, err := repo.GetBySlug(ctx, "kb-a", original.Slug)
	require.NoError(t, err)
	require.Equal(t, original, after)
	var afterRevs []types.WikiPageRevision
	require.NoError(t, db.Find(&afterRevs).Error)
	require.Equal(t, beforeRevs, afterRevs)
	other := makeWikiPage("kb-b", original.Slug, types.WikiPageTypeConcept, types.WikiPageStatusPublished)
	require.NoError(t, repo.Create(ctx, other))
	duplicateID := makeWikiPage("kb-a", "concept/unique", types.WikiPageTypeConcept, types.WikiPageStatusPublished)
	duplicateID.ID = original.ID
	err = repo.Create(ctx, duplicateID)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrWikiPageSlugConflict)
	require.NoError(t, db.Delete(original).Error)
	require.NoError(t, repo.Create(ctx, makeWikiPage("kb-a", original.Slug, types.WikiPageTypeConcept, types.WikiPageStatusPublished)))
}

func TestWikiPageSlugCreatePreservesNonSlugErrors(t *testing.T) {
	for _, failure := range []error{errors.New("database is locked"), errors.New("connection closed"), &pgconn.PgError{Code: "23505", ConstraintName: "wiki_pages_pkey"}} {
		t.Run(failure.Error(), func(t *testing.T) {
			db := setupWikiPagesTestDB(t)
			require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}))
			require.NoError(t, db.Create(&types.KnowledgeBase{ID: "kb", TenantID: 1}).Error)
			require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:fail", func(tx *gorm.DB) { tx.AddError(failure) }))
			err := NewWikiPageRepository(db).Create(context.Background(), makeWikiPage("kb", "concept/test", types.WikiPageTypeConcept, types.WikiPageStatusPublished))
			require.Same(t, failure, err)
			require.NotErrorIs(t, err, ErrWikiPageSlugConflict)
		})
	}
}
