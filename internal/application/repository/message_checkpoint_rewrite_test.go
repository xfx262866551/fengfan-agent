package repository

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

// TestRewriteSandboxCheckpointsBulkUpdate verifies #16: single bulk UPDATE retargets only matching
// session+sandbox_id rows and preserves CommitSHA/CommittedAt/BackgroundActive and untouched rows.
func TestRewriteSandboxCheckpointsBulkUpdate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Message{}))

	repo := NewMessageRepository(db)
	ctx := context.Background()
	ts := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	rows := []*types.Message{
		{
			ID: "m-match-1", SessionID: "s-1", RequestID: "r1", Role: "assistant", Content: "a1",
			SandboxCheckpoint: &types.SandboxCheckpoint{
				SandboxID: "sb-old", CommitSHA: "sha-1", CommittedAt: ts, BackgroundActive: true,
			},
		},
		{
			ID: "m-match-2", SessionID: "s-1", RequestID: "r2", Role: "assistant", Content: "a2",
			SandboxCheckpoint: &types.SandboxCheckpoint{
				SandboxID: "sb-old", CommitSHA: "sha-2", CommittedAt: ts,
			},
		},
		{
			ID: "m-other-sb", SessionID: "s-1", RequestID: "r3", Role: "assistant", Content: "a3",
			SandboxCheckpoint: &types.SandboxCheckpoint{
				SandboxID: "sb-keep", CommitSHA: "sha-3", CommittedAt: ts,
			},
		},
		{
			ID: "m-nil-cp", SessionID: "s-1", RequestID: "r4", Role: "user", Content: "u1",
			SandboxCheckpoint: nil,
		},
		{
			ID: "m-other-sess", SessionID: "s-2", RequestID: "r5", Role: "assistant", Content: "a5",
			SandboxCheckpoint: &types.SandboxCheckpoint{
				SandboxID: "sb-old", CommitSHA: "sha-5", CommittedAt: ts,
			},
		},
	}
	for _, r := range rows {
		require.NoError(t, db.Create(r).Error)
	}

	require.NoError(t, repo.RewriteSandboxCheckpoints(ctx, "s-1", "sb-old", "sb-new"))

	load := func(id string) *types.Message {
		var m types.Message
		require.NoError(t, db.Where("id = ?", id).First(&m).Error)
		return &m
	}

	m1 := load(rows[0].ID)
	require.NotNil(t, m1.SandboxCheckpoint)
	assert.Equal(t, "sb-new", m1.SandboxCheckpoint.SandboxID)
	assert.Equal(t, "sha-1", m1.SandboxCheckpoint.CommitSHA)
	assert.True(t, m1.SandboxCheckpoint.BackgroundActive)

	m2 := load(rows[1].ID)
	require.NotNil(t, m2.SandboxCheckpoint)
	assert.Equal(t, "sb-new", m2.SandboxCheckpoint.SandboxID)
	assert.Equal(t, "sha-2", m2.SandboxCheckpoint.CommitSHA)

	m3 := load(rows[2].ID)
	require.NotNil(t, m3.SandboxCheckpoint)
	assert.Equal(t, "sb-keep", m3.SandboxCheckpoint.SandboxID)

	m4 := load(rows[3].ID)
	assert.Nil(t, m4.SandboxCheckpoint)

	m5 := load(rows[4].ID)
	require.NotNil(t, m5.SandboxCheckpoint)
	assert.Equal(t, "sb-old", m5.SandboxCheckpoint.SandboxID)
}
