package router

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/observability"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// NewHealthOnlyRouter creates a minimal HTTP router for non-API process roles
// (WEKNORA_ROLE=worker / WEKNORA_ROLE=scheduler). It exposes only /health,
// /health/ready, and /metrics so Kubernetes probes and Prometheus scrapers work
// without opening any user-facing API or SPA endpoints on background pods.
func NewHealthOnlyRouter(db *gorm.DB, rdb *redis.Client, role string) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "role": role})
	})

	r.GET("/health/ready", func(c *gin.Context) {
		pingCtx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		checks := gin.H{"role": role}
		healthy := true
		if db != nil {
			sqlDB, err := db.DB()
			if err != nil || sqlDB.PingContext(pingCtx) != nil {
				checks["db"] = "error"
				healthy = false
			} else {
				checks["db"] = "ok"
			}
		}
		if rdb != nil {
			if err := rdb.Ping(pingCtx).Err(); err != nil {
				checks["redis"] = "error"
				healthy = false
			} else {
				checks["redis"] = "ok"
			}
		}
		if !healthy {
			c.JSON(503, gin.H{"status": "unavailable", "checks": checks})
			return
		}
		c.JSON(200, gin.H{"status": "ok", "checks": checks})
	})

	r.GET("/metrics", observability.DefaultCollector.Handler())
	return r
}
