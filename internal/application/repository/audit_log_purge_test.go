package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestAuditLogRepositoryDeleteOlderThanForTenants(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.AuditLog{}))

	repo := NewAuditLogRepository(db)
	ctx := context.Background()
	oldTime := time.Now().UTC().Add(-100 * 24 * time.Hour)

	for _, entry := range []*types.AuditLog{
		{TenantID: 0, ActorUserID: "sys", Action: types.AuditActionSystemSettingChanged, CreatedAt: oldTime},
		{TenantID: 1, ActorUserID: "u1", Action: types.AuditActionMemberAdded, CreatedAt: oldTime},
		{TenantID: 2, ActorUserID: "u2", Action: types.AuditActionMemberAdded, CreatedAt: oldTime},
		{TenantID: 1, ActorUserID: "u1", Action: types.AuditActionMemberRemoved, CreatedAt: time.Now().UTC()},
	} {
		require.NoError(t, repo.Create(ctx, entry))
	}

	cutoff := time.Now().UTC().Add(-30 * 24 * time.Hour)
	deleted, err := repo.DeleteOlderThanForTenants(ctx, []uint64{0, 1}, cutoff)
	require.NoError(t, err)
	require.Equal(t, int64(1), deleted)

	var remaining []types.AuditLog
	require.NoError(t, db.Order("id ASC").Find(&remaining).Error)
	require.Len(t, remaining, 3)
	require.Equal(t, uint64(0), remaining[0].TenantID)
	require.Equal(t, uint64(2), remaining[1].TenantID)
	require.Equal(t, uint64(1), remaining[2].TenantID)
}
