package router

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务137/#10：测试 CORS_ALLOWED_ORIGINS 白名单解析与生产模式安全策略。
func TestBuildCORSConfigFromEnv(t *testing.T) {
	t.Run("explicit whitelist allows listed origins and enables credentials", func(t *testing.T) {
		cfg := buildCORSConfigFromEnv(" https://ai.fengfan.com/ , https://admin.fengfan.com , ", gin.ReleaseMode)
		assert.Equal(t, []string{"https://ai.fengfan.com", "https://admin.fengfan.com"}, cfg.AllowOrigins)
		assert.True(t, cfg.AllowCredentials)
		assert.Nil(t, cfg.AllowOriginFunc)
	})

	t.Run("release mode without whitelist does not expose wildcard with credentials", func(t *testing.T) {
		t.Setenv("GIN_MODE", "release")
		cfg := buildCORSConfigFromEnv("", gin.ReleaseMode)
		assert.Empty(t, cfg.AllowOrigins, "release mode must not expose AllowOrigins=['*']")
		assert.False(t, cfg.AllowCredentials, "release mode without whitelist must not enable credentials for arbitrary origins")
		require.NotNil(t, cfg.AllowOriginFunc)
		assert.False(t, cfg.AllowOriginFunc("https://evil.example.com"))
	})

	t.Run("release mode with wildcard falls back to safe origin func without credentials", func(t *testing.T) {
		t.Setenv("GIN_MODE", "release")
		cfg := buildCORSConfigFromEnv("*", gin.ReleaseMode)
		assert.Empty(t, cfg.AllowOrigins)
		assert.False(t, cfg.AllowCredentials)
		require.NotNil(t, cfg.AllowOriginFunc)
		assert.False(t, cfg.AllowOriginFunc("https://evil.example.com"))
	})

	t.Run("non-release development mode without whitelist uses explicit localhost allowlist", func(t *testing.T) {
		t.Setenv("GIN_MODE", "debug")
		cfg := buildCORSConfigFromEnv("", gin.DebugMode)
		assert.NotContains(t, cfg.AllowOrigins, "*", "dev fallback must not pair wildcard with credentials")
		assert.Contains(t, cfg.AllowOrigins, "http://localhost:5173")
		assert.Contains(t, cfg.AllowOrigins, "http://127.0.0.1:18080")
		assert.True(t, cfg.AllowCredentials)
	})
}
