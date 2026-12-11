// Package common holds shared, dependency-light helpers used across services.
package common

import (
	"context"
	"crypto/tls"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/redis/go-redis/v9"
)

// RedisClientConfig holds parsed Redis standalone or Sentinel HA settings.
type RedisClientConfig struct {
	Addr             string
	SentinelAddrs    []string
	MasterName       string
	Username         string
	Password         string
	SentinelUsername string
	SentinelPassword string
	DB               int
	PoolSize         int
	MinIdleConns     int
	TLSConfig        *tls.Config
}

// Enabled reports whether either Sentinel HA or standalone Redis is configured.
func (c RedisClientConfig) Enabled() bool {
	return len(c.SentinelAddrs) > 0 || strings.TrimSpace(c.Addr) != ""
}

// IsSentinel reports whether Redis Sentinel failover mode is configured.
func (c RedisClientConfig) IsSentinel() bool {
	return len(c.SentinelAddrs) > 0
}

// ParseRedisClientConfigFromEnv parses Redis standalone or Sentinel HA configuration
// from environment variables.
//
// Sentinel mode activates when REDIS_SENTINEL_ADDRS (comma-separated host:port list)
// is non-empty, using REDIS_MASTER_NAME (default "mymaster") and optional
// REDIS_SENTINEL_USERNAME / REDIS_SENTINEL_PASSWORD. Otherwise standalone REDIS_ADDR
// is used. Both modes share REDIS_USERNAME, REDIS_PASSWORD, REDIS_DB, REDIS_POOL_SIZE,
// REDIS_MIN_IDLE_CONNS, and RedisTLSConfig().
func ParseRedisClientConfigFromEnv() RedisClientConfig {
	cfg := RedisClientConfig{
		Addr:             strings.TrimSpace(os.Getenv("REDIS_ADDR")),
		MasterName:       strings.TrimSpace(os.Getenv("REDIS_MASTER_NAME")),
		Username:         os.Getenv("REDIS_USERNAME"),
		Password:         os.Getenv("REDIS_PASSWORD"),
		SentinelUsername: os.Getenv("REDIS_SENTINEL_USERNAME"),
		SentinelPassword: os.Getenv("REDIS_SENTINEL_PASSWORD"),
		TLSConfig:        RedisTLSConfig(),
	}
	if rawSentinels := strings.TrimSpace(os.Getenv("REDIS_SENTINEL_ADDRS")); rawSentinels != "" {
		for _, part := range strings.Split(rawSentinels, ",") {
			if addr := strings.TrimSpace(part); addr != "" {
				cfg.SentinelAddrs = append(cfg.SentinelAddrs, addr)
			}
		}
		if len(cfg.SentinelAddrs) > 0 && cfg.MasterName == "" {
			cfg.MasterName = "mymaster"
		}
	}
	if db, err := strconv.Atoi(strings.TrimSpace(os.Getenv("REDIS_DB"))); err == nil && db >= 0 {
		cfg.DB = db
	}
	if ps, err := strconv.Atoi(strings.TrimSpace(os.Getenv("REDIS_POOL_SIZE"))); err == nil && ps > 0 {
		cfg.PoolSize = ps
	}
	if mi, err := strconv.Atoi(strings.TrimSpace(os.Getenv("REDIS_MIN_IDLE_CONNS"))); err == nil && mi > 0 {
		cfg.MinIdleConns = mi
	}
	return cfg
}

// NewRedisClient constructs a *redis.Client for either standalone or Sentinel HA
// mode without performing network I/O. Returns nil when !cfg.Enabled().
func NewRedisClient(cfg RedisClientConfig) *redis.Client {
	if !cfg.Enabled() {
		return nil
	}
	if cfg.IsSentinel() {
		masterName := strings.TrimSpace(cfg.MasterName)
		if masterName == "" {
			masterName = "mymaster"
		}
		return redis.NewFailoverClient(&redis.FailoverOptions{
			MasterName:       masterName,
			SentinelAddrs:    cfg.SentinelAddrs,
			SentinelUsername: cfg.SentinelUsername,
			SentinelPassword: cfg.SentinelPassword,
			Username:         cfg.Username,
			Password:         cfg.Password,
			DB:               cfg.DB,
			PoolSize:         cfg.PoolSize,
			MinIdleConns:     cfg.MinIdleConns,
			TLSConfig:        cfg.TLSConfig,
		})
	}
	return redis.NewClient(&redis.Options{
		Addr:         cfg.Addr,
		Username:     cfg.Username,
		Password:     cfg.Password,
		DB:           cfg.DB,
		PoolSize:     cfg.PoolSize,
		MinIdleConns: cfg.MinIdleConns,
		TLSConfig:    cfg.TLSConfig,
	})
}

// NewRedisClientFromEnv constructs and pings the shared process-wide *redis.Client
// (supporting both standalone REDIS_ADDR and Sentinel REDIS_SENTINEL_ADDRS).
// Returns (nil, nil) when Redis is not configured (Lite mode).
func NewRedisClientFromEnv(ctx context.Context) (*redis.Client, error) {
	cfg := ParseRedisClientConfigFromEnv()
	if !cfg.Enabled() {
		return nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	client := NewRedisClient(cfg)
	if _, err := client.Ping(ctx).Result(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("connect redis failed: %w", err)
	}
	return client, nil
}
