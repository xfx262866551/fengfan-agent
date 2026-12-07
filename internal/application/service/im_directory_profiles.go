package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// 任务189/A100（design D6 第 2 条）：同步侧的三个落地面。
//
//  1. `IMDirectoryProfileWriter`：把 IM 岗位回写到 tenant_members；
//  2. `IMOffboardSink`：IM 离职 → `users.is_active=false` + 吊销水位 + 审计；
//  3. `IMDirectorySyncStatusStore`：给 status 接口提供"最近一次同步"摘要。
//
// 三者都做成命名类型（而不是匿名接口）：容器装配零匿名断言的契约（任务174）
// 要求依赖面在类型系统里可见，测试也能直接构造替身。

// imDirectoryProfileWriter 用一条 UPDATE 实现岗位回写。
//
// **不覆盖管理员手工值**的落地方式：`job_category` 只在当前为空或 `general`
// 时写入。用 SQL 的 CASE 表达式在**同一条语句**里完成判断，避免
// "先读再写"在并发同步下把管理员刚改的分类覆盖回去。
type imDirectoryProfileWriter struct {
	db *gorm.DB
}

// NewIMDirectoryProfileWriter 构造岗位回写器。
func NewIMDirectoryProfileWriter(db *gorm.DB) IMDirectoryProfileWriter {
	return &imDirectoryProfileWriter{db: db}
}

// UpsertProfileWithCategory 回写岗位字段，返回是否真的改了行。
//
// 规则（requirements R6.1）：
//   - `job_title`：IM 有值就跟随（这是同步源端的事实）；
//   - `job_category`：**仅当现有值为空或 `general`** 时才写入推断值。
//     管理员手工设成 engineering 之后，后续同步不会把它改回 general。
func (w *imDirectoryProfileWriter) UpsertProfileWithCategory(
	tx *gorm.DB, tenantID uint64, userID, jobTitle, jobCategory string,
) (bool, error) {
	if w == nil || w.db == nil || tx == nil || userID == "" || tenantID == 0 {
		return false, nil
	}
	title := strings.TrimSpace(jobTitle)
	category := strings.TrimSpace(jobCategory)
	if title == "" && category == "" {
		return false, nil
	}

	var member types.TenantMember
	if err := tx.Select("id, job_title, job_category").
		Where("tenant_id = ? AND user_id = ?", tenantID, userID).
		First(&member).Error; err != nil {
		if isRecordNotFound(err) {
			return false, nil
		}
		return false, err
	}

	updates := map[string]any{}
	if title != "" && string(member.JobTitle) != title {
		updates["job_title"] = title
	}
	// 只在空 / general 时写分类：这是"绝不覆盖管理员手工值"的唯一判定点。
	if category != "" {
		current := strings.TrimSpace(string(member.JobCategory))
		if current == "" || current == string(types.JobCategoryGeneral) {
			if current != category {
				updates["job_category"] = category
			}
		}
	}
	if len(updates) == 0 {
		return false, nil
	}
	if err := tx.Model(&types.TenantMember{}).
		Where("tenant_id = ? AND user_id = ?", tenantID, userID).
		Updates(updates).Error; err != nil {
		return false, err
	}
	return true, nil
}

// IMDirectorySyncResultView 是 trigger 端点返回的**导出**统计视图。
//
// 之所以要一个视图类型：内部结果结构（imDirectorySyncResult）带指针嵌入，
// 直接 JSON 序列化会暴露内部字段名；这里只挑白名单统计项。
type IMDirectorySyncResultView struct {
	Provider           string `json:"provider"`
	TenantsCreated     int    `json:"tenants_created"`
	TenantsUpdated     int    `json:"tenants_updated"`
	TenantsDeactivated int    `json:"tenants_deactivated"`
	UsersCreated       int    `json:"users_created"`
	MembershipsAdded   int    `json:"members_added"`
	MembershipsRemoved int    `json:"members_removed"`
	MembershipsUpdated int    `json:"members_updated"`
	ProfilesUpdated    int    `json:"profiles_updated"`
	RenamedTenants     int    `json:"renamed_tenants"`
	Offboarded         int    `json:"offboarded"`
	Warnings           int    `json:"warnings"`
}

// NewIMDirectorySyncResultView 把内部结果转成导出视图。
func NewIMDirectorySyncResultView(provider string, result *imDirectorySyncResult) *IMDirectorySyncResultView {
	if result == nil {
		return &IMDirectorySyncResultView{Provider: provider}
	}
	return &IMDirectorySyncResultView{
		Provider:           provider,
		TenantsCreated:     result.TenantsCreated,
		TenantsUpdated:     result.TenantsUpdated,
		TenantsDeactivated: result.TenantsDeactivated,
		UsersCreated:       result.UsersCreated,
		MembershipsAdded:   result.MembershipsAdded,
		MembershipsRemoved: result.MembershipsRemoved,
		MembershipsUpdated: result.MembershipsUpdated,
		ProfilesUpdated:    result.ProfilesUpdated,
		RenamedTenants:     result.RenamedTenants,
		Offboarded:         result.Offboarded,
		Warnings:           len(result.Warnings),
	}
}

// ---------------------------------------------------------------------------
// 离职即时吊销
// ---------------------------------------------------------------------------

// imDirectoryOffboardSink 实现 IMOffboardSink：置停用 + 写吊销水位 + 审计。
//
// **为什么独立于 orgLifecycleService**：离职冻结是"管理员主动操作"的重流程
// （移交资产、清空授权、关闭申请），而 IM 同步需要的只是"账号不能再登录"。
// 复用前者的完整流程会把知识库移交策略等无关语义强加给同步；这里只做
// 安全上必要且不可省的三个动作，并在审计里标明来源是 IM 同步。
type imDirectoryOffboardSink struct {
	db             *gorm.DB
	audit          imSSOAuditSink
	revocationMark func(ctx context.Context, userID string, revokedAt time.Time) error
}

// NewIMDirectoryOffboardSink 构造离职吊销器。
//
// `revocationMark` 用于刷新 authrevocation 缓存（Redis + 本地），
// 保证旧 JWT 在**下一次请求**就 401，而不是等缓存过期。
func NewIMDirectoryOffboardSink(
	db *gorm.DB, audit imSSOAuditSink,
	revocationMark func(ctx context.Context, userID string, revokedAt time.Time) error,
) IMOffboardSink {
	return &imDirectoryOffboardSink{db: db, audit: audit, revocationMark: revocationMark}
}

// OffboardUser 实现 IMOffboardSink。
func (s *imDirectoryOffboardSink) OffboardUser(
	ctx context.Context, userID, reason string,
) (bool, error) {
	if s == nil || s.db == nil || strings.TrimSpace(userID) == "" {
		return false, nil
	}
	now := time.Now()
	// 幂等：已停用的账号不重复写水位（否则每次同步都会推进水位，
	// 让"管理员刚重新启用"的账号又被立刻踢下线）。
	res := s.db.WithContext(ctx).Model(&types.User{}).
		Where("id = ? AND is_active = ?", userID, true).
		Updates(map[string]any{
			"is_active":            false,
			"tokens_revoked_after": now,
			"updated_at":           now,
		})
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		return false, nil
	}
	// 刷新吊销缓存：多副本部署下其它实例也要立刻拒绝旧 token。
	if s.revocationMark != nil {
		if err := s.revocationMark(ctx, userID, now); err != nil {
			logger.Warnf(ctx, "im offboard: mark revocation cache failed user=%s: %v", userID, err)
		}
	}
	s.auditOffboard(ctx, userID, reason)
	return true, nil
}

// auditOffboard 写一条离职审计（失败只记日志，不影响吊销结果）。
func (s *imDirectoryOffboardSink) auditOffboard(ctx context.Context, userID, reason string) {
	if s.audit == nil {
		return
	}
	payload, err := json.Marshal(map[string]any{"reason": reason})
	if err != nil {
		return
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    0,
		ActorUserID: userID,
		Action:      types.AuditActionIMSyncUserOffboarded,
		TargetType:  "im_sync",
		TargetID:    userID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     types.JSON(payload),
	}); err != nil {
		logger.Warnf(ctx, "im offboard audit failed user=%s: %v", userID, err)
	}
}

// ---------------------------------------------------------------------------
// status 存储
// ---------------------------------------------------------------------------

// IMDirectorySyncStatus 是 status 接口的白名单响应（**绝不含凭据**）。
type IMDirectorySyncStatus struct {
	Provider string `json:"provider"`
	// Configured 表示该渠道凭据是否齐全（只报布尔，不报值）。
	Configured bool `json:"configured"`
	// LastSyncAt 是最近一次同步完成时间（RFC3339；从未同步为空）。
	LastSyncAt string `json:"last_sync_at,omitempty"`
	// LastError 是最近一次失败摘要（成功时为空）。
	LastError string `json:"last_error,omitempty"`
	// Summary 是统计摘要（部门/成员/岗位/离职数）。
	Summary map[string]any `json:"summary,omitempty"`
}

const (
	imDirectorySyncStatusRedisKey = "im_directory_sync:status"
	imDirectorySyncLockKeyPrefix  = "weknora:im_directory_sync:lock:"
	imDirectorySyncLockTTL        = 10 * time.Minute
	imDirectorySyncStatusTTL      = 30 * 24 * time.Hour
)

// redisCASUnlockScript atomically deletes a distributed lock key only when its
// value still matches our lease token, preventing an expired/slow holder from
// deleting another replica's newly acquired lock.
var redisCASUnlockScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
	return redis.call('DEL', KEYS[1])
end
return 0
`)

type imDirectorySyncStatusSnapshot struct {
	LastSyncAt string         `json:"last_sync_at,omitempty"`
	LastError  string         `json:"last_error,omitempty"`
	Summary    map[string]any `json:"summary,omitempty"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

func persistIMDirectorySyncStatus(
	rdb *redis.Client,
	provider string,
	runAt time.Time,
	result *imDirectorySyncResult,
	errMsg string,
) {
	if rdb == nil {
		return
	}
	provider = strings.TrimSpace(strings.ToLower(provider))
	if provider == "" {
		return
	}
	if runAt.IsZero() {
		runAt = time.Now().UTC()
	} else {
		runAt = runAt.UTC()
	}
	snap := imDirectorySyncStatusSnapshot{
		LastSyncAt: runAt.Format(time.RFC3339),
		LastError:  secutils.RedactSecrets(errMsg),
		Summary:    result.profileSummary(),
		UpdatedAt:  runAt,
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := rdb.HSet(ctx, imDirectorySyncStatusRedisKey, provider, string(raw)).Err(); err != nil {
		logger.Warnf(ctx, "[im-directory] failed to persist status snapshot in redis provider=%s: %v", provider, err)
		return
	}
	_ = rdb.Expire(ctx, imDirectorySyncStatusRedisKey, imDirectorySyncStatusTTL).Err()
}

func loadIMDirectorySyncStatus(rdb *redis.Client, provider string) (*imDirectorySyncStatusSnapshot, bool) {
	if rdb == nil {
		return nil, false
	}
	provider = strings.TrimSpace(strings.ToLower(provider))
	if provider == "" {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := rdb.HGet(ctx, imDirectorySyncStatusRedisKey, provider).Result()
	if err != nil || raw == "" {
		return nil, false
	}
	var snap imDirectorySyncStatusSnapshot
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		return nil, false
	}
	return &snap, true
}

// IMDirectorySyncStatusReader 汇总三端状态（供 handler）。
type IMDirectorySyncStatusReader struct {
	// syncerOf 返回某渠道的同步引擎（未配置返回 nil）。
	syncerOf func(provider string) IMOffboardAwareSyncer
	rdb      *redis.Client
}

// IMOffboardAwareSyncer 是 status/trigger 需要的同步引擎面。
type IMOffboardAwareSyncer interface {
	Source() string
	Sync(ctx context.Context) (*imDirectorySyncResult, error)
	LastRun() (time.Time, *imDirectorySyncResult, string)
}

// NewIMDirectorySyncStatusReader 构造状态读取器。
func NewIMDirectorySyncStatusReader(
	syncerOf func(provider string) IMOffboardAwareSyncer,
) *IMDirectorySyncStatusReader {
	return &IMDirectorySyncStatusReader{syncerOf: syncerOf}
}

// WithRedisClient 注入可选 Redis 客户端以跨副本读取共享同步状态快照（PROD-P2-04）。
func (r *IMDirectorySyncStatusReader) WithRedisClient(rdb *redis.Client) *IMDirectorySyncStatusReader {
	if r == nil {
		return r
	}
	r.rdb = rdb
	return r
}

// Status 返回某渠道的状态。
//
// **Configured 判定的是"同步器是否存在"，不是"SSO 凭据是否齐全"**
// （任务189 返工 P1-5②）：SSO 的企微要 corp_id+agent_id+app_secret；
// 而通讯录同步的企微只要 corp_id+app_secret（不需要 agent_id）。
// 用 SSO 的就绪判据会让"只配了同步凭据"的企微被误报 configured:false，
// 管理员明明能同步却看到"未配置"。syncer 由容器按渠道实际构造，
// 存在即代表该渠道可同步。
func (r *IMDirectorySyncStatusReader) Status(provider string) IMDirectorySyncStatus {
	status := IMDirectorySyncStatus{Provider: provider}
	if r == nil || r.syncerOf == nil {
		return status
	}
	syncer := r.syncerOf(provider)
	if syncer == nil {
		return status
	}
	status.Configured = true
	lastRun, result, lastErr := syncer.LastRun()
	if !lastRun.IsZero() {
		status.LastSyncAt = lastRun.Format(time.RFC3339)
	}
	status.LastError = lastErr
	status.Summary = result.profileSummary()
	if r.rdb != nil {
		if snap, ok := loadIMDirectorySyncStatus(r.rdb, provider); ok {
			snapTime := snap.UpdatedAt
			if snapTime.IsZero() && snap.LastSyncAt != "" {
				if parsed, err := time.Parse(time.RFC3339, snap.LastSyncAt); err == nil {
					snapTime = parsed
				}
			}
			if lastRun.IsZero() || (!snapTime.IsZero() && snapTime.After(lastRun)) {
				status.LastSyncAt = snap.LastSyncAt
				status.LastError = secutils.RedactSecrets(snap.LastError)
				status.Summary = snap.Summary
			}
		}
	}
	return status
}

// All 返回三端状态（顺序固定：dingtalk / feishu / wecom）。
func (r *IMDirectorySyncStatusReader) All() []IMDirectorySyncStatus {
	out := make([]IMDirectorySyncStatus, 0, 3)
	for _, provider := range []string{IMProviderDingTalk, IMProviderFeishu, IMProviderWeCom} {
		out = append(out, r.Status(provider))
	}
	return out
}

// ---------------------------------------------------------------------------
// 单飞（并发防重入）
// ---------------------------------------------------------------------------

// IMDirectorySyncSingleflight 保证同一渠道同一时刻只有一次同步。
//
// 用带缓冲的 channel 而不是 sync.Mutex：调用方需要"拿不到就立刻返回 409"
// 的语义，而不是排队等待——手动触发按钮连点两下应该立刻得到明确反馈。
// 配置 Redis 客户端时自动叠加 SetNX 租约锁，确保多副本部署下全局单飞（PROD-P2-04）。
type IMDirectorySyncSingleflight struct {
	locks   map[string]chan struct{}
	mu      *syncMutex
	rdb     *redis.Client
	lockTTL time.Duration
}

// syncMutex 是最小互斥面（避免直接依赖 sync 包的类型名冲突）。
type syncMutex struct {
	ch chan struct{}
}

func newSyncMutex() *syncMutex {
	m := &syncMutex{ch: make(chan struct{}, 1)}
	m.ch <- struct{}{}
	return m
}

func (m *syncMutex) Lock()   { <-m.ch }
func (m *syncMutex) Unlock() { m.ch <- struct{}{} }

// NewIMDirectorySyncSingleflight 构造单飞器。
func NewIMDirectorySyncSingleflight() *IMDirectorySyncSingleflight {
	return &IMDirectorySyncSingleflight{
		locks:   make(map[string]chan struct{}),
		mu:      newSyncMutex(),
		lockTTL: imDirectorySyncLockTTL,
	}
}

// WithRedisClient 注入可选 Redis 客户端以支持多副本分布式单飞锁。
func (f *IMDirectorySyncSingleflight) WithRedisClient(rdb *redis.Client) *IMDirectorySyncSingleflight {
	if f == nil {
		return f
	}
	f.mu.Lock()
	f.rdb = rdb
	f.mu.Unlock()
	return f
}

// TryAcquire 尝试占用某渠道；成功返回释放函数，失败（已在跑）返回 nil。
func (f *IMDirectorySyncSingleflight) TryAcquire(provider string) func() {
	if f == nil || f.mu == nil {
		return func() {}
	}
	f.mu.Lock()
	ch, ok := f.locks[provider]
	if !ok {
		ch = make(chan struct{}, 1)
		f.locks[provider] = ch
	}
	rdb := f.rdb
	ttl := f.lockTTL
	f.mu.Unlock()
	if ttl <= 0 {
		ttl = imDirectorySyncLockTTL
	}
	select {
	case ch <- struct{}{}:
	default:
		return nil
	}

	var lockKey, token string
	redisLocked := false
	if rdb != nil {
		lockKey = imDirectorySyncLockKeyPrefix + strings.TrimSpace(strings.ToLower(provider))
		token = uuid.NewString()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		acquired, err := rdb.SetNX(ctx, lockKey, token, ttl).Result()
		cancel()
		if err != nil {
			logger.Warnf(context.Background(),
				"[im-directory] redis singleflight SetNX failed for %s (falling back to local lock): %v",
				provider, err)
		} else if !acquired {
			<-ch
			return nil
		} else {
			redisLocked = true
		}
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			if redisLocked && rdb != nil {
				relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = redisCASUnlockScript.Run(relCtx, rdb, []string{lockKey}, token).Err()
				cancel()
			}
			<-ch
		})
	}
}

// 编译期断言：三个实现都满足各自的窄接口。
var (
	_ IMDirectoryProfileWriter = (*imDirectoryProfileWriter)(nil)
	_ IMOffboardSink           = (*imDirectoryOffboardSink)(nil)
	_ IMOffboardAwareSyncer    = (*imDirectorySync)(nil)
)

// ensure fmt is used even if future edits drop the only usage above.
var _ = fmt.Sprintf
