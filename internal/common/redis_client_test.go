package common

import (
	"context"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRedisClientConfigFromEnv_StandaloneAndSentinel(t *testing.T) {
	// 1) Lite mode (neither REDIS_ADDR nor REDIS_SENTINEL_ADDRS)
	t.Setenv("REDIS_ADDR", "")
	t.Setenv("REDIS_SENTINEL_ADDRS", "")
	t.Setenv("REDIS_MASTER_NAME", "")
	t.Setenv("REDIS_DB", "")
	t.Setenv("REDIS_POOL_SIZE", "")
	cfg := ParseRedisClientConfigFromEnv()
	assert.False(t, cfg.Enabled())
	assert.Nil(t, NewRedisClient(cfg))

	// 2) Sentinel HA mode with default master name & pool tuning
	t.Setenv("REDIS_SENTINEL_ADDRS", " 10.0.0.1:26379 , 10.0.0.2:26379 , ")
	t.Setenv("REDIS_MASTER_NAME", "")
	t.Setenv("REDIS_SENTINEL_PASSWORD", "sent-pass")
	t.Setenv("REDIS_DB", "2")
	t.Setenv("REDIS_POOL_SIZE", "64")
	t.Setenv("REDIS_MIN_IDLE_CONNS", "8")
	sCfg := ParseRedisClientConfigFromEnv()
	assert.True(t, sCfg.Enabled())
	assert.True(t, sCfg.IsSentinel())
	assert.Equal(t, []string{"10.0.0.1:26379", "10.0.0.2:26379"}, sCfg.SentinelAddrs)
	assert.Equal(t, "mymaster", sCfg.MasterName)
	assert.Equal(t, "sent-pass", sCfg.SentinelPassword)
	assert.Equal(t, 2, sCfg.DB)
	assert.Equal(t, 64, sCfg.PoolSize)
	assert.Equal(t, 8, sCfg.MinIdleConns)
	sc := NewRedisClient(sCfg)
	require.NotNil(t, sc)
	_ = sc.Close()

	// 3) Standalone mode live ping against miniredis
	mr := miniredis.RunT(t)
	t.Setenv("REDIS_SENTINEL_ADDRS", "")
	t.Setenv("REDIS_ADDR", mr.Addr())
	t.Setenv("REDIS_DB", "0")
	c, err := NewRedisClientFromEnv(context.Background())
	require.NoError(t, err)
	require.NotNil(t, c)
	assert.NoError(t, c.Close())
}
