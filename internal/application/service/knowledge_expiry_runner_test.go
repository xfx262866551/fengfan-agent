package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
)

// ---- 有效期扫描 ----

type fakeExpiryRepo struct {
	due       []*types.Knowledge
	listed    []*types.Knowledge
	notified  []string
	listCalls int
	listErr   error
}

func (r *fakeExpiryRepo) ListDueExpiry(
	_ context.Context, _ time.Time, _ time.Duration, _ bool, _ int,
) ([]*types.Knowledge, error) {
	r.listCalls++
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.due, nil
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
