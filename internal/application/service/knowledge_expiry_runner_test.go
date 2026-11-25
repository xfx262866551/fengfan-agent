package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- 有效期扫描 ----

type fakeExpiryRepo struct {
	due           []*types.Knowledge
	listed        []*types.Knowledge
	notified      []string
	listCalls     int
	lastTenantIDs []uint64
	listErr       error
}

func (r *fakeExpiryRepo) ListDueExpiry(
	_ context.Context, tenantIDs []uint64, _ time.Time, _ time.Duration, _ bool, _ int,
) ([]*types.Knowledge, error) {
	r.listCalls++
	r.lastTenantIDs = append([]uint64(nil), tenantIDs...)
	if r.listErr != nil {
		return nil, r.listErr
	}
	if len(tenantIDs) == 0 {
		return r.due, nil
	}
	allowed := make(map[uint64]bool, len(tenantIDs))
	for _, id := range tenantIDs {
		allowed[id] = true
	}
	var out []*types.Knowledge
	for _, doc := range r.due {
		if doc != nil && allowed[doc.TenantID] {
			out = append(out, doc)
		}
	}
	return out, nil
}

func (r *fakeExpiryRepo) MarkExpiryNotified(
	_ context.Context, knowledgeID string, _ time.Time,
) error {
	r.notified = append(r.notified, knowledgeID)
	return nil
}

type fakeExpiryNotifier struct {
	byTenant map[uint64]map[string][]string // tenant -> level -> knowledge ids
	err      error
}

func newFakeExpiryNotifier() *fakeExpiryNotifier {
	return &fakeExpiryNotifier{byTenant: map[uint64]map[string][]string{}}
}

func (n *fakeExpiryNotifier) NotifyKnowledgeExpiry(
	_ context.Context, tenantID uint64, level string, docs []*types.Knowledge,
) error {
	if n.err != nil {
		return n.err
	}
	if n.byTenant[tenantID] == nil {
		n.byTenant[tenantID] = map[string][]string{}
	}
	for _, doc := range docs {
		n.byTenant[tenantID][level] = append(n.byTenant[tenantID][level], doc.ID)
	}
	return nil
}

// 任务156 ⑦：到期与即将到期两类都能被扫出，并分租户分组提醒。
func TestExpirySweepClassifiesAndNotifies(t *testing.T) {
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	expired := now.Add(-48 * time.Hour)
	soon := now.Add(3 * 24 * time.Hour)
	far := now.Add(60 * 24 * time.Hour)

	repo := &fakeExpiryRepo{due: []*types.Knowledge{
		{ID: "k-expired", TenantID: 1, ExpiresAt: &expired},
		{ID: "k-soon", TenantID: 1, ExpiresAt: &soon},
		{ID: "k-far", TenantID: 1, ExpiresAt: &far},  // 不在 7 天内，应被忽略
		{ID: "k-never", TenantID: 1, ExpiresAt: nil}, // 永不过期，应被忽略
		{ID: "k-other-expired", TenantID: 2, ExpiresAt: &expired},
	}}
	notifier := newFakeExpiryNotifier()
	runner := NewKnowledgeExpiryRunner(repo, notifier, nil).WithClock(func() time.Time { return now })

	result := runner.Sweep(context.Background())

	assert.Equal(t, 2, result.Expired, "两篇已过期（两个租户各一篇）")
	assert.Equal(t, 1, result.Upcoming, "一篇 3 天后到期")
	assert.Equal(t, 2, result.Tenants)
	assert.Equal(t, 3, result.Notified, "3 篇提醒成功的应写标记")

	assert.ElementsMatch(t, []string{"k-expired"}, notifier.byTenant[1][ExpiryLevelExpired])
	assert.ElementsMatch(t, []string{"k-soon"}, notifier.byTenant[1][ExpiryLevelUpcoming])
	assert.ElementsMatch(t, []string{"k-other-expired"}, notifier.byTenant[2][ExpiryLevelExpired])

	assert.ElementsMatch(t, []string{"k-expired", "k-soon", "k-other-expired"}, repo.notified,
		"只有真正提醒过的文档写标记；7 天外与永不过期的不碰")
}

// 防坑 #2：扫描绝不删除文档 —— 仓储接口根本没有删除方法，这里额外断言
// 扫描后"文档仍在"这一语义（fake 里 due 列表原样保留、没有删除调用）。
func TestExpirySweepNeverDeletes(t *testing.T) {
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	expired := now.Add(-72 * time.Hour)
	doc := &types.Knowledge{ID: "k-old", TenantID: 1, ExpiresAt: &expired}
	repo := &fakeExpiryRepo{due: []*types.Knowledge{doc}}

	runner := NewKnowledgeExpiryRunner(repo, newFakeExpiryNotifier(), nil).
		WithClock(func() time.Time { return now })
	runner.Sweep(context.Background())

	assert.Len(t, repo.due, 1, "扫描后文档对象仍在")
	assert.Equal(t, "k-old", repo.due[0].ID)
	assert.Equal(t, []string{"k-old"}, repo.notified, "只写提醒标记")
}

// 投递失败的租户不写标记，下一轮会重试（宁可重复，不可漏提醒）。
func TestExpirySweepNotifyFailureKeepsUnmarked(t *testing.T) {
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	expired := now.Add(-time.Hour)
	repo := &fakeExpiryRepo{due: []*types.Knowledge{
		{ID: "k1", TenantID: 1, ExpiresAt: &expired},
	}}
	notifier := newFakeExpiryNotifier()
	notifier.err = context.DeadlineExceeded

	runner := NewKnowledgeExpiryRunner(repo, notifier, nil).WithClock(func() time.Time { return now })
	result := runner.Sweep(context.Background())

	assert.Equal(t, 1, result.Expired)
	assert.Equal(t, 0, result.Notified)
	assert.Empty(t, repo.notified, "投递失败不得写标记，否则下一轮就不会重试")
}

// 列表查询失败时安静返回，不 panic、不写标记。
func TestExpirySweepListErrorIsQuiet(t *testing.T) {
	repo := &fakeExpiryRepo{listErr: context.Canceled}
	runner := NewKnowledgeExpiryRunner(repo, newFakeExpiryNotifier(), nil)
	result := runner.Sweep(context.Background())
	assert.Equal(t, 0, result.Expired)
	assert.Empty(t, repo.notified)
}

// 分类边界：恰好等于 now 算已过期；恰好等于 now+7d 算即将到期。
func TestExpiryClassificationBoundaries(t *testing.T) {
	now := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	window := 7 * 24 * time.Hour

	atNow := now
	assert.Equal(t, ExpiryLevelExpired,
		ExpiryClassification(&types.Knowledge{ExpiresAt: &atNow}, now, window))

	atWindow := now.Add(window)
	assert.Equal(t, ExpiryLevelUpcoming,
		ExpiryClassification(&types.Knowledge{ExpiresAt: &atWindow}, now, window))

	beyond := now.Add(window + time.Second)
	assert.Equal(t, "",
		ExpiryClassification(&types.Knowledge{ExpiresAt: &beyond}, now, window))

	assert.Equal(t, "",
		ExpiryClassification(&types.Knowledge{ExpiresAt: nil}, now, window))
}

// 任务156 审计 P1-3：手动触发扫描只计数和标记所属公司租户集合，严禁越过租户边界。
func TestExpirySweepTenantsIsolatesMultiRoot(t *testing.T) {
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	expired := now.Add(-6 * time.Hour)
	soon := now.Add(2 * 24 * time.Hour)

	repo := &fakeExpiryRepo{due: []*types.Knowledge{
		{ID: "a-expired", TenantID: 1, ExpiresAt: &expired},
		{ID: "a-dept-soon", TenantID: 11, ExpiresAt: &soon},
		{ID: "b-expired", TenantID: 2, ExpiresAt: &expired},
		{ID: "b-dept-soon", TenantID: 22, ExpiresAt: &soon},
	}}
	notifier := newFakeExpiryNotifier()
	runner := NewKnowledgeExpiryRunner(repo, notifier, nil).WithClock(func() time.Time { return now })

	res := runner.SweepTenants(context.Background(), []uint64{1, 11})
	assert.Equal(t, []uint64{1, 11}, repo.lastTenantIDs)
	assert.Equal(t, 1, res.Expired)
	assert.Equal(t, 1, res.Upcoming)
	assert.Equal(t, 2, res.Tenants)
	assert.Equal(t, 2, res.Notified)
	assert.ElementsMatch(t, []string{"a-expired", "a-dept-soon"}, repo.notified)
	assert.Empty(t, notifier.byTenant[2])
	assert.Empty(t, notifier.byTenant[22])
}

type fakeExpiryNoticeWriter struct {
	items []*types.Notification
	err   error
}

func (w *fakeExpiryNoticeWriter) NotifyWithError(_ context.Context, n *types.Notification) error {
	if w.err != nil {
		return w.err
	}
	w.items = append(w.items, n)
	return nil
}

type fakeExpiryRecipientResolver struct {
	byTenant map[uint64][]string
}

func (r *fakeExpiryRecipientResolver) ApproverUserIDs(_ context.Context, tenantID uint64) ([]string, error) {
	return r.byTenant[tenantID], nil
}

type fakeExpiryTenants struct {
	tenants map[uint64]*types.Tenant
}

func (f *fakeExpiryTenants) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return f.tenants[id], nil
}

type fakeExpiryIMAlerter struct {
	calls int
	err   error
}

func (a *fakeExpiryIMAlerter) AlertKnowledgeExpiry(_ context.Context, _, _ string) error {
	a.calls++
	return a.err
}

// 任务156 审计 P1-2：真实站内信写入 NotificationKnowledgeExpiry、部门无管理员回退公司管理员、
// 且所有投递通道均失败时返回错误以免误写 expiry_notified_at。
func TestExpiryNotificationNotifierDeliversInAppAndFallbackRoot(t *testing.T) {
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	exp := now.Add(-2 * time.Hour)
	rootID := uint64(1)

	notices := &fakeExpiryNoticeWriter{}
	members := &fakeExpiryRecipientResolver{
		byTenant: map[uint64][]string{
			1: {"root-admin-1", "root-admin-2"},
		},
	}
	tenants := &fakeExpiryTenants{
		tenants: map[uint64]*types.Tenant{
			1:  {ID: 1},
			11: {ID: 11, ParentID: &rootID},
		},
	}
	im := &fakeExpiryIMAlerter{}
	notifier := NewNotificationExpiryNotifier(notices, members, tenants, im)

	err := notifier.NotifyKnowledgeExpiry(context.Background(), 11, ExpiryLevelExpired, []*types.Knowledge{
		{ID: "doc-1", TenantID: 11, Title: "报销管理办法", ExpiresAt: &exp},
	})
	require.NoError(t, err)
	require.Len(t, notices.items, 2, "部门无独立管理员时必须回退通知公司根管理员")
	for _, n := range notices.items {
		assert.Equal(t, uint64(1), n.TenantID)
		assert.Equal(t, types.NotificationKnowledgeExpiry, n.Kind)
		assert.Equal(t, "/platform/knowledge-quality", n.Link)
		assert.Equal(t, "knowledge", n.SourceType)
		assert.Equal(t, "doc-1", n.SourceID)
		assert.Contains(t, n.Body, "报销管理办法")
	}
	assert.Equal(t, 1, im.calls)

	// 负对照：站内与 IM 均失败时必须返回 error，避免 runner 标记 expiry_notified_at
	failNotices := &fakeExpiryNoticeWriter{err: errors.New("db down")}
	failIM := &fakeExpiryIMAlerter{err: errors.New("webhook down")}
	failNotifier := NewNotificationExpiryNotifier(failNotices, members, tenants, failIM)
	err = failNotifier.NotifyKnowledgeExpiry(context.Background(), 11, ExpiryLevelExpired, []*types.Knowledge{
		{ID: "doc-2", TenantID: 11, Title: "制度", ExpiresAt: &exp},
	})
	require.Error(t, err)
}
