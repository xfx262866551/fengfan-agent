package stream

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/common"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/redis/go-redis/v9"
)

// 流管理器类型
const (
	TypeMemory = "memory"
	TypeRedis  = "redis"
)

// NewStreamManager 创建流管理器（独立模式；生产容器请优先使用 NewStreamManagerWithRedis 复用连接池）。
func NewStreamManager() (interfaces.StreamManager, error) {
	return NewStreamManagerWithRedis(nil)
}

// NewStreamManagerWithRedis 创建流管理器，在 Redis 模式下优先复用共享 *redis.Client 连接池（Arch #7a），
// 避免每 Pod 额外创建独立连接池；若 shared 为 nil 且环境变量配置了 REDIS_ADDR / REDIS_SENTINEL_ADDRS
// 则通过 common.NewRedisClientFromEnv 创建并持有独立连接。
func NewStreamManagerWithRedis(shared *redis.Client) (interfaces.StreamManager, error) {
	explicitMode := strings.ToLower(strings.TrimSpace(os.Getenv("STREAM_MANAGER_TYPE")))
	mode := explicitMode
	redisCfg := common.ParseRedisClientConfigFromEnv()
	if mode == "" && (shared != nil || redisCfg.Enabled()) {
		mode = TypeRedis
	}
	switch mode {
	case TypeRedis:
		// Default 1h. Live-run keys are refreshed while the turn is still
		// streaming (AppendEvent / GetEvents / steer writes), so a run that
		// lasts longer than this TTL does not look idle to /steer.
		ttl := time.Hour
		prefix := os.Getenv("REDIS_PREFIX")
		if shared != nil {
			return NewRedisStreamManagerWithClient(shared, prefix, ttl)
		}
		client, err := common.NewRedisClientFromEnv(context.Background())
		if err != nil {
			return nil, err
		}
		if client == nil {
			if explicitMode == TypeRedis {
				return nil, errors.New("STREAM_MANAGER_TYPE=redis requires REDIS_ADDR or REDIS_SENTINEL_ADDRS")
			}
			return NewMemoryStreamManager(), nil
		}
		mgr, err := NewRedisStreamManagerWithClient(client, prefix, ttl)
		if err != nil {
			_ = client.Close()
			return nil, err
		}
		mgr.ownsClient = true
		return mgr, nil
	default:
		return NewMemoryStreamManager(), nil
	}
}
