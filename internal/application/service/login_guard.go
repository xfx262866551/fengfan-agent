package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// 登录失败保护（账号系统 P0）。
//
// 为什么必须有：
//   /auth/login 此前只有 bcrypt 的天然延迟（约 50–100ms/次），没有任何
//   限流或失败锁定。单机 10–20 req/s 一小时可试 3–7 万次口令；分布式
//   来源更是把这层延迟摊薄。对内部系统而言这是最容易被利用的缺口。
//
// 两条独立防线：
//   1. 按来源 IP 限流（在路由层用既有 ratelimit.Limiter，防止单 IP 洪水）
//   2. 按账号失败锁定（本文件，防止针对某个人的慢速爆破）
//
// 关键设计：**按登录标识而不是用户 ID 计数**。若只为"存在的账号"计数，
// 攻击者就能用"是否被锁"反推账号是否存在。这里对任何标识一视同仁，
// 不存在的邮箱同样会被计数并锁定——行为一致，无法用于枚举。

const (
	// loginLockThreshold 连续失败次数阈值。
	loginLockThreshold = 5
	// loginLockWindow 失败计数的滑动窗口（也是锁定持续时间的上限）。
	// 15 分钟足够挡住手工/脚本爆破，又不会让忘记密码的用户长时间卡住。
	loginLockWindow = 15 * time.Minute
)

// LoginGuard 记录登录失败并在超过阈值后锁定。
type LoginGuard interface {
	// Locked 报告该标识当前是否处于锁定状态。
	Locked(ctx context.Context, identifier string) bool
	// RecordFailure 记录一次失败；返回是否因本次失败触发锁定。
	RecordFailure(ctx context.Context, identifier string) bool
	// Reset 在登录成功后清空计数。
	Reset(ctx context.Context, identifier string)
}

// NewLoginGuard 构造防护器。rdb 为 nil 时退化为进程内计数
// （单实例部署可用；多实例部署时必须传 Redis，否则各实例各算一份）。
func NewLoginGuard(rdb *redis.Client) LoginGuard {
	if rdb == nil {
		return &localLoginGuard{entries: map[string]*loginEntry{}}
	}
	return &redisLoginGuard{rdb: rdb}
}

// loginGuardKey 对标识做归一化与哈希后作为存储键：
//   - trim + 转小写：避免攻击者用大小写变体把 5 次预算拆成多份。
//     当前 users.email 是精确匹配（区分大小写）时这不算绕过，但部署若改用
//     CITEXT 或大小写不敏感排序规则，不归一会直接让锁定失效。
//   - 哈希：Redis 键里不该出现用户邮箱这类个人信息（会进监控、慢日志、备份）。
func loginGuardKey(identifier string) string {
	normalized := strings.ToLower(strings.TrimSpace(identifier))
	sum := sha256.Sum256([]byte("weknora:login:" + normalized))
	return "login:fail:" + hex.EncodeToString(sum[:16])
}

// ---------------------------------------------------------------- Redis 实现

type redisLoginGuard struct{ rdb *redis.Client }

func (g *redisLoginGuard) Locked(ctx context.Context, identifier string) bool {
	n, err := g.rdb.Get(ctx, loginGuardKey(identifier)).Int()
	if err != nil {
		// Redis 故障时放行而不是拒绝：锁定的目的是防滥用，不是把所有人挡在
		// 门外。IP 限流仍在生效，且口令校验本身仍是 bcrypt。
		return false
	}
	return n >= loginLockThreshold
}

var loginFailIncrScript = redis.NewScript(`
local n = redis.call("INCR", KEYS[1])
if n == 1 or redis.call("PTTL", KEYS[1]) < 0 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return n
`)

func (g *redisLoginGuard) RecordFailure(ctx context.Context, identifier string) bool {
	key := loginGuardKey(identifier)
	n, err := loginFailIncrScript.Run(ctx, g.rdb, []string{key}, loginLockWindow.Milliseconds()).Int()
	if err != nil {
		return false
	}
	return n >= loginLockThreshold
}

func (g *redisLoginGuard) Reset(ctx context.Context, identifier string) {
	g.rdb.Del(ctx, loginGuardKey(identifier))
}

// ---------------------------------------------------------------- 本地实现

type loginEntry struct {
	count   int
	expires time.Time
}

type localLoginGuard struct {
	mu      sync.Mutex
	entries map[string]*loginEntry
}

func (g *localLoginGuard) Locked(ctx context.Context, identifier string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.live(identifier) >= loginLockThreshold
}

const maxLocalLoginGuardEntries = 100000

func (g *localLoginGuard) RecordFailure(ctx context.Context, identifier string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if len(g.entries) >= maxLocalLoginGuardEntries {
		for k, entry := range g.entries {
			if now.After(entry.expires) {
				delete(g.entries, k)
			}
		}
		// If still at capacity under spray attack, evict an arbitrary subset to bound RAM.
		if len(g.entries) >= maxLocalLoginGuardEntries {
			evicted := 0
			for k := range g.entries {
				delete(g.entries, k)
				evicted++
				if evicted >= maxLocalLoginGuardEntries/10 {
					break
				}
			}
		}
	}
	key := loginGuardKey(identifier)
	e, ok := g.entries[key]
	if !ok || now.After(e.expires) {
		e = &loginEntry{expires: now.Add(loginLockWindow)}
		g.entries[key] = e
	}
	e.count++
	return e.count >= loginLockThreshold
}

func (g *localLoginGuard) Reset(ctx context.Context, identifier string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.entries, loginGuardKey(identifier))
}

// live 返回未过期的计数（调用方已持锁）。
func (g *localLoginGuard) live(identifier string) int {
	key := loginGuardKey(identifier)
	e, ok := g.entries[key]
	if !ok {
		return 0
	}
	if time.Now().After(e.expires) {
		delete(g.entries, key)
		return 0
	}
	return e.count
}

// ErrLoginLocked 表示账号因连续失败被暂时锁定。
// 单独的错误类型让 handler 能给出"稍后再试"，同时不泄露账号是否存在
// （因为不存在的账号同样会被锁）。
var ErrLoginLocked = errLoginLocked{}

type errLoginLocked struct{}

func (errLoginLocked) Error() string {
	return "too many failed login attempts; try again in " +
		strconv.Itoa(int(loginLockWindow.Minutes())) + " minutes"
}
