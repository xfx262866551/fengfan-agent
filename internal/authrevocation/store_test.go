package authrevocation

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStoreWatermarkLifecycleAndConcurrency(t *testing.T) {
	store := NewStore(nil)
	ctx := context.Background()
	revokedAt := time.Unix(1700000100, 0).UTC()

	require.False(t, store.IsRevoked(ctx, "user-1", 1700000100))
	require.NoError(t, store.MarkRevoked(ctx, "user-1", revokedAt))

	// 同秒与更早签发的令牌均立即判定吊销
	require.True(t, store.IsRevoked(ctx, "user-1", 1700000099))
	require.True(t, store.IsRevoked(ctx, "user-1", 1700000100))
	require.True(t, store.IsRevoked(ctx, "user-1", 0))
	// 吊销水位之后签发的令牌放行
	require.False(t, store.IsRevoked(ctx, "user-1", 1700000101))

	// 并发读写与覆盖写入不能出现数据竞态
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			uid := fmt.Sprintf("u-%d", idx%8)
			_ = store.MarkRevoked(ctx, uid, time.Unix(1700000200+int64(idx), 0).UTC())
			_ = store.IsRevoked(ctx, uid, 1700000150)
			store.MarkLocal(uid, time.Unix(1700000100, 0).UTC())
		}(i)
	}
	wg.Wait()
}
