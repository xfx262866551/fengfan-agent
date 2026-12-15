package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestR26BorrowManagersScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.TenantMember{}))
	for _, id := range []string{"owner", "admin", "removed", "inactive", "suspended", "other", "viewer"} {
		u := &types.User{ID: id, Username: id, Email: id + "@test.local"}
		require.NoError(t, db.Create(u).Error)
		m := &types.TenantMember{TenantID: 3, UserID: id, Role: types.TenantRoleAdmin,
			Status: types.TenantMemberStatusActive}
		switch id {
		case "owner":
			m.Role = types.TenantRoleOwner
		case "other":
			m.TenantID = 2
		case "viewer":
			m.Role = types.TenantRoleViewer
		case "inactive":
			require.NoError(t, db.Model(u).Update("is_active", false).Error)
		case "suspended":
			m.Status = types.TenantMemberStatusSuspended
		}
		require.NoError(t, db.Create(m).Error)
		if id == "removed" {
			require.NoError(t, db.Delete(m).Error)
		}
	}
	ids, err := NewKBBorrowRequestRepository(db).BorrowManagers(context.Background(), 3)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"owner", "admin"}, ids)
}

func TestR26ExpiryRetryAfterNotificationFailure(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.KBBorrowGrant{}))
	repo := NewKBAccessGrantRepository(db)
	ctx := context.Background()
	user := "user"
	past := time.Now().Add(-time.Hour)
	grant := &types.KBBorrowGrant{KBID: "kb", GranteeUserID: &user, ExpiresAt: &past, GrantedBy: "mgr",
		GrantKind: types.KBGrantKindBorrow}
	require.NoError(t, repo.Create(ctx, grant))
	deliver := func(g *types.KBBorrowGrant) ([]types.Notification, error) {
		return []types.Notification{{TenantID: 2, UserID: user, Kind: "kb_grant", SourceID: g.ID}}, nil
	}
	changed, err := repo.ExpireDue(ctx, deliver)
	require.Error(t, err)
	require.Empty(t, changed)
	require.NoError(t, db.AutoMigrate(&types.Notification{}))
	changed, err = repo.ExpireDue(ctx, deliver)
	require.NoError(t, err)
	require.Len(t, changed, 1)
	var n int64
	require.NoError(t, db.Model(&types.Notification{}).Where("source_id = ?", grant.ID).Count(&n).Error)
	require.EqualValues(t, 1, n)
}
