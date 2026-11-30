package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务176/177 返工：过期策略按「逐库映射」执行（返工单 P1-1 / P1-2）。
//
// 本组锁死两件事，都是复核者在 :18081 现场实测复现过的：
//  1. P1-1 跨租户：租户 11 的员工检索租户 1 的公司库时，demote/exclude 必须生效。
//     原实现用 GetKnowledgeBaseByIDAndTenant(callerTenant) 查不到库 → 静默退回
//     remind_only，策略完全失效。
//  2. P1-2 多库串扰：一个组里同时有 remind_only / demote / exclude 三种库时，
//     三库各按自己的策略执行、互不误伤。原实现按「组内最严」一刀切。

// expiryPolicyRepoStub 同时满足逐库策略读取与兜底过滤用到的两个仓储方法。
//
// 刻意实现 GetKnowledgeBaseByIDs（租户无关）而**不**实现按调用者租户查询的
// 版本：负对照就是「改回带调用者租户的查询会查不到公司库」。
type expiryPolicyRepoStub struct {
	interfaces.KnowledgeBaseRepository
	kbs map[string]*types.KnowledgeBase
	// tenantScopedQueries 记录被按调用者租户查过的次数。正确实现恒为 0。
	tenantScopedQueries int
}

func (s *expiryPolicyRepoStub) GetKnowledgeBaseByIDs(
	_ context.Context, ids []string,
) ([]*types.KnowledgeBase, error) {
	out := make([]*types.KnowledgeBase, 0, len(ids))
	for _, id := range ids {
		if kb, ok := s.kbs[id]; ok {
			out = append(out, kb)
		}
	}
	return out, nil
}

// GetKnowledgeBaseByIDAndTenant 模拟「按调用者租户查库」的旧路径。
//
// 调用者租户与库租户不同时查不到（返回 nil），这正是 P1-1 的成因。保留这个
// 方法是为了让负对照能真的把策略读取打回旧实现并观察测试变红。
func (s *expiryPolicyRepoStub) GetKnowledgeBaseByIDAndTenant(
	_ context.Context, id string, tenantID uint64,
) (*types.KnowledgeBase, error) {
	s.tenantScopedQueries++
	kb, ok := s.kbs[id]
	if !ok || kb.TenantID != tenantID {
		return nil, nil
	}
	return kb, nil
}

// newThreeKBPolicyHarness 建三库各一篇过期 + 一篇有效文档，并返回逐库策略表。
func newThreeKBPolicyHarness(t *testing.T) (*knowledgeBaseService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Knowledge{}))

	past := time.Now().Add(-24 * time.Hour)
	future := time.Now().Add(24 * time.Hour)
	rows := []*types.Knowledge{
		// 三个库，每库一篇过期 + 一篇有效。
		{ID: "k-remind-exp", TenantID: 11, KnowledgeBaseID: "kb-remind", Title: "提醒库过期", ParseStatus: types.ParseStatusCompleted, ExpiresAt: &past},
		{ID: "k-remind-ok", TenantID: 11, KnowledgeBaseID: "kb-remind", Title: "提醒库有效", ParseStatus: types.ParseStatusCompleted, ExpiresAt: &future},
		{ID: "k-demote-exp", TenantID: 1, KnowledgeBaseID: "kb-demote", Title: "降权库过期", ParseStatus: types.ParseStatusCompleted, ExpiresAt: &past},
		{ID: "k-demote-ok", TenantID: 1, KnowledgeBaseID: "kb-demote", Title: "降权库有效", ParseStatus: types.ParseStatusCompleted, ExpiresAt: &future},
		{ID: "k-exclude-exp", TenantID: 1, KnowledgeBaseID: "kb-exclude", Title: "屏蔽库过期", ParseStatus: types.ParseStatusCompleted, ExpiresAt: &past},
		{ID: "k-exclude-ok", TenantID: 1, KnowledgeBaseID: "kb-exclude", Title: "屏蔽库有效", ParseStatus: types.ParseStatusCompleted, ExpiresAt: &future},
	}
	for _, row := range rows {
		require.NoError(t, db.Create(row).Error)
	}

	repo := &expiryPolicyRepoStub{kbs: map[string]*types.KnowledgeBase{
		"kb-remind":  {ID: "kb-remind", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyRemindOnly},
		"kb-demote":  {ID: "kb-demote", TenantID: 1, ExpiryRetrievalPolicy: types.ExpiryPolicyDemote},
		"kb-exclude": {ID: "kb-exclude", TenantID: 1, ExpiryRetrievalPolicy: types.ExpiryPolicyExclude},
	}}
	svc := &knowledgeBaseService{
		kgRepo: newExpiryTestKnowledgeRepo(db),
		repo:   repo,
	}
	return svc, db
}

// P1-1：租户 11 的调用者读租户 1 的库，策略必须按库自己的策略生效。
//
// 负对照：把 expiryPolicyByKB 改回按调用者租户查询（GetKnowledgeBaseByIDAndTenant），
// 公司库查不到 → 全部退回 remind_only → demote 不再标注、exclude 不再过滤，本测试变红。
func TestExpiryPolicyAppliesAcrossTenantsByKB(t *testing.T) {
	svc, _ := newThreeKBPolicyHarness(t)
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "lisi", Role: types.TenantRoleViewer,
	})

	// 逐库取策略：租户无关，两个外租户库都必须读到自己的策略。
	policyByKB := svc.expiryPolicyByKB(ctx, []string{"kb-demote", "kb-exclude"})
	require.NotNil(t, policyByKB)
	assert.Equal(t, types.ExpiryPolicyDemote, policyForKB(policyByKB, "kb-demote"),
		"cross-tenant demote KB must keep its policy")
	assert.Equal(t, types.ExpiryPolicyExclude, policyForKB(policyByKB, "kb-exclude"),
		"cross-tenant exclude KB must keep its policy")

	// exclude 库的过期文档必须进排除清单；demote 库的不得进。
	expired := svc.expiredKnowledgeIDs(ctx, []*types.KnowledgeBase{
		{ID: "kb-demote", TenantID: 1, ExpiryRetrievalPolicy: types.ExpiryPolicyDemote},
		{ID: "kb-exclude", TenantID: 1, ExpiryRetrievalPolicy: types.ExpiryPolicyExclude},
	})
	assert.Equal(t, []string{"k-exclude-exp"}, expired,
		"only the exclude KB may contribute to the engine-side exclusion list")

	// 负对照：旧路径（按调用者租户 11 查租户 1 的库）确实查不到。
	repo := svc.repo.(*expiryPolicyRepoStub)
	missed, err := repo.GetKnowledgeBaseByIDAndTenant(ctx, "kb-demote", 11)
	require.NoError(t, err)
	assert.Nil(t, missed,
		"negative control: tenant-scoped lookup misses a company KB, which is exactly the P1-1 bug")
}

// P1-2：三库混搜——每库各按自己的策略执行，互不串扰。
func TestExpiryPolicyThreeKBMixDoesNotCrossContaminate(t *testing.T) {
	svc, db := newThreeKBPolicyHarness(t)
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "lisi", Role: types.TenantRoleViewer,
	})

	policyByKB := svc.expiryPolicyByKB(ctx, []string{"kb-remind", "kb-demote", "kb-exclude"})
	require.Len(t, policyByKB, 3)

	// ① 引擎侧排除清单：只有 exclude 库的过期文档。
	expired := svc.expiredKnowledgeIDs(ctx, []*types.KnowledgeBase{
		svc.repo.(*expiryPolicyRepoStub).kbs["kb-remind"],
		svc.repo.(*expiryPolicyRepoStub).kbs["kb-demote"],
		svc.repo.(*expiryPolicyRepoStub).kbs["kb-exclude"],
	})
	assert.Equal(t, []string{"k-exclude-exp"}, expired,
		"only the exclude KB may contribute to the engine-side list")

	// ② 兜底门（父块/FAQ 的 chunk_id 直查路径）：同样只有 exclude 库被过滤。
	chunks := []*types.IndexWithScore{
		{ChunkID: "c-remind-exp", KnowledgeBaseID: "kb-remind", KnowledgeID: "k-remind-exp", Score: 1.0},
		{ChunkID: "c-remind-ok", KnowledgeBaseID: "kb-remind", KnowledgeID: "k-remind-ok", Score: 0.9},
		{ChunkID: "c-demote-exp", KnowledgeBaseID: "kb-demote", KnowledgeID: "k-demote-exp", Score: 0.8},
		{ChunkID: "c-demote-ok", KnowledgeBaseID: "kb-demote", KnowledgeID: "k-demote-ok", Score: 0.7},
		{ChunkID: "c-exclude-exp", KnowledgeBaseID: "kb-exclude", KnowledgeID: "k-exclude-exp", Score: 0.6},
		{ChunkID: "c-exclude-ok", KnowledgeBaseID: "kb-exclude", KnowledgeID: "k-exclude-ok", Score: 0.5},
	}
	gated := svc.dropKnownExpiredChunks(ctx, chunks)
	gatedIDs := make([]string, 0, len(gated))
	for _, c := range gated {
		gatedIDs = append(gatedIDs, c.ChunkID)
	}
	assert.NotContains(t, gatedIDs, "c-exclude-exp", "exclude KB's expired chunk must be dropped")
	assert.Contains(t, gatedIDs, "c-remind-exp", "remind_only KB's expired chunk must survive")
	assert.Contains(t, gatedIDs, "c-demote-exp", "demote KB's expired chunk must survive")
	assert.Len(t, gated, 5)

	// ③ demote 段：只有 demote 库的结果被降权标注，其余库原样。
	results := []*types.SearchResult{
		{ID: "c-remind-exp", KnowledgeBaseID: "kb-remind", KnowledgeID: "k-remind-exp", Score: 1.0},
		{ID: "c-remind-ok", KnowledgeBaseID: "kb-remind", KnowledgeID: "k-remind-ok", Score: 0.9},
		{ID: "c-demote-exp", KnowledgeBaseID: "kb-demote", KnowledgeID: "k-demote-exp", Score: 0.8},
		{ID: "c-demote-ok", KnowledgeBaseID: "kb-demote", KnowledgeID: "k-demote-ok", Score: 0.7},
		{ID: "c-exclude-ok", KnowledgeBaseID: "kb-exclude", KnowledgeID: "k-exclude-ok", Score: 0.5},
	}
	svc.applyPerKBDemote(ctx, results, policyByKB)

	byKnowledge := make(map[string]*types.SearchResult, len(results))
	for _, r := range results {
		byKnowledge[r.KnowledgeID] = r
	}

	// remind_only 库：过期文档保留、不标记、分数不变。
	remindExp, ok := byKnowledge["k-remind-exp"]
	require.True(t, ok, "remind_only KB must keep its expired document")
	assert.False(t, remindExp.IsExpired, "remind_only must not flag expiry")
	assert.Nil(t, remindExp.ExpiresAt, "remind_only must not surface a deadline")
	assert.InDelta(t, 1.0, remindExp.Score, 1e-9, "remind_only must not rescale scores")

	// demote 库：过期文档保留、标记、分数乘 0.35。
	demoteExp, ok := byKnowledge["k-demote-exp"]
	require.True(t, ok, "demote KB must keep its expired document")
	assert.True(t, demoteExp.IsExpired, "demote must flag the expired hit")
	require.NotNil(t, demoteExp.ExpiresAt)
	assert.InDelta(t, 0.8*types.DemoteExpiryWeight, demoteExp.Score, 1e-9,
		"demote must scale by the documented weight")

	// exclude 库：即便还有未过期结果也不标注（该库不打算提醒）。
	excludeOK, ok := byKnowledge["k-exclude-ok"]
	require.True(t, ok)
	assert.False(t, excludeOK.IsExpired, "exclude KB results must not be demote-annotated")

	// 降权后重排：0.8*0.35=0.28 落到 0.5 之后。
	assert.Equal(t, "k-remind-exp", results[0].KnowledgeID,
		"after demotion the remind_only hit still leads")

	// 数据面：三库底层行一行都没删。
	var total int64
	require.NoError(t, db.Model(&types.Knowledge{}).Count(&total).Error)
	assert.Equal(t, int64(6), total, "no policy may delete knowledge rows")
}

// 负对照：若把 exclude 库的过滤扩展到整组（旧 groupExpiryPolicy 行为），
// remind_only 与 demote 库的过期文档会被误杀。这条断言确保现在不会。
func TestExpiryPolicyDoesNotKillSiblingKBsExpiredDocs(t *testing.T) {
	svc, _ := newThreeKBPolicyHarness(t)
	ctx := context.Background()

	// 只给 exclude 库的过期文档：remind/demote 两库的过期文档不得出现在排除集里。
	expired := svc.expiredKnowledgeIDs(ctx, []*types.KnowledgeBase{
		{ID: "kb-remind", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyRemindOnly},
		{ID: "kb-exclude", TenantID: 1, ExpiryRetrievalPolicy: types.ExpiryPolicyExclude},
	})
	assert.Equal(t, []string{"k-exclude-exp"}, expired,
		"a sibling exclude KB must not drag remind_only KB documents into exclusion")

	// 兜底门同样逐库判断：只有 exclude 库的过期分块会被丢弃。
	chunks := []*types.IndexWithScore{
		{ChunkID: "c1", KnowledgeBaseID: "kb-remind", KnowledgeID: "k-remind-exp", Score: 1},
		{ChunkID: "c2", KnowledgeBaseID: "kb-exclude", KnowledgeID: "k-exclude-exp", Score: 1},
	}
	got := svc.dropKnownExpiredChunks(ctx, chunks)
	require.Len(t, got, 1, "only the exclude KB contributes drops")
	assert.Equal(t, "c1", got[0].ChunkID,
		"remind_only KB's expired chunk must survive the fallback gate")
}

// 没有任何 exclude/demote 库时，两条路径都必须零额外查询（零回归的结构保证）。
func TestExpiryPolicyNoExtraWorkWhenAllRemindOnly(t *testing.T) {
	svc := &knowledgeBaseService{}
	kbs := []*types.KnowledgeBase{
		{ID: "kb-a", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyRemindOnly},
		{ID: "kb-b", TenantID: 12, ExpiryRetrievalPolicy: types.ExpiryPolicyRemindOnly},
	}
	// kgRepo 为 nil：只要实现真的去查就会 panic，这里能安全返回即证明没查。
	assert.Nil(t, svc.expiredKnowledgeIDs(context.Background(), kbs))
	assert.False(t, hasPolicy(expiryPoliciesForKBs(kbs), types.ExpiryPolicyExclude))
	assert.False(t, hasPolicy(expiryPoliciesForKBs(kbs), types.ExpiryPolicyDemote))
}
