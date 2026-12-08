package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestP1MultiReplicaRedisStateTruth(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	t.Run("TeamPresenceAggregator hydrates status, lastSeen, and focus mode on cold-started peer pod", func(t *testing.T) {
		now := time.Now().UTC()
		podA := NewTeamPresenceAggregatorForContainer()
		podA.now = func() time.Time { return now }
		podA.SetRedisClient(rdb)

		podA.Report(context.Background(), types.OfficePresenceReport{
			TenantID: 11,
			UserID:   "u-alice",
			Kind:     types.PresenceEventDraftStart,
			Topic:    "季度总结方案",
			At:       now,
		})
		podA.SetFocusMode(11, "u-alice", true)

		// Cold-started Pod B boots AFTER Pod A wrote (receives zero historical Pub/Sub frames).
		podB := NewTeamPresenceAggregatorForContainer()
		podB.now = func() time.Time { return now.Add(10 * time.Second) }
		podB.SetRedisClient(rdb)

		snap := podB.SnapshotFor(11, "u-alice", now.Add(10*time.Second))
		require.NotNil(t, snap)
		assert.Equal(t, types.OfficeStatusDrafting, snap.Status)
		assert.Equal(t, types.OfficeOnlineWorking, snap.OnlineState)
		assert.True(t, snap.FocusMode)
		assert.True(t, podB.IsUserOnline(11, "u-alice", now.Add(10*time.Second)))
		assert.True(t, podB.IsUserFocusing("u-alice"))
	})

	t.Run("OfficeKnockService ListInbox and AckKnock succeed on cold-started peer pod via Redis truth", func(t *testing.T) {
		now := time.Now().UTC()
		podA := NewOfficeKnockService(nil, nil, nil, nil, nil, nil, nil, nil)
		podA.redis = rdb
		podA.nowFn = func() time.Time { return now }

		item := types.OfficeKnockItem{
			ID:              "knock-cold-1",
			CompanyTenantID: 1,
			SenderUserID:    "u-sender",
			SenderName:      "张三",
			TargetUserID:    "u-target",
			Topic:           "核对合同条款",
			Status:          types.OfficeKnockStatusPending,
			CreatedAt:       now.Format(time.RFC3339),
			ExpiresAt:       now.Add(2 * time.Hour).Format(time.RFC3339),
		}
		podA.persistKnockToRedis(item, now)

		// Cold-started Pod B has completely empty in-memory maps.
		podB := NewOfficeKnockService(nil, nil, nil, nil, nil, nil, nil, nil)
		podB.redis = rdb
		podB.nowFn = func() time.Time { return now.Add(time.Minute) }

		inbox, ok := podB.listInboxFromRedis("u-target", 1, now.Add(time.Minute))
		require.True(t, ok)
		require.Len(t, inbox, 1)
		assert.Equal(t, "knock-cold-1", inbox[0].ID)

		fetched, found := podB.getKnockFromRedis("knock-cold-1", now.Add(time.Minute))
		require.True(t, found)
		fetched.Status = types.OfficeKnockStatusAccepted
		podB.persistKnockToRedis(*fetched, now.Add(time.Minute))

		// Pending inbox on Pod A is now empty after Pod B accepted the knock.
		inboxAfter, ok := podA.listInboxFromRedis("u-target", 1, now.Add(2*time.Minute))
		require.True(t, ok)
		assert.Empty(t, inboxAfter)
	})

	t.Run("LastImageCache shares generated image across peer pods and deletes cleanly from Redis", func(t *testing.T) {
		cacheA := tools.NewLastImageCache()
		cacheA.SetRedisClient(rdb)
		cacheB := tools.NewLastImageCache()
		cacheB.SetRedisClient(rdb)

		cacheA.Put("sess-p1", "data:image/png;base64,QUFB", "1024x1024")
		assert.True(t, cacheB.Has("sess-p1"), "cold peer pod B must read cached last image from Redis")

		cacheA.Delete("sess-p1")
		cacheC := tools.NewLastImageCache()
		cacheC.SetRedisClient(rdb)
		assert.False(t, cacheC.Has("sess-p1"), "deleted session image must be removed from Redis")
	})
}
