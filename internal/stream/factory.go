package stream

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 流管理器类型
const (
	TypeMemory = "memory"
	TypeRedis  = "redis"
)

// NewStreamManager 创建流管理器。
//
// 任务229 (PROD-P1-15)：当未显式指定 STREAM_MANAGER_TYPE 且已配置 REDIS_ADDR 时，
// 默认自动选择 Redis 流管理器（从而同步驱动 RedisNoticeInbox 实现多副本一致）；
// 仅在显式设置 STREAM_MANAGER_TYPE=memory 或未配置 REDIS_ADDR（Lite 模式）时使用内存实现。
func NewStreamManager() (interfaces.StreamManager, error) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("STREAM_MANAGER_TYPE")))
	redisAddr := strings.TrimSpace(os.Getenv("REDIS_ADDR"))
	if mode == "" && redisAddr != "" {
		mode = TypeRedis
	}
	switch mode {
	case TypeRedis:
		db, err := strconv.Atoi(os.Getenv("REDIS_DB"))
		if err != nil {
			db = 0
		}
		// Default 1h. Live-run keys are refreshed while the turn is still
		// streaming (AppendEvent / GetEvents / steer writes), so a run that
		// lasts longer than this TTL does not look idle to /steer.
		ttl := time.Hour
		return NewRedisStreamManager(
			redisAddr,
			os.Getenv("REDIS_USERNAME"),
			os.Getenv("REDIS_PASSWORD"),
			db,
			os.Getenv("REDIS_PREFIX"),
			ttl,
		)
	default:
		return NewMemoryStreamManager(), nil
	}
}
