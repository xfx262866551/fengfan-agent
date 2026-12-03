package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// TestAuthTokenCleanupAndDatasetNoPanic verifies #29 (expired/revoked >7d token deletion)
// and #24 (DatasetService returns error instead of panicking when parquet samples are absent).
func TestAuthTokenCleanupAndDatasetNoPanic(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.AuthToken{}))

	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	tokens := []*types.AuthToken{
		{ID: "old-revoked", UserID: "u1", Token: "t1", TokenType: "refresh", IsRevoked: true, ExpiresAt: now.Add(24 * time.Hour), UpdatedAt: now.Add(-10 * 24 * time.Hour)},
		{ID: "old-expired", UserID: "u1", Token: "t2", TokenType: "refresh", IsRevoked: false, ExpiresAt: now.Add(-9 * 24 * time.Hour), UpdatedAt: now.Add(-9 * 24 * time.Hour)},
		{ID: "recent-revoked", UserID: "u1", Token: "t3", TokenType: "refresh", IsRevoked: true, ExpiresAt: now.Add(24 * time.Hour), UpdatedAt: now.Add(-2 * 24 * time.Hour)},
		{ID: "active", UserID: "u1", Token: "t4", TokenType: "refresh", IsRevoked: false, ExpiresAt: now.Add(24 * time.Hour), UpdatedAt: now},
	}
	for _, tok := range tokens {
		require.NoError(t, db.Create(tok).Error)
		// Preserve exact UpdatedAt since GORM AutoUpdateTime overrides it on Create.
		require.NoError(t, db.Model(&types.AuthToken{}).Where("id = ?", tok.ID).UpdateColumn("updated_at", tok.UpdatedAt).Error)
	}

	cleaner := NewAuthTokenCleaner(db)
	cleaner.now = func() time.Time { return now }

	deleted, err := cleaner.CleanupExpiredAuthTokens(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(2), deleted, "must delete old-revoked and old-expired only")

	var remaining []types.AuthToken
	require.NoError(t, db.Order("id ASC").Find(&remaining).Error)
	require.Len(t, remaining, 2)
	assert.Equal(t, "active", remaining[0].ID)
	assert.Equal(t, "recent-revoked", remaining[1].ID)

	// #24: GetDatasetByID must return an error instead of panicking when sample parquet files are missing.
	dsSvc := NewDatasetService()
	assert.NotPanics(t, func() {
		_, dsErr := dsSvc.GetDatasetByID(context.Background(), "default")
		assert.Error(t, dsErr)
	})
}
