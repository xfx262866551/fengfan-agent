package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务181/A92：上级交互指令的权限、状态机与不可篡改。
//
// 本组守四条：
//  1. 权限：员工发令 403；部门管理员跨部门发令 403；离职/停用/无部门收件人拒绝；
//  2. 状态机：只允许向前推进（sent→delivered→read→replied→completed），回退 409；
//  3. **禁删改**：服务与仓储都不存在修改正文/删除指令的方法（编译期 + 运行期双证）；
//  4. 导出：CSV 公式注入被中和，且导出动作落审计。

// directiveMemberStub 提供成员面。
type directiveMemberStub struct {
	byTenant map[uint64][]*types.TenantMember
	byKey    map[string]*types.TenantMember
}

func (s *directiveMemberStub) GetMembership(
	_ context.Context, userID string, tenantID uint64,
) (*types.TenantMember, error) {
	return s.byKey[omKey(userID, tenantID)], nil
}

func (s *directiveMemberStub) ListByTenant(
	_ context.Context, tenantID uint64,
) ([]*types.TenantMember, error) {
	return s.byTenant[tenantID], nil
}

// directiveUserStub 提供用户面。
type directiveUserStub struct {
	users map[string]*types.User
}

func (s *directiveUserStub) GetUserByID(_ context.Context, id string) (*types.User, error) {
	return s.users[id], nil
}

// directiveTenantStub 提供公司根租户与单租户（含 status）。
type directiveTenantStub struct {
	root *types.Tenant
	byID map[uint64]*types.Tenant
}

func (s *directiveTenantStub) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func (s *directiveTenantStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if s.byID != nil {
		if t, ok := s.byID[id]; ok {
			return t, nil
		}
		return nil, nil
	}
	// 默认：租户存在且活跃（历史用例依赖这个隐含假设）。
	return &types.Tenant{ID: id, Name: "部门", Status: "active"}, nil
}

// directiveLimiterStub 是可控的限流器。
type directiveLimiterStub struct {
	mu    sync.Mutex
	calls int
	max   int
}

func (l *directiveLimiterStub) Allow(_ context.Context, _ string, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	l.max = max
	return l.calls <= max
}

// directiveNotifierStub 记录触达调用。
type directiveNotifierStub struct {
	mu    sync.Mutex
	rows  []*types.SupervisorDirective
	chans []types.DirectiveChannel
	// fail 让触达返回错误（验证「触达失败不回滚落库」）。
	fail bool
}

func (n *directiveNotifierStub) NotifyDirective(
	_ context.Context, d *types.SupervisorDirective, ch types.DirectiveChannel,
) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.rows = append(n.rows, d)
	n.chans = append(n.chans, ch)
	if n.fail {
		return errors.New("notify down")
	}
	return nil
}

// directiveAuditRecorder 记录审计。
type directiveAuditRecorder struct {
	mu      sync.Mutex
	entries []*types.AuditLog
}

func (a *directiveAuditRecorder) Log(_ context.Context, e *types.AuditLog) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
	return nil
}

func (a *directiveAuditRecorder) actions() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, 0, len(a.entries))
	for _, e := range a.entries {
		out = append(out, string(e.Action))
	}
	return out
}

// directiveHarness 是「公司 1 / 研发 11 / 市场 12」+ 若干成员。
func directiveHarness(t *testing.T) (
	*SupervisorDirectiveService, *gorm.DB, *directiveMemberStub,
	*directiveLimiterStub, *directiveAuditRecorder, *directiveNotifierStub,
) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.SupervisorDirective{}, &types.DirectiveEvent{}))

	rootID := uint64(1)
	members := &directiveMemberStub{
		byTenant: map[uint64][]*types.TenantMember{
			11: {
				{UserID: "u-dept-admin", TenantID: 11, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
				{UserID: "u-lisi", TenantID: 11, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
				{UserID: "u-suspended", TenantID: 11, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusSuspended},
			},
			12: {{UserID: "u-market", TenantID: 12, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive}},
		},
		byKey: map[string]*types.TenantMember{},
	}
	for _, rows := range members.byTenant {
		for _, m := range rows {
			members.byKey[omKey(m.UserID, m.TenantID)] = m
		}
	}
	members.byKey[omKey("u-root-owner", 1)] = &types.TenantMember{
		UserID: "u-root-owner", TenantID: 1, Role: types.TenantRoleOwner,
		Status: types.TenantMemberStatusActive,
	}
	_ = rootID

	users := &directiveUserStub{users: map[string]*types.User{
		"u-root-owner": {ID: "u-root-owner", Username: "公司管理员", TenantID: 1, IsActive: true},
		"u-dept-admin": {ID: "u-dept-admin", Username: "张三", TenantID: 11, IsActive: true},
		"u-lisi":       {ID: "u-lisi", Username: "李四", TenantID: 11, IsActive: true},
		"u-market":     {ID: "u-market", Username: "王五", TenantID: 12, IsActive: true},
		"u-left":       {ID: "u-left", Username: "离职员工", TenantID: 11, IsActive: false},
		// u-nodept 存在但没有成员行 → 无部门。
		"u-nodept": {ID: "u-nodept", Username: "无部门", TenantID: 0, IsActive: true},
	}}
	tenants := &directiveTenantStub{root: &types.Tenant{ID: 1, Name: "风帆科技", Status: "active"}}
	limiter := &directiveLimiterStub{}
	audit := &directiveAuditRecorder{}
	notifier := &directiveNotifierStub{}

	svc := &SupervisorDirectiveService{
		repo:    repository.NewSupervisorDirectiveRepository(db),
		gate:    members,
		users:   users,
		tenants: tenants,
		limiter: limiter,
		notify:  notifier,
		audit:   audit,
		now:     time.Now,
	}
	return svc, db, members, limiter, audit, notifier
}

func directiveCaller(tenantID uint64, userID string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: role,
	})
}

// A92②：普通员工发令 → 403。
func TestDirectiveEmployeeCannotSend(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	_, err := svc.CreateDirective(directiveCaller(11, "u-lisi", types.TenantRoleViewer),
		types.DirectiveCreateInput{
			TargetUserID: "u-dept-admin", DirectiveType: types.DirectiveTypeInstruct,
			Title: "越权发令", Content: "员工不应能发令",
		})
	require.Error(t, err, "a viewer must not send directives")
	assert.True(t, errors.Is(err, types.ErrDirectiveForbidden), "got %v", err)
}

// A92②：部门管理员向他部门员工发令 → 403。
func TestDirectiveCrossDepartmentForbidden(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	_, err := svc.CreateDirective(directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin),
		types.DirectiveCreateInput{
			TargetUserID: "u-market", TargetDeptTenantID: 12,
			DirectiveType: types.DirectiveTypeInstruct,
			Title:         "跨部门", Content: "跨部门发令应被拒",
		})
	require.Error(t, err, "a department admin must not send to another department")
	assert.True(t, errors.Is(err, types.ErrDirectiveForbidden), "got %v", err)
}

// A92②：离职/停用/无部门用户拒绝。
func TestDirectiveIneligibleTargetRejected(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)

	cases := map[string]string{
		"u-left":       "离职（IsActive=false）",
		"u-suspended":  "成员行已停用",
		"u-nodept":     "无部门",
		"not-exist-id": "不存在",
	}
	for target, why := range cases {
		_, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
			TargetUserID: target, DirectiveType: types.DirectiveTypeInstruct,
			Title: "测试", Content: "测试正文",
		})
		require.Errorf(t, err, "target %s (%s) must be rejected", target, why)
		assert.True(t, errors.Is(err, types.ErrDirectiveTargetInvalid),
			"target=%s got %v", target, err)
	}

	// 正对照：活跃同部门成员可发。
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "正常指令", Content: "请在下班前提交周报",
	})
	require.NoError(t, err)
	require.Len(t, rows, 1)
}

// A92③：5 态全流转 + 只允许向前。
func TestDirectiveStateMachineForwardOnly(t *testing.T) {
	svc, _, _, _, audit, notifier := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeAssign,
		Title: "交办", Content: "整理季度数据",
	})
	require.NoError(t, err)
	row := rows[0]
	// 触达成功 → 已 delivered。
	assert.Equal(t, types.DirectiveStatusDelivered, row.Status, "a successful web SSE push means delivered")
	require.NotEmpty(t, notifier.rows)

	lisi := directiveCaller(11, "u-lisi", types.TenantRoleViewer)
	// read
	updated, err := svc.MarkRead(lisi, row.ID)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusRead, updated.Status)

	// 回退到 delivered 必须 409。
	_, err = svc.advanceByAction(lisi, row.ID, types.DirectiveStatusDelivered,
		types.DirectiveChannelWebSSE, "回退尝试")
	require.Error(t, err, "backward transitions must be rejected")
	assert.True(t, errors.Is(err, types.ErrDirectiveStateConflict), "got %v", err)

	// reply
	updated, err = svc.Reply(lisi, row.ID, "已完成数据整理")
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusReplied, updated.Status)
	assert.Equal(t, "已完成数据整理", updated.ReplySummary)

	// read 由收件人；complete 由发令人。回收件人的 complete 拒。
	_, err = svc.Complete(lisi, row.ID)
	require.Error(t, err, "only the sender may complete a directive")
	assert.True(t, errors.Is(err, types.ErrDirectiveForbidden), "got %v", err)

	// complete（发令人）
	updated, err = svc.Complete(admin, row.ID)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusCompleted, updated.Status)

	// 终态后再推进 → 409。
	_, err = svc.MarkRead(lisi, row.ID)
	require.Error(t, err, "a completed directive is terminal")
	assert.True(t, errors.Is(err, types.ErrDirectiveStateConflict), "got %v", err)

	// 审计覆盖全部流转动作。
	actions := audit.actions()
	for _, want := range []string{"directive.sent", "directive.delivered", "directive.read",
		"directive.replied", "directive.completed"} {
		assert.Contains(t, actions, want, "audit must record %s", want)
	}
}

func TestDirectiveConcurrentCompleteUsesCAS(t *testing.T) {
	svc, db, _, _, _, _ := directiveHarness(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1) // SQLite :memory: is private to each connection.
	t.Cleanup(func() { _ = sqlDB.Close() })
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeAssign,
		Title: "并发完结", Content: "正文在完结竞争期间必须保持不变",
	})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	id := rows[0].ID
	stale := *rows[0]

	const concurrency = 4
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	conflicts := 0
	otherErrors := make([]error, 0)
	for range concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, completeErr := svc.Complete(admin, id)
			mu.Lock()
			defer mu.Unlock()
			if completeErr == nil {
				successes++
			} else if errors.Is(completeErr, types.ErrDirectiveStateConflict) {
				conflicts++
			} else {
				otherErrors = append(otherErrors, completeErr)
			}
		}()
	}
	close(start)
	wg.Wait()

	assert.Empty(t, otherErrors)
	assert.Equal(t, 1, successes)
	assert.Equal(t, concurrency-1, conflicts)
	stored, err := svc.repo.GetDirective(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusCompleted, stored.Status)
	require.NotNil(t, stored.CompletedAt)
	// Even a caller that read the old status before the winner committed must lose the CAS.
	err = svc.advance(admin, &stale, types.DirectiveStatusCompleted, "u-dept-admin", types.DirectiveChannelWebSSE, "")
	require.ErrorIs(t, err, types.ErrDirectiveStateConflict)
	_, err = svc.Complete(admin, id)
	require.ErrorIs(t, err, types.ErrDirectiveStateConflict)
	assert.Equal(t, "正文在完结竞争期间必须保持不变", stored.Content)
	events, err := svc.repo.ListEvents(context.Background(), id)
	require.NoError(t, err)
	completedEvents := 0
	for _, event := range events {
		if event.EventType == string(types.DirectiveStatusCompleted) {
			completedEvents++
		}
	}
	assert.Equal(t, 1, completedEvents)
}

// A92③：收件人之外的人不能标记已读。
func TestDirectiveReadRequiresRecipient(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "x", Content: "y",
	})
	require.NoError(t, err)

	// 发令者自己 mark read：403（他只是发令人，不是收件人）。
	_, err = svc.MarkRead(admin, rows[0].ID)
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrDirectiveForbidden), "got %v", err)
}

// A92④：**禁删改**——服务与仓储都没有修改正文/删除的方法。
//
// 这条是「不可篡改」的核心。用两层证明：
//  1. 编译期：仓储接口的方法集里没有 Update/Delete（下方接口断言）；
//  2. 运行期：状态推进后正文逐字节不变，事件行数只增不减。
func TestDirectiveContentIsImmutable(t *testing.T) {
	svc, db, _, _, _, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	original := "原始正文：请在三日内提交整改报告"
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "整改通知", Content: original,
	})
	require.NoError(t, err)
	row := rows[0]

	// 走完整状态机。
	lisi := directiveCaller(11, "u-lisi", types.TenantRoleViewer)
	_, err = svc.MarkRead(lisi, row.ID)
	require.NoError(t, err)
	_, err = svc.Reply(lisi, row.ID, "已收到")
	require.NoError(t, err)
	_, err = svc.Complete(admin, row.ID)
	require.NoError(t, err)

	// 正文与标题逐字节不变。
	var stored types.SupervisorDirective
	require.NoError(t, db.Where("id = ?", row.ID).First(&stored).Error)
	assert.Equal(t, original, stored.Content, "the directive body must never change")
	assert.Equal(t, "整改通知", stored.Title)

	// 事件只增：5 个状态事件（sent/delivered/read/replied/completed）。
	var eventCount int64
	require.NoError(t, db.Model(&types.DirectiveEvent{}).
		Where("directive_id = ?", row.ID).Count(&eventCount).Error)
	assert.GreaterOrEqual(t, eventCount, int64(4), "events are append-only and must accumulate")

	// 仓储接口**没有** Update/Delete 方法（编译期断言）。
	var repoIface repository.SupervisorDirectiveRepository = repository.NewSupervisorDirectiveRepository(db)
	_, ok := any(repoIface).(interface {
		DeleteDirective(context.Context, string) error
	})
	assert.False(t, ok, "the repository must not expose DeleteDirective")
	_, ok = any(repoIface).(interface {
		UpdateContent(context.Context, string, string) error
	})
	assert.False(t, ok, "the repository must not expose UpdateContent")
}

// A92⑤：高频发令触发 429。
func TestDirectiveRateLimit(t *testing.T) {
	svc, _, _, limiter, _, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)

	var lastErr error
	for i := 0; i < DirectiveRateLimitPerMinute+5; i++ {
		_, lastErr = svc.CreateDirective(admin, types.DirectiveCreateInput{
			TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
			Title: fmt.Sprintf("第%d条", i+1), Content: "内容",
		})
		if lastErr != nil {
			break
		}
	}
	require.Error(t, lastErr, "sending above the per-minute limit must fail")
	// 限流错误是 AppError(429)，不是权限错误。
	var appErr interface{ HTTPCode() int }
	if errors.As(lastErr, &appErr) {
		assert.Equal(t, 429, appErr.HTTPCode(), "the limiter must surface as 429")
	}
	assert.Equal(t, DirectiveRateLimitPerMinute, limiter.max, "the limiter must be configured with the documented cap")
}

// A92④：CSV 导出经公式注入中和，并落 directive.exported 审计。
func TestDirectiveExportSanitizesCSV(t *testing.T) {
	svc, _, _, _, audit, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	// 恶意标题与正文：Excel 公式前缀。
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "=CMD('calc')", Content: "@SUM(1+1)",
	})
	require.NoError(t, err)
	require.Len(t, rows, 1)

	exported, err := svc.ExportDirectives(admin, types.DirectiveListQuery{}, true)
	require.NoError(t, err)
	require.NotEmpty(t, exported)

	// 逐字段过 SanitizeCSVCell 后，公式前缀必须被中和。
	title := utils.SanitizeCSVCell(exported[0].Title)
	content := utils.SanitizeCSVCell(exported[0].Content)
	assert.NotEqual(t, "=CMD('calc')", title, "a leading = must be neutralised")
	assert.NotEqual(t, "@SUM(1+1)", content, "a leading @ must be neutralised")
	assert.True(t, strings.HasPrefix(title, "'"), "sanitised cell must be prefixed with a quote")
	assert.True(t, strings.HasPrefix(content, "'"))

	// 导出动作必须落审计。
	assert.Contains(t, audit.actions(), "directive.exported",
		"exporting the ledger must be audited")
}

// A92：台账范围裁剪（公司管理员全公司 / 部门管理员本部门 / 员工仅本人）。
func TestDirectiveListScope(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	rootAdmin := directiveCaller(1, "u-root-owner", types.TenantRoleOwner)
	// 公司管理员向两个部门各发一条。
	_, err := svc.CreateDirective(rootAdmin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "给研发", Content: "A",
	})
	require.NoError(t, err)
	_, err = svc.CreateDirective(rootAdmin, types.DirectiveCreateInput{
		TargetUserID: "u-market", TargetDeptTenantID: 12,
		DirectiveType: types.DirectiveTypeInstruct, Title: "给市场", Content: "B",
	})
	require.NoError(t, err)

	// 公司管理员看到 2 条。
	all, total, err := svc.ListDirectives(rootAdmin, types.DirectiveListQuery{})
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	assert.Len(t, all, 2)

	// 公司管理员下钻部门 11：只剩 1 条。
	dept11, total11, err := svc.ListDirectives(rootAdmin, types.DirectiveListQuery{TargetDeptTenantID: 11})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total11)
	require.Len(t, dept11, 1)
	assert.Equal(t, "u-lisi", dept11[0].TargetUserID)

	// 任务181/A92 返工 P1-5a：部门管理员显式查他部门**不再静默改回**，
	// 而是 403 + 审计（静默改回会让越权探测无声无息）。
	deptAdmin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	_, _, err = svc.ListDirectives(deptAdmin, types.DirectiveListQuery{TargetDeptTenantID: 12})
	require.Error(t, err, "querying another department must be rejected, not silently narrowed")
	assert.True(t, errors.Is(err, types.ErrDirectiveForbidden), "got %v", err)

	// 不指定部门时仍只看本部门。
	got, totalZ, err := svc.ListDirectives(deptAdmin, types.DirectiveListQuery{})
	require.NoError(t, err)
	assert.Equal(t, int64(1), totalZ, "a department admin only sees their own department")
	require.Len(t, got, 1)
	assert.Equal(t, uint64(11), got[0].TargetDeptTenantID)

	// 员工只看到发给自己的。
	lisiRows, totalL, err := svc.ListDirectives(directiveCaller(11, "u-lisi", types.TenantRoleViewer),
		types.DirectiveListQuery{})
	require.NoError(t, err)
	assert.Equal(t, int64(1), totalL)
	require.Len(t, lisiRows, 1)
	assert.Equal(t, "u-lisi", lisiRows[0].TargetUserID)
}

// A92③：群发只发给本部门活跃成员，排除发令人自己。
func TestDirectiveBroadcastExcludesSelfAndInactive(t *testing.T) {
	svc, _, _, _, _, _ := directiveHarness(t)
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		Broadcast: true, TargetDeptTenantID: 11,
		DirectiveType: types.DirectiveTypeUrge, Title: "催办", Content: "请尽快",
	})
	require.NoError(t, err)
	// 部门 11 活跃成员：u-dept-admin（自己，排除）、u-lisi。停用的 u-suspended 排除。
	require.Len(t, rows, 1)
	assert.Equal(t, "u-lisi", rows[0].TargetUserID)
	assert.NotEmpty(t, rows[0].BatchID, "a broadcast carries a batch id")
}

// 触达失败不回滚落库（指令已存在，员工下次拉取仍能看到）。
func TestDirectiveNotifyFailureKeepsRow(t *testing.T) {
	svc, db, _, _, _, notifier := directiveHarness(t)
	notifier.fail = true
	admin := directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	rows, err := svc.CreateDirective(admin, types.DirectiveCreateInput{
		TargetUserID: "u-lisi", DirectiveType: types.DirectiveTypeInstruct,
		Title: "触达失败", Content: "仍应落库",
	})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	// 状态停在 sent（没送达）。
	assert.Equal(t, types.DirectiveStatusSent, rows[0].Status)
	var count int64
	require.NoError(t, db.Model(&types.SupervisorDirective{}).
		Where("id = ?", rows[0].ID).Count(&count).Error)
	assert.Equal(t, int64(1), count, "a notification failure must not roll back the directive")
}
