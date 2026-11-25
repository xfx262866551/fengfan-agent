package service

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeFeedbackRepo 是内存版仓储，覆盖任务156 用到的全部方法。
type fakeFeedbackRepo struct {
	rows      []*types.MessageFeedback
	markCalls [][]string
}

func (r *fakeFeedbackRepo) Create(_ context.Context, fb *types.MessageFeedback) error {
	if fb.ID == "" {
		fb.ID = "fb-" + time.Now().Format("150405.000000000")
	}
	r.rows = append(r.rows, fb)
	return nil
}

func (r *fakeFeedbackRepo) ListDisliked(
	_ context.Context, tenantID uint64, _ int,
) ([]*types.MessageFeedback, error) {
	var out []*types.MessageFeedback
	for _, row := range r.rows {
		if row.TenantID == tenantID && row.Rating == types.FeedbackRatingDown && !row.UsedInGolden {
			out = append(out, row)
		}
	}
	return out, nil
}

func (r *fakeFeedbackRepo) MarkUsedInGolden(
	_ context.Context, tenantID uint64, ids []string,
) error {
	r.markCalls = append(r.markCalls, ids)
	for _, row := range r.rows {
		if row.TenantID != tenantID {
			continue
		}
		for _, id := range ids {
			if row.ID == id {
				row.UsedInGolden = true
			}
		}
	}
	return nil
}

func (r *fakeFeedbackRepo) GetByID(
	_ context.Context, tenantID uint64, id string,
) (*types.MessageFeedback, error) {
	for _, row := range r.rows {
		if row.ID == id && row.TenantID == tenantID {
			return row, nil
		}
	}
	return nil, nil
}

func (r *fakeFeedbackRepo) ListPendingDown(
	_ context.Context, tenantIDs []uint64, reason string, limit, offset int,
) ([]*types.MessageFeedback, int64, map[string]int64, error) {
	counts := map[string]int64{}
	var matched []*types.MessageFeedback
	inScope := map[uint64]bool{}
	for _, id := range tenantIDs {
		inScope[id] = true
	}
	for _, row := range r.rows {
		if !inScope[row.TenantID] || row.Rating != types.FeedbackRatingDown || row.UsedInGolden {
			continue
		}
		counts[row.Reason]++
		if reason == "" || row.Reason == reason {
			matched = append(matched, row)
		}
	}
	total := int64(len(matched))
	if offset > len(matched) {
		return nil, total, counts, nil
	}
	end := offset + limit
	if end > len(matched) {
		end = len(matched)
	}
	return matched[offset:end], total, counts, nil
}

// 任务156 ①：点踩原因白名单校验。
func TestFeedbackSubmitReasonWhitelist(t *testing.T) {
	svc := NewFeedbackService(&fakeFeedbackRepo{})
	ctx := context.Background()

	for _, reason := range types.FeedbackReasons {
		fb, err := svc.Submit(ctx, 1, "u1", "s1", "m1", "问题", types.FeedbackRatingDown, "", reason)
		require.NoErrorf(t, err, "reason %q 应合法", reason)
		assert.Equal(t, reason, fb.Reason)
	}

	// 空串（旧客户端不传）必须仍然可用：NOT NULL DEFAULT '' 的语义兜底。
	fb, err := svc.Submit(ctx, 1, "u1", "s1", "m1", "问题", types.FeedbackRatingDown, "", "")
	require.NoError(t, err, "空 reason 必须向后兼容")
	assert.Equal(t, "", fb.Reason)

	for _, bad := range []string{"bogus", "missing_citations", "out dated"} {
		_, err := svc.Submit(ctx, 1, "u1", "s1", "m1", "问题", types.FeedbackRatingDown, "", bad)
		require.ErrorIsf(t, err, ErrInvalidFeedbackReason, "reason %q 应被拒", bad)
	}
}

// 原因大小写与空白应被规范化，而不是被当成非法值拒绝。
func TestFeedbackSubmitReasonNormalized(t *testing.T) {
	svc := NewFeedbackService(&fakeFeedbackRepo{})
	fb, err := svc.Submit(context.Background(), 1, "u1", "", "",
		"问题", "DOWN", "", "  OUTDATED  ")
	require.NoError(t, err)
	assert.Equal(t, types.FeedbackRatingDown, fb.Rating)
	assert.Equal(t, types.FeedbackReasonOutdated, fb.Reason)
}

// 任务156 ③：待处理队列按原因筛选，且 reason_counts 覆盖全部桶。
func TestFeedbackPendingQueueReasonFilter(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	svc.WithPromoteFaqDeps(nil, nil, nil, nil, companyTenantTree(), nil)
	ctx := context.Background()

	for _, reason := range []string{
		types.FeedbackReasonOutdated,
		types.FeedbackReasonOutdated,
		types.FeedbackReasonIrrelevant,
		"",
	} {
		_, err := svc.Submit(ctx, 7, "u1", "s1", "m1", "问题", types.FeedbackRatingDown, "", reason)
		require.NoError(t, err)
	}
	// 别家的点踩不能出现在本租户队列里。
	_, err := svc.Submit(ctx, 9, "u2", "s2", "m2", "别家问题", types.FeedbackRatingDown,
		"", types.FeedbackReasonOutdated)
	require.NoError(t, err)

	// 队列是公司范围的：调用者必须是公司根租户（1）的 admin，数据在子部门 7。
	admin := companyAdminCaller()
	all, err := svc.PendingDown(ctx, admin, "", 50, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 4, all.Total)
	assert.EqualValues(t, 2, all.ReasonCounts[types.FeedbackReasonOutdated])
	assert.EqualValues(t, 1, all.ReasonCounts[types.FeedbackReasonIrrelevant])
	assert.EqualValues(t, 1, all.ReasonCounts[""], "未分类也要单独成桶")

	filtered, err := svc.PendingDown(ctx, admin, types.FeedbackReasonOutdated, 50, 0)
	require.NoError(t, err)
	assert.EqualValues(t, 2, filtered.Total)
	assert.EqualValues(t, 2, filtered.ReasonCounts[types.FeedbackReasonOutdated],
		"筛选后 counts 仍应给出全部桶，供前端渲染筛选标签")

	// 非法筛选值必须是 400 级错误，而不是静默返回空列表。
	_, err = svc.PendingDown(ctx, admin, "not_a_reason", 50, 0)
	require.ErrorIs(t, err, ErrInvalidFeedbackReason)
}

// ---- PromoteToFAQ 的依赖桩 ----

// companyTenantTree 造一个「租户 1 = 公司根，7 是它的子部门」的层级，
// 供治理权限判定使用：只有根租户的 admin 能通过。
func companyTenantTree() *fakeQualityTenants {
	root := uint64(1)
	return &fakeQualityTenants{
		tenants: map[uint64]*types.Tenant{
			1: {ID: 1},
			7: {ID: 7, ParentID: &root},
		},
		children: []*types.Tenant{{ID: 7, ParentID: &root}},
	}
}

// companyAdminCaller 造一个公司根租户（id=1）的 admin 调用者。
func companyAdminCaller() types.Caller {
	return types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleAdmin}
}

type fakeKBLookup struct {
	kbs map[string]*types.KnowledgeBase
}

func (s *fakeKBLookup) GetKnowledgeBaseByIDForCaller(
	_ context.Context, id string,
) (*types.KnowledgeBase, error) {
	return s.kbs[id], nil
}

type fakeKBWriteTier struct {
	allowed map[string]bool
	calls   []string
}

func (c *fakeKBWriteTier) CheckWritableForKB(
	_ context.Context, kbID string, _ uint64,
) (bool, error) {
	c.calls = append(c.calls, kbID)
	return c.allowed[kbID], nil
}

type fakeFAQWriter struct {
	created []*types.FAQEntryPayload
	kbIDs   []string
}

func (s *fakeFAQWriter) CreateFAQEntry(
	_ context.Context, kbID string, payload *types.FAQEntryPayload,
) (*types.FAQEntry, error) {
	s.kbIDs = append(s.kbIDs, kbID)
	s.created = append(s.created, payload)
	return &types.FAQEntry{ID: int64(len(s.created)), KnowledgeBaseID: kbID}, nil
}

// 任务156 ④（负对照）：目标库无写权限 → 403，且库内容零变化。
func TestPromoteToFAQRejectsReadOnlyKB(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	ctx := context.Background()

	fb, err := svc.Submit(ctx, 1, "u1", "s1", "m1", "报销怎么走", types.FeedbackRatingDown, "",
		types.FeedbackReasonOutdated)
	require.NoError(t, err)

	faq := &fakeFAQWriter{}
	tier := &fakeKBWriteTier{allowed: map[string]bool{"kb-readonly": false}}
	svc.WithPromoteFaqDeps(
		&fakeKBLookup{kbs: map[string]*types.KnowledgeBase{
			"kb-readonly": {ID: "kb-readonly", TenantID: 1},
		}},
		faq, tier, nil, companyTenantTree(), nil,
	)

	_, err = svc.PromoteToFAQ(ctx, companyAdminCaller(), fb.ID, PromoteFAQInput{
		KBID: "kb-readonly", Question: "报销怎么走", Answer: "先填单再审批",
	})
	require.Error(t, err, "只读库必须被拒")

	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr, "应返回 AppError")
	assert.Equal(t, 403, appErr.HTTPCode)

	// 负对照的核心断言：库内容零变化、反馈未被标记为已处理。
	assert.Empty(t, faq.created, "只读库不得写入任何 FAQ")
	assert.False(t, fb.UsedInGolden, "被拒的转换不能把反馈标记为已处理")
	assert.Equal(t, []string{"kb-readonly"}, tier.calls, "写权限校验必须真的被调用")
}

// 任务156 ⑤：可写库 → 成功，FAQ 落库、反馈置为已处理。
func TestPromoteToFAQWritesFAQ(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	ctx := context.Background()

	fb, err := svc.Submit(ctx, 1, "u1", "s1", "m1", "年假几天", types.FeedbackRatingDown, "",
		types.FeedbackReasonMissingCitation)
	require.NoError(t, err)

	faq := &fakeFAQWriter{}
	svc.WithPromoteFaqDeps(
		&fakeKBLookup{kbs: map[string]*types.KnowledgeBase{
			"kb-rw": {ID: "kb-rw", TenantID: 1},
		}},
		faq, &fakeKBWriteTier{allowed: map[string]bool{"kb-rw": true}}, nil, companyTenantTree(), nil,
	)

	res, err := svc.PromoteToFAQ(ctx, companyAdminCaller(), fb.ID, PromoteFAQInput{
		KBID: "kb-rw", Question: "年假几天", Answer: "入职满一年 5 天",
	})
	require.NoError(t, err)
	assert.Equal(t, "kb-rw", res.KnowledgeBaseID)
	assert.Equal(t, int64(1), res.FAQEntryID)

	require.Len(t, faq.created, 1)
	assert.Equal(t, "年假几天", faq.created[0].StandardQuestion)
	assert.Equal(t, []string{"入职满一年 5 天"}, faq.created[0].Answers)
	assert.True(t, fb.UsedInGolden, "转换后应复用 used_in_golden 表达已处理")
}

// 跨租户库不得作为转 FAQ 目标（即使它对调用者可读）。
func TestPromoteToFAQRejectsForeignTenantKB(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	ctx := context.Background()

	fb, err := svc.Submit(ctx, 1, "u1", "s1", "m1", "问题", types.FeedbackRatingDown, "", "")
	require.NoError(t, err)

	faq := &fakeFAQWriter{}
	svc.WithPromoteFaqDeps(
		&fakeKBLookup{kbs: map[string]*types.KnowledgeBase{
			"kb-other": {ID: "kb-other", TenantID: 2},
		}},
		faq, &fakeKBWriteTier{allowed: map[string]bool{"kb-other": true}}, nil, companyTenantTree(), nil,
	)

	_, err = svc.PromoteToFAQ(ctx, companyAdminCaller(), fb.ID, PromoteFAQInput{
		KBID: "kb-other", Question: "问题", Answer: "答案",
	})
	require.Error(t, err)
	assert.Empty(t, faq.created, "别家租户的库不得写入")
}

// 反馈行不存在 → 404，不写 FAQ。
func TestPromoteToFAQUnknownFeedback(t *testing.T) {
	svc := NewFeedbackService(&fakeFeedbackRepo{})
	faq := &fakeFAQWriter{}
	svc.WithPromoteFaqDeps(
		&fakeKBLookup{kbs: map[string]*types.KnowledgeBase{"kb": {ID: "kb", TenantID: 1}}},
		faq, &fakeKBWriteTier{allowed: map[string]bool{"kb": true}}, nil, companyTenantTree(), nil,
	)
	_, err := svc.PromoteToFAQ(context.Background(), companyAdminCaller(), "missing", PromoteFAQInput{
		KBID: "kb", Question: "q", Answer: "a",
	})
	require.Error(t, err)
	assert.Empty(t, faq.created)
}

// 依赖未接线时报 503，而不是静默写入一条无审计的 FAQ。
func TestPromoteToFAQUnwiredDeps(t *testing.T) {
	svc := NewFeedbackService(&fakeFeedbackRepo{})
	_, err := svc.PromoteToFAQ(context.Background(), companyAdminCaller(), "any", PromoteFAQInput{
		KBID: "kb", Question: "q", Answer: "a",
	})
	require.Error(t, err)
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, 503, appErr.HTTPCode)
}
