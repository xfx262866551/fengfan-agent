package middleware

import (
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/ratelimit"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const (
	publicAuthRateLimitWindow     = 60 * time.Second
	publicAuthRateLimitMax        = 30
	loginRateLimitWindow          = 60 * time.Second
	loginRateLimitMax             = 60
	changePasswordRateLimitWindow = 60 * time.Second
	changePasswordRateLimitMax    = 10
	borrowRateLimitWindow         = 60 * time.Second
	borrowRateLimitMax            = 30
	exportRateLimitWindow         = 60 * time.Second
	exportRateLimitMax            = 30
	imApprovalRateLimitWindow     = 60 * time.Second
	imApprovalRateLimitMax        = 60
	healthProbeRateLimitWindow    = 60 * time.Second
	healthProbeRateLimitMax       = 12
	// 任务189/A100：IM 组织同步手动触发（每用户每分钟 3 次足够）。
	officeSyncRateLimitWindow = 60 * time.Second
	officeSyncRateLimitMax    = 3
	// S3-A7：OpenAI 兼容 Agent API 按 Key 滑动窗口限流（默认每 Key 每分钟 60 次）。
	openAIChatRateLimitWindow = 60 * time.Second
	openAIChatRateLimitMax    = 60
)

var (
	rateLimitRedisMu     sync.RWMutex
	rateLimitRedisClient *redis.Client
	registeredLimiters   []*ratelimit.Limiter
)

// SetDefaultRateLimitRedis attaches the live Redis client to all package-level
// sliding-window limiters so Redis + mutex local fallback work across instances.
func SetDefaultRateLimitRedis(rdb *redis.Client) {
	rateLimitRedisMu.Lock()
	rateLimitRedisClient = rdb
	snapshot := append([]*ratelimit.Limiter(nil), registeredLimiters...)
	rateLimitRedisMu.Unlock()
	for _, l := range snapshot {
		if l != nil {
			l.SetRedis(rdb)
		}
	}
}

func envIntOrDefault(name string, def int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return def
	}
	return v
}

func envWindowOrDefault(name string, def time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	sec, err := strconv.Atoi(raw)
	if err != nil || sec <= 0 {
		return def
	}
	return time.Duration(sec) * time.Second
}

func registerRateLimiter(prefix string, window time.Duration) *ratelimit.Limiter {
	rateLimitRedisMu.Lock()
	rdb := rateLimitRedisClient
	lim := ratelimit.New(rdb, prefix, window, "")
	registeredLimiters = append(registeredLimiters, lim)
	rateLimitRedisMu.Unlock()
	stopCh := make(chan struct{})
	go lim.StartCleanup(stopCh)
	return lim
}

// NewSlidingWindowRateLimit builds a sliding-window middleware backed by Redis
// with an in-memory sync.Mutex fallback. Exceeding max requests returns HTTP 429
// with a Retry-After header (in seconds).
func NewSlidingWindowRateLimit(
	limiter *ratelimit.Limiter,
	maxFn func() int,
	keyFn func(*gin.Context) string,
	denyMessage string,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := "_unknown_"
		if keyFn != nil {
			if k := strings.TrimSpace(keyFn(c)); k != "" {
				key = k
			}
		}
		maxReq := 0
		if maxFn != nil {
			maxReq = maxFn()
		}
		allowed, retryAfter := limiter.AllowWithRetry(c.Request.Context(), key, maxReq)
		if !allowed {
			secs := int(math.Ceil(retryAfter.Seconds()))
			if secs < 1 {
				secs = 1
			}
			c.Header("Retry-After", strconv.Itoa(secs))
			c.Error(&apperrors.AppError{
				Code:     apperrors.ErrTooManyRequests,
				Message:  denyMessage,
				HTTPCode: http.StatusTooManyRequests,
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

func clientIPKey(c *gin.Context) string {
	if c == nil {
		return "_unknown_"
	}
	if ip := strings.TrimSpace(c.ClientIP()); ip != "" {
		return ip
	}
	return "_unknown_"
}

func userOrIPKey(c *gin.Context) string {
	ip := clientIPKey(c)
	if c == nil || c.Request == nil {
		return ip
	}
	if uid, ok := types.UserIDFromContext(c.Request.Context()); ok && uid != "" {
		return uid + ":" + ip
	}
	return ip
}

var (
	publicAuthLimiterOnce sync.Once
	publicAuthLimiterInst *ratelimit.Limiter

	loginLimiterOnce sync.Once
	loginLimiterInst *ratelimit.Limiter

	changePasswordLimiterOnce sync.Once
	changePasswordLimiterInst *ratelimit.Limiter

	borrowLimiterOnce sync.Once
	borrowLimiterInst *ratelimit.Limiter

	exportLimiterOnce sync.Once
	exportLimiterInst *ratelimit.Limiter
	// 任务189/A100：IM 组织同步手动触发限流（按用户，防止连点/脚本刷）。
	officeSyncLimiterOnce sync.Once
	officeSyncLimiterInst *ratelimit.Limiter

	imApprovalLimiterOnce sync.Once
	imApprovalLimiterInst *ratelimit.Limiter

	healthProbeLimiterOnce sync.Once
	healthProbeLimiterInst *ratelimit.Limiter

	openAIChatLimiterOnce sync.Once
	openAIChatLimiterInst *ratelimit.Limiter
)

func getPublicAuthLimiter() *ratelimit.Limiter {
	publicAuthLimiterOnce.Do(func() {
		win := envWindowOrDefault("RATE_LIMIT_AUTH_PUBLIC_WINDOW_SEC", publicAuthRateLimitWindow)
		publicAuthLimiterInst = registerRateLimiter("weknora:rl:auth_public:", win)
	})
	return publicAuthLimiterInst
}

func getLoginLimiter() *ratelimit.Limiter {
	loginLimiterOnce.Do(func() {
		win := envWindowOrDefault("RATE_LIMIT_LOGIN_WINDOW_SEC", loginRateLimitWindow)
		loginLimiterInst = registerRateLimiter("weknora:rl:login:", win)
	})
	return loginLimiterInst
}

func getChangePasswordLimiter() *ratelimit.Limiter {
	changePasswordLimiterOnce.Do(func() {
		win := envWindowOrDefault("RATE_LIMIT_CHANGE_PASSWORD_WINDOW_SEC", changePasswordRateLimitWindow)
		changePasswordLimiterInst = registerRateLimiter("weknora:rl:change_password:", win)
	})
	return changePasswordLimiterInst
}

func getBorrowLimiter() *ratelimit.Limiter {
	borrowLimiterOnce.Do(func() {
		win := envWindowOrDefault("RATE_LIMIT_BORROW_WINDOW_SEC", borrowRateLimitWindow)
		borrowLimiterInst = registerRateLimiter("weknora:rl:borrow:", win)
	})
	return borrowLimiterInst
}

func getExportLimiter() *ratelimit.Limiter {
	exportLimiterOnce.Do(func() {
		win := envWindowOrDefault("RATE_LIMIT_EXPORT_WINDOW_SEC", exportRateLimitWindow)
		exportLimiterInst = registerRateLimiter("weknora:rl:export:", win)
	})
	return exportLimiterInst
}

func getOfficeSyncLimiter() *ratelimit.Limiter {
	officeSyncLimiterOnce.Do(func() {
		win := envWindowOrDefault("RATE_LIMIT_OFFICE_SYNC_WINDOW_SEC", officeSyncRateLimitWindow)
		officeSyncLimiterInst = registerRateLimiter("weknora:rl:office_sync:", win)
	})
	return officeSyncLimiterInst
}

// OfficeSyncTriggerRateLimit 限制 IM 组织同步的手动触发（任务189/A100）。
//
// 按**用户**限流而不是按 IP：公司管理员可能共用出口 IP，按 IP 会让
// 两个管理员互相挤占；而按用户能精确拦住"连点触发"这种真实误用。
func OfficeSyncTriggerRateLimit() gin.HandlerFunc {
	lim := getOfficeSyncLimiter()
	return NewSlidingWindowRateLimit(
		lim,
		func() int { return envIntOrDefault("RATE_LIMIT_OFFICE_SYNC_MAX", officeSyncRateLimitMax) },
		userOrIPKey,
		"too many sync triggers; please retry shortly",
	)
}

// PublicAuthRateLimit limits unauthenticated / account-recovery / invite-register
// endpoints per client IP and responds with 429 + Retry-After when exceeded.
func PublicAuthRateLimit() gin.HandlerFunc {
	lim := getPublicAuthLimiter()
	return NewSlidingWindowRateLimit(
		lim,
		func() int { return envIntOrDefault("RATE_LIMIT_AUTH_PUBLIC_MAX", publicAuthRateLimitMax) },
		clientIPKey,
		"too many requests; please retry shortly",
	)
}

// LoginRateLimit limits /auth/login per client IP with sliding-window enforcement
// and returns HTTP 429 + Retry-After when exceeded.
func LoginRateLimit() gin.HandlerFunc {
	lim := getLoginLimiter()
	return NewSlidingWindowRateLimit(
		lim,
		func() int { return envIntOrDefault("RATE_LIMIT_LOGIN_MAX", loginRateLimitMax) },
		clientIPKey,
		"too many login attempts; please retry shortly",
	)
}

// ChangePasswordRateLimit limits authenticated password changes using user+IP keys
// so authenticated users don't share quota with unauthenticated public auth endpoints.
func ChangePasswordRateLimit() gin.HandlerFunc {
	lim := getChangePasswordLimiter()
	return NewSlidingWindowRateLimit(
		lim,
		func() int { return envIntOrDefault("RATE_LIMIT_CHANGE_PASSWORD_MAX", changePasswordRateLimitMax) },
		userOrIPKey,
		"too many password change attempts; please retry shortly",
	)
}

// BorrowSubmitRateLimit limits cross-department KB borrow submission requests.
func BorrowSubmitRateLimit() gin.HandlerFunc {
	lim := getBorrowLimiter()
	return NewSlidingWindowRateLimit(
		lim,
		func() int { return envIntOrDefault("RATE_LIMIT_BORROW_MAX", borrowRateLimitMax) },
		userOrIPKey,
		"too many borrow requests; please retry shortly",
	)
}

// ExportDownloadRateLimit limits high-risk file download and audit-log export endpoints.
func ExportDownloadRateLimit() gin.HandlerFunc {
	lim := getExportLimiter()
	return NewSlidingWindowRateLimit(
		lim,
		func() int { return envIntOrDefault("RATE_LIMIT_EXPORT_MAX", exportRateLimitMax) },
		userOrIPKey,
		"too many export or download requests; please retry shortly",
	)
}

func getIMApprovalLimiter() *ratelimit.Limiter {
	imApprovalLimiterOnce.Do(func() {
		win := envWindowOrDefault("RATE_LIMIT_IM_APPROVAL_WINDOW_SEC", imApprovalRateLimitWindow)
		imApprovalLimiterInst = registerRateLimiter("weknora:rl:im_approval:", win)
	})
	return imApprovalLimiterInst
}

// IMApprovalCallbackRateLimit limits interactive IM approval callbacks per channel + client IP.
func IMApprovalCallbackRateLimit() gin.HandlerFunc {
	lim := getIMApprovalLimiter()
	return NewSlidingWindowRateLimit(
		lim,
		func() int { return envIntOrDefault("RATE_LIMIT_IM_APPROVAL_MAX", imApprovalRateLimitMax) },
		func(c *gin.Context) string {
			ch := ""
			if c != nil {
				ch = strings.ToLower(strings.TrimSpace(c.Param("channel")))
			}
			switch ch {
			case types.IMApprovalChannelDingTalk, types.IMApprovalChannelFeishu, types.IMApprovalChannelWeCom:
			default:
				ch = "_invalid_"
			}
			return ch + ":" + clientIPKey(c)
		},
		"too many im approval callbacks; please retry shortly",
	)
}

func getHealthProbeLimiter() *ratelimit.Limiter {
	healthProbeLimiterOnce.Do(func() {
		win := envWindowOrDefault("RATE_LIMIT_HEALTH_PROBE_WINDOW_SEC", healthProbeRateLimitWindow)
		healthProbeLimiterInst = registerRateLimiter("weknora:rl:health_probe:", win)
	})
	return healthProbeLimiterInst
}

// HealthProbeRateLimit limits manual platform health re-probes per user+IP.
func HealthProbeRateLimit() gin.HandlerFunc {
	lim := getHealthProbeLimiter()
	return NewSlidingWindowRateLimit(
		lim,
		func() int { return envIntOrDefault("RATE_LIMIT_HEALTH_PROBE_MAX", healthProbeRateLimitMax) },
		userOrIPKey,
		"too many health probe requests; please retry shortly",
	)
}

func getOpenAIChatLimiter() *ratelimit.Limiter {
	openAIChatLimiterOnce.Do(func() {
		win := envWindowOrDefault("OPENAI_API_RATE_LIMIT_WINDOW_SEC", openAIChatRateLimitWindow)
		openAIChatLimiterInst = registerRateLimiter("weknora:rl:openai_chat:", win)
	})
	return openAIChatLimiterInst
}

// OpenAIChatRateLimit enforces a Redis-backed (with local mutex fallback) sliding-window
// rate limit per API key ID (or user/IP fallback) for S3 OpenAI-compatible completions.
func OpenAIChatRateLimit() gin.HandlerFunc {
	lim := getOpenAIChatLimiter()
	return NewSlidingWindowRateLimit(
		lim,
		func() int { return envIntOrDefault("OPENAI_API_RATE_LIMIT_MAX", openAIChatRateLimitMax) },
		func(c *gin.Context) string {
			if c != nil {
				if scope, ok := types.TenantAPIKeyScopeFromContext(c.Request.Context()); ok && scope.KeyID > 0 {
					return "apikey:" + strconv.FormatUint(scope.KeyID, 10)
				}
			}
			return userOrIPKey(c)
		},
		"rate limit exceeded for agent API; please retry shortly",
	)
}
