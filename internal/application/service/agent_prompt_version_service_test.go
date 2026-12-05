package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openPromptVersionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared&_busy_timeout=5000"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	require.NoError(t, db.Exec(`
		CREATE TABLE IF NOT EXISTS custom_agents (
			id VARCHAR(36) NOT NULL,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			avatar VARCHAR(64),
			is_builtin INTEGER DEFAULT 0,
			tenant_id INTEGER NOT NULL,
			created_by VARCHAR(36),
			visibility VARCHAR(32) NOT NULL DEFAULT 'department',
			office_seat_enabled INTEGER NOT NULL DEFAULT 0,
			active_prompt_version INTEGER NULL,
			ab_test_config TEXT NULL,
			config TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME NULL,
			PRIMARY KEY (id, tenant_id)
		);
		CREATE TABLE IF NOT EXISTS agent_prompt_versions (
			id VARCHAR(36) PRIMARY KEY,
			agent_id VARCHAR(36) NOT NULL,
			tenant_id INTEGER NOT NULL,
			version_number INTEGER NOT NULL,
			content TEXT NOT NULL,
			description VARCHAR(500) DEFAULT '',
			created_by VARCHAR(36) NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (agent_id, version_number)
		);
	`).Error)
	return db
}

func TestAgentPromptVersionService_LifecycleABAndTenantIsolation(t *testing.T) {
	db := openPromptVersionTestDB(t)
	repo := repository.NewAgentPromptVersionRepository(db)
	store := NewDBAgentPromptStore(db)
	svc := NewAgentPromptVersionService(repo, store)

	// Seed Tenant 10 shared agent and Tenant 10 private agent (owned by user-owner).
	require.NoError(t, db.Exec(`
		INSERT INTO custom_agents (id, name, tenant_id, created_by, visibility)
		VALUES
			('ag-dept-10', '研发助手', 10, 'user-a', 'department'),
			('ag-priv-10', '个人草稿助手', 10, 'user-owner', 'private')
	`).Error)

	ctxT10 := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "user-a", Role: types.TenantRoleContributor,
	})
	ctxT20 := types.WithCaller(context.Background(), types.Caller{
		TenantID: 20, UserID: "user-evil", Role: types.TenantRoleAdmin,
	})

	// 1. Create immutable v1 and v2 on Tenant 10.
	v1, err := svc.CreateVersion(ctxT10, 10, "ag-dept-10", "Prompt V1", "初始版本", "user-a")
	require.NoError(t, err)
	require.Equal(t, 1, v1.VersionNumber)
	require.NotEmpty(t, v1.ID)

	v2, err := svc.CreateVersion(ctxT10, 10, "ag-dept-10", "Prompt V2", "优化版", "user-a")
	require.NoError(t, err)
	require.Equal(t, 2, v2.VersionNumber)

	// 2. P0 Cross-tenant isolation: Tenant 20 MUST NOT read, create, activate, or set AB on Tenant 10's agent.
	_, err = svc.ListVersions(ctxT20, 20, "ag-dept-10")
	require.ErrorIs(t, err, ErrPromptAgentNotFound)
	_, err = svc.CreateVersion(ctxT20, 20, "ag-dept-10", "Hijack", "", "user-evil")
	require.ErrorIs(t, err, ErrPromptAgentNotFound)
	err = svc.SetActiveVersion(ctxT20, 20, "ag-dept-10", 1)
	require.ErrorIs(t, err, ErrPromptAgentNotFound)
	err = svc.SetABTest(ctxT20, 20, "ag-dept-10", &types.ABTestConfig{Control: 1, Variant: 2, Split: 0.5})
	require.ErrorIs(t, err, ErrPromptAgentNotFound)
	_, err = svc.GetABTest(ctxT20, 20, "ag-dept-10")
	require.ErrorIs(t, err, ErrPromptAgentNotFound)

	// 3. Task 171 private-agent isolation: non-owner Contributor in Tenant 10 cannot touch user-owner's private agent.
	_, err = svc.ListVersions(ctxT10, 10, "ag-priv-10")
	require.ErrorIs(t, err, ErrPromptAgentNotFound)
	ctxPrivOwner := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10, UserID: "user-owner", Role: types.TenantRoleContributor,
	})
	pv1, err := svc.CreateVersion(ctxPrivOwner, 10, "ag-priv-10", "My Private Prompt", "", "user-owner")
	require.NoError(t, err)
	require.Equal(t, 1, pv1.VersionNumber)

	// 4. Built-in agent mutation rejected.
	_, err = svc.CreateVersion(ctxT10, 10, types.BuiltinSmartReasoningID, "Hack builtin", "", "user-a")
	require.ErrorIs(t, err, ErrPromptBuiltinImmutable)

	// 5. Active version selection + A/B deterministic session routing.
	require.NoError(t, svc.SetActiveVersion(ctxT10, 10, "ag-dept-10", 1))
	content, label, vNum, err := svc.ResolvePromptForSession(ctxT10, 10, "ag-dept-10", "sess-fixed")
	require.NoError(t, err)
	require.Equal(t, "Prompt V1", content)
	require.Equal(t, "active", label)
	require.Equal(t, 1, vNum)

	require.NoError(t, svc.SetABTest(ctxT10, 10, "ag-dept-10", &types.ABTestConfig{
		Control: 1, Variant: 2, Split: 0.5,
	}))
	cfg, err := svc.GetABTest(ctxT10, 10, "ag-dept-10")
	require.NoError(t, err)
	require.NotNil(t, cfg)
	require.Equal(t, 2, cfg.Variant)

	// Same session_id must deterministically resolve to the identical variant every time.
	c1, l1, n1, err := svc.ResolvePromptForSession(ctxT10, 10, "ag-dept-10", "sess-deterministic-99")
	require.NoError(t, err)
	for i := 0; i < 10; i++ {
		c2, l2, n2, err := svc.ResolvePromptForSession(ctxT10, 10, "ag-dept-10", "sess-deterministic-99")
		require.NoError(t, err)
		require.Equal(t, c1, c2)
		require.Equal(t, l1, l2)
		require.Equal(t, n1, n2)
	}

	// Clearing AB test falls back to active_prompt_version (v1).
	require.NoError(t, svc.SetABTest(ctxT10, 10, "ag-dept-10", nil))
	cleared, err := svc.GetABTest(ctxT10, 10, "ag-dept-10")
	require.NoError(t, err)
	require.Nil(t, cleared)
	cBack, lBack, nBack, err := svc.ResolvePromptForSession(ctxT10, 10, "ag-dept-10", "sess-deterministic-99")
	require.NoError(t, err)
	require.Equal(t, "Prompt V1", cBack)
	require.Equal(t, "active", lBack)
	require.Equal(t, 1, nBack)
}
