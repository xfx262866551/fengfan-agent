package service

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// lifecycleEffects is race-safe: concurrent attempts must emit exactly one success.
type lifecycleEffects struct {
	interfaces.AuditLogService
	mu            sync.Mutex
	audits        []*types.AuditLog
	notifications []orgChangeCall
}

func (e *lifecycleEffects) Log(_ context.Context, entry *types.AuditLog) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.audits = append(e.audits, entry)
	return nil
}

func (e *lifecycleEffects) NotifyOrgChanged(companyID uint64, reason string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.notifications = append(e.notifications, orgChangeCall{companyTenantID: companyID, reason: reason})
}

func (e *lifecycleEffects) requireCounts(t *testing.T, count int) {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	require.Len(t, e.audits, count)
	require.Len(t, e.notifications, count)
	for _, entry := range e.audits {
		require.Equal(t, types.AuditOutcomeSuccess, entry.Outcome)
		require.Equal(t, "emp-a", entry.TargetUserID)
	}
}

// Observe write attempts, not merely the final cache value (a repeated write of
// the same watermark would otherwise be invisible).
type lifecycleRedisWrites struct{ count atomic.Int64 }

func (h *lifecycleRedisWrites) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h *lifecycleRedisWrites) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		switch strings.ToLower(cmd.Name()) {
		case "eval", "evalsha", "set", "del":
			h.count.Add(1)
		}
		return next(ctx, cmd)
	}
}
func (h *lifecycleRedisWrites) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		for _, cmd := range cmds {
			switch strings.ToLower(cmd.Name()) {
			case "eval", "evalsha", "set", "del":
				h.count.Add(1)
			}
		}
		return next(ctx, cmds)
	}
}

// Keep SQLite's :memory: database on one connection. Concurrent service calls
// still overlap, but SQLite serializes transactions instead of ROW FOR UPDATE;
// PostgreSQL/MySQL use the production lockRowsIfSupported target-row lock.
func newLifecycleConsistencyHarness(t *testing.T) (*lifecycleHarness, *lifecycleEffects, *miniredis.Miniredis, *lifecycleRedisWrites) {
	t.Helper()
	h := newLifecycleHarness(t)
	sqlDB, err := h.db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	cache := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	writes := &lifecycleRedisWrites{}
	client.AddHook(writes)
	h.store = authrevocation.NewStore(client)
	effects := &lifecycleEffects{}
	svc := h.svc.(*orgLifecycleService)
	svc.revocationStore = h.store
	svc.audit = effects
	svc.SetOrgChangeNotifier(effects)
	seedLifecycleConsistencyAssets(t, h.db)
	return h, effects, cache, writes
}

func seedLifecycleConsistencyAssets(t *testing.T, db *gorm.DB) {
	t.Helper()
	uid, dept := "emp-a", uint64(11)
	require.NoError(t, db.Model(&types.User{}).Where("id = ?", uid).
		Update("preferences", types.UserPreferences{LastActiveTenantID: &dept}).Error)
	for _, row := range []any{
		&types.AuthToken{ID: "d13-access", UserID: uid, Token: "access", TokenType: "access_token", ExpiresAt: time.Now().Add(time.Hour)},
		&types.AuthToken{ID: "d13-refresh", UserID: uid, Token: "refresh", TokenType: "refresh_token", ExpiresAt: time.Now().Add(time.Hour)},
		&types.KnowledgeBase{ID: "d13-kb", Name: "personal", Type: "document", TenantID: dept, CreatorID: uid, Hierarchy: types.KBHierarchyPersonal},
		&types.Knowledge{ID: "d13-doc", KnowledgeBaseID: "d13-kb", TenantID: dept, Type: "file", Title: "document", Source: "upload"},
		&types.Chunk{ID: "d13-chunk", KnowledgeBaseID: "d13-kb", KnowledgeID: "d13-doc", TenantID: dept, Content: "original"},
		&types.CustomAgent{ID: "d13-agent", Name: "private", TenantID: dept, CreatedBy: uid, Visibility: types.AgentVisibilityPrivate},
		&types.PersonalSkill{ID: "d13-skill", TenantID: dept, UserID: uid, Name: "personal", Instructions: "original", Enabled: true},
		&types.KBBorrowGrant{ID: "d13-assign", KBID: "department-kb", GrantKind: types.KBGrantKindAssign, GranteeUserID: &uid, GrantedBy: "dept-mgr", Status: types.KBGrantStatusActive},
		&types.KBBorrowGrant{ID: "d13-share", KBID: "d13-kb", GrantKind: types.KBGrantKindShare, GranteeUserID: strPtr("emp-b"), GrantedBy: uid, Status: types.KBGrantStatusActive},
		&types.KBBorrowRequest{ID: "d13-borrow", BatchID: "d13-batch", KBID: "department-kb", RequesterUserID: uid, OwnerTenantID: 12, Status: types.KBBorrowStatusPending},
		&types.DepartmentJoinRequest{ID: "d13-join", UserID: uid, DeptTenantID: 12, Status: types.DepartmentJoinStatusPending},
	} {
		require.NoError(t, db.Create(row).Error)
	}
	// Minimal real cascade tables keep the test focused without relying on the
	// optional workflow/API-key service fixtures. All rows are actually updated.
	require.NoError(t, db.Exec(`
        CREATE TABLE agent_prompt_versions (id TEXT PRIMARY KEY, agent_id TEXT, tenant_id INTEGER, updated_at DATETIME);
        INSERT INTO agent_prompt_versions VALUES ('d13-prompt', 'd13-agent', 11, NULL);
        CREATE TABLE workflow_definitions (id TEXT PRIMARY KEY, tenant_id INTEGER, created_by TEXT, published_by TEXT, is_published BOOLEAN, deleted_at DATETIME, updated_at DATETIME);
        INSERT INTO workflow_definitions VALUES ('d13-workflow', 11, 'emp-a', 'emp-a', 1, NULL, NULL);
        CREATE TABLE workflow_runs (id TEXT PRIMARY KEY, tenant_id INTEGER, created_by TEXT, status TEXT, error_message TEXT, completed_at DATETIME, updated_at DATETIME);
        INSERT INTO workflow_runs VALUES ('d13-run', 11, 'emp-a', 'running', '', NULL, NULL);
        CREATE TABLE tenant_api_keys (id TEXT PRIMARY KEY, tenant_id INTEGER, created_by TEXT, revoked_at DATETIME, updated_at DATETIME);
        INSERT INTO tenant_api_keys VALUES ('d13-key', 11, 'emp-a', NULL, NULL);
        INSERT INTO tenant_api_keys VALUES ('d13-platform-key', NULL, 'emp-a', NULL, NULL);
    `).Error)
}

// Compare every column, including soft-deleted membership rows, grant/key
// revoked_at values, token watermarks, asset names/config and timestamps.
func lifecycleTableSnapshot(t *testing.T, db *gorm.DB) map[string]string {
	t.Helper()
	snapshot := make(map[string]string)
	for _, table := range []string{
		"users", "auth_tokens", "tenant_members", "kb_access_grants", "kb_borrow_requests", "department_join_requests",
		"knowledge_bases", "knowledges", "chunks", "custom_agents", "personal_skills", "agent_prompt_versions",
		"workflow_definitions", "workflow_runs", "tenant_api_keys",
	} {
		var rows []map[string]any
		require.NoError(t, db.Table(table).Order("id").Find(&rows).Error, table)
		data, err := json.Marshal(rows)
		require.NoError(t, err)
		snapshot[table] = string(data)
	}
	return snapshot
}

func lifecycleAdminCaller() types.Caller {
	return types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}
}

func TestOrgLifecycleConsistencyRepeatedOffboardConflict(t *testing.T) {
	for _, strategy := range []string{types.OffboardAssetStrategyArchive, types.OffboardAssetStrategyTransfer} {
		t.Run(strategy, func(t *testing.T) {
			h, effects, cache, writes := newLifecycleConsistencyHarness(t)
			ctx := context.Background()
			req := &types.OffboardMemberRequest{AssetStrategy: strategy, TargetUserID: "emp-b"}
			first, err := h.svc.OffboardMember(ctx, lifecycleAdminCaller(), "emp-a", req)
			require.NoError(t, err)
			require.NotNil(t, first) // successful service result maps to HTTP 200
			effects.requireCounts(t, 1)
			require.Positive(t, writes.count.Load())
			require.NotEmpty(t, cache.Keys())
			var user types.User
			require.NoError(t, h.db.First(&user, "id = ?", "emp-a").Error)
			require.False(t, user.IsActive)
			require.Zero(t, user.TenantID)
			require.NotNil(t, user.TokensRevokedAfter)
			require.True(t, first.RevokedAt.Equal(*user.TokensRevokedAfter))
			var memberships int64
			require.NoError(t, h.db.Model(&types.TenantMember{}).Where("user_id = ?", "emp-a").Count(&memberships).Error)
			require.Zero(t, memberships)
			before := lifecycleTableSnapshot(t, h.db)
			cacheBefore, writeCount := cache.Dump(), writes.count.Load()
			second, err := h.svc.OffboardMember(ctx, lifecycleAdminCaller(), "emp-a", req)
			require.Nil(t, second)
			requireAppCode(t, err, http.StatusConflict)
			require.ErrorContains(t, err, "该员工已处于离职或停用状态")
			require.Equal(t, before, lifecycleTableSnapshot(t, h.db))
			effects.requireCounts(t, 1)
			require.Equal(t, writeCount, writes.count.Load(), "duplicate must not attempt cache writes")
			require.Equal(t, cacheBefore, cache.Dump())
			require.False(t, h.store.IsRevoked(ctx, "emp-a", first.RevokedAt.UnixNano()+1), "duplicate must not advance local watermark")
		})
	}
}

func TestOrgLifecycleConsistencyConcurrentOffboardConflict(t *testing.T) {
	h, effects, _, _ := newLifecycleConsistencyHarness(t)
	start := make(chan struct{})
	outcomes := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			_, err := h.svc.OffboardMember(context.Background(), lifecycleAdminCaller(), "emp-a",
				&types.OffboardMemberRequest{AssetStrategy: types.OffboardAssetStrategyArchive})
			outcomes <- err
		}()
	}
	close(start)
	successes, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		err := <-outcomes
		if err == nil {
			successes++
		} else {
			requireAppCode(t, err, http.StatusConflict)
			conflicts++
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, conflicts)
	effects.requireCounts(t, 1)
}

func TestOrgLifecycleConsistencyAtomicRollback(t *testing.T) {
	for _, operation := range []string{"offboard-archive", "offboard-transfer", "transfer-department"} {
		t.Run(operation, func(t *testing.T) {
			h, effects, cache, writes := newLifecycleConsistencyHarness(t)
			before := lifecycleTableSnapshot(t, h.db)
			// API-key reclamation is after user/token/member/grant/asset/workflow
			// mutations, so this tests rollback of the entire preceding cascade.
			require.NoError(t, h.db.Exec(`CREATE TRIGGER d13_fail_api_key BEFORE UPDATE ON tenant_api_keys
                BEGIN SELECT RAISE(ABORT, 'd13 injected API key failure'); END;`).Error)
			var err error
			if operation == "transfer-department" {
				var result *types.TransferDepartmentResult
				result, err = h.svc.TransferDepartment(context.Background(), lifecycleAdminCaller(), "emp-a",
					&types.TransferDepartmentRequest{TargetDepartmentID: 12})
				require.Nil(t, result)
			} else {
				strategy := types.OffboardAssetStrategyArchive
				if operation == "offboard-transfer" {
					strategy = types.OffboardAssetStrategyTransfer
				}
				var result *types.OffboardMemberResult
				result, err = h.svc.OffboardMember(context.Background(), lifecycleAdminCaller(), "emp-a",
					&types.OffboardMemberRequest{AssetStrategy: strategy, TargetUserID: "emp-b"})
				require.Nil(t, result)
			}
			require.ErrorContains(t, err, "d13 injected API key failure", "must reach late injected failure, not an earlier validation error")
			require.Equal(t, before, lifecycleTableSnapshot(t, h.db), "all table columns must roll back atomically")
			effects.requireCounts(t, 0)
			require.Zero(t, writes.count.Load())
			require.Empty(t, cache.Keys())
			require.False(t, h.store.IsRevoked(context.Background(), "emp-a", time.Now().Add(-time.Hour).UnixNano()), "no local revocation on rollback")
			// Remove fault and retry to prove fixtures really exercise a valid
			// lifecycle path, including successful API key and workflow cleanup.
			require.NoError(t, h.db.Exec("DROP TRIGGER d13_fail_api_key").Error)
			if operation == "transfer-department" {
				_, err = h.svc.TransferDepartment(context.Background(), lifecycleAdminCaller(), "emp-a", &types.TransferDepartmentRequest{TargetDepartmentID: 12})
			} else {
				strategy := types.OffboardAssetStrategyArchive
				if operation == "offboard-transfer" {
					strategy = types.OffboardAssetStrategyTransfer
				}
				_, err = h.svc.OffboardMember(context.Background(), lifecycleAdminCaller(), "emp-a", &types.OffboardMemberRequest{AssetStrategy: strategy, TargetUserID: "emp-b"})
			}
			require.NoError(t, err)
			effects.requireCounts(t, 1)
			var liveKeys int64
			require.NoError(t, h.db.Table("tenant_api_keys").Where("revoked_at IS NULL").Count(&liveKeys).Error)
			require.Zero(t, liveKeys)
		})
	}
}

func TestOrgLifecycleConsistencyInactiveCompanyScopeBeforeConflict(t *testing.T) {
	for _, scenario := range []struct {
		name             string
		tenantID         uint64
		membershipTenant uint64
		softDeleted      bool
		want             int
	}{
		{"local-home", 11, 0, false, http.StatusConflict},
		{"local-historical", 0, 11, true, http.StatusConflict},
		{"foreign-home", 99, 0, false, http.StatusForbidden},
		{"foreign-active-membership", 0, 99, false, http.StatusForbidden},
		{"foreign-historical", 0, 99, true, http.StatusForbidden},
		{"unattributed", 0, 0, false, http.StatusForbidden},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			h, effects, cache, writes := newLifecycleConsistencyHarness(t)
			require.NoError(t, h.db.Create(&types.User{ID: "inactive", Username: "inactive", Email: "inactive@test.local", PasswordHash: "x", TenantID: scenario.tenantID, IsActive: true}).Error)
			require.NoError(t, h.db.Model(&types.User{}).Where("id = ?", "inactive").Update("is_active", false).Error)
			if scenario.membershipTenant != 0 {
				member := &types.TenantMember{UserID: "inactive", TenantID: scenario.membershipTenant, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive}
				require.NoError(t, h.db.Create(member).Error)
				if scenario.softDeleted {
					require.NoError(t, h.db.Delete(member).Error)
				}
			}
			before := lifecycleTableSnapshot(t, h.db)
			result, err := h.svc.OffboardMember(context.Background(), lifecycleAdminCaller(), "inactive", &types.OffboardMemberRequest{AssetStrategy: types.OffboardAssetStrategyArchive})
			require.Nil(t, result)
			requireAppCode(t, err, scenario.want)
			require.Equal(t, before, lifecycleTableSnapshot(t, h.db))
			effects.requireCounts(t, 0)
			require.Zero(t, writes.count.Load())
			require.Empty(t, cache.Keys())
		})
	}
}
