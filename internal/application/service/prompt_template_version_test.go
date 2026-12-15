package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func promptVersionService(t *testing.T) (*PromptTemplateService, *repository.PromptTemplateRepository, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "templates.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, name := range []string{"000072_prompt_templates_library.up.sql", "000073_prompt_templates_unique_tenant.up.sql",
		"000103_prompt_template_versions.up.sql"} {
		sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "sqlite", name))
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(sql)).Error)
	}
	require.NoError(t, db.Exec("CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT)").Error)
	svc, _, _ := newPromptTemplateServiceWithFakes()
	repo := repository.NewPromptTemplateRepository(db)
	svc.repo = repo
	return svc, repo, db
}

func requirePromptVersionStatus(t *testing.T, err error, code int) {
	t.Helper()
	var app *apperrors.AppError
	require.True(t, errors.As(err, &app), "expected HTTP %d, got %v", code, err)
	require.Equal(t, code, app.HTTPCode)
}

func TestPromptTemplateVersionsThreeScopes(t *testing.T) {
	for _, tc := range []struct {
		scope, user string
		tenant      uint64
	}{
		{"company", userCompanyAdmin, testRootTenant},
		{"department", userDeptAAdmin, testDeptATenant},
		{"personal", userEmployeeA, testDeptATenant},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			svc, repo, _ := promptVersionService(t)
			ctx := context.Background()
			caller := types.Caller{UserID: tc.user, TenantID: tc.tenant}
			dept := testDeptATenant
			in := PromptTemplateInput{Scope: tc.scope, DepartmentTenantID: &dept,
				Title: "Initial", GroupName: "Group A", Body: "Hello {{name}}"}
			row, err := svc.Create(ctx, caller, in)
			require.NoError(t, err)
			require.Equal(t, 1, row.CurrentVersion)
			original := *row
			first, err := repo.GetVersion(ctx, row.ID, 1)
			require.NoError(t, err)
			require.Equal(t, "create", first.Operation)
			require.Equal(t, caller.UserID, first.ActorUserID)
			row, err = svc.Update(ctx, caller, row.ID, PromptTemplateUpdateInput{})
			require.NoError(t, err)
			require.Equal(t, 1, row.CurrentVersion)
			require.Equal(t, original.UpdatedAt, row.UpdatedAt)
			stale := 1
			title, body, group, sortOrder := "Changed", "New {{other}}", "Group B", 0
			row, err = svc.Update(ctx, caller, row.ID, PromptTemplateUpdateInput{
				ExpectedVersion: &stale, Title: &title, Body: &body, GroupName: &group, SortOrder: &sortOrder})
			require.NoError(t, err)
			require.Equal(t, 2, row.CurrentVersion)
			off := false
			row, err = svc.Update(ctx, caller, row.ID, PromptTemplateUpdateInput{Enabled: &off})
			require.NoError(t, err)
			require.Equal(t, 3, row.CurrentVersion)
			require.False(t, row.Enabled)
			_, err = svc.Update(ctx, caller, row.ID, PromptTemplateUpdateInput{ExpectedVersion: &stale})
			requirePromptVersionStatus(t, err, 409)
			page, err := svc.ListVersions(ctx, caller, row.ID, 0, 2)
			require.NoError(t, err)
			require.True(t, page.CanRollback)
			require.True(t, page.HasMore)
			require.Equal(t, 3, page.CurrentVersion)
			require.Equal(t, 3, page.Versions[0].Version)
			require.Equal(t, 2, *page.NextBeforeVersion)
			tail, err := svc.ListVersions(ctx, caller, row.ID, *page.NextBeforeVersion, 2)
			require.NoError(t, err)
			require.Len(t, tail.Versions, 1)
			require.False(t, tail.HasMore)
			require.Nil(t, tail.NextBeforeVersion)
			history, err := repo.ListVersions(ctx, row.ID, 0, 10)
			require.NoError(t, err)
			current := 3
			_, err = svc.Rollback(ctx, caller, row.ID, 1, nil)
			requirePromptVersionStatus(t, err, 400)
			_, err = svc.Rollback(ctx, caller, row.ID, 3, &current)
			requirePromptVersionStatus(t, err, 400)
			_, err = svc.Rollback(ctx, caller, row.ID, 1, &stale)
			requirePromptVersionStatus(t, err, 409)
			_, err = svc.Rollback(ctx, caller, row.ID, 99, &current)
			requirePromptVersionStatus(t, err, 404)
			// Same-scope title collision must leave both the head and history untouched.
			duplicate, err := svc.Create(ctx, caller, in)
			require.NoError(t, err)
			_, err = svc.Rollback(ctx, caller, row.ID, 1, &current)
			requirePromptVersionStatus(t, err, 409)
			head, err := repo.GetByID(ctx, row.ID)
			require.NoError(t, err)
			require.Equal(t, *row, *head)
			unchanged, err := repo.ListVersions(ctx, row.ID, 0, 10)
			require.NoError(t, err)
			require.Equal(t, history, unchanged)
			require.NoError(t, svc.Delete(ctx, caller, duplicate.ID))
			// Personal ownership intentionally survives a workspace switch, even across companies.
			if tc.scope == "personal" {
				caller.TenantID = 999
			}
			row, err = svc.Rollback(ctx, caller, row.ID, 1, &current)
			require.NoError(t, err)
			require.Equal(t, 4, row.CurrentVersion)
			require.Equal(t, original.Title, row.Title)
			require.Equal(t, original.GroupName, row.GroupName)
			require.Equal(t, original.Body, row.Body)
			require.Equal(t, original.Variables, row.Variables)
			require.Equal(t, original.SortOrder, row.SortOrder)
			require.Equal(t, original.Enabled, row.Enabled)
			require.Equal(t, original.TenantID, row.TenantID)
			require.Equal(t, original.ID, row.ID)
			require.Equal(t, original.CreatedAt, row.CreatedAt)
			require.Equal(t, original.CreatedByUserID, row.CreatedByUserID)
			after, err := repo.ListVersions(ctx, row.ID, 0, 10)
			require.NoError(t, err)
			require.Len(t, after, 4)
			require.Equal(t, history, after[1:])
			require.Equal(t, "rollback", after[0].Operation)
			require.Equal(t, 1, *after[0].RestoredFromVersion)
			require.Equal(t, caller.UserID, after[0].ActorUserID)
			require.NoError(t, svc.Delete(ctx, caller, row.ID))
			current = 4
			_, err = svc.Rollback(ctx, caller, row.ID, 1, &current)
			requirePromptVersionStatus(t, err, 404)
			_, err = svc.ListVersions(ctx, caller, row.ID, 0, 20)
			requirePromptVersionStatus(t, err, 404)
		})
	}
}

func TestPromptTemplateVersionPermissionAndVariableRecalculation(t *testing.T) {
	svc, repo, db := promptVersionService(t)
	ctx := context.Background()
	rootOther := uint64(2)
	svc.tenantRepo.(*fakeTenantRepo).tenants[rootOther] = &types.Tenant{ID: rootOther}
	for _, tc := range []struct {
		scope, owner string
		tenant       uint64
		denied       types.Caller
	}{
		{"company", userCompanyAdmin, 1, types.Caller{UserID: userCompanyAdmin, TenantID: 2}},
		{"company", userCompanyAdmin, 1, types.Caller{UserID: userEmployeeA, TenantID: 11}},
		{"department", userDeptAAdmin, 11, types.Caller{UserID: userEmployeeB, TenantID: 12}},
		{"personal", userEmployeeA, 11, types.Caller{UserID: userEmployeeB, TenantID: 11}},
	} {
		t.Run(tc.scope+tc.denied.UserID, func(t *testing.T) {
			dept := uint64(11)
			owner := types.Caller{UserID: tc.owner, TenantID: tc.tenant}
			row, err := svc.Create(ctx, owner, PromptTemplateInput{Scope: tc.scope, DepartmentTenantID: &dept,
				Title: tc.scope + tc.denied.UserID, Body: "{{correct}}"})
			require.NoError(t, err)
			expected := 1
			_, err = svc.ListVersions(ctx, tc.denied, row.ID, 0, 10)
			requirePromptVersionStatus(t, err, 403)
			_, err = svc.Rollback(ctx, tc.denied, row.ID, 1, &expected)
			requirePromptVersionStatus(t, err, 403)
			// Emulate a migrated legacy snapshot with outdated derived variables.
			require.NoError(t, db.Exec("UPDATE prompt_template_versions SET variables = '[]' WHERE template_id = ?", row.ID).Error)
			body := "changed"
			row, err = svc.Update(ctx, owner, row.ID, PromptTemplateUpdateInput{Body: &body})
			require.NoError(t, err)
			expected = 2
			row, err = svc.Rollback(ctx, owner, row.ID, 1, &expected)
			require.NoError(t, err)
			require.Equal(t, `["correct"]`, row.Variables)
			v1, err := repo.GetVersion(ctx, row.ID, 1)
			require.NoError(t, err)
			require.Equal(t, "[]", v1.Variables)
		})
	}
}
