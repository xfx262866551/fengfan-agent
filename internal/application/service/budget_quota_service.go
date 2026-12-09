package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/observability"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/redis/go-redis/v9"
)

const (
	defaultBudgetCacheTTL        = 20 * time.Second
	defaultTenantCacheTTL        = 30 * time.Second
	defaultBudgetWarnPct         = 80
	budgetWarningHeaderCap       = 512
	budgetInflightKeyPrefix      = "weknora:budget:inflight:"
	budgetCacheKeyPrefix         = "weknora:budget:"
	budgetRedisCacheOpTimeout    = 250 * time.Millisecond
	defaultBudgetPredeductTokens = int64(4000)
	budgetInflightTTLSec         = 600
)

// budgetReserveScript 工单 #6：原子判断「已用 + 在途预扣 < 上限」后才递增在途预扣，
// 超限时零递增（绝不泄漏额度）。
var budgetReserveScript = redis.NewScript(`
local inflight = tonumber(redis.call('GET', KEYS[1]) or '0')
local used = tonumber(ARGV[1])
local est = tonumber(ARGV[2])
local lim = tonumber(ARGV[3])
local ttl = tonumber(ARGV[4])
if lim > 0 and (used + inflight) >= lim then
	return {0, inflight}
end
local nextVal = redis.call('INCRBY', KEYS[1], est)
redis.call('EXPIRE', KEYS[1], ttl)
return {1, nextVal}
`)

// budgetReleaseScript 归还在途预扣并下限钳位到 0，防止重复结算减成负数。
var budgetReleaseScript = redis.NewScript(`
local cur = tonumber(redis.call('GET', KEYS[1]) or '0')
local dec = tonumber(ARGV[1])
local nextVal = cur - dec
if nextVal <= 0 then
	redis.call('DEL', KEYS[1])
	return 0
end
redis.call('SET', KEYS[1], nextVal, 'KEEPTTL')
return nextVal
`)

// budgetUsageSeedScript atomically seeds a scope's monthly usage into the shared
// per-(rootID, monthKey) Redis Hash only when absent or expired, preventing stale DB
// reads from overwriting concurrent RecordUsageDelta increments on sibling replicas.
var budgetUsageSeedScript = redis.NewScript(`
local curExp = tonumber(redis.call('HGET', KEYS[1], ARGV[3])) or 0
local nowMs = tonumber(ARGV[6]) or 0
if curExp <= nowMs then
	redis.call('HSET', KEYS[1], ARGV[1], ARGV[4], ARGV[2], ARGV[5], ARGV[3], ARGV[7])
	redis.call('PEXPIRE', KEYS[1], tonumber(ARGV[8]))
	return 1
end
return 0
`)

// budgetUsageDeltaScript atomically increments active (unexpired) scope entries inside
// the shared per-(rootID, monthKey) Redis Hash in a single round-trip. Unseeded or
// expired scopes are skipped so historical monthly DB totals are never masked.
var budgetUsageDeltaScript = redis.NewScript(`
local nowMs = tonumber(ARGV[1]) or 0
local updated = 0
local i = 2
while i <= #ARGV do
	local tokField = ARGV[i]
	local costField = ARGV[i+1]
	local expField = ARGV[i+2]
	local dTok = ARGV[i+3]
	local dCost = ARGV[i+4]
	local curExp = tonumber(redis.call('HGET', KEYS[1], expField)) or 0
	if curExp > nowMs then
		redis.call('HINCRBY', KEYS[1], tokField, dTok)
		redis.call('HINCRBY', KEYS[1], costField, dCost)
		updated = updated + 1
	end
	i = i + 5
end
return updated
`)

type redisCachedQuotasEnvelope struct {
	ExpiresAtMs int64                `json:"expires_at_ms"`
	Rows        []*types.BudgetQuota `json:"rows"`
}

type budgetQuotaStore interface {
	Create(ctx context.Context, row *types.BudgetQuota) error
	Update(ctx context.Context, row *types.BudgetQuota) error
	SoftDelete(ctx context.Context, id string) error
	GetByID(ctx context.Context, id string) (*types.BudgetQuota, error)
	GetByScope(ctx context.Context, rootTenantID uint64, scopeType types.BudgetScopeType, scopeID string) (*types.BudgetQuota, error)
	ListByRoot(ctx context.Context, rootTenantID uint64, departmentIDs []uint64, includeCompany bool) ([]*types.BudgetQuota, error)
	ListEnabledByRoot(ctx context.Context, rootTenantID uint64) ([]*types.BudgetQuota, error)
	TryInsertAlertEvent(ctx context.Context, evt *types.BudgetAlertEvent) (bool, error)
	ListAlertEvents(ctx context.Context, rootTenantID uint64, monthKey string, limit int) ([]*types.BudgetAlertEvent, error)
	SumMonthlyUsageByTenants(ctx context.Context, tenantIDs []uint64, since, until time.Time) (int64, int64, error)
	SumMonthlyUsageByUser(ctx context.Context, tenantIDs []uint64, userID string, since, until time.Time) (int64, int64, error)
}

type budgetTenantLookup interface {
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
	ListChildTenants(ctx context.Context, parentID uint64) ([]*types.Tenant, error)
	ListTenants(ctx context.Context) ([]*types.Tenant, error)
}

type budgetMemberLookup interface {
	GetMembership(ctx context.Context, userID string, tenantID uint64) (*types.TenantMember, error)
	ListByUser(ctx context.Context, userID string) ([]*types.TenantMember, error)
	ListByTenant(ctx context.Context, tenantID uint64) ([]*types.TenantMember, error)
}

type budgetUserLookup interface {
	GetUsersByIDs(ctx context.Context, ids []string) (map[string]*types.User, error)
}

type budgetPoolLookup interface {
	List(ctx context.Context, tenantID uint64, modelType types.ModelType) ([]*types.ModelPool, error)
	Get(ctx context.Context, tenantID uint64, id string) (*types.ModelPool, error)
	Members(ctx context.Context, poolID string) ([]*types.ModelPoolMember, error)
}

type budgetNotifier interface {
	Notify(ctx context.Context, n *types.Notification)
}

// BudgetIMAlerter pushes one-shot monthly 80% warning messages to an IM channel.
type BudgetIMAlerter interface {
	AlertBudgetWarning(ctx context.Context, title, body string) error
}

type webhookBudgetAlerter struct {
	pusher  *AutomationWebhookPusher
	channel string
	target  string
}

// NewWebhookBudgetAlerter builds an optional IM alerter backed by AutomationWebhookPusher.
func NewWebhookBudgetAlerter(channel, webhook string) BudgetIMAlerter {
	ch := strings.TrimSpace(channel)
	wh := strings.TrimSpace(webhook)
	if ch == "" || wh == "" {
		return nil
	}
	return &webhookBudgetAlerter{
		pusher:  NewAutomationWebhookPusher(),
		channel: ch,
		target:  wh,
	}
}

// NewDefaultWebhookBudgetAlerter reads FINOPS_ALERT_* (falling back to MODEL_POOL_ALERT_*).
func NewDefaultWebhookBudgetAlerter() BudgetIMAlerter {
	ch := os.Getenv("FINOPS_ALERT_CHANNEL")
	wh := os.Getenv("FINOPS_ALERT_WEBHOOK")
	if ch == "" || wh == "" {
		ch = os.Getenv("MODEL_POOL_ALERT_CHANNEL")
		wh = os.Getenv("MODEL_POOL_ALERT_WEBHOOK")
	}
	return NewWebhookBudgetAlerter(ch, wh)
}

func (a *webhookBudgetAlerter) AlertBudgetWarning(ctx context.Context, title, body string) error {
	if a == nil || a.pusher == nil {
		return nil
	}
	return a.pusher.Push(ctx, a.channel, a.target, AutomationPushMessage{
		Title: title,
		Body:  body,
	})
}

// BudgetQuotaCreateInput 是新建预算配额的入参。
type BudgetQuotaCreateInput struct {
	// ScopeType 是配额作用域：company / department / personal。
	ScopeType string `json:"scope_type" extensions:"x-agent,x-agent-required"`
	// ScopeID 是目标作用域的标识（部门租户号或用户 ID）。
	ScopeID string `json:"scope_id" extensions:"x-agent,x-agent-required"`
	// DepartmentTenantID 是部门作用域下的部门租户号。
	DepartmentTenantID uint64 `json:"department_tenant_id"`
	// MonthlyTokenLimit 是月度 token 上限。
	MonthlyTokenLimit      int64 `json:"monthly_token_limit" extensions:"x-agent"`
	MonthlyCostLimitMicros int64 `json:"monthly_cost_limit_micros"`
	WarnThresholdPercent   *int  `json:"warn_threshold_percent"`
	// OverLimitAction 是超限后的动作：block / warn / downgrade_pool。
	OverLimitAction string `json:"over_limit_action" extensions:"x-agent"`
	// DowngradePoolID 是超限后降级到的模型池。
	DowngradePoolID string `json:"downgrade_pool_id" extensions:"x-agent"`
	Enabled         *bool  `json:"enabled"`
}

// BudgetQuotaUpdateInput 是更新预算配额的入参；指针字段允许显式将某一上限重置为 0 或切状态。
type BudgetQuotaUpdateInput struct {
	// MonthlyTokenLimit 是月度 token 上限。
	MonthlyTokenLimit      *int64 `json:"monthly_token_limit" extensions:"x-agent"`
	MonthlyCostLimitMicros *int64 `json:"monthly_cost_limit_micros"`
	WarnThresholdPercent   *int   `json:"warn_threshold_percent"`
	// OverLimitAction 是超限后的动作：block / warn / downgrade_pool。
	OverLimitAction *string `json:"over_limit_action" extensions:"x-agent"`
	// DowngradePoolID 是超限后降级到的模型池。
	DowngradePoolID *string `json:"downgrade_pool_id" extensions:"x-agent"`
	Enabled         *bool   `json:"enabled"`
}

// BudgetQuotaView 是管理端展示的一条配额（含目标名称与本月实时用量）。
type BudgetQuotaView struct {
	ID                     string  `json:"id" extensions:"x-agent"`
	RootTenantID           uint64  `json:"root_tenant_id"`
	ScopeType              string  `json:"scope_type" extensions:"x-agent"`
	ScopeID                string  `json:"scope_id"`
	ScopeName              string  `json:"scope_name" extensions:"x-agent"`
	DepartmentTenantID     *uint64 `json:"department_tenant_id,omitempty"`
	DepartmentName         string  `json:"department_name,omitempty" extensions:"x-agent"`
	MonthlyTokenLimit      int64   `json:"monthly_token_limit" extensions:"x-agent"`
	MonthlyCostLimitMicros int64   `json:"monthly_cost_limit_micros"`
	WarnThresholdPercent   int     `json:"warn_threshold_percent"`
	OverLimitAction        string  `json:"over_limit_action"`
	DowngradePoolID        string  `json:"downgrade_pool_id,omitempty"`
	DowngradePoolName      string  `json:"downgrade_pool_name,omitempty"`
	Enabled                bool    `json:"enabled"`
	UsedTokens             int64   `json:"used_tokens"`
	UsedCostMicros         int64   `json:"used_cost_micros"`
	UsagePercent           int     `json:"usage_percent"`
	Status                 string  `json:"status"` // normal | warning | exceeded | disabled
	CreatedAt              string  `json:"created_at"`
	UpdatedAt              string  `json:"updated_at"`
}

// BudgetManagePermissions 描述当前登录者对 FinOps 预算面板的操作能力。
type BudgetManagePermissions struct {
	IsCompanyAdmin       bool     `json:"is_company_admin"`
	CanManageCompany     bool     `json:"can_manage_company"`
	CanManageDepartment  bool     `json:"can_manage_department"`
	ManagedDepartmentIDs []uint64 `json:"managed_department_ids"`
	RootTenantID         uint64   `json:"root_tenant_id"`
}

// BudgetQuotaListResult 是管理页列表与权限响应。
type BudgetQuotaListResult struct {
	MonthKey    string                    `json:"month_key" extensions:"x-agent"`
	Items       []*BudgetQuotaView        `json:"items" extensions:"x-agent"`
	Alerts      []*types.BudgetAlertEvent `json:"alerts"`
	Permissions BudgetManagePermissions   `json:"permissions"`
}

// BudgetDowngradePoolOption 是可用降级模型池选项。
type BudgetDowngradePoolOption struct {
	ID                 string `json:"id" extensions:"x-agent=pool_id"`
	Name               string `json:"name" extensions:"x-agent"`
	EnabledMemberCount int    `json:"enabled_member_count" extensions:"x-agent"`
}

// MyBudgetQuotaItem 是员工视角看到的一条适用配额状态。
type MyBudgetQuotaItem struct {
	ScopeType              string `json:"scope_type"`
	ScopeName              string `json:"scope_name"`
	MonthlyTokenLimit      int64  `json:"monthly_token_limit"`
	MonthlyCostLimitMicros int64  `json:"monthly_cost_limit_micros"`
	UsedTokens             int64  `json:"used_tokens"`
	UsedCostMicros         int64  `json:"used_cost_micros"`
	UsagePercent           int    `json:"usage_percent"`
	WarnThresholdPercent   int    `json:"warn_threshold_percent"`
	OverLimitAction        string `json:"over_limit_action"`
	Status                 string `json:"status"` // normal | warning | exceeded
}

// MyBudgetStatusResult 是员工「我的本月配额」只读状态响应。
//
// 任务192/A103：x-agent 只投影「我用了多少 + 总体状态」。配额上限、预算金额、
// 百分比与逐档明细**一律不投影**——R2/R4 的产品红线是「只显示我用了多少」，
// 模型也没有理由看到工作区的钱和额度。
type MyBudgetStatusResult struct {
	MonthKey        string               `json:"month_key" extensions:"x-agent"`
	HasQuota        bool                 `json:"has_quota" extensions:"x-agent"`
	PersonalTokens  int64                `json:"personal_tokens" extensions:"x-agent"`
	PersonalCost    int64                `json:"personal_cost_micros"`
	HighestPercent  int                  `json:"highest_percent"`
	EffectiveAction string               `json:"effective_action,omitempty"`
	OverallStatus   string               `json:"overall_status" extensions:"x-agent"` // unlimited | normal | warning | exceeded
	Quotas          []*MyBudgetQuotaItem `json:"quotas"`
}

type cachedBudgetQuotas struct {
	rows      []*types.BudgetQuota
	expiresAt time.Time
}

type usageCacheKey struct {
	rootID    uint64
	monthKey  string
	scopeType types.BudgetScopeType
	scopeID   string
}

type cachedMonthlyUsage struct {
	tokens     int64
	costMicros int64
	expiresAt  time.Time
}

type cachedTenantScope struct {
	rootID       uint64
	departmentID uint64
	expiresAt    time.Time
}

type cachedTenantGroup struct {
	ids       []uint64
	expiresAt time.Time
}

type alertDedupKey struct {
	rootTenantID uint64
	scopeType    string
	scopeID      string
	monthKey     string
	threshold    int
}

const maxTrackedInflightRequests = 4096

type inflightReservation struct {
	keys      []string
	expiresAt time.Time
	once      sync.Once
	releaseFn func()
}

func (r *inflightReservation) release() {
	if r == nil {
		return
	}
	r.once.Do(func() {
		if r.releaseFn != nil {
			r.releaseFn()
		}
	})
}

// BudgetQuotaService 提供 FinOps 月度预算配额管理、RBAC 守卫、短 TTL 缓存及 80%/100% 调控判定。
type BudgetQuotaService struct {
	repo    budgetQuotaStore
	tenants budgetTenantLookup
	members budgetMemberLookup
	users   budgetUserLookup
	pools   budgetPoolLookup
	audit   interfaces.AuditLogService
	notices budgetNotifier
	alerter BudgetIMAlerter
	// redis 用于 block 策略的实时在途预扣（#6）；nil 或异常时 fail-open 回落 20s 缓存。
	redis *redis.Client

	nowFn    func() time.Time
	cacheTTL time.Duration

	cacheMu      sync.RWMutex
	quotasCache  map[uint64]cachedBudgetQuotas
	usageCache   map[usageCacheKey]cachedMonthlyUsage
	scopeCache   map[uint64]cachedTenantScope
	groupCache   map[uint64]cachedTenantGroup
	alertedMem   map[alertDedupKey]struct{}
	inflightReqs map[string]*inflightReservation

	wg     sync.WaitGroup
	mu     sync.Mutex
	closed bool
}

// NewBudgetQuotaService builds BudgetQuotaService with explicit nil checks against typed-nil interfaces.
func NewBudgetQuotaService(
	repo repository.BudgetQuotaRepository,
	tenants interfaces.TenantRepository,
	members interfaces.TenantMemberService,
	users interfaces.UserService,
	pools repository.ModelPoolRepository,
	audit interfaces.AuditLogService,
	notices *NotificationService,
) *BudgetQuotaService {
	svc := newBudgetQuotaServiceCore()
	if repo != nil {
		svc.repo = repo
	}
	if tenants != nil {
		svc.tenants = tenants
	}
	if members != nil {
		svc.members = members
	}
	if users != nil {
		svc.users = users
	}
	if pools != nil {
		svc.pools = pools
	}
	if audit != nil {
		svc.audit = audit
	}
	if notices != nil {
		svc.notices = notices
	}
	svc.alerter = NewDefaultWebhookBudgetAlerter()
	return svc
}

func newBudgetQuotaServiceCore() *BudgetQuotaService {
	return &BudgetQuotaService{
		nowFn:        time.Now,
		cacheTTL:     defaultBudgetCacheTTL,
		quotasCache:  make(map[uint64]cachedBudgetQuotas),
		usageCache:   make(map[usageCacheKey]cachedMonthlyUsage),
		scopeCache:   make(map[uint64]cachedTenantScope),
		groupCache:   make(map[uint64]cachedTenantGroup),
		alertedMem:   make(map[alertDedupKey]struct{}),
		inflightReqs: make(map[string]*inflightReservation),
	}
}

func newBudgetQuotaServiceForTest(
	repo budgetQuotaStore,
	tenants budgetTenantLookup,
	members budgetMemberLookup,
	users budgetUserLookup,
	pools budgetPoolLookup,
	audit interfaces.AuditLogService,
	notices budgetNotifier,
	alerter BudgetIMAlerter,
) *BudgetQuotaService {
	svc := newBudgetQuotaServiceCore()
	svc.repo = repo
	svc.tenants = tenants
	svc.members = members
	svc.users = users
	svc.pools = pools
	svc.audit = audit
	svc.notices = notices
	svc.alerter = alerter
	return svc
}

// Close stops new background alert spawns and drains pending alert writes cleanly.
func (s *BudgetQuotaService) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.wg.Wait()
	return nil
}

// WaitAlerts waits for any in-flight asynchronous alert deliveries (intended for deterministic tests).
func (s *BudgetQuotaService) WaitAlerts() {
	if s != nil {
		s.wg.Wait()
	}
}

func (s *BudgetQuotaService) now() time.Time {
	if s != nil && s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

func monthWindowFor(t time.Time) (string, time.Time, time.Time) {
	t = t.UTC()
	start := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	return start.Format("2006-01"), start, end
}

func cloneBudgetQuota(q *types.BudgetQuota) *types.BudgetQuota {
	if q == nil {
		return nil
	}
	cp := *q
	if q.DepartmentTenantID != nil {
		v := *q.DepartmentTenantID
		cp.DepartmentTenantID = &v
	}
	return &cp
}

func mapBudgetQuotaRepoErr(err error) error {
	if errors.Is(err, repository.ErrBudgetQuotaDuplicate) {
		return werrors.NewConflictError("该层级下已存在预算配额配置，请直接编辑现有记录")
	}
	if errors.Is(err, repository.ErrBudgetQuotaNotFound) {
		return werrors.NewNotFoundError("预算配额不存在")
	}
	return err
}

func (s *BudgetQuotaService) resolveCallerRootAndDept(
	ctx context.Context, tenantID uint64,
) (rootID uint64, deptID uint64, err error) {
	if tenantID == 0 {
		return 0, 0, werrors.NewBadRequestError("缺少有效的工作空间上下文")
	}
	if s.tenants == nil {
		return tenantID, 0, nil
	}
	now := s.now()
	s.cacheMu.RLock()
	cached, ok := s.scopeCache[tenantID]
	s.cacheMu.RUnlock()
	if ok && now.Before(cached.expiresAt) {
		return cached.rootID, cached.departmentID, nil
	}

	t, err := s.tenants.GetTenantByID(ctx, tenantID)
	if err != nil {
		return 0, 0, err
	}
	if t == nil {
		return 0, 0, werrors.NewNotFoundError("工作空间不存在")
	}
	if t.ParentID == nil {
		rootID = t.ID
		deptID = 0
	} else {
		// Walk the full ancestor chain (up to 16 hops with cycle protection) so depth >= 2
		// sub-departments resolve to the true company root instead of their parent department.
		deptID = t.ID
		rootID = *t.ParentID
		visited := map[uint64]bool{t.ID: true}
		for depth := 0; depth < 16; depth++ {
			if visited[rootID] {
				break
			}
			visited[rootID] = true
			parent, pErr := s.tenants.GetTenantByID(ctx, rootID)
			if pErr != nil || parent == nil || parent.ParentID == nil {
				break
			}
			rootID = *parent.ParentID
		}
	}
	s.cacheMu.Lock()
	s.scopeCache[tenantID] = cachedTenantScope{
		rootID:       rootID,
		departmentID: deptID,
		expiresAt:    now.Add(defaultTenantCacheTTL),
	}
	s.cacheMu.Unlock()
	return rootID, deptID, nil
}

func (s *BudgetQuotaService) companyTenantIDs(ctx context.Context, rootID uint64) ([]uint64, error) {
	if rootID == 0 {
		return nil, nil
	}
	if s.tenants == nil {
		return []uint64{rootID}, nil
	}
	now := s.now()
	s.cacheMu.RLock()
	cached, ok := s.groupCache[rootID]
	s.cacheMu.RUnlock()
	if ok && now.Before(cached.expiresAt) {
		return append([]uint64(nil), cached.ids...), nil
	}
	children, err := s.tenants.ListChildTenants(ctx, rootID)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, 1+len(children))
	ids = append(ids, rootID)
	for _, ch := range children {
		if ch != nil && ch.ID != 0 {
			ids = append(ids, ch.ID)
		}
	}
	s.cacheMu.Lock()
	s.groupCache[rootID] = cachedTenantGroup{
		ids:       append([]uint64(nil), ids...),
		expiresAt: now.Add(defaultTenantCacheTTL),
	}
	s.cacheMu.Unlock()
	return ids, nil
}

func (s *BudgetQuotaService) isCompanyAdmin(ctx context.Context, userID string, rootID uint64) (bool, error) {
	if userID == "" || rootID == 0 {
		return false, nil
	}
	if types.IsSystemAdminFromContext(ctx) {
		return true, nil
	}
	if s.tenants == nil || s.members == nil {
		return false, nil
	}
	rootTenant, err := s.tenants.GetTenantByID(ctx, rootID)
	if err != nil {
		return false, err
	}
	if rootTenant == nil || rootTenant.ParentID != nil {
		return false, nil
	}
	m, err := s.members.GetMembership(ctx, userID, rootID)
	if err != nil {
		return false, err
	}
	if m == nil {
		return false, nil
	}
	return m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin, nil
}

func (s *BudgetQuotaService) managedDepartments(
	ctx context.Context, userID string, rootID uint64,
) ([]uint64, error) {
	if s.members == nil || s.tenants == nil || userID == "" || rootID == 0 {
		return nil, nil
	}
	memberships, err := s.members.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	children, err := s.tenants.ListChildTenants(ctx, rootID)
	if err != nil {
		return nil, err
	}
	activeDept := make(map[uint64]bool, len(children))
	for _, ch := range children {
		if ch != nil && ch.Status != types.DepartmentStatusDisabled {
			activeDept[ch.ID] = true
		}
	}
	seen := make(map[uint64]bool)
	var out []uint64
	for _, m := range memberships {
		if m == nil || (m.Role != types.TenantRoleOwner && m.Role != types.TenantRoleAdmin) {
			continue
		}
		if activeDept[m.TenantID] && !seen[m.TenantID] {
			seen[m.TenantID] = true
			out = append(out, m.TenantID)
		}
	}
	return out, nil
}

func (s *BudgetQuotaService) resolveManagePermissions(
	ctx context.Context, caller types.Caller,
) (BudgetManagePermissions, error) {
	if caller.UserID == "" {
		return BudgetManagePermissions{}, werrors.NewUnauthorizedError("未登录")
	}
	rootID, _, err := s.resolveCallerRootAndDept(ctx, caller.TenantID)
	if err != nil {
		return BudgetManagePermissions{}, err
	}
	isCompAdmin, err := s.isCompanyAdmin(ctx, caller.UserID, rootID)
	if err != nil {
		return BudgetManagePermissions{}, err
	}
	managedDepts, err := s.managedDepartments(ctx, caller.UserID, rootID)
	if err != nil {
		return BudgetManagePermissions{}, err
	}
	if managedDepts == nil {
		managedDepts = []uint64{}
	}
	return BudgetManagePermissions{
		IsCompanyAdmin:       isCompAdmin,
		CanManageCompany:     isCompAdmin,
		CanManageDepartment:  isCompAdmin || len(managedDepts) > 0,
		ManagedDepartmentIDs: managedDepts,
		RootTenantID:         rootID,
	}, nil
}

func uintSliceContains(list []uint64, target uint64) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func budgetQuotasCacheKey(rootID uint64) string {
	return budgetCacheKeyPrefix + "{" + strconv.FormatUint(rootID, 10) + "}:quotas"
}

func budgetUsageHashKey(rootID uint64, monthKey string) string {
	return budgetCacheKeyPrefix + "{" + strconv.FormatUint(rootID, 10) + "}:usage:" + monthKey
}

func budgetUsageFields(scopeType types.BudgetScopeType, scopeID string) (tokField, costField, expField string) {
	base := string(scopeType) + ":" + scopeID
	return base + ":tokens", base + ":cost", base + ":exp_ms"
}

func (s *BudgetQuotaService) effectiveCacheTTL() time.Duration {
	if s != nil && s.cacheTTL > 0 {
		return s.cacheTTL
	}
	return defaultBudgetCacheTTL
}

func (s *BudgetQuotaService) invalidateRootCache(rootID uint64) {
	if s == nil {
		return
	}
	s.cacheMu.Lock()
	delete(s.quotasCache, rootID)
	for k := range s.usageCache {
		if k.rootID == rootID {
			delete(s.usageCache, k)
		}
	}
	rdb := s.redis
	s.cacheMu.Unlock()

	if rdb != nil && rootID != 0 {
		monthKey, _, _ := monthWindowFor(s.now())
		rctx, cancel := context.WithTimeout(context.Background(), budgetRedisCacheOpTimeout)
		err := rdb.Del(rctx, budgetQuotasCacheKey(rootID), budgetUsageHashKey(rootID, monthKey)).Err()
		cancel()
		if err != nil {
			logger.Warnf(context.Background(), "[budget] redis cache invalidation failed for root=%d: %v", rootID, err)
		}
	}
}

func (s *BudgetQuotaService) invalidateScopeAlertCache(scopeType, scopeID string) {
	if s == nil {
		return
	}
	s.cacheMu.Lock()
	for k := range s.alertedMem {
		if k.scopeType == scopeType && k.scopeID == scopeID {
			delete(s.alertedMem, k)
		}
	}
	s.cacheMu.Unlock()
}

func (s *BudgetQuotaService) recordBudgetAudit(
	ctx context.Context,
	caller types.Caller,
	action types.AuditAction,
	quota *types.BudgetQuota,
	before, after *types.BudgetQuota,
) {
	if s == nil || s.audit == nil || quota == nil {
		return
	}
	payload := map[string]interface{}{
		"quota_id":         quota.ID,
		"root_tenant_id":   quota.RootTenantID,
		"scope_type":       quota.ScopeType,
		"scope_id":         quota.ScopeID,
		"operator_user_id": caller.UserID,
		"before":           before,
		"after":            after,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		logger.Warnf(ctx, "budget quota audit marshal failed: %v", err)
		return
	}
	auditTenantID := caller.TenantID
	if auditTenantID == 0 {
		auditTenantID = quota.RootTenantID
	}
	targetUserID := ""
	if quota.ScopeType == string(types.BudgetScopeUser) {
		targetUserID = quota.ScopeID
	}
	entry := &types.AuditLog{
		TenantID:      auditTenantID,
		ActorUserID:   caller.UserID,
		ActorRole:     string(types.TenantRoleFromContext(ctx)),
		Action:        action,
		ScopeType:     quota.ScopeType,
		ScopeID:       quota.ScopeID,
		TargetType:    "budget_quota",
		TargetID:      quota.ID,
		TargetUserID:  targetUserID,
		RequestPath:   "/api/v1/tenants/budget-quotas",
		RequestMethod: "WRITE",
		Outcome:       types.AuditOutcomeSuccess,
		Details:       types.JSON(raw),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "budget quota audit write failed: %v", err)
	}
}

func (s *BudgetQuotaService) validateQuotaPayload(
	ctx context.Context,
	rootID uint64,
	tokenLimit, costLimit int64,
	warnPct int,
	action types.BudgetOverLimitAction,
	poolID string,
) (string, error) {
	if tokenLimit < 0 || costLimit < 0 {
		return "", werrors.NewValidationError("预算上限不能为负数")
	}
	if tokenLimit == 0 && costLimit == 0 {
		return "", werrors.NewValidationError("Token 上限与费用上限不能同时为 0，请至少配置一项预算")
	}
	if warnPct < 1 || warnPct > 99 {
		return "", werrors.NewValidationError("预警阈值百分比必须在 1 到 99 之间")
	}
	if !action.IsValid() {
		return "", werrors.NewValidationError("超限策略必须是 warn_only / downgrade_pool / block")
	}
	trimmedPool := strings.TrimSpace(poolID)
	if action == types.BudgetActionDowngradePool {
		if trimmedPool == "" {
			return "", werrors.NewValidationError("选择降级备池策略时必须指定有效的备用模型池")
		}
		if s.pools == nil {
			return "", werrors.NewValidationError("系统未配置模型池服务，无法校验降级备池")
		}
		p, err := s.pools.Get(ctx, rootID, trimmedPool)
		if err != nil || p == nil || !p.Enabled {
			return "", werrors.NewValidationError("所选降级备用模型池不存在或已停用")
		}
		if p.ModelType != types.ModelTypeKnowledgeQA {
			return "", werrors.NewValidationError("降级备用模型池必须是对话生成（KnowledgeQA）类型")
		}
		members, err := s.pools.Members(ctx, p.ID)
		if err != nil {
			return "", err
		}
		hasEnabled := false
		for _, m := range members {
			if m != nil && m.Enabled {
				hasEnabled = true
				break
			}
		}
		if !hasEnabled {
			return "", werrors.NewValidationError("所选降级备用模型池没有可用成员，请先添加启用成员")
		}
		return trimmedPool, nil
	}
	return "", nil
}

func checkAgainstParentQuota(child, parent *types.BudgetQuota, parentLabel string) error {
	if parent == nil || !parent.Enabled || !child.Enabled {
		return nil
	}
	if parent.MonthlyTokenLimit > 0 {
		if child.MonthlyTokenLimit == 0 {
			return werrors.NewValidationError(parentLabel + "已设置月度 Token 上限，下级配额不能设为不限额")
		}
		if child.MonthlyTokenLimit > parent.MonthlyTokenLimit {
			return werrors.NewValidationError(
				fmt.Sprintf("月度 Token 上限 (%d) 不得超过%s上限 (%d)",
					child.MonthlyTokenLimit, parentLabel, parent.MonthlyTokenLimit),
			)
		}
	}
	if parent.MonthlyCostLimitMicros > 0 {
		if child.MonthlyCostLimitMicros == 0 {
			return werrors.NewValidationError(parentLabel + "已设置月度费用上限，下级配额不能设为不限额")
		}
		if child.MonthlyCostLimitMicros > parent.MonthlyCostLimitMicros {
			return werrors.NewValidationError(
				fmt.Sprintf("月度费用上限 (%d 微元) 不得超过%s上限 (%d 微元)",
					child.MonthlyCostLimitMicros, parentLabel, parent.MonthlyCostLimitMicros),
			)
		}
	}
	return nil
}

func (s *BudgetQuotaService) enforceHierarchyCaps(ctx context.Context, row *types.BudgetQuota) error {
	if row == nil || s.repo == nil {
		return nil
	}
	if row.ScopeType == string(types.BudgetScopeCompany) {
		return nil
	}
	companyQuota, err := s.repo.GetByScope(
		ctx, row.RootTenantID, types.BudgetScopeCompany, strconv.FormatUint(row.RootTenantID, 10),
	)
	if err != nil {
		return err
	}
	if err := checkAgainstParentQuota(row, companyQuota, "公司级预算"); err != nil {
		return err
	}
	if row.ScopeType == string(types.BudgetScopeUser) && row.DepartmentTenantID != nil && *row.DepartmentTenantID != 0 {
		deptQuota, err := s.repo.GetByScope(
			ctx, row.RootTenantID, types.BudgetScopeDepartment, strconv.FormatUint(*row.DepartmentTenantID, 10),
		)
		if err != nil {
			return err
		}
		if err := checkAgainstParentQuota(row, deptQuota, "所属部门预算"); err != nil {
			return err
		}
	}
	return nil
}

func (s *BudgetQuotaService) resolveUserDepartmentUnderRoot(
	ctx context.Context, userID string, rootID uint64,
) (*uint64, bool, error) {
	if s.members == nil || s.tenants == nil {
		return nil, false, nil
	}
	memberships, err := s.members.ListByUser(ctx, userID)
	if err != nil {
		return nil, false, err
	}
	children, err := s.tenants.ListChildTenants(ctx, rootID)
	if err != nil {
		return nil, false, err
	}
	childSet := make(map[uint64]bool, len(children))
	for _, ch := range children {
		if ch != nil {
			childSet[ch.ID] = true
		}
	}
	belongsToRootGroup := false
	for _, m := range memberships {
		if m == nil {
			continue
		}
		if childSet[m.TenantID] {
			deptID := m.TenantID
			return &deptID, true, nil
		}
		if m.TenantID == rootID {
			belongsToRootGroup = true
		}
	}
	return nil, belongsToRootGroup, nil
}

// Create 新增预算配额（含 RBAC、上级上限校验与审计留痕）。
func (s *BudgetQuotaService) Create(
	ctx context.Context, caller types.Caller, in BudgetQuotaCreateInput,
) (*types.BudgetQuota, error) {
	if s.repo == nil {
		return nil, werrors.NewInternalServerError("预算仓储未初始化")
	}
	perms, err := s.resolveManagePermissions(ctx, caller)
	if err != nil {
		return nil, err
	}
	if !perms.CanManageCompany && !perms.CanManageDepartment {
		return nil, werrors.NewForbiddenError("仅公司或部门管理员可配置预算配额")
	}

	scopeType := types.BudgetScopeType(strings.TrimSpace(in.ScopeType))
	if !scopeType.IsValid() {
		return nil, werrors.NewValidationError("作用域必须是 company / department / user")
	}

	var scopeID string
	var deptPtr *uint64
	switch scopeType {
	case types.BudgetScopeCompany:
		if !perms.IsCompanyAdmin {
			return nil, werrors.NewForbiddenError("仅公司管理员可配置全公司预算配额")
		}
		scopeID = strconv.FormatUint(perms.RootTenantID, 10)

	case types.BudgetScopeDepartment:
		targetDeptID := in.DepartmentTenantID
		if targetDeptID == 0 && strings.TrimSpace(in.ScopeID) != "" {
			parsed, parseErr := strconv.ParseUint(strings.TrimSpace(in.ScopeID), 10, 64)
			if parseErr == nil {
				targetDeptID = parsed
			}
		}
		if targetDeptID == 0 {
			return nil, werrors.NewValidationError("部门级配额必须指定有效部门")
		}
		if s.tenants != nil {
			t, tErr := s.tenants.GetTenantByID(ctx, targetDeptID)
			if tErr != nil || t == nil || t.ParentID == nil || *t.ParentID != perms.RootTenantID {
				return nil, werrors.NewForbiddenError("无权配置其他企业或非部门工作空间的预算")
			}
		}
		if !perms.IsCompanyAdmin && !uintSliceContains(perms.ManagedDepartmentIDs, targetDeptID) {
			return nil, werrors.NewForbiddenError("部门管理员仅可配置自己管理的部门预算")
		}
		scopeID = strconv.FormatUint(targetDeptID, 10)
		deptPtr = &targetDeptID

	case types.BudgetScopeUser:
		targetUserID := strings.TrimSpace(in.ScopeID)
		if targetUserID == "" {
			return nil, werrors.NewValidationError("个人级配额必须指定目标员工")
		}
		userDeptID, inCompany, uErr := s.resolveUserDepartmentUnderRoot(ctx, targetUserID, perms.RootTenantID)
		if uErr != nil {
			return nil, uErr
		}
		if !inCompany {
			return nil, werrors.NewForbiddenError("目标员工不属于本公司组织架构")
		}
		if !perms.IsCompanyAdmin {
			if userDeptID == nil || !uintSliceContains(perms.ManagedDepartmentIDs, *userDeptID) {
				return nil, werrors.NewForbiddenError("部门管理员仅可配置本部门成员的预算")
			}
		}
		scopeID = targetUserID
		deptPtr = userDeptID
	}

	warnPct := defaultBudgetWarnPct
	if in.WarnThresholdPercent != nil {
		warnPct = *in.WarnThresholdPercent
	}
	action := types.BudgetOverLimitAction(strings.TrimSpace(in.OverLimitAction))
	if action == "" {
		action = types.BudgetActionWarnOnly
	}
	poolID, err := s.validateQuotaPayload(
		ctx, perms.RootTenantID, in.MonthlyTokenLimit, in.MonthlyCostLimitMicros, warnPct, action, in.DowngradePoolID,
	)
	if err != nil {
		return nil, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	row := &types.BudgetQuota{
		RootTenantID:           perms.RootTenantID,
		ScopeType:              string(scopeType),
		ScopeID:                scopeID,
		DepartmentTenantID:     deptPtr,
		MonthlyTokenLimit:      in.MonthlyTokenLimit,
		MonthlyCostLimitMicros: in.MonthlyCostLimitMicros,
		WarnThresholdPercent:   warnPct,
		OverLimitAction:        string(action),
		DowngradePoolID:        poolID,
		Enabled:                enabled,
		CreatedByUserID:        caller.UserID,
		UpdatedByUserID:        caller.UserID,
	}
	if err := s.enforceHierarchyCaps(ctx, row); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, row); err != nil {
		return nil, mapBudgetQuotaRepoErr(err)
	}
	s.invalidateRootCache(row.RootTenantID)
	s.recordBudgetAudit(ctx, caller, types.AuditActionBudgetQuotaCreated, row, nil, row)
	return row, nil
}

func (s *BudgetQuotaService) loadMutable(
	ctx context.Context, caller types.Caller, id string,
) (*types.BudgetQuota, error) {
	if s.repo == nil {
		return nil, werrors.NewInternalServerError("预算仓储未初始化")
	}
	perms, err := s.resolveManagePermissions(ctx, caller)
	if err != nil {
		return nil, err
	}
	if !perms.CanManageCompany && !perms.CanManageDepartment {
		return nil, werrors.NewForbiddenError("仅公司或部门管理员可维护预算配额")
	}
	row, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, mapBudgetQuotaRepoErr(err)
	}
	if row.RootTenantID != perms.RootTenantID {
		return nil, werrors.NewForbiddenError("无权操作其他企业的预算配额")
	}
	switch types.BudgetScopeType(row.ScopeType) {
	case types.BudgetScopeCompany:
		if !perms.IsCompanyAdmin {
			return nil, werrors.NewForbiddenError("仅公司管理员可维护全公司预算配额")
		}
	case types.BudgetScopeDepartment, types.BudgetScopeUser:
		if !perms.IsCompanyAdmin {
			if row.DepartmentTenantID == nil || !uintSliceContains(perms.ManagedDepartmentIDs, *row.DepartmentTenantID) {
				return nil, werrors.NewForbiddenError("无权维护其他部门或非本部门成员的预算配额")
			}
		}
	default:
		return nil, werrors.NewForbiddenError("未知预算作用域")
	}
	return row, nil
}

// Update 更新已有预算配额，支持重置单一上限为 0，并写审计前后快照。
func (s *BudgetQuotaService) Update(
	ctx context.Context, caller types.Caller, id string, in BudgetQuotaUpdateInput,
) (*types.BudgetQuota, error) {
	row, err := s.loadMutable(ctx, caller, id)
	if err != nil {
		return nil, err
	}
	before := cloneBudgetQuota(row)

	if in.MonthlyTokenLimit != nil {
		row.MonthlyTokenLimit = *in.MonthlyTokenLimit
	}
	if in.MonthlyCostLimitMicros != nil {
		row.MonthlyCostLimitMicros = *in.MonthlyCostLimitMicros
	}
	if in.WarnThresholdPercent != nil {
		row.WarnThresholdPercent = *in.WarnThresholdPercent
	}
	if in.OverLimitAction != nil {
		row.OverLimitAction = strings.TrimSpace(*in.OverLimitAction)
	}
	if in.DowngradePoolID != nil {
		row.DowngradePoolID = strings.TrimSpace(*in.DowngradePoolID)
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}

	cleanPoolID, err := s.validateQuotaPayload(
		ctx,
		row.RootTenantID,
		row.MonthlyTokenLimit,
		row.MonthlyCostLimitMicros,
		row.WarnThresholdPercent,
		types.BudgetOverLimitAction(row.OverLimitAction),
		row.DowngradePoolID,
	)
	if err != nil {
		return nil, err
	}
	row.DowngradePoolID = cleanPoolID
	row.UpdatedByUserID = caller.UserID

	if err := s.enforceHierarchyCaps(ctx, row); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, row); err != nil {
		return nil, mapBudgetQuotaRepoErr(err)
	}
	s.invalidateRootCache(row.RootTenantID)
	s.recordBudgetAudit(ctx, caller, types.AuditActionBudgetQuotaUpdated, row, before, row)
	return row, nil
}

// Delete 软删预算配额并写入审计留痕。
func (s *BudgetQuotaService) Delete(ctx context.Context, caller types.Caller, id string) error {
	row, err := s.loadMutable(ctx, caller, id)
	if err != nil {
		return err
	}
	before := cloneBudgetQuota(row)
	if err := s.repo.SoftDelete(ctx, id); err != nil {
		return mapBudgetQuotaRepoErr(err)
	}
	s.invalidateRootCache(row.RootTenantID)
	s.invalidateScopeAlertCache(row.ScopeType, row.ScopeID)
	s.recordBudgetAudit(ctx, caller, types.AuditActionBudgetQuotaDeleted, row, before, nil)
	return nil
}

func cloneBudgetQuotas(rows []*types.BudgetQuota) []*types.BudgetQuota {
	if len(rows) == 0 {
		return []*types.BudgetQuota{}
	}
	out := make([]*types.BudgetQuota, 0, len(rows))
	for _, r := range rows {
		out = append(out, cloneBudgetQuota(r))
	}
	return out
}

func (s *BudgetQuotaService) getEnabledQuotas(ctx context.Context, rootID uint64) ([]*types.BudgetQuota, error) {
	if s.repo == nil || rootID == 0 {
		return nil, nil
	}
	now := s.now()
	ttl := s.effectiveCacheTTL()
	s.cacheMu.RLock()
	rdb := s.redis
	s.cacheMu.RUnlock()

	if rdb != nil {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budgetRedisCacheOpTimeout)
		raw, rErr := rdb.Get(rctx, budgetQuotasCacheKey(rootID)).Bytes()
		cancel()
		if rErr == nil {
			var env redisCachedQuotasEnvelope
			if jErr := json.Unmarshal(raw, &env); jErr == nil && now.UnixMilli() < env.ExpiresAtMs {
				localCopy := cloneBudgetQuotas(env.Rows)
				out := cloneBudgetQuotas(env.Rows)
				s.cacheMu.Lock()
				s.quotasCache[rootID] = cachedBudgetQuotas{
					rows:      localCopy,
					expiresAt: time.UnixMilli(env.ExpiresAtMs),
				}
				s.cacheMu.Unlock()
				return out, nil
			}
			// Authoritative Redis entry expired or unreadable -> evict stale local mirror before DB reload.
			s.cacheMu.Lock()
			delete(s.quotasCache, rootID)
			s.cacheMu.Unlock()
		} else if rErr == redis.Nil {
			// Authoritative Redis miss (e.g. peer replica invalidated) -> evict stale local mirror.
			s.cacheMu.Lock()
			delete(s.quotasCache, rootID)
			s.cacheMu.Unlock()
		} else {
			// Transient Redis error: re-read freshest local fallback AFTER Redis fails.
			s.cacheMu.RLock()
			cached, ok := s.quotasCache[rootID]
			var fallback []*types.BudgetQuota
			if ok && now.Before(cached.expiresAt) {
				fallback = cloneBudgetQuotas(cached.rows)
			}
			s.cacheMu.RUnlock()
			if fallback != nil {
				return fallback, nil
			}
		}
	} else {
		s.cacheMu.RLock()
		cached, ok := s.quotasCache[rootID]
		var hit []*types.BudgetQuota
		if ok && now.Before(cached.expiresAt) {
			hit = cloneBudgetQuotas(cached.rows)
		}
		s.cacheMu.RUnlock()
		if hit != nil {
			return hit, nil
		}
	}

	rows, err := s.repo.ListEnabledByRoot(ctx, rootID)
	if err != nil {
		return nil, err
	}
	localCopy := cloneBudgetQuotas(rows)
	out := cloneBudgetQuotas(rows)
	expAt := now.Add(ttl)

	var payload []byte
	var mErr error
	if rdb != nil {
		payload, mErr = json.Marshal(redisCachedQuotasEnvelope{
			ExpiresAtMs: expAt.UnixMilli(),
			Rows:        localCopy,
		})
	}
	s.cacheMu.Lock()
	s.quotasCache[rootID] = cachedBudgetQuotas{
		rows:      localCopy,
		expiresAt: expAt,
	}
	s.cacheMu.Unlock()

	if rdb != nil && mErr == nil {
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budgetRedisCacheOpTimeout)
		_ = rdb.Set(wctx, budgetQuotasCacheKey(rootID), payload, ttl).Err()
		cancel()
	}
	return out, nil
}

func (s *BudgetQuotaService) getMonthlyUsageCached(
	ctx context.Context,
	rootID uint64,
	scopeType types.BudgetScopeType,
	scopeID string,
) (tokens, costMicros int64, err error) {
	if s.repo == nil || rootID == 0 || scopeID == "" {
		return 0, 0, nil
	}
	now := s.now()
	ttl := s.effectiveCacheTTL()
	monthKey, monthStart, monthEnd := monthWindowFor(now)
	key := usageCacheKey{rootID: rootID, monthKey: monthKey, scopeType: scopeType, scopeID: scopeID}

	s.cacheMu.RLock()
	rdb := s.redis
	s.cacheMu.RUnlock()

	tokField, costField, expField := budgetUsageFields(scopeType, scopeID)
	hashKey := budgetUsageHashKey(rootID, monthKey)
	if rdb != nil {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budgetRedisCacheOpTimeout)
		vals, rErr := rdb.HMGet(rctx, hashKey, tokField, costField, expField).Result()
		cancel()
		if rErr == nil {
			if len(vals) == 3 && vals[0] != nil && vals[1] != nil && vals[2] != nil {
				tokStr, ok1 := vals[0].(string)
				costStr, ok2 := vals[1].(string)
				expStr, ok3 := vals[2].(string)
				if ok1 && ok2 && ok3 {
					tVal, e1 := strconv.ParseInt(tokStr, 10, 64)
					cVal, e2 := strconv.ParseInt(costStr, 10, 64)
					expMs, e3 := strconv.ParseInt(expStr, 10, 64)
					if e1 == nil && e2 == nil && e3 == nil && now.UnixMilli() < expMs {
						s.cacheMu.Lock()
						s.usageCache[key] = cachedMonthlyUsage{
							tokens:     tVal,
							costMicros: cVal,
							expiresAt:  time.UnixMilli(expMs),
						}
						s.cacheMu.Unlock()
						return tVal, cVal, nil
					}
				}
			}
			// Authoritative Redis miss or expired scope -> evict stale local entry before DB reload.
			s.cacheMu.Lock()
			delete(s.usageCache, key)
			s.cacheMu.Unlock()
		} else if rErr == redis.Nil {
			s.cacheMu.Lock()
			delete(s.usageCache, key)
			s.cacheMu.Unlock()
		} else {
			// Transient Redis error: re-read freshest local fallback AFTER Redis fails.
			s.cacheMu.RLock()
			cached, ok := s.usageCache[key]
			s.cacheMu.RUnlock()
			if ok && now.Before(cached.expiresAt) {
				return cached.tokens, cached.costMicros, nil
			}
		}
	} else {
		s.cacheMu.RLock()
		cached, ok := s.usageCache[key]
		s.cacheMu.RUnlock()
		if ok && now.Before(cached.expiresAt) {
			return cached.tokens, cached.costMicros, nil
		}
	}

	switch scopeType {
	case types.BudgetScopeCompany:
		ids, cErr := s.companyTenantIDs(ctx, rootID)
		if cErr != nil {
			return 0, 0, cErr
		}
		tokens, costMicros, err = s.repo.SumMonthlyUsageByTenants(ctx, ids, monthStart, monthEnd)
	case types.BudgetScopeDepartment:
		deptID, parseErr := strconv.ParseUint(scopeID, 10, 64)
		if parseErr != nil || deptID == 0 {
			return 0, 0, nil
		}
		tokens, costMicros, err = s.repo.SumMonthlyUsageByTenants(ctx, []uint64{deptID}, monthStart, monthEnd)
	case types.BudgetScopeUser:
		ids, cErr := s.companyTenantIDs(ctx, rootID)
		if cErr != nil {
			return 0, 0, cErr
		}
		tokens, costMicros, err = s.repo.SumMonthlyUsageByUser(ctx, ids, scopeID, monthStart, monthEnd)
	}
	if err != nil {
		return 0, 0, err
	}

	expAt := now.Add(ttl)
	s.cacheMu.Lock()
	s.usageCache[key] = cachedMonthlyUsage{
		tokens:     tokens,
		costMicros: costMicros,
		expiresAt:  expAt,
	}
	s.cacheMu.Unlock()

	if rdb != nil {
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budgetRedisCacheOpTimeout)
		_ = budgetUsageSeedScript.Run(
			wctx,
			rdb,
			[]string{hashKey},
			tokField,
			costField,
			expField,
			strconv.FormatInt(tokens, 10),
			strconv.FormatInt(costMicros, 10),
			now.UnixMilli(),
			strconv.FormatInt(expAt.UnixMilli(), 10),
			(2 * ttl).Milliseconds(),
		).Err()
		cancel()
	}
	return tokens, costMicros, nil
}

// RecordUsageDelta 消费落库成功后调用：只递增未过期的缓存条目，不增加额外 DB 阻塞。
func (s *BudgetQuotaService) RecordUsageDelta(row *types.LLMUsage) {
	if s == nil || row == nil || row.TenantID == 0 {
		return
	}
	observability.DefaultCollector.RecordLLMCall(int64(row.InputTokens), int64(row.OutputTokens), false)
	deltaTokens := row.InputTokens + row.OutputTokens
	deltaCost := row.EstimatedCostMicros
	reqID := strings.TrimSpace(row.RequestID)

	now := s.now()
	ts := row.CreatedAt
	if ts.IsZero() {
		ts = now
	}
	monthKey, _, _ := monthWindowFor(ts)

	s.cacheMu.RLock()
	cachedScope, ok := s.scopeCache[row.TenantID]
	s.cacheMu.RUnlock()
	rootID := row.TenantID
	if ok && now.Before(cachedScope.expiresAt) {
		rootID = cachedScope.rootID
	} else if s.tenants != nil {
		// 任务229 (PROD-P2-06)：冷启动/缓存过期时回源解析真实根租户，避免部门用量误记或错放。
		resolveCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if resolvedRoot, _, err := s.resolveCallerRootAndDept(resolveCtx, row.TenantID); err == nil && resolvedRoot > 0 {
			rootID = resolvedRoot
		}
		cancel()
	}

	s.cacheMu.Lock()

	targets := []usageCacheKey{
		{rootID: rootID, monthKey: monthKey, scopeType: types.BudgetScopeCompany, scopeID: strconv.FormatUint(rootID, 10)},
	}
	if row.TenantID != rootID {
		targets = append(targets, usageCacheKey{
			rootID: rootID, monthKey: monthKey, scopeType: types.BudgetScopeDepartment, scopeID: strconv.FormatUint(row.TenantID, 10),
		})
	}
	if row.UserID != "" {
		targets = append(targets, usageCacheKey{
			rootID: rootID, monthKey: monthKey, scopeType: types.BudgetScopeUser, scopeID: row.UserID,
		})
	}
	if deltaTokens > 0 || deltaCost > 0 {
		for _, key := range targets {
			if entry, ok := s.usageCache[key]; ok && now.Before(entry.expiresAt) {
				entry.tokens += deltaTokens
				entry.costMicros += deltaCost
				s.usageCache[key] = entry
			}
		}
	}

	// Task 222 / P1-16: Always release any 4000-token inflight reservation BEFORE returning on
	// deltaTokens <= 0 (e.g. failed LLM call, empty refusal, or zero-token abort).
	var reqReservation *inflightReservation
	if reqID != "" {
		if res, ok := s.inflightReqs[reqID]; ok {
			delete(s.inflightReqs, reqID)
			reqReservation = res
		}
	}
	rdb := s.redis
	s.cacheMu.Unlock()

	if rdb != nil && (deltaTokens > 0 || deltaCost > 0) {
		argv := make([]interface{}, 0, 1+len(targets)*5)
		argv = append(argv, now.UnixMilli())
		tokStr := strconv.FormatInt(deltaTokens, 10)
		costStr := strconv.FormatInt(deltaCost, 10)
		for _, t := range targets {
			tf, cf, ef := budgetUsageFields(t.scopeType, t.scopeID)
			argv = append(argv, tf, cf, ef, tokStr, costStr)
		}
		dctx, cancel := context.WithTimeout(context.Background(), budgetRedisCacheOpTimeout)
		_ = budgetUsageDeltaScript.Run(dctx, rdb, []string{budgetUsageHashKey(rootID, monthKey)}, argv...).Err()
		cancel()
	}

	if reqID != "" {
		if reqReservation != nil {
			s.mu.Lock()
			if !s.closed {
				s.wg.Add(1)
				s.mu.Unlock()
				go func(res *inflightReservation) {
					defer s.wg.Done()
					res.release()
				}(reqReservation)
			} else {
				s.mu.Unlock()
			}
		}
		return
	}

	// Only release untracked inflight reservations for user-attributed positive usage;
	// background system jobs (UserID == "") or zero-token rows must never decrement active user reservations.
	if rdb != nil && strings.TrimSpace(row.UserID) != "" && deltaTokens > 0 {
		keys := make([]string, 0, len(targets))
		for _, t := range targets {
			keys = append(keys, budgetInflightKey(t.rootID, t.monthKey, t.scopeType, t.scopeID))
		}
		s.mu.Lock()
		if !s.closed {
			s.wg.Add(1)
			s.mu.Unlock()
			go func(releaseKeys []string) {
				defer s.wg.Done()
				relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				for _, k := range releaseKeys {
					_ = budgetReleaseScript.Run(relCtx, rdb, []string{k}, defaultBudgetPredeductTokens).Err()
				}
			}(keys)
		} else {
			s.mu.Unlock()
		}
	}
}

func (s *BudgetQuotaService) readCurrentInflightTokens(
	ctx context.Context, rootTenantID uint64, monthKey string, scopeType types.BudgetScopeType, scopeID string,
) int64 {
	s.cacheMu.RLock()
	rdb := s.redis
	s.cacheMu.RUnlock()
	if rdb == nil {
		return 0
	}
	v, err := rdb.Get(ctx, budgetInflightKey(rootTenantID, monthKey, scopeType, scopeID)).Int64()
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func (s *BudgetQuotaService) getActiveRequestReservation(reqID string, now time.Time) *inflightReservation {
	if reqID == "" {
		return nil
	}
	s.cacheMu.RLock()
	res := s.inflightReqs[reqID]
	s.cacheMu.RUnlock()
	if res != nil && now.Before(res.expiresAt) {
		return res
	}
	return nil
}

func (s *BudgetQuotaService) registerInflightReservation(
	reqID string, keys []string, now time.Time,
) *inflightReservation {
	cp := append([]string(nil), keys...)
	res := &inflightReservation{
		keys:      cp,
		expiresAt: now.Add(time.Duration(budgetInflightTTLSec) * time.Second),
	}
	res.releaseFn = func() {
		if reqID != "" {
			s.cacheMu.Lock()
			if cur, ok := s.inflightReqs[reqID]; ok && cur == res {
				delete(s.inflightReqs, reqID)
			}
			s.cacheMu.Unlock()
		}
		s.releaseInflightKeys(context.Background(), cp, defaultBudgetPredeductTokens)
	}
	if reqID != "" {
		s.cacheMu.Lock()
		if len(s.inflightReqs) >= maxTrackedInflightRequests {
			for k, v := range s.inflightReqs {
				if v == nil || !now.Before(v.expiresAt) {
					delete(s.inflightReqs, k)
				}
			}
			if len(s.inflightReqs) >= maxTrackedInflightRequests {
				for k := range s.inflightReqs {
					delete(s.inflightReqs, k)
					break
				}
			}
		}
		s.inflightReqs[reqID] = res
		s.cacheMu.Unlock()
	}
	return res
}
func (s *BudgetQuotaService) SetRedisClient(rdb *redis.Client) {
	if s == nil {
		return
	}
	s.cacheMu.Lock()
	s.redis = rdb
	s.cacheMu.Unlock()
}

func budgetInflightKey(rootTenantID uint64, monthKey string, scopeType types.BudgetScopeType, scopeID string) string {
	return budgetInflightKeyPrefix + strconv.FormatUint(rootTenantID, 10) + ":" + monthKey + ":" + string(scopeType) + ":" + scopeID
}

func (s *BudgetQuotaService) tryReserveInflightTokens(
	ctx context.Context, rootTenantID uint64, monthKey string, scopeType types.BudgetScopeType, scopeID string,
	usedTokens, estTokens, limitTokens int64,
) (key string, allowed bool, inflightAfter int64, err error) {
	s.cacheMu.RLock()
	rdb := s.redis
	s.cacheMu.RUnlock()
	if rdb == nil {
		return "", false, 0, errors.New("redis not configured")
	}
	key = budgetInflightKey(rootTenantID, monthKey, scopeType, scopeID)
	res, runErr := budgetReserveScript.Run(
		ctx, rdb, []string{key},
		usedTokens, estTokens, limitTokens, budgetInflightTTLSec,
	).Int64Slice()
	if runErr != nil || len(res) < 2 {
		return key, false, 0, fmt.Errorf("budget prededuct redis failed: %w", runErr)
	}
	return key, res[0] == 1, res[1], nil
}

func (s *BudgetQuotaService) releaseInflightKeys(ctx context.Context, keys []string, estTokens int64) {
	if len(keys) == 0 {
		return
	}
	s.cacheMu.RLock()
	rdb := s.redis
	s.cacheMu.RUnlock()
	if rdb == nil {
		return
	}
	relCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	for _, k := range keys {
		_ = budgetReleaseScript.Run(relCtx, rdb, []string{k}, estTokens).Err()
	}
}

func computeQuotaProgress(q *types.BudgetQuota, usedTokens, usedCost int64) (pct int, hitWarn, hitLimit bool) {
	if q == nil {
		return 0, false, false
	}
	warnPct := q.WarnThresholdPercent
	if warnPct <= 0 || warnPct >= 100 {
		warnPct = defaultBudgetWarnPct
	}
	if q.MonthlyTokenLimit > 0 {
		tp := int((usedTokens * 100) / q.MonthlyTokenLimit)
		if tp > pct {
			pct = tp
		}
		if usedTokens*100 >= q.MonthlyTokenLimit*int64(warnPct) {
			hitWarn = true
		}
		if usedTokens >= q.MonthlyTokenLimit {
			hitLimit = true
		}
	}
	if q.MonthlyCostLimitMicros > 0 {
		cp := int((usedCost * 100) / q.MonthlyCostLimitMicros)
		if cp > pct {
			pct = cp
		}
		if usedCost*100 >= q.MonthlyCostLimitMicros*int64(warnPct) {
			hitWarn = true
		}
		if usedCost >= q.MonthlyCostLimitMicros {
			hitLimit = true
		}
	}
	return pct, hitWarn, hitLimit
}

func quotaMatchesCaller(q *types.BudgetQuota, rootID, deptID uint64, userID string) bool {
	if q == nil || !q.Enabled {
		return false
	}
	switch types.BudgetScopeType(q.ScopeType) {
	case types.BudgetScopeCompany:
		return q.ScopeID == strconv.FormatUint(rootID, 10)
	case types.BudgetScopeDepartment:
		return deptID != 0 && q.ScopeID == strconv.FormatUint(deptID, 10)
	case types.BudgetScopeUser:
		return userID != "" && q.ScopeID == userID
	default:
		return false
	}
}

func budgetScopeLabelCN(scope types.BudgetScopeType) string {
	switch scope {
	case types.BudgetScopeCompany:
		return "公司月度预算"
	case types.BudgetScopeDepartment:
		return "部门月度预算"
	case types.BudgetScopeUser:
		return "个人月度预算"
	default:
		return "月度预算"
	}
}

// Evaluate 在问答或模型解析入口执行零阻塞预算判定：
//   - 未配任何启用配额：立即返回空放行（零额外开销）；
//   - 达 80%：触发异步一次性月度告警事件落库与站内/IM 推送（同月同档不重复）；
//   - 达 100%：按 block > downgrade_pool > warn_only 生效最严策略。
func (s *BudgetQuotaService) Evaluate(
	ctx context.Context, caller types.Caller,
) (*types.BudgetDecision, error) {
	if s == nil || s.repo == nil || caller.UserID == "" || caller.TenantID == 0 {
		return &types.BudgetDecision{}, nil
	}
	rootID, deptID, err := s.resolveCallerRootAndDept(ctx, caller.TenantID)
	if err != nil {
		// 判定通道故障绝不让正常问答挂死：记日志后放行。
		logger.Warnf(ctx, "finops evaluate resolve root failed: %v", err)
		return &types.BudgetDecision{}, nil
	}
	quotas, err := s.getEnabledQuotas(ctx, rootID)
	if err != nil {
		logger.Warnf(ctx, "finops evaluate load quotas failed: %v", err)
		return &types.BudgetDecision{}, nil
	}
	if len(quotas) == 0 {
		return &types.BudgetDecision{}, nil
	}

	now := s.now()
	monthKey, _, _ := monthWindowFor(now)
	reqID, _ := types.RequestIDFromContext(ctx)
	reqID = strings.TrimSpace(reqID)
	existingRes := s.getActiveRequestReservation(reqID, now)

	var bestDecision *types.BudgetDecision
	bestStrictness := -1
	var reservedKeys []string

	for _, q := range quotas {
		if !quotaMatchesCaller(q, rootID, deptID, caller.UserID) {
			continue
		}
		usedTokens, usedCost, uErr := s.getMonthlyUsageCached(
			ctx, rootID, types.BudgetScopeType(q.ScopeType), q.ScopeID,
		)
		if uErr != nil {
			logger.Warnf(ctx, "finops evaluate usage query failed: %v", uErr)
			continue
		}
		effectiveTokens := usedTokens
		action := types.BudgetOverLimitAction(q.OverLimitAction)
		// #6：仅 block 策略走 Redis 原子在途预扣，防 20s 缓存窗口内高并发超跑；Redis 异常自动 fail-open 走缓存值。
		// 同一 request_id 在单轮请求内若已完成预扣则只读复用当前在途值，避免 handler -> service -> model 重复预扣。
		if action == types.BudgetActionBlock && q.MonthlyTokenLimit > 0 {
			if existingRes != nil {
				curInflight := s.readCurrentInflightTokens(ctx, rootID, monthKey, types.BudgetScopeType(q.ScopeType), q.ScopeID)
				priorInflight := curInflight - defaultBudgetPredeductTokens
				if priorInflight < 0 {
					priorInflight = 0
				}
				effectiveTokens = usedTokens + priorInflight
			} else {
				rKey, allowed, inflightAfter, rErr := s.tryReserveInflightTokens(
					ctx, rootID, monthKey, types.BudgetScopeType(q.ScopeType), q.ScopeID,
					usedTokens, defaultBudgetPredeductTokens, q.MonthlyTokenLimit,
				)
				if rErr == nil {
					if allowed {
						reservedKeys = append(reservedKeys, rKey)
						// 放行本次请求时以扣前在途量参与进度判定，避免恰好压线放行的请求被二次误判阻断。
						priorInflight := inflightAfter - defaultBudgetPredeductTokens
						if priorInflight < 0 {
							priorInflight = 0
						}
						effectiveTokens = usedTokens + priorInflight
					} else {
						effectiveTokens = usedTokens + inflightAfter
					}
				}
			}
		}
		pct, hitWarn, hitLimit := computeQuotaProgress(q, effectiveTokens, usedCost)
		if hitWarn {
			s.dispatchMonthlyAlertAsync(ctx, q, caller, monthKey, effectiveTokens, usedCost, pct)
		}
		if !hitLimit {
			continue
		}
		strict := types.EffectiveBudgetActionStrictness(action)
		if strict > bestStrictness || (strict == bestStrictness && bestDecision != nil && pct > bestDecision.UsagePercent) {
			bestStrictness = strict
			d := &types.BudgetDecision{
				Action:          action,
				ScopeType:       types.BudgetScopeType(q.ScopeType),
				ScopeID:         q.ScopeID,
				UsagePercent:    pct,
				UsedTokens:      effectiveTokens,
				LimitTokens:     q.MonthlyTokenLimit,
				UsedCostMicros:  usedCost,
				LimitCostMicros: q.MonthlyCostLimitMicros,
			}
			label := budgetScopeLabelCN(d.ScopeType)
			switch action {
			case types.BudgetActionBlock:
				d.Blocked = true
				d.Message = fmt.Sprintf(
					"当月 %s 已达到或超出配额上限（当前使用率 %d%%），已触发预算阻断策略，暂无法继续发起问答，请联系管理员调整月度预算。",
					label, pct,
				)
			case types.BudgetActionDowngradePool:
				d.DowngradePoolID = q.DowngradePoolID
				d.WarningHeader = url.PathEscape(
					fmt.Sprintf("当月 %s 已达 %d%%，已自动切换至轻量备用模型池继续服务。", label, pct),
				)
			case types.BudgetActionWarnOnly:
				d.WarningHeader = url.PathEscape(
					fmt.Sprintf("当月 %s 已达 %d%%（仅告警放行），请注意控制用量。", label, pct),
				)
			}
			bestDecision = d
		}
	}

	// 任务203/R1-#1：仅当最终决策为 Blocked（HTTP 429 拒绝放行，不会进入下游 LLM 结算）时，
	// 立即回滚本次循环已在父级作用域预扣成功的 reservedKeys，杜绝多档配额连坐泄漏；
	// 放行路径保留在途预留直至首笔 RecordUsageDelta 结算或请求收尾 ReleaseInflight() 幂等释放。
	if bestDecision != nil && bestDecision.Blocked {
		if len(reservedKeys) > 0 {
			s.releaseInflightKeys(ctx, reservedKeys, defaultBudgetPredeductTokens)
		}
		return bestDecision, nil
	}

	if bestDecision == nil {
		bestDecision = &types.BudgetDecision{}
	}
	if existingRes != nil {
		bestDecision.Release = existingRes.release
	} else if len(reservedKeys) > 0 {
		res := s.registerInflightReservation(reqID, reservedKeys, now)
		bestDecision.Release = res.release
	}
	return bestDecision, nil
}

func (s *BudgetQuotaService) dispatchMonthlyAlertAsync(
	ctx context.Context,
	quota *types.BudgetQuota,
	caller types.Caller,
	monthKey string,
	usedTokens, usedCost int64,
	pct int,
) {
	if s == nil || quota == nil || s.repo == nil {
		return
	}
	threshold := quota.WarnThresholdPercent
	if threshold <= 0 || threshold >= 100 {
		threshold = defaultBudgetWarnPct
	}
	dedupKey := alertDedupKey{
		rootTenantID: quota.RootTenantID,
		scopeType:    quota.ScopeType,
		scopeID:      quota.ScopeID,
		monthKey:     monthKey,
		threshold:    threshold,
	}
	s.cacheMu.RLock()
	_, already := s.alertedMem[dedupKey]
	s.cacheMu.RUnlock()
	if already {
		return
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()

	quotaCopy := cloneBudgetQuota(quota)
	bgCtx := context.WithoutCancel(ctx)
	go func() {
		defer s.wg.Done()
		channels := "in_app"
		if s.alerter != nil {
			channels = "in_app,im"
		}
		evt := &types.BudgetAlertEvent{
			QuotaID:          quotaCopy.ID,
			RootTenantID:     quotaCopy.RootTenantID,
			ScopeType:        quotaCopy.ScopeType,
			ScopeID:          quotaCopy.ScopeID,
			MonthKey:         monthKey,
			Threshold:        threshold,
			UsedTokens:       usedTokens,
			UsedCostMicros:   usedCost,
			LimitTokens:      quotaCopy.MonthlyTokenLimit,
			LimitCostMicros:  quotaCopy.MonthlyCostLimitMicros,
			NotifiedChannels: channels,
		}
		inserted, err := s.repo.TryInsertAlertEvent(bgCtx, evt)
		if err != nil {
			logger.Warnf(bgCtx, "finops alert dedup insert failed: %v", err)
			return
		}
		// 无论是本节点抢先写入还是库里已存在同月同档告警，本进程都不再重复触发。
		s.cacheMu.Lock()
		s.alertedMem[dedupKey] = struct{}{}
		s.cacheMu.Unlock()
		if !inserted {
			return
		}

		label := budgetScopeLabelCN(types.BudgetScopeType(quotaCopy.ScopeType))
		title := fmt.Sprintf("FinOps 月度预算预警（%s 达 %d%%）", label, pct)
		body := fmt.Sprintf(
			"%s %s 本月用量已达到预警线（阈值 %d%%，当前 %d%%）。Token：%d / %d，费用：%d / %d 微元。超限策略：%s。",
			monthKey, label, threshold, pct,
			usedTokens, quotaCopy.MonthlyTokenLimit,
			usedCost, quotaCopy.MonthlyCostLimitMicros,
			quotaCopy.OverLimitAction,
		)
		s.deliverAlertNotifications(bgCtx, quotaCopy, caller, title, body, evt)
	}()
}

func (s *BudgetQuotaService) deliverAlertNotifications(
	ctx context.Context,
	quota *types.BudgetQuota,
	caller types.Caller,
	title, body string,
	evt *types.BudgetAlertEvent,
) {
	if s.notices != nil {
		recipients, notifyTenantID := s.resolveAlertRecipients(ctx, quota, caller)
		for _, uid := range recipients {
			s.notices.Notify(ctx, &types.Notification{
				TenantID:   notifyTenantID,
				UserID:     uid,
				Kind:       types.NotificationBudgetWarning,
				Title:      title,
				Body:       body,
				Link:       "/platform/operations",
				SourceType: "budget_quota",
				SourceID:   quota.ID,
			})
		}
	}
	if s.alerter != nil {
		if err := s.alerter.AlertBudgetWarning(ctx, title, body); err != nil {
			logger.Warnf(ctx, "finops IM alert push failed (quota=%s event=%s): %v", quota.ID, evt.ID, err)
		}
	}
}

func (s *BudgetQuotaService) resolveAlertRecipients(
	ctx context.Context, quota *types.BudgetQuota, caller types.Caller,
) ([]string, uint64) {
	seen := make(map[string]bool)
	var out []string
	addUser := func(uid string) {
		if uid != "" && !seen[uid] {
			seen[uid] = true
			out = append(out, uid)
		}
	}

	targetTenantID := quota.RootTenantID
	switch types.BudgetScopeType(quota.ScopeType) {
	case types.BudgetScopeCompany:
		if s.members != nil {
			if rows, err := s.members.ListByTenant(ctx, quota.RootTenantID); err == nil {
				for _, m := range rows {
					if m != nil && (m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
						addUser(m.UserID)
					}
				}
			}
		}
	case types.BudgetScopeDepartment:
		if quota.DepartmentTenantID != nil && *quota.DepartmentTenantID != 0 {
			targetTenantID = *quota.DepartmentTenantID
			if s.members != nil {
				if rows, err := s.members.ListByTenant(ctx, targetTenantID); err == nil {
					for _, m := range rows {
						if m != nil && (m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
							addUser(m.UserID)
						}
					}
				}
			}
		}
	case types.BudgetScopeUser:
		addUser(quota.ScopeID)
		if quota.DepartmentTenantID != nil && *quota.DepartmentTenantID != 0 {
			targetTenantID = *quota.DepartmentTenantID
		} else if caller.TenantID != 0 {
			targetTenantID = caller.TenantID
		}
	}
	if len(out) == 0 && caller.UserID != "" {
		addUser(caller.UserID)
	}
	return out, targetTenantID
}

// List 返回管理员可见的三层预算配额（含本月实时使用与操作权限）。
func (s *BudgetQuotaService) List(
	ctx context.Context, caller types.Caller,
) (*BudgetQuotaListResult, error) {
	if s.repo == nil {
		return nil, werrors.NewInternalServerError("预算仓储未初始化")
	}
	perms, err := s.resolveManagePermissions(ctx, caller)
	if err != nil {
		return nil, err
	}
	if !perms.CanManageCompany && !perms.CanManageDepartment {
		return nil, werrors.NewForbiddenError("仅公司或部门管理员可查看预算配额管理")
	}
	rows, err := s.repo.ListByRoot(ctx, perms.RootTenantID, perms.ManagedDepartmentIDs, perms.IsCompanyAdmin)
	if err != nil {
		return nil, err
	}

	monthKey, _, _ := monthWindowFor(s.now())
	deptNames, userNames, poolNames := s.loadQuotaDisplayLookups(ctx, perms.RootTenantID, rows)
	views := make([]*BudgetQuotaView, 0, len(rows))
	for _, r := range rows {
		usedTokens, usedCost, uErr := s.getMonthlyUsageCached(
			ctx, perms.RootTenantID, types.BudgetScopeType(r.ScopeType), r.ScopeID,
		)
		if uErr != nil {
			logger.Warnf(ctx, "[budget] list usage lookup failed scope=%s/%s: %v", r.ScopeType, r.ScopeID, uErr)
		}
		pct, hitWarn, hitLimit := computeQuotaProgress(r, usedTokens, usedCost)
		status := "normal"
		if !r.Enabled {
			status = "disabled"
		} else if hitLimit {
			status = "exceeded"
		} else if hitWarn {
			status = "warning"
		}
		var scopeName string
		switch types.BudgetScopeType(r.ScopeType) {
		case types.BudgetScopeCompany:
			scopeName = deptNames[r.RootTenantID]
			if scopeName == "" {
				scopeName = "全公司"
			}
		case types.BudgetScopeDepartment:
			did, _ := strconv.ParseUint(r.ScopeID, 10, 64)
			scopeName = deptNames[did]
			if scopeName == "" {
				scopeName = "部门 #" + r.ScopeID
			}
		case types.BudgetScopeUser:
			scopeName = userNames[r.ScopeID]
			if scopeName == "" {
				scopeName = r.ScopeID
			}
		}
		deptName := ""
		if r.DepartmentTenantID != nil {
			deptName = deptNames[*r.DepartmentTenantID]
		}
		views = append(views, &BudgetQuotaView{
			ID:                     r.ID,
			RootTenantID:           r.RootTenantID,
			ScopeType:              r.ScopeType,
			ScopeID:                r.ScopeID,
			ScopeName:              scopeName,
			DepartmentTenantID:     r.DepartmentTenantID,
			DepartmentName:         deptName,
			MonthlyTokenLimit:      r.MonthlyTokenLimit,
			MonthlyCostLimitMicros: r.MonthlyCostLimitMicros,
			WarnThresholdPercent:   r.WarnThresholdPercent,
			OverLimitAction:        r.OverLimitAction,
			DowngradePoolID:        r.DowngradePoolID,
			DowngradePoolName:      poolNames[r.DowngradePoolID],
			Enabled:                r.Enabled,
			UsedTokens:             usedTokens,
			UsedCostMicros:         usedCost,
			UsagePercent:           pct,
			Status:                 status,
			CreatedAt:              r.CreatedAt.Format(time.RFC3339),
			UpdatedAt:              r.UpdatedAt.Format(time.RFC3339),
		})
	}

	alerts, alertErr := s.repo.ListAlertEvents(ctx, perms.RootTenantID, monthKey, 50)
	if alertErr != nil {
		logger.Warnf(ctx, "[budget] list alert events failed root=%d month=%s: %v", perms.RootTenantID, monthKey, alertErr)
	}
	if !perms.IsCompanyAdmin {
		filteredAlerts := make([]*types.BudgetAlertEvent, 0, len(alerts))
		for _, a := range alerts {
			if a.ScopeType == string(types.BudgetScopeDepartment) {
				did, _ := strconv.ParseUint(a.ScopeID, 10, 64)
				if uintSliceContains(perms.ManagedDepartmentIDs, did) {
					filteredAlerts = append(filteredAlerts, a)
				}
			} else if a.ScopeType == string(types.BudgetScopeUser) {
				for _, q := range rows {
					if q.ID == a.QuotaID {
						filteredAlerts = append(filteredAlerts, a)
						break
					}
				}
			}
		}
		alerts = filteredAlerts
	}
	if alerts == nil {
		alerts = []*types.BudgetAlertEvent{}
	}

	return &BudgetQuotaListResult{
		MonthKey:    monthKey,
		Items:       views,
		Alerts:      alerts,
		Permissions: perms,
	}, nil
}

func (s *BudgetQuotaService) loadQuotaDisplayLookups(
	ctx context.Context, rootID uint64, rows []*types.BudgetQuota,
) (deptNames map[uint64]string, userNames map[string]string, poolNames map[string]string) {
	deptNames = make(map[uint64]string)
	userNames = make(map[string]string)
	poolNames = make(map[string]string)

	if s.tenants != nil {
		if root, err := s.tenants.GetTenantByID(ctx, rootID); err == nil && root != nil {
			deptNames[root.ID] = root.Name
		}
		if children, err := s.tenants.ListChildTenants(ctx, rootID); err == nil {
			for _, ch := range children {
				if ch != nil {
					deptNames[ch.ID] = ch.Name
				}
			}
		}
	}
	if s.users != nil && len(rows) > 0 {
		var uids []string
		for _, r := range rows {
			if r.ScopeType == string(types.BudgetScopeUser) && r.ScopeID != "" {
				uids = append(uids, r.ScopeID)
			}
		}
		if len(uids) > 0 {
			if byID, err := s.users.GetUsersByIDs(ctx, uids); err == nil {
				for uid, u := range byID {
					if u == nil {
						continue
					}
					if u.Username != "" {
						userNames[uid] = u.Username
					} else {
						userNames[uid] = u.Email
					}
				}
			}
		}
	}
	if s.pools != nil {
		if pools, err := s.pools.List(ctx, rootID, types.ModelTypeKnowledgeQA); err == nil {
			for _, p := range pools {
				if p != nil {
					poolNames[p.ID] = p.Name
				}
			}
		}
	}
	return deptNames, userNames, poolNames
}

// ListDowngradePools 返回管理员可选用的降级备用对话池列表（含启用成员数）。
func (s *BudgetQuotaService) ListDowngradePools(
	ctx context.Context, caller types.Caller,
) ([]*BudgetDowngradePoolOption, error) {
	perms, err := s.resolveManagePermissions(ctx, caller)
	if err != nil {
		return nil, err
	}
	if !perms.CanManageCompany && !perms.CanManageDepartment {
		return nil, werrors.NewForbiddenError("仅公司或部门管理员可查看降级模型池")
	}
	if s.pools == nil {
		return []*BudgetDowngradePoolOption{}, nil
	}
	pools, err := s.pools.List(ctx, perms.RootTenantID, types.ModelTypeKnowledgeQA)
	if err != nil {
		return nil, err
	}
	out := make([]*BudgetDowngradePoolOption, 0, len(pools))
	for _, p := range pools {
		if p == nil || !p.Enabled {
			continue
		}
		members, mErr := s.pools.Members(ctx, p.ID)
		if mErr != nil {
			continue
		}
		cnt := 0
		for _, m := range members {
			if m != nil && m.Enabled {
				cnt++
			}
		}
		if cnt > 0 {
			out = append(out, &BudgetDowngradePoolOption{
				ID:                 p.ID,
				Name:               p.Name,
				EnabledMemberCount: cnt,
			})
		}
	}
	return out, nil
}

// GetMyStatus 返回当前登录员工可见的「我的本月预算配额」只读状态（任何登录成员可用）。
func (s *BudgetQuotaService) GetMyStatus(
	ctx context.Context, caller types.Caller,
) (*MyBudgetStatusResult, error) {
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	rootID, deptID, err := s.resolveCallerRootAndDept(ctx, caller.TenantID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	monthKey, _, _ := monthWindowFor(now)
	personalTokens, personalCost, err := s.getMonthlyUsageCached(ctx, rootID, types.BudgetScopeUser, caller.UserID)
	if err != nil {
		return nil, err
	}
	res := &MyBudgetStatusResult{
		MonthKey:       monthKey,
		PersonalTokens: personalTokens,
		PersonalCost:   personalCost,
		OverallStatus:  "unlimited",
		Quotas:         []*MyBudgetQuotaItem{},
	}
	quotas, err := s.getEnabledQuotas(ctx, rootID)
	if err != nil {
		return nil, err
	}

	deptNames := map[uint64]string{}
	if s.tenants != nil {
		if root, tErr := s.tenants.GetTenantByID(ctx, rootID); tErr == nil && root != nil {
			deptNames[rootID] = root.Name
		}
		if deptID != 0 {
			if dept, tErr := s.tenants.GetTenantByID(ctx, deptID); tErr == nil && dept != nil {
				deptNames[deptID] = dept.Name
			}
		}
	}

	bestStrict := -1
	for _, q := range quotas {
		if !quotaMatchesCaller(q, rootID, deptID, caller.UserID) {
			continue
		}
		usedTokens, usedCost, uErr := s.getMonthlyUsageCached(ctx, rootID, types.BudgetScopeType(q.ScopeType), q.ScopeID)
		if uErr != nil {
			return nil, uErr
		}
		pct, hitWarn, hitLimit := computeQuotaProgress(q, usedTokens, usedCost)
		status := "normal"
		if hitLimit {
			status = "exceeded"
			res.OverallStatus = "exceeded"
			strict := types.EffectiveBudgetActionStrictness(types.BudgetOverLimitAction(q.OverLimitAction))
			if strict > bestStrict {
				bestStrict = strict
				res.EffectiveAction = q.OverLimitAction
			}
		} else if hitWarn {
			status = "warning"
			if res.OverallStatus != "exceeded" {
				res.OverallStatus = "warning"
			}
		} else if res.OverallStatus == "unlimited" {
			res.OverallStatus = "normal"
		}
		if pct > res.HighestPercent {
			res.HighestPercent = pct
		}
		scopeName := ""
		switch types.BudgetScopeType(q.ScopeType) {
		case types.BudgetScopeCompany:
			scopeName = deptNames[rootID]
			if scopeName == "" {
				scopeName = "全公司"
			}
		case types.BudgetScopeDepartment:
			scopeName = deptNames[deptID]
			if scopeName == "" {
				scopeName = "本部门"
			}
		case types.BudgetScopeUser:
			scopeName = "个人"
		}
		res.Quotas = append(res.Quotas, &MyBudgetQuotaItem{
			ScopeType:              q.ScopeType,
			ScopeName:              scopeName,
			MonthlyTokenLimit:      q.MonthlyTokenLimit,
			MonthlyCostLimitMicros: q.MonthlyCostLimitMicros,
			UsedTokens:             usedTokens,
			UsedCostMicros:         usedCost,
			UsagePercent:           pct,
			WarnThresholdPercent:   q.WarnThresholdPercent,
			OverLimitAction:        q.OverLimitAction,
			Status:                 status,
		})
	}
	res.HasQuota = len(res.Quotas) > 0
	return res, nil
}
