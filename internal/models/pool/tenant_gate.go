package pool

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// 工单 #10：模型池租户级公平调度（轻量 token bucket 准入控制）。
//
// 单个租户突发洪峰不会耗尽共享模型池配额，其他租户保持各自独立令牌桶；
// 可通过 WEKNORA_TENANT_RPS（默认 10）与 WEKNORA_TENANT_BURST（默认 20）调节，
// 设为 <= 0 时关闭限流。

const (
	defaultTenantRPS   = 10.0
	defaultTenantBurst = 20
	tenantRPSEnvKey    = "WEKNORA_TENANT_RPS"
	tenantBurstEnvKey  = "WEKNORA_TENANT_BURST"
)

// ErrTenantRateLimited 在单租户超过公平调度令牌桶突发上限时返回。
var ErrTenantRateLimited = errors.New("model pool: tenant request rate limit exceeded")

type tenantBucket struct {
	tokens   float64
	lastFill time.Time
}

// TenantGate 维护 per-tenant 令牌桶，O(1) 判定准入。
type TenantGate struct {
	mu      sync.Mutex
	buckets map[uint64]*tenantBucket
	rps     float64
	burst   int
	now     func() time.Time
}

// NewTenantGate 构造租户公平调度门控。rps <= 0 或 burst <= 0 表示不限流。
func NewTenantGate(rps float64, burst int) *TenantGate {
	return &TenantGate{
		buckets: make(map[uint64]*tenantBucket),
		rps:     rps,
		burst:   burst,
		now:     time.Now,
	}
}

// NewTenantGateFromEnv 读取环境变量构造进程级租户公平调度门控。
func NewTenantGateFromEnv() *TenantGate {
	rps := defaultTenantRPS
	if raw := strings.TrimSpace(os.Getenv(tenantRPSEnvKey)); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			rps = v
		}
	}
	burst := defaultTenantBurst
	if raw := strings.TrimSpace(os.Getenv(tenantBurstEnvKey)); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			burst = v
		}
	}
	return NewTenantGate(rps, burst)
}

// Allow 判断 tenantID 是否允许发起一次模型池请求。
func (g *TenantGate) Allow(tenantID uint64) bool {
	if g == nil || tenantID == 0 || g.rps <= 0 || g.burst <= 0 {
		return true
	}
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()

	b, ok := g.buckets[tenantID]
	if !ok {
		// 简单内存兜底：防止恶意海量伪造 tenantID 无限膨胀。
		if len(g.buckets) >= 4096 {
			cutoff := now.Add(-10 * time.Minute)
			for tid, entry := range g.buckets {
				if entry.lastFill.Before(cutoff) {
					delete(g.buckets, tid)
				}
			}
		}
		b = &tenantBucket{tokens: float64(g.burst), lastFill: now}
		g.buckets[tenantID] = b
	}
	if elapsed := now.Sub(b.lastFill).Seconds(); elapsed > 0 {
		b.tokens += elapsed * g.rps
		if b.tokens > float64(g.burst) {
			b.tokens = float64(g.burst)
		}
		b.lastFill = now
	}
	if b.tokens >= 1 {
		b.tokens -= 1
		return true
	}
	return false
}

// resolvePoolTenantID 提取调用归属租户（优先 Caller.TenantID，共享智能体调用归因真实发起租户）。
func resolvePoolTenantID(ctx context.Context) uint64 {
	if ctx == nil {
		return 0
	}
	if tid := types.CallerFromContext(ctx).TenantID; tid != 0 {
		return tid
	}
	tid, _ := types.TenantIDFromContext(ctx)
	return tid
}
