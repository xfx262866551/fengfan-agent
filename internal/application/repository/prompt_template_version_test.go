package repository

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func promptVersionDB(t *testing.T, migrated bool) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "versions.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, name := range []string{"000072_prompt_templates_library.up.sql", "000073_prompt_templates_unique_tenant.up.sql"} {
		promptVersionSQL(t, db, name)
	}
	require.NoError(t, db.Exec("CREATE TABLE users (id VARCHAR(36) PRIMARY KEY, username TEXT)").Error)
	if migrated {
		promptVersionSQL(t, db, "000103_prompt_template_versions.up.sql")
	}
	return db
}

func promptVersionSQL(t *testing.T, db *gorm.DB, name string) {
	t.Helper()
	sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "sqlite", name))
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(sql)).Error)
}

func TestPromptTemplateSQLite103BaselineUpDown(t *testing.T) {
	db := promptVersionDB(t, false)
	require.NoError(t, db.Exec(`INSERT INTO prompt_templates_library
  (id, tenant_id, scope, title, body, variables, deleted_at)
  VALUES ('live', 1, 'company', 'Live', '{{name}}', '["name"]', NULL),
         ('deleted', 1, 'company', 'Deleted', 'old', '[]', CURRENT_TIMESTAMP)`).Error)
	promptVersionSQL(t, db, "000103_prompt_template_versions.up.sql")
	var versions []types.PromptTemplateVersionEntity
	require.NoError(t, db.Order("template_id").Find(&versions).Error)
	require.Len(t, versions, 2)
	for _, v := range versions {
		require.Equal(t, 1, v.Version)
		require.Equal(t, "baseline", v.Operation)
		require.Empty(t, v.ActorUserID)
		require.Nil(t, v.RestoredFromVersion)
	}
	require.Equal(t, `["name"]`, versions[1].Variables)
	var heads []types.PromptTemplateEntity
	require.NoError(t, db.Find(&heads).Error)
	for _, h := range heads {
		require.Equal(t, 1, h.CurrentVersion)
	}
	require.Error(t, db.Exec("UPDATE prompt_templates_library SET current_version = 0 WHERE id = 'live'").Error)
	require.Error(t, db.Exec(`INSERT INTO prompt_template_versions
  SELECT 'duplicate', template_id, version, title, group_name, body, variables,
  sort_order, enabled, actor_user_id, created_at, operation, restored_from_version
  FROM prompt_template_versions WHERE template_id = 'live'`).Error)
	// Physical deletion must not cascade into audit history.
	require.NoError(t, db.Exec("DELETE FROM prompt_templates_library WHERE id = 'deleted'").Error)
	var count int64
	require.NoError(t, db.Model(&types.PromptTemplateVersionEntity{}).Count(&count).Error)
	require.EqualValues(t, 2, count)
	promptVersionSQL(t, db, "000103_prompt_template_versions.down.sql")
	require.False(t, db.Migrator().HasTable("prompt_template_versions"))
	require.False(t, db.Migrator().HasColumn("prompt_templates_library", "current_version"))
	require.NoError(t, db.Table("prompt_templates_library").Count(&count).Error)
	require.EqualValues(t, 1, count)
	promptVersionSQL(t, db, "000103_prompt_template_versions.up.sql")
	require.NoError(t, db.Model(&types.PromptTemplateVersionEntity{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func promptVersionRow() *types.PromptTemplateEntity {
	return &types.PromptTemplateEntity{TenantID: 1, Scope: "personal", OwnerUserID: "actor",
		Title: "Initial", Body: "{{name}}", Variables: `["name"]`, SortOrder: 100, Enabled: true,
		CreatedByUserID: "actor"}
}

func TestPromptTemplateVersionAtomicWritesAndCAS(t *testing.T) {
	db := promptVersionDB(t, true)
	repo := NewPromptTemplateRepository(db)
	ctx := context.Background()
	row := promptVersionRow()
	require.NoError(t, repo.Create(ctx, row))
	require.Equal(t, 1, row.CurrentVersion)
	original := *row
	v1, err := repo.GetVersion(ctx, row.ID, 1)
	require.NoError(t, err)
	require.Equal(t, "create", v1.Operation)
	require.Equal(t, "actor", v1.ActorUserID)
	require.NoError(t, repo.UpdateVersion(ctx, row, 1, "actor", "update", nil))
	require.Equal(t, original.UpdatedAt, row.UpdatedAt)
	// Force the history insert to fail: both head and history must remain unchanged.
	require.NoError(t, db.Exec(`CREATE TRIGGER fail_snapshot BEFORE INSERT ON prompt_template_versions
  WHEN NEW.operation = 'update' BEGIN SELECT RAISE(ABORT, 'injected history failure'); END`).Error)
	row.Title = "Changed"
	require.Error(t, repo.UpdateVersion(ctx, row, 1, "actor", "update", nil))
	head, err := repo.GetByID(ctx, row.ID)
	require.NoError(t, err)
	require.Equal(t, original, *head)
	require.NoError(t, db.Exec("DROP TRIGGER fail_snapshot").Error)
	// Both callers read v1; exactly one CAS may commit, even without an API expected_version.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		candidate := original
		candidate.Title = fmt.Sprintf("Writer %d", i)
		wg.Add(1)
		go func() { defer wg.Done(); errs <- repo.UpdateVersion(ctx, &candidate, 1, "actor", "update", nil) }()
	}
	wg.Wait()
	close(errs)
	successes, conflicts := 0, 0
	for err := range errs {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrPromptTemplateVersionConflict)
			conflicts++
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, conflicts)
	head, err = repo.GetByID(ctx, row.ID)
	require.NoError(t, err)
	require.Equal(t, 2, head.CurrentVersion)
	v1After, err := repo.GetVersion(ctx, row.ID, 1)
	require.NoError(t, err)
	require.Equal(t, v1, v1After)
	require.NoError(t, db.Exec("INSERT INTO users (id, username) VALUES ('actor', 'Operator')").Error)
	history, err := repo.ListVersions(ctx, row.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.Equal(t, "Operator", history[0].ActorName)
	_, err = repo.GetVersion(ctx, "another-template", 1)
	require.ErrorIs(t, err, ErrPromptTemplateNotFound)
	require.NoError(t, repo.SoftDelete(ctx, row.ID))
	require.ErrorIs(t, repo.UpdateVersion(ctx, head, 2, "actor", "update", nil), ErrPromptTemplateNotFound)
}

func TestPromptTemplateCreateHistoryFailureRollsBack(t *testing.T) {
	db := promptVersionDB(t, true)
	require.NoError(t, db.Exec(`CREATE TRIGGER fail_create BEFORE INSERT ON prompt_template_versions
  BEGIN SELECT RAISE(ABORT, 'injected history failure'); END`).Error)
	repo := NewPromptTemplateRepository(db)
	require.Error(t, repo.Create(context.Background(), promptVersionRow()))
	var count int64
	require.NoError(t, db.Model(&types.PromptTemplateEntity{}).Count(&count).Error)
	require.Zero(t, count)
}
