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

// 任务177/A88：过期检索策略。
//
// 本组测试锁死三条：
//  1. 三档枚举与默认归一（空串必须落成 remind_only，否则升级即行为变更）；
//  2. exclude 的兜底过滤确实丢弃过期文档的分块（父块/FAQ 只有这一道门）；
//  3. demote 降权 + is_expired/expires_at 透传，且**不删数据**。

// expiryKBStub 是策略服务需要的最小知识库仓储面。
type expiryKBStub struct {
	kbs        map[string]*types.KnowledgeBase
	writable   map[string]bool
	updated    map[string]types.ExpiryRetrievalPolicy
	updateCall int
}

func (s *expiryKBStub) GetKnowledgeBaseByIDTrusted(
	_ context.Context, id, _ string,
) (*types.KnowledgeBase, error) {
	if kb, ok := s.kbs[id]; ok {
		return kb, nil
	}
	return nil, nil
}

func (s *expiryKBStub) UpdateExpiryRetrievalPolicy(
	_ context.Context, id string, policy types.ExpiryRetrievalPolicy,
) error {
	s.updateCall++
	if s.updated == nil {
		s.updated = make(map[string]types.ExpiryRetrievalPolicy)
	}
	s.updated[id] = policy
	if kb, ok := s.kbs[id]; ok {
		kb.ExpiryRetrievalPolicy = policy
	}
	return nil
}

func (s *expiryKBStub) CheckWritableForKB(_ context.Context, kbID string, _ uint64) (bool, error) {
	return s.writable[kbID], nil
}

// expiryAuditStub 嵌入接口，只实现 Log——其余方法本测试用不到。
type expiryAuditStub struct {
	interfaces.AuditLogService
	entries []*types.AuditLog
}

func (a *expiryAuditStub) Log(_ context.Context, e *types.AuditLog) error {
	a.entries = append(a.entries, e)
	return nil
}

func newExpiryPolicyHarness(t *testing.T) (*ExpiryPolicyService, *expiryKBStub, *expiryAuditStub) {
	t.Helper()
	kb := &types.KnowledgeBase{
		ID: "kb-1", TenantID: 11, Name: "研发部库",
		Hierarchy:             types.KBHierarchyDepartment,
		ExpiryRetrievalPolicy: types.ExpiryPolicyRemindOnly,
	}
	stub := &expiryKBStub{
		kbs:      map[string]*types.KnowledgeBase{"kb-1": kb},
		writable: map[string]bool{"kb-1": true},
	}
	audit := &expiryAuditStub{}
	svc := &ExpiryPolicyService{repo: stub, writeGate: stub, audit: audit}
	return svc, stub, audit
}

// A88①：默认值是 remind_only，未知值归一为 remind_only。
func TestExpiryPolicyDefaultsAndNormalization(t *testing.T) {
	assert.Equal(t, types.ExpiryPolicyRemindOnly, types.NormalizeExpiryRetrievalPolicy(""))
	assert.Equal(t, types.ExpiryPolicyRemindOnly, types.NormalizeExpiryRetrievalPolicy("bogus"))
	assert.Equal(t, types.ExpiryPolicyDemote, types.NormalizeExpiryRetrievalPolicy("demote"))
	assert.Equal(t, types.ExpiryPolicyExclude, types.NormalizeExpiryRetrievalPolicy("exclude"))
	assert.True(t, types.IsValidExpiryRetrievalPolicy(types.ExpiryPolicyRemindOnly))
	assert.False(t, types.IsValidExpiryRetrievalPolicy("nope"))

	// EnsureDefaults 会把空值落成默认，避免历史行走上「未知策略」分支。
	kb := &types.KnowledgeBase{}
	kb.EnsureDefaults()
	assert.Equal(t, types.ExpiryPolicyRemindOnly, kb.ExpiryRetrievalPolicy)
}

// A88②：写权限复用层级写门——有权限可写并落审计，越权 403。
func TestExpiryPolicyWriteGateAndAudit(t *testing.T) {
	svc, stub, audit := newExpiryPolicyHarness(t)
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "user-admin", Role: types.TenantRoleAdmin,
	})

	got, err := svc.SetPolicy(ctx, "kb-1", types.ExpiryPolicyExclude)
	require.NoError(t, err)
	assert.Equal(t, types.ExpiryPolicyExclude, got)
	require.Len(t, audit.entries, 1, "policy change must be audited")
	assert.Equal(t, ExpiryPolicyAuditAction, audit.entries[0].Action)

	// 同值重复提交：不写库也不写审计（避免重复点击刷屏）。
	callsBefore := stub.updateCall
	_, err = svc.SetPolicy(ctx, "kb-1", types.ExpiryPolicyExclude)
	require.NoError(t, err)
	assert.Equal(t, callsBefore, stub.updateCall, "no-op change must not write")

	// 反例：无写权限 → 403。
	ctxNoPerm := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "user-staff", Role: types.TenantRoleContributor,
	})
	stub.writable["kb-1"] = false
	_, err = svc.SetPolicy(ctxNoPerm, "kb-1", types.ExpiryPolicyDemote)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrExpiryPolicyForbidden)

	// 反例：非法策略值 → 400。
	_, err = svc.SetPolicy(ctx, "kb-1", "whatever")
	assert.ErrorIs(t, err, ErrExpiryPolicyInvalid)
}

// A88⑤：exclude 的兜底过滤丢弃过期文档分块（父块/FAQ 唯一的一道门）。
func TestExcludeDropsExpiredChunks(t *testing.T) {
	chunks := []*types.IndexWithScore{
		{ChunkID: "c-fresh", KnowledgeID: "k-fresh", Score: 1},
		{ChunkID: "c-expired", KnowledgeID: "k-expired", Score: 2},
	}
	excluded := map[string]struct{}{"k-expired": {}}

	got := filterExcludedExpired(chunks, excluded)
	require.Len(t, got, 1)
	assert.Equal(t, "c-fresh", got[0].ChunkID)

	// 负对照：不传排除集合时原样返回（说明上面确实靠集合在过滤）。
	assert.Len(t, filterExcludedExpired(chunks, nil), 2)
}

// A88④：demote 降权 + is_expired/expires_at 透传，且未过期文档不被误伤。
func TestDemoteWeightsExpiredAndPropagatesFlags(t *testing.T) {
	now := time.Now()
	past := now.Add(-48 * time.Hour)
	future := now.Add(48 * time.Hour)
	idx := knowledgeExpiryIndex{
		"k-expired": &past,
		"k-fresh":   &future,
	}

	results := []*types.SearchResult{
		{KnowledgeID: "k-expired", Score: 1.0},
		{KnowledgeID: "k-fresh", Score: 0.5},
	}
	applyDemoteExpiryToResults(results, idx, now)

	assert.True(t, results[0].IsExpired, "past deadline must be flagged")
	require.NotNil(t, results[0].ExpiresAt)
	assert.InDelta(t, types.DemoteExpiryWeight, results[0].Score, 1e-9,
		"expired hit must be scaled by the documented weight")

	assert.False(t, results[1].IsExpired, "future deadline must not be flagged")
	require.NotNil(t, results[1].ExpiresAt, "validity is still surfaced")
	assert.InDelta(t, 0.5, results[1].Score, 1e-9, "fresh hit keeps its score")

	// 降权后重排：原本 1.0 的过期文档降到 0.35，落后于 0.5 的新鲜文档。
	sortSearchResultsByScoreDesc(results)
	assert.Equal(t, "k-fresh", results[0].KnowledgeID, "demoted hit must rank below the fresh one")

	// neg对照：不降权时原顺序不变。
	plain := []*types.SearchResult{
		{KnowledgeID: "k-expired", Score: 1.0},
		{KnowledgeID: "k-fresh", Score: 0.5},
	}
	sortSearchResultsByScoreDesc(plain)
	assert.Equal(t, "k-expired", plain[0].KnowledgeID)
}

// A88⑥：exclude 只影响检索可见性，绝不删 knowledges 行——原文与管理列表必须还在。
func TestExcludeNeverDeletesRows(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Knowledge{}))

	past := time.Now().Add(-24 * time.Hour)
	row := &types.Knowledge{
		ID: "k-expired", TenantID: 11, KnowledgeBaseID: "kb-1",
		Title: "过期制度", ParseStatus: types.ParseStatusCompleted, ExpiresAt: &past,
	}
	require.NoError(t, db.Create(row).Error)

	repo := newExpiryTestKnowledgeRepo(db)
	svc := &knowledgeBaseService{kgRepo: repo}

	// exclude 下该文档确实被「检索排除」。
	expired := svc.expiredKnowledgeIDs(context.Background(),
		[]*types.KnowledgeBase{{ID: "kb-1", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyExclude}})
	assert.Equal(t, []string{"k-expired"}, expired)

	// 但原始行仍在，且管理列表（按库列举）可见。
	var count int64
	require.NoError(t, db.Model(&types.Knowledge{}).Where("id = ?", "k-expired").Count(&count).Error)
	assert.Equal(t, int64(1), count, "exclude must never delete the knowledge row")

	var listed []*types.Knowledge
	require.NoError(t, db.Where("knowledge_base_id = ?", "kb-1").Find(&listed).Error)
	assert.Len(t, listed, 1, "exclude must keep the document visible in the admin list")

	// 续期后立即恢复可检索（不再出现在过期清单里）。
	future := time.Now().Add(24 * time.Hour)
	require.NoError(t, db.Model(&types.Knowledge{}).Where("id = ?", "k-expired").
		Update("expires_at", future).Error)
	assert.Empty(t, svc.expiredKnowledgeIDs(context.Background(),
		[]*types.KnowledgeBase{{ID: "kb-1", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyExclude}}),
		"extending the deadline must restore retrievability")
}

// A88③：remind_only 不查、不过滤、不降权——与任务176 基线完全一致。
func TestRemindOnlyIsNoop(t *testing.T) {
	svc := &knowledgeBaseService{}
	kbs := []*types.KnowledgeBase{{ID: "kb-1", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyRemindOnly}}

	assert.Nil(t, svc.expiredKnowledgeIDs(context.Background(), kbs),
		"remind_only must not build an exclusion list")

	// demote 也不过滤：它需要保留这些文档（只是降权）。
	assert.Nil(t, svc.expiredKnowledgeIDs(context.Background(),
		[]*types.KnowledgeBase{{ID: "kb-1", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyDemote}}),
		"demote must keep expired documents retrievable")
}

// 组内混有多档策略时不再取「最严格」——策略是逐库属性（返工 P1-2）。
//
// 这条测试替换了原来的 TestGroupExpiryPolicyTakesStrictest：groupExpiryPolicy
// 已废弃，因为它正是多库串扰的根因（组内一个 exclude 库会把 remind_only/demote
// 库的过期文档连带误杀，主库 remind_only 时又会漏掉副库 exclude）。
func TestPerKBExpiryPolicyMapping(t *testing.T) {
	assert.Nil(t, expiryPoliciesForKBs(nil))

	byKB := expiryPoliciesForKBs([]*types.KnowledgeBase{
		{ID: "kb-remind", ExpiryRetrievalPolicy: types.ExpiryPolicyRemindOnly},
		{ID: "kb-demote", ExpiryRetrievalPolicy: types.ExpiryPolicyDemote},
		{ID: "kb-exclude", ExpiryRetrievalPolicy: types.ExpiryPolicyExclude},
		{ID: "kb-empty"}, // 空串归一为 remind_only
	})
	require.Len(t, byKB, 4)
	assert.Equal(t, types.ExpiryPolicyRemindOnly, policyForKB(byKB, "kb-remind"))
	assert.Equal(t, types.ExpiryPolicyDemote, policyForKB(byKB, "kb-demote"))
	assert.Equal(t, types.ExpiryPolicyExclude, policyForKB(byKB, "kb-exclude"))
	assert.Equal(t, types.ExpiryPolicyRemindOnly, policyForKB(byKB, "kb-empty"),
		"an empty policy column must normalize to remind_only")

	// 不在映射里的库（未加载到）= remind_only，不能默认成更严格的档。
	assert.Equal(t, types.ExpiryPolicyRemindOnly, policyForKB(byKB, "kb-unknown"))
	assert.Equal(t, types.ExpiryPolicyRemindOnly, policyForKB(nil, "kb-any"))

	assert.True(t, hasPolicy(byKB, types.ExpiryPolicyExclude))
	assert.True(t, hasPolicy(byKB, types.ExpiryPolicyDemote))
	assert.False(t, hasPolicy(map[string]types.ExpiryRetrievalPolicy{
		"kb-remind": types.ExpiryPolicyRemindOnly,
	}, types.ExpiryPolicyExclude))
}

// newExpiryTestKnowledgeRepo 用真实 sqlite 支撑两个新增的过期查询，
// 只实现本测试用到的方法（其余委托到嵌入接口）。
type expiryTestKnowledgeRepo struct {
	interfaces.KnowledgeRepository
	db *gorm.DB
}

func newExpiryTestKnowledgeRepo(db *gorm.DB) *expiryTestKnowledgeRepo {
	return &expiryTestKnowledgeRepo{db: db}
}

func (r *expiryTestKnowledgeRepo) ListExpiredKnowledgeIDs(
	_ context.Context, tenantID uint64, kbID string, now time.Time,
) ([]string, error) {
	var ids []string
	err := r.db.Model(&types.Knowledge{}).
		Where("tenant_id = ? AND knowledge_base_id = ? AND expires_at IS NOT NULL AND expires_at <= ?",
			tenantID, kbID, now).
		Pluck("id", &ids).Error
	return ids, err
}

// GetKnowledgeBatch 支撑 processSearchResultsAtRevisions 的装配路径。
//
// 只有负对照用例（remind_only 不过滤）会真的走到装配，但这两个窄查询是
// 同一条链路上必需的，因此一并实现，避免嵌入接口在运行期 panic。
func (r *expiryTestKnowledgeRepo) GetKnowledgeBatch(
	_ context.Context, tenantID uint64, ids []string,
) ([]*types.Knowledge, error) {
	var rows []*types.Knowledge
	if err := r.db.Where("tenant_id = ? AND id IN ?", tenantID, ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *expiryTestKnowledgeRepo) ListChunksByID(
	_ context.Context, tenantID uint64, chunkIDs []string,
) ([]*types.Chunk, error) {
	return nil, nil
}

// GetKnowledgeExpiryBatch 取这批文档的有效期（demote 降权与透传共用）。
func (r *expiryTestKnowledgeRepo) GetKnowledgeExpiryBatch(
	_ context.Context, ids []string,
) (map[string]*time.Time, error) {
	type row struct {
		ID        string
		ExpiresAt *time.Time
	}
	var rows []row
	if err := r.db.Model(&types.Knowledge{}).Select("id", "expires_at").
		Where("id IN ?", ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]*time.Time, len(rows))
	for _, x := range rows {
		if x.ExpiresAt != nil {
			out[x.ID] = x.ExpiresAt
		}
	}
	return out, nil
}

// A88⑤ 的端到端兜底门：dropKnownExpiredChunks 必须真的丢掉过期文档分块。
//
// 这是父块水合与 FAQ 相邻问唯一的过滤点——引擎侧的 ExcludeKnowledgeIDs 对
// chunk_id 直查无效，所以这里必须单独覆盖（上面那个用例只测了过滤函数本身）。
func TestDropKnownExpiredChunksUsesDBState(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Knowledge{}))

	past := time.Now().Add(-24 * time.Hour)
	require.NoError(t, db.Create(&types.Knowledge{
		ID: "k-expired", TenantID: 11, KnowledgeBaseID: "kb-1",
		Title: "过期制度", ParseStatus: types.ParseStatusCompleted, ExpiresAt: &past,
	}).Error)

	repo := newExpiryTestKnowledgeRepo(db)
	svc := &knowledgeBaseService{
		kgRepo: repo,
		// 返工 P1-2 后兜底门只对 exclude 库过滤，所以这里必须显式给策略。
		repo: &expiryKBLookupStub{kb: &types.KnowledgeBase{
			ID: "kb-1", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyExclude,
		}},
	}
	chunks := []*types.IndexWithScore{
		{ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeID: "k-expired", Score: 1},
		{ChunkID: "c2", KnowledgeBaseID: "kb-1", KnowledgeID: "k-fresh", Score: 0.5},
	}

	got := svc.dropKnownExpiredChunks(context.Background(), chunks)
	require.Len(t, got, 1, "expired document chunks must be dropped by the fallback gate")
	assert.Equal(t, "c2", got[0].ChunkID)
}

// expiryKBLookupStub 只满足 dropKnownExpiredChunks 用到的 GetKnowledgeBaseByIDs。
type expiryKBLookupStub struct {
	interfaces.KnowledgeBaseRepository
	kb *types.KnowledgeBase
}

func (s *expiryKBLookupStub) GetKnowledgeBaseByIDs(
	_ context.Context, ids []string,
) ([]*types.KnowledgeBase, error) {
	for _, id := range ids {
		if s.kb != nil && s.kb.ID == id {
			return []*types.KnowledgeBase{s.kb}, nil
		}
	}
	return nil, nil
}

// A88⑤ 接线守卫：processSearchResultsWithExpiry 在 exclude 下必须真的调用兜底门。
//
// 这条断言的是「接线」而不是「函数本身」——只测 dropKnownExpiredChunks 无法
// 发现「函数写对了但没被调用」这种漏接，而那正是交付单点名的负对照。
func TestProcessSearchResultsWiresExcludeGate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Knowledge{}))

	past := time.Now().Add(-24 * time.Hour)
	require.NoError(t, db.Create(&types.Knowledge{
		ID: "k-expired", TenantID: 11, KnowledgeBaseID: "kb-1",
		Title: "过期制度", ParseStatus: types.ParseStatusCompleted, ExpiresAt: &past,
	}).Error)

	svc := &knowledgeBaseService{
		kgRepo: newExpiryTestKnowledgeRepo(db),
		repo: &expiryKBLookupStub{kb: &types.KnowledgeBase{
			ID: "kb-1", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyExclude,
		}},
	}
	chunks := []*types.IndexWithScore{
		{ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeID: "k-expired", Score: 1},
	}
	// exclude 应先把过期分块清空，于是装配拿到空候选直接返回、不产出任何结果。
	// 返工后策略由逐库映射驱动，这里显式传政策表（也可传 nil 让实现自查）。
	policyByKB := map[string]types.ExpiryRetrievalPolicy{"kb-1": types.ExpiryPolicyExclude}
	results, err := svc.processSearchResultsWithExpiry(newSharedAccessContext(), chunks, 5, false, policyByKB)
	require.NoError(t, err)
	assert.Empty(t, results, "exclude must wire the fallback gate before assembly")
}

// 负对照（返工 P1-2）：remind_only / demote 库**不得**触发引擎侧排除清单。
//
// 只测「dropKnownExpiredChunks 丢得掉」无法发现「不该丢时也丢了」——那正是
// 多库串扰。这里直接盯策略层：非 exclude 库一律不查过期清单（零额外查询）。
func TestRemindOnlyNeverCollectsExpiredIDs(t *testing.T) {
	var listCalls int
	svc := &knowledgeBaseService{
		kgRepo: &countedExpiryRepo{onList: func() { listCalls++ }},
	}
	// 混合档位但无 exclude：即便调用方想过滤，也不该产生任何查询。
	got := svc.expiredKnowledgeIDs(context.Background(), []*types.KnowledgeBase{
		{ID: "kb-remind", TenantID: 11, ExpiryRetrievalPolicy: types.ExpiryPolicyRemindOnly},
		{ID: "kb-demote", TenantID: 1, ExpiryRetrievalPolicy: types.ExpiryPolicyDemote},
	})
	assert.Nil(t, got, "no exclude KB means no exclusion list")
	assert.Equal(t, 0, listCalls,
		"remind_only/demote must not query the expired list at all (no cross-KB contamination)")

	// 正对照：同样的桩换成 exclude 库就必须查一次，证明上面的 0 是「没查」而非「桩坏了」。
	got = svc.expiredKnowledgeIDs(context.Background(), []*types.KnowledgeBase{
		{ID: "kb-exclude", TenantID: 1, ExpiryRetrievalPolicy: types.ExpiryPolicyExclude},
	})
	assert.Nil(t, got)
	assert.Equal(t, 1, listCalls, "the exclude KB must be queried exactly once")
}

// countedExpiryRepo 只用于统计「过期清单查询」是否被触发。
type countedExpiryRepo struct {
	interfaces.KnowledgeRepository
	onList func()
}

func (r *countedExpiryRepo) ListExpiredKnowledgeIDs(
	_ context.Context, _ uint64, _ string, _ time.Time,
) ([]string, error) {
	if r.onList != nil {
		r.onList()
	}
	return nil, nil
}
