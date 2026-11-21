package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type externalIdentityAuditStub struct {
	interfaces.AuditLogService
	entries []*types.AuditLog
}

func (a *externalIdentityAuditStub) Log(_ context.Context, entry *types.AuditLog) error {
	a.entries = append(a.entries, entry)
	return nil
}

type externalIdentityHarness struct {
	db    *gorm.DB
	repo  interfaces.ExternalIdentityRepository
	users interfaces.UserRepository
	audit *externalIdentityAuditStub
	svc   *ExternalIdentityService
}

func newExternalIdentityHarness(t *testing.T) *externalIdentityHarness {
	t.Helper()
	db, err := gorm.Open(
		sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())),
		&gorm.Config{Logger: gormlogger.Discard},
	)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, db.AutoMigrate(&types.User{}, &types.ExternalIdentity{}))
	for _, ddl := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_external_identities_source_external
			ON external_identities(source, external_user_id) WHERE deleted_at IS NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_external_identities_user_source
			ON external_identities(user_id, source) WHERE deleted_at IS NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_external_identities_source_union
			ON external_identities(source, external_union_id)
			WHERE deleted_at IS NULL AND external_union_id IS NOT NULL AND external_union_id <> ''`,
	} {
		require.NoError(t, db.Exec(ddl).Error)
	}

	repo := repository.NewExternalIdentityRepository(db)
	userRepo := repository.NewUserRepository(db)
	audit := &externalIdentityAuditStub{}
	svc := NewExternalIdentityService(repo).WithUserRepository(userRepo).WithAuditService(audit)

	return &externalIdentityHarness{
		db:    db,
		repo:  repo,
		users: userRepo,
		audit: audit,
		svc:   svc,
	}
}

func (h *externalIdentityHarness) createUser(t *testing.T, id string, tenantID uint64, oidcOnly bool) *types.User {
	t.Helper()
	flag := oidcOnly
	u := &types.User{
		ID:       id,
		Username: "user_" + id,
		Email:    id + "@example.local",
		TenantID: tenantID,
		IsActive: true,
		Preferences: types.UserPreferences{
			OidcOnlyLogin: &flag,
		},
	}
	require.NoError(t, h.db.Create(u).Error)
	return u
}

func TestExternalIdentityStrictOneToOne_UpsertAndBind(t *testing.T) {
	h := newExternalIdentityHarness(t)
	ctx := context.Background()
	h.createUser(t, "user-1", 100, false)
	h.createUser(t, "user-2", 100, false)
	admin := AdminCaller{TenantID: 100, UserID: "admin-1", IsAdmin: true}

	// 1. 首次绑定成功，发 identity.bound 审计
	first, err := h.svc.Upsert(ctx, admin, "dingtalk", "dt-1", "union-1", "user-1", "dept-a")
	require.NoError(t, err)
	require.NotEmpty(t, first.ID)
	assert.Equal(t, "user-1", first.UserID)
	assert.Equal(t, "union-1", first.ExternalUnionID)
	require.Len(t, h.audit.entries, 1)
	assert.Equal(t, types.AuditAction("identity.bound"), h.audit.entries[0].Action)
	assert.Equal(t, "user-1", h.audit.entries[0].TargetUserID)

	// 2. 同一用户 + 同一外部账号：幂等刷新部门与保留 ID
	refreshed, err := h.svc.Upsert(ctx, admin, "dingtalk", "dt-1", "", "user-1", "dept-b")
	require.NoError(t, err)
	assert.Equal(t, first.ID, refreshed.ID)
	assert.Equal(t, "union-1", refreshed.ExternalUnionID, "empty unionID must not wipe existing unionID")
	assert.Equal(t, "dept-b", refreshed.OrgNodeExternalID)

	// 3. 另一用户试图抢绑同一 external_user_id -> ErrIdentityAlreadyBound（绝不静默改绑）
	_, err = h.svc.Upsert(ctx, admin, "dingtalk", "dt-1", "union-other", "user-2", "")
	require.ErrorIs(t, err, ErrIdentityAlreadyBound)
	_, err = h.svc.BindForUser(ctx, "user-2", "dingtalk", "dt-1", "union-other", "")
	require.ErrorIs(t, err, ErrIdentityAlreadyBound)

	// 4. 另一用户用不同的 external_user_id 但相同的 union_id -> ErrIdentityAlreadyBound
	_, err = h.svc.Upsert(ctx, admin, "dingtalk", "dt-2", "union-1", "user-2", "")
	require.ErrorIs(t, err, ErrIdentityAlreadyBound)
	_, err = h.svc.BindForUser(ctx, "user-2", "dingtalk", "dt-2", "union-1", "")
	require.ErrorIs(t, err, ErrIdentityAlreadyBound)

	// 5. 同一用户试图在同渠道绑定另一个 external_user_id -> ErrUserAlreadyBound
	_, err = h.svc.BindForUser(ctx, "user-1", "dingtalk", "dt-other", "union-other", "")
	require.ErrorIs(t, err, ErrUserAlreadyBound)
	_, err = h.svc.Upsert(ctx, admin, "dingtalk", "dt-other", "union-other", "user-1", "")
	require.ErrorIs(t, err, ErrUserAlreadyBound)

	// 6. 同一用户同渠道同 external_user_id 但冲突的 union_id -> ErrUserAlreadyBound
	_, err = h.svc.BindForUser(ctx, "user-1", "dingtalk", "dt-1", "union-conflict", "")
	require.ErrorIs(t, err, ErrUserAlreadyBound)

	// 7. 跨渠道（飞书/企微）允许同一用户各自 1 对 1 绑定
	feishu, err := h.svc.BindForUser(ctx, "user-1", "feishu", "fs-1", "", "")
	require.NoError(t, err)
	assert.Equal(t, "feishu", feishu.Source)
	wecom, err := h.svc.BindForUser(ctx, "user-1", "wecom", "wc-1", "", "")
	require.NoError(t, err)
	assert.Equal(t, "wecom", wecom.Source)

	// 8. 空 union_id 不在多用户之间误冲突（user-2 在 feishu 上也传空 union_id 允许绑定）
	feishu2, err := h.svc.BindForUser(ctx, "user-2", "feishu", "fs-2", "", "")
	require.NoError(t, err)
	assert.Equal(t, "user-2", feishu2.UserID)

	// 9. 仓储层 Upsert 自身也拒绝静默抢绑 user_id
	err = h.repo.Upsert(ctx, &types.ExternalIdentity{
		UserID: "user-2", Source: "dingtalk", ExternalUserID: "dt-1", ExternalUnionID: "union-1",
	})
	require.ErrorIs(t, err, repository.ErrExternalIdentityConflict)

	// 原绑定归属仍为 user-1
	stored, err := h.repo.FindByExternalUserID(ctx, "dingtalk", "dt-1")
	require.NoError(t, err)
	assert.Equal(t, "user-1", stored.UserID)
}

func TestExternalIdentityListMine(t *testing.T) {
	h := newExternalIdentityHarness(t)
	ctx := context.Background()
	h.createUser(t, "user-a", 100, false)
	h.createUser(t, "user-b", 100, false)

	_, err := h.svc.BindForUser(ctx, "user-a", "dingtalk", "dt-a", "u-a", "")
	require.NoError(t, err)
	_, err = h.svc.BindForUser(ctx, "user-a", "feishu", "fs-a", "", "")
	require.NoError(t, err)
	_, err = h.svc.BindForUser(ctx, "user-b", "dingtalk", "dt-b", "u-b", "")
	require.NoError(t, err)

	mine, err := h.svc.ListMine(ctx, "user-a")
	require.NoError(t, err)
	require.Len(t, mine, 2)
	sources := []string{mine[0].Source, mine[1].Source}
	assert.ElementsMatch(t, []string{"dingtalk", "feishu"}, sources)
}

func TestExternalIdentityUnbindMine_PasswordUserCanUnbindAndRebind(t *testing.T) {
	h := newExternalIdentityHarness(t)
	ctx := context.Background()
	h.createUser(t, "user-pwd-1", 100, false)
	h.createUser(t, "user-pwd-2", 100, false)

	_, err := h.svc.BindForUser(ctx, "user-pwd-1", "dingtalk", "dt-10", "union-10", "")
	require.NoError(t, err)

	// 未绑定的渠道解绑 -> 404
	err = h.svc.UnbindMine(ctx, "user-pwd-1", "feishu")
	require.ErrorIs(t, err, ErrIdentityNotFound)

	// 有本地密码的用户可以解绑唯一外部账号
	err = h.svc.UnbindMine(ctx, "user-pwd-1", "dingtalk")
	require.NoError(t, err)

	mine, err := h.svc.ListMine(ctx, "user-pwd-1")
	require.NoError(t, err)
	assert.Empty(t, mine)

	// 审计记录 identity.unbound
	lastAudit := h.audit.entries[len(h.audit.entries)-1]
	assert.Equal(t, types.AuditAction("identity.unbound"), lastAudit.Action)
	assert.Equal(t, "user-pwd-1", lastAudit.TargetUserID)

	// 解绑释放后，另一用户可以绑定同一个 dt-10 / union-10
	rebound, err := h.svc.BindForUser(ctx, "user-pwd-2", "dingtalk", "dt-10", "union-10", "")
	require.NoError(t, err)
	assert.Equal(t, "user-pwd-2", rebound.UserID)

	// 原用户也可重新绑定新外部账号
	newBind, err := h.svc.BindForUser(ctx, "user-pwd-1", "dingtalk", "dt-11", "union-11", "")
	require.NoError(t, err)
	assert.Equal(t, "dt-11", newBind.ExternalUserID)
}

func TestExternalIdentityUnbindMine_OidcOnlyLockoutGuard(t *testing.T) {
	h := newExternalIdentityHarness(t)
	ctx := context.Background()
	h.createUser(t, "sso-user", 101, true)

	_, err := h.svc.BindForUser(ctx, "sso-user", "dingtalk", "dt-sso", "union-sso", "")
	require.NoError(t, err)

	// 纯 SSO 无本地密码且只有 1 个外部账号 -> 禁止解绑，防止锁死
	err = h.svc.UnbindMine(ctx, "sso-user", "dingtalk")
	require.ErrorIs(t, err, ErrCannotUnbindOnlyLogin)

	// 绑定第二个渠道后，可解绑其中一个（剩余 >= 1）
	_, err = h.svc.BindForUser(ctx, "sso-user", "feishu", "fs-sso", "", "")
	require.NoError(t, err)

	err = h.svc.UnbindMine(ctx, "sso-user", "feishu")
	require.NoError(t, err)

	// 仅剩最后 1 个时再次禁止解绑
	err = h.svc.UnbindMine(ctx, "sso-user", "dingtalk")
	require.ErrorIs(t, err, ErrCannotUnbindOnlyLogin)

	// 用户设置本地密码（OidcOnlyLogin 置为 false）后即可解绑
	cleared := false
	require.NoError(t, h.db.Model(&types.User{}).Where("id = ?", "sso-user").
		Update("preferences", types.UserPreferences{OidcOnlyLogin: &cleared}).Error)
	err = h.svc.UnbindMine(ctx, "sso-user", "dingtalk")
	require.NoError(t, err)
}

func TestExternalIdentityUnbindByAdmin(t *testing.T) {
	h := newExternalIdentityHarness(t)
	ctx := context.Background()
	h.createUser(t, "pwd-user", 100, false)
	h.createUser(t, "sso-user", 100, true)

	bPwd, err := h.svc.BindForUser(ctx, "pwd-user", "dingtalk", "dt-p", "u-p", "")
	require.NoError(t, err)
	bSSO, err := h.svc.BindForUser(ctx, "sso-user", "dingtalk", "dt-s", "u-s", "")
	require.NoError(t, err)

	nonAdmin := AdminCaller{TenantID: 100, UserID: "member-1", IsAdmin: false}
	admin := AdminCaller{TenantID: 100, UserID: "admin-1", IsAdmin: true}

	// 非管理员拒绝
	err = h.svc.UnbindByAdmin(ctx, nonAdmin, bPwd.ID)
	require.ErrorIs(t, err, ErrForbidden)

	// 不存在的 ID -> 404
	err = h.svc.UnbindByAdmin(ctx, admin, "missing-id")
	require.ErrorIs(t, err, ErrIdentityNotFound)

	// 管理员解绑纯 SSO 用户的唯一账号也受防锁死保护
	err = h.svc.UnbindByAdmin(ctx, admin, bSSO.ID)
	require.ErrorIs(t, err, ErrCannotUnbindOnlyLogin)

	// 管理员解绑有本地密码的用户成功并落审计
	err = h.svc.UnbindByAdmin(ctx, admin, bPwd.ID)
	require.NoError(t, err)
	last := h.audit.entries[len(h.audit.entries)-1]
	assert.Equal(t, types.AuditAction("identity.unbound"), last.Action)
	assert.Equal(t, "admin-1", last.ActorUserID)
	assert.Equal(t, "pwd-user", last.TargetUserID)
}

func TestExternalIdentityMapWriteConflict(t *testing.T) {
	h := newExternalIdentityHarness(t)
	ctx := context.Background()
	h.createUser(t, "u1", 100, false)
	h.createUser(t, "u2", 100, false)

	_, err := h.svc.BindForUser(ctx, "u1", "dingtalk", "dt-race", "union-race", "")
	require.NoError(t, err)

	// 模拟绕过前置检查的并发冲突写入错误映射
	errDup := h.repo.Create(ctx, &types.ExternalIdentity{
		UserID: "u2", Source: "dingtalk", ExternalUserID: "dt-race", ExternalUnionID: "union-race",
	})
	require.Error(t, errDup)
	mapped := h.svc.mapWriteConflict(ctx, errDup, "u2", "dingtalk", "dt-race", "union-race")
	require.ErrorIs(t, mapped, ErrIdentityAlreadyBound)

	errDupUser := h.repo.Create(ctx, &types.ExternalIdentity{
		UserID: "u1", Source: "dingtalk", ExternalUserID: "dt-other", ExternalUnionID: "union-other",
	})
	require.Error(t, errDupUser)
	mappedUser := h.svc.mapWriteConflict(ctx, errDupUser, "u1", "dingtalk", "dt-other", "union-other")
	require.ErrorIs(t, mappedUser, ErrUserAlreadyBound)
}
