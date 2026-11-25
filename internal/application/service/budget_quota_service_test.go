package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type fakeBudgetQuotaStore struct {
	mu      sync.Mutex
	quotas  map[string]*types.BudgetQuota
	alerts  map[string]*types.BudgetAlertEvent
	usages  []*types.LLMUsage
	sumErr  error
	seq     int
	sumHits int
}

func newFakeBudgetQuotaStore() *fakeBudgetQuotaStore {
	return &fakeBudgetQuotaStore{
		quotas: make(map[string]*types.BudgetQuota),
		alerts: make(map[string]*types.BudgetAlertEvent),
	}
}

func (f *fakeBudgetQuotaStore) Create(_ context.Context, row *types.BudgetQuota) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, q := range f.quotas {
		if !q.DeletedAt.Valid && q.RootTenantID == row.RootTenantID &&
			q.ScopeType == row.ScopeType && q.ScopeID == row.ScopeID {
			return repository.ErrBudgetQuotaDuplicate
		}
	}
	f.seq++
	if row.ID == "" {
		row.ID = "bq-" + string(rune('a'+f.seq))
	}
	now := time.Now()
	row.CreatedAt = now
	row.UpdatedAt = now
	f.quotas[row.ID] = cloneBudgetQuota(row)
	return nil
}

func (f *fakeBudgetQuotaStore) Update(_ context.Context, row *types.BudgetQuota) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.quotas[row.ID]; !ok {
		return repository.ErrBudgetQuotaNotFound
	}
	row.UpdatedAt = time.Now()
	f.quotas[row.ID] = cloneBudgetQuota(row)
	return nil
}

func (f *fakeBudgetQuotaStore) SoftDelete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	q, ok := f.quotas[id]
	if !ok || q.DeletedAt.Valid {
		return repository.ErrBudgetQuotaNotFound
	}
	delete(f.quotas, id)
	return nil
}

func (f *fakeBudgetQuotaStore) GetByID(_ context.Context, id string) (*types.BudgetQuota, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q, ok := f.quotas[id]
	if !ok {
		return nil, repository.ErrBudgetQuotaNotFound
	}
	return cloneBudgetQuota(q), nil
}

func (f *fakeBudgetQuotaStore) GetByScope(
	_ context.Context, rootTenantID uint64, scopeType types.BudgetScopeType, scopeID string,
) (*types.BudgetQuota, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, q := range f.quotas {
		if q.RootTenantID == rootTenantID && q.ScopeType == string(scopeType) && q.ScopeID == scopeID {
			return cloneBudgetQuota(q), nil
		}
	}
	return nil, nil
}

func (f *fakeBudgetQuotaStore) ListByRoot(
	_ context.Context, rootTenantID uint64, departmentIDs []uint64, includeCompany bool,
) ([]*types.BudgetQuota, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*types.BudgetQuota
	for _, q := range f.quotas {
		if q.RootTenantID != rootTenantID {
			continue
		}
		if includeCompany || (q.DepartmentTenantID != nil && uintSliceContains(departmentIDs, *q.DepartmentTenantID)) {
			out = append(out, cloneBudgetQuota(q))
		}
	}
	return out, nil
}

func (f *fakeBudgetQuotaStore) ListEnabledByRoot(_ context.Context, rootTenantID uint64) ([]*types.BudgetQuota, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*types.BudgetQuota
	for _, q := range f.quotas {
		if q.RootTenantID == rootTenantID && q.Enabled {
			out = append(out, cloneBudgetQuota(q))
		}
	}
	return out, nil
}

func (f *fakeBudgetQuotaStore) TryInsertAlertEvent(_ context.Context, evt *types.BudgetAlertEvent) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := evt.ScopeType + ":" + evt.ScopeID + ":" + evt.MonthKey + ":" + string(rune(evt.Threshold))
	if _, exists := f.alerts[key]; exists {
		return false, nil
	}
	f.seq++
	if evt.ID == "" {
		evt.ID = "alert-" + string(rune('a'+f.seq))
	}
	evtCopy := *evt
	f.alerts[key] = &evtCopy
	return true, nil
}

func (f *fakeBudgetQuotaStore) ListAlertEvents(
	_ context.Context, rootTenantID uint64, monthKey string, _ int,
) ([]*types.BudgetAlertEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*types.BudgetAlertEvent
	for _, a := range f.alerts {
		if a.RootTenantID == rootTenantID && (monthKey == "" || a.MonthKey == monthKey) {
			cp := *a
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeBudgetQuotaStore) SumMonthlyUsageByTenants(
	_ context.Context, tenantIDs []uint64, since, until time.Time,
) (int64, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sumHits++
	if f.sumErr != nil {
		return 0, 0, f.sumErr
	}
	var toks, cost int64
	for _, u := range f.usages {
		if uintSliceContains(tenantIDs, u.TenantID) && !u.CreatedAt.Before(since) && u.CreatedAt.Before(until) {
			toks += u.InputTokens + u.OutputTokens
			cost += u.EstimatedCostMicros
		}
	}
	return toks, cost, nil
}

func (f *fakeBudgetQuotaStore) SumMonthlyUsageByUser(
	_ context.Context, tenantIDs []uint64, userID string, since, until time.Time,
) (int64, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sumHits++
	if f.sumErr != nil {
		return 0, 0, f.sumErr
	}
	var toks, cost int64
	for _, u := range f.usages {
		if uintSliceContains(tenantIDs, u.TenantID) && u.UserID == userID && !u.CreatedAt.Before(since) && u.CreatedAt.Before(until) {
			toks += u.InputTokens + u.OutputTokens
			cost += u.EstimatedCostMicros
		}
	}
	return toks, cost, nil
}

type fakeBudgetTenantLookup struct {
	tenants map[uint64]*types.Tenant
}

func (f *fakeBudgetTenantLookup) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if t, ok := f.tenants[id]; ok {
		return t, nil
	}
	return nil, errors.New("tenant not found")
}

func (f *fakeBudgetTenantLookup) ListChildTenants(_ context.Context, parentID uint64) ([]*types.Tenant, error) {
	var out []*types.Tenant
	for _, t := range f.tenants {
		if t.ParentID != nil && *t.ParentID == parentID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeBudgetTenantLookup) ListTenants(_ context.Context) ([]*types.Tenant, error) {
	var out []*types.Tenant
	for _, t := range f.tenants {
		out = append(out, t)
	}
	return out, nil
}

type fakeBudgetMemberLookup struct {
	byUser map[string][]*types.TenantMember
}

func (f *fakeBudgetMemberLookup) GetMembership(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	for _, m := range f.byUser[userID] {
		if m.TenantID == tenantID {
			return m, nil
		}
	}
	return nil, nil
}

func (f *fakeBudgetMemberLookup) ListByUser(_ context.Context, userID string) ([]*types.TenantMember, error) {
	return f.byUser[userID], nil
}

func (f *fakeBudgetMemberLookup) ListByTenant(_ context.Context, tenantID uint64) ([]*types.TenantMember, error) {
	var out []*types.TenantMember
	for _, list := range f.byUser {
		for _, m := range list {
			if m.TenantID == tenantID {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

type fakeBudgetPoolLookup struct {
	pools   map[string]*types.ModelPool
	members map[string][]*types.ModelPoolMember
}

func (f *fakeBudgetPoolLookup) List(_ context.Context, tenantID uint64, modelType types.ModelType) ([]*types.ModelPool, error) {
	var out []*types.ModelPool
	for _, p := range f.pools {
		if p.TenantID == tenantID && (modelType == "" || p.ModelType == modelType) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeBudgetPoolLookup) Get(_ context.Context, tenantID uint64, id string) (*types.ModelPool, error) {
	p, ok := f.pools[id]
	if !ok || p.TenantID != tenantID {
		return nil, errors.New("pool not found")
	}
	return p, nil
}

func (f *fakeBudgetPoolLookup) Members(_ context.Context, poolID string) ([]*types.ModelPoolMember, error) {
	return f.members[poolID], nil
}

type fakeBudgetAudit struct {
	interfaces.AuditLogService
	mu      sync.Mutex
	entries []*types.AuditLog
}

func (f *fakeBudgetAudit) Log(_ context.Context, entry *types.AuditLog) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries = append(f.entries, entry)
	return nil
}

type fakeBudgetNotifier struct {
	mu    sync.Mutex
	items []*types.Notification
}

func (f *fakeBudgetNotifier) Notify(_ context.Context, n *types.Notification) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = append(f.items, n)
}

type fakeBudgetIMAlerter struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeBudgetIMAlerter) AlertBudgetWarning(_ context.Context, title, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, title)
	return nil
}

func newTestBudgetQuotaSvc() (*BudgetQuotaService, *fakeBudgetQuotaStore, *fakeBudgetAudit, *fakeBudgetNotifier, *fakeBudgetIMAlerter) {
	rootID := uint64(1)
	store := newFakeBudgetQuotaStore()
	audit := &fakeBudgetAudit{}
	notices := &fakeBudgetNotifier{}
	imAlerter := &fakeBudgetIMAlerter{}
	tenants := &fakeBudgetTenantLookup{tenants: map[uint64]*types.Tenant{
		1:  {ID: 1, Name: "总公司", Status: "active"},
		11: {ID: 11, Name: "研发部", ParentID: &rootID, Status: "active"},
		12: {ID: 12, Name: "财务部", ParentID: &rootID, Status: "active"},
	}}
	members := &fakeBudgetMemberLookup{byUser: map[string][]*types.TenantMember{
		"admin":    {{UserID: "admin", TenantID: 1, Role: types.TenantRoleOwner}},
		"zhangsan": {{UserID: "zhangsan", TenantID: 11, Role: types.TenantRoleAdmin}},
		"lisi":     {{UserID: "lisi", TenantID: 11, Role: types.TenantRoleViewer}},
		"wangwu":   {{UserID: "wangwu", TenantID: 12, Role: types.TenantRoleContributor}},
	}}
	pools := &fakeBudgetPoolLookup{
		pools: map[string]*types.ModelPool{
			"pool-lite":  {ID: "pool-lite", TenantID: 1, Name: "轻量备池", ModelType: types.ModelTypeKnowledgeQA, Enabled: true},
			"pool-empty": {ID: "pool-empty", TenantID: 1, Name: "空池", ModelType: types.ModelTypeKnowledgeQA, Enabled: true},
		},
		members: map[string][]*types.ModelPoolMember{
			"pool-lite": {{ID: "pm-1", PoolID: "pool-lite", ModelID: "m-lite-1", Enabled: true}},
		},
	}
	svc := newBudgetQuotaServiceForTest(store, tenants, members, nil, pools, audit, notices, imAlerter)
	svc.nowFn = func() time.Time { return time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC) }
	return svc, store, audit, notices, imAlerter
}

func isBudgetHTTP(err error, code int) bool {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return appErr.HTTPCode == code
	}
	return false
}

func TestBudgetQuotaRBACBoundsAndAudit(t *testing.T) {
	svc, _, audit, _, _ := newTestBudgetQuotaSvc()
	ctx := context.Background()

	adminCaller := types.Caller{TenantID: 1, UserID: "admin"}
	deptACaller := types.Caller{TenantID: 11, UserID: "zhangsan"}
	empCaller := types.Caller{TenantID: 11, UserID: "lisi"}

	// 员工调管理端与写操作一律 403
	_, err := svc.List(ctx, empCaller)
	require.True(t, isBudgetHTTP(err, 403))
	_, err = svc.Create(ctx, empCaller, BudgetQuotaCreateInput{
		ScopeType: "user", ScopeID: "lisi", MonthlyTokenLimit: 1000, OverLimitAction: "block",
	})
	require.True(t, isBudgetHTTP(err, 403))

	// 部门管理员不得配公司配额，不得配他部门或他部门成员
	_, err = svc.Create(ctx, deptACaller, BudgetQuotaCreateInput{
		ScopeType: "company", MonthlyTokenLimit: 1000, OverLimitAction: "warn_only",
	})
	require.True(t, isBudgetHTTP(err, 403))
	_, err = svc.Create(ctx, deptACaller, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 12, MonthlyTokenLimit: 1000, OverLimitAction: "warn_only",
	})
	require.True(t, isBudgetHTTP(err, 403))
	_, err = svc.Create(ctx, deptACaller, BudgetQuotaCreateInput{
		ScopeType: "user", ScopeID: "wangwu", MonthlyTokenLimit: 1000, OverLimitAction: "warn_only",
	})
	require.True(t, isBudgetHTTP(err, 403))

	// 公司配额 10000 token / 100000 micro
	compQ, err := svc.Create(ctx, adminCaller, BudgetQuotaCreateInput{
		ScopeType: "company", MonthlyTokenLimit: 10000, MonthlyCostLimitMicros: 100000, OverLimitAction: "warn_only",
	})
	require.NoError(t, err)

	// 部门管理员突破公司上限 → 400
	_, err = svc.Create(ctx, deptACaller, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 11, MonthlyTokenLimit: 20000, MonthlyCostLimitMicros: 50000, OverLimitAction: "warn_only",
	})
	require.True(t, isBudgetHTTP(err, 400), "超公司 Token 上限必须 400，实际: %v", err)

	// 部门管理员传 0 试图绕过公司有限额 → 400
	_, err = svc.Create(ctx, deptACaller, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 11, MonthlyTokenLimit: 0, MonthlyCostLimitMicros: 50000, OverLimitAction: "warn_only",
	})
	require.True(t, isBudgetHTTP(err, 400))

	// downgrade_pool 校验空池 → 400
	_, err = svc.Create(ctx, deptACaller, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 11, MonthlyTokenLimit: 5000, MonthlyCostLimitMicros: 50000,
		OverLimitAction: "downgrade_pool", DowngradePoolID: "pool-empty",
	})
	require.True(t, isBudgetHTTP(err, 400))

	// 合法创建本部门与本部门员工配额
	deptQ, err := svc.Create(ctx, deptACaller, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 11, MonthlyTokenLimit: 5000, MonthlyCostLimitMicros: 50000,
		OverLimitAction: "downgrade_pool", DowngradePoolID: "pool-lite",
	})
	require.NoError(t, err)

	newTok := int64(4000)
	_, err = svc.Update(ctx, deptACaller, deptQ.ID, BudgetQuotaUpdateInput{MonthlyTokenLimit: &newTok})
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, adminCaller, compQ.ID))

	// 校验 audit_logs 包含 before/after
	require.Len(t, audit.entries, 4)
	require.Equal(t, types.AuditActionBudgetQuotaCreated, audit.entries[0].Action)
	require.Equal(t, types.AuditActionBudgetQuotaUpdated, audit.entries[2].Action)
	var details map[string]any
	require.NoError(t, json.Unmarshal(audit.entries[2].Details, &details))
	require.NotNil(t, details["before"])
	require.NotNil(t, details["after"])
	require.Equal(t, "zhangsan", details["operator_user_id"])
	require.Equal(t, types.AuditActionBudgetQuotaDeleted, audit.entries[3].Action)
}

func TestBudgetQuotaEvaluate80PercentOnceAndThreeOverLimitActions(t *testing.T) {
	svc, store, _, notices, imAlerter := newTestBudgetQuotaSvc()
	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin"}
	deptCaller := types.Caller{TenantID: 11, UserID: "zhangsan"}
	lisiCaller := types.Caller{TenantID: 11, UserID: "lisi"}

	// 未配任何配额：零查询，直接放行
	d, err := svc.Evaluate(ctx, lisiCaller)
	require.NoError(t, err)
	require.False(t, d.Blocked)
	require.Equal(t, 0, store.sumHits)

	// 设部门配额 1000 tokens，策略 warn_only
	deptQ, err := svc.Create(ctx, deptCaller, BudgetQuotaCreateInput{
		ScopeType: "department", DepartmentTenantID: 11,
		MonthlyTokenLimit: 1000, OverLimitAction: "warn_only",
	})
	require.NoError(t, err)

	// 消耗 800 tokens（80%）→ 触发一次站内 + IM 预警
	store.usages = append(store.usages, &types.LLMUsage{
		ID: "u1", TenantID: 11, UserID: "lisi", InputTokens: 500, OutputTokens: 300,
		CreatedAt: time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC),
	})
	d, err = svc.Evaluate(ctx, lisiCaller)
	require.NoError(t, err)
	require.False(t, d.Blocked)
	svc.WaitAlerts()

	// 同月再触发一次（90%）→ 绝不重复刷屏
	u2 := &types.LLMUsage{
		ID: "u2", TenantID: 11, UserID: "lisi", InputTokens: 100, OutputTokens: 0,
		CreatedAt: time.Date(2026, 11, 25, 9, 5, 0, 0, time.UTC),
	}
	store.usages = append(store.usages, u2)
	svc.RecordUsageDelta(u2)
	d, err = svc.Evaluate(ctx, lisiCaller)
	require.NoError(t, err)
	svc.WaitAlerts()
	require.Len(t, notices.items, 1, "同月 80% 预警只能发送一次")
	require.Len(t, imAlerter.calls, 1)

	// 100% 策略 1：warn_only 放行并带告警
	u3 := &types.LLMUsage{
		ID: "u3", TenantID: 11, UserID: "lisi", InputTokens: 150, OutputTokens: 0,
		CreatedAt: time.Date(2026, 11, 25, 9, 10, 0, 0, time.UTC),
	}
	store.usages = append(store.usages, u3)
	svc.RecordUsageDelta(u3)
	d, err = svc.Evaluate(ctx, lisiCaller)
	require.NoError(t, err)
	require.False(t, d.Blocked)
	require.Equal(t, types.BudgetActionWarnOnly, d.Action)
	require.NotEmpty(t, d.WarningHeader)
	require.False(t, strings.Contains(d.WarningHeader, "+"), "WarningHeader 必须用 PathEscape（空格编码为 %%20，不得出现字面 +）")
	decodedWarn, decErr := url.PathUnescape(d.WarningHeader)
	require.NoError(t, decErr)
	require.Contains(t, decodedWarn, "当月 部门月度预算 已达")

	// 100% 策略 2：downgrade_pool
	actPool := string(types.BudgetActionDowngradePool)
	poolID := "pool-lite"
	_, err = svc.Update(ctx, adminCaller, deptQ.ID, BudgetQuotaUpdateInput{
		OverLimitAction: &actPool, DowngradePoolID: &poolID,
	})
	require.NoError(t, err)
	d, err = svc.Evaluate(ctx, lisiCaller)
	require.NoError(t, err)
	require.False(t, d.Blocked)
	require.Equal(t, types.BudgetActionDowngradePool, d.Action)
	require.Equal(t, "pool-lite", d.DowngradePoolID)

	// 100% 策略 3：block
	actBlock := string(types.BudgetActionBlock)
	_, err = svc.Update(ctx, adminCaller, deptQ.ID, BudgetQuotaUpdateInput{
		OverLimitAction: &actBlock,
	})
	require.NoError(t, err)
	d, err = svc.Evaluate(ctx, lisiCaller)
	require.NoError(t, err)
	require.True(t, d.Blocked)
	require.Equal(t, types.BudgetActionBlock, d.Action)
	require.Contains(t, d.Message, "阻断")

	// 员工只读查询「我的本月配额」
	myStatus, err := svc.GetMyStatus(ctx, lisiCaller)
	require.NoError(t, err)
	require.True(t, myStatus.HasQuota)
	require.Equal(t, "exceeded", myStatus.OverallStatus)
	require.Len(t, myStatus.Quotas, 1)
}

func TestBudgetQuotaConcurrentEvaluateAndDeltaNoRace(t *testing.T) {
	svc, store, _, _, _ := newTestBudgetQuotaSvc()
	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin"}
	lisiCaller := types.Caller{TenantID: 11, UserID: "lisi"}

	_, err := svc.Create(ctx, adminCaller, BudgetQuotaCreateInput{
		ScopeType: "company", MonthlyTokenLimit: 10000, OverLimitAction: "warn_only",
	})
	require.NoError(t, err)
	store.usages = append(store.usages, &types.LLMUsage{
		ID: "u-base", TenantID: 11, UserID: "lisi", InputTokens: 8500,
		CreatedAt: time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC),
	})

	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, evalErr := svc.Evaluate(ctx, lisiCaller)
			require.NoError(t, evalErr)
			svc.RecordUsageDelta(&types.LLMUsage{
				TenantID: 11, UserID: "lisi", InputTokens: 10,
				CreatedAt: time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC),
			})
		}()
	}
	wg.Wait()
	require.NoError(t, svc.Close())
}
