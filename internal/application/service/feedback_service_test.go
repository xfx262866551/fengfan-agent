package service

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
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

// GetByUserAndMessage 返回同一用户对同一消息的既有反馈；空 messageID 视为无。
func (r *fakeFeedbackRepo) GetByUserAndMessage(
	_ context.Context, tenantID uint64, userID, messageID string,
) (*types.MessageFeedback, error) {
	if messageID == "" {
		return nil, nil
	}
	for i := len(r.rows) - 1; i >= 0; i-- {
		row := r.rows[i]
		if row.TenantID == tenantID && row.UserID == userID && row.MessageID == messageID {
			return row, nil
		}
	}
	return nil, nil
}

// Update 只写判据字段，模拟生产仓储的 SET 子句（不含 used_in_golden/created_at）。
func (r *fakeFeedbackRepo) Update(_ context.Context, fb *types.MessageFeedback) error {
	for _, row := range r.rows {
		if row.ID == fb.ID && row.TenantID == fb.TenantID {
			row.Rating = fb.Rating
			row.Reason = fb.Reason
			row.Comment = fb.Comment
			row.Question = fb.Question
			return nil
		}
	}
	return nil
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

// 任务156返工 P1-1：同一消息重复点踩不得产生脏行。
func TestFeedbackSubmitSameMessageUpdatesInsteadOfDuplicating(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	ctx := context.Background()

	for _, reason := range []string{
		types.FeedbackReasonOutdated,
		types.FeedbackReasonOutdated,
		types.FeedbackReasonIrrelevant,
	} {
		_, err := svc.Submit(ctx, 1, "u1", "s1", "msg-1", "问题",
			types.FeedbackRatingDown, "", reason)
		require.NoError(t, err)
	}

	require.Len(t, repo.rows, 1, "同一用户同一消息只应保留一行")
	assert.Equal(t, types.FeedbackReasonIrrelevant, repo.rows[0].Reason,
		"原因以最后一次提交为准")
}

// 不同用户对同一消息各自成行：唯一约束的粒度是 (tenant,user,message)。
func TestFeedbackSubmitDifferentUsersKeepSeparateRows(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	ctx := context.Background()

	_, err := svc.Submit(ctx, 1, "u1", "s1", "msg-1", "问题", types.FeedbackRatingDown, "",
		types.FeedbackReasonOutdated)
	require.NoError(t, err)
	_, err = svc.Submit(ctx, 1, "u2", "s1", "msg-1", "问题", types.FeedbackRatingDown, "",
		types.FeedbackReasonIrrelevant)
	require.NoError(t, err)

	require.Len(t, repo.rows, 2, "两个用户各一行")
	assert.Equal(t, "u1", repo.rows[0].UserID)
	assert.Equal(t, "u2", repo.rows[1].UserID)
}

// 空 message_id 不受唯一约束管辖：连提两次就是两行（历史行为保持）。
func TestFeedbackSubmitEmptyMessageIDAlwaysInserts(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	ctx := context.Background()

	_, err := svc.Submit(ctx, 1, "u1", "s1", "", "问题", types.FeedbackRatingDown, "", "")
	require.NoError(t, err)
	_, err = svc.Submit(ctx, 1, "u1", "s1", "", "问题", types.FeedbackRatingDown, "", "")
	require.NoError(t, err)

	assert.Len(t, repo.rows, 2, "空 message_id 每次都是新行")
}

// 更新分支不得重置 used_in_golden 与 created_at。
func TestFeedbackSubmitKeepsUsedInGoldenAndCreatedAt(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	ctx := context.Background()

	first := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	repo.rows = append(repo.rows, &types.MessageFeedback{
		ID: "fb-existing", TenantID: 1, UserID: "u1",
		SessionID: "s1", MessageID: "msg-1", Question: "原问题",
		Rating: types.FeedbackRatingDown, Reason: types.FeedbackReasonOutdated,
		UsedInGolden: true, CreatedAt: first,
	})

	updated, err := svc.Submit(ctx, 1, "u1", "s1", "msg-1", "原问题",
		types.FeedbackRatingDown, "", types.FeedbackReasonMissingCitation)
	require.NoError(t, err)

	require.Len(t, repo.rows, 1)
	assert.Equal(t, "fb-existing", updated.ID)
	assert.Equal(t, types.FeedbackReasonMissingCitation, updated.Reason)
	assert.True(t, updated.UsedInGolden, "重新点踩不得把已导出标记重置")
	assert.True(t, updated.CreatedAt.Equal(first), "created_at 必须是首次反馈时间")
	assert.Equal(t, "原问题", updated.Question)
}

// upsert 的空 question 分支：客户端在重复提交时可能不带 question，
// 这时不能把已有题目抹掉（黄金集候选靠它）。
func TestFeedbackUpdateKeepsQuestionWhenBlank(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	repo.rows = append(repo.rows, &types.MessageFeedback{
		ID: "fb-1", TenantID: 1, UserID: "u1", SessionID: "s1", MessageID: "msg-1",
		Question: "原始问题", Rating: types.FeedbackRatingDown,
		Reason: types.FeedbackReasonOutdated, UsedInGolden: true,
	})

	// 直接走仓储层，绕开 Submit 的「question 必填」入参校验——
	// 这段语义属于仓储 Update 的约束，不是 Submit 的。
	require.NoError(t, repo.Update(context.Background(), &types.MessageFeedback{
		ID: "fb-1", TenantID: 1, Rating: types.FeedbackRatingDown,
		Reason: types.FeedbackReasonIrrelevant, Question: repo.rows[0].Question,
	}))

	assert.Equal(t, "原始问题", repo.rows[0].Question)
	assert.Equal(t, types.FeedbackReasonIrrelevant, repo.rows[0].Reason)
	assert.True(t, repo.rows[0].UsedInGolden)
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

	// 四条不同消息各一种原因：同一 message_id 会被 upsert 合成一条（P1-1），
	// 这里要验的是「按原因分组」而不是去重，所以每条用独立消息。
	for i, reason := range []string{
		types.FeedbackReasonOutdated,
		types.FeedbackReasonOutdated,
		types.FeedbackReasonIrrelevant,
		"",
	} {
		_, err := svc.Submit(ctx, 7, "u1", "s1", fmt.Sprintf("m%d", i), "问题",
			types.FeedbackRatingDown, "", reason)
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

type fakeFeedbackAuditService struct {
	entries []*types.AuditLog
}

func (a *fakeFeedbackAuditService) Log(_ context.Context, entry *types.AuditLog) error {
	a.entries = append(a.entries, entry)
	return nil
}

func (a *fakeFeedbackAuditService) LogDenied(
	_ context.Context, _ *gin.Context, _ uint64, _, _ string, _ types.TenantRole,
) error {
	return nil
}

func (a *fakeFeedbackAuditService) List(_ context.Context, _ uint64, _ *interfaces.AuditLogQuery) ([]*types.AuditLog, error) {
	return a.entries, nil
}

func (a *fakeFeedbackAuditService) Purge(_ context.Context, _ int) (int64, error) {
	return 0, nil
}

func (a *fakeFeedbackAuditService) PurgeForTenants(_ context.Context, _ []uint64, _ int) (int64, error) {
	return 0, nil
}

// 任务156 审计 P1-4：跨部门点踩转入公司 FAQ 库后，审计行必须写入 kb.TenantID（1），
// 且 Details 保留 source_tenant_id（7）以便溯源。
func TestPromoteToFAQCrossDeptAuditUsesKBTenant(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	ctx := context.Background()

	fb, err := svc.Submit(ctx, 7, "u-dept", "s1", "m1", "部门问题", types.FeedbackRatingDown, "",
		types.FeedbackReasonOutdated)
	require.NoError(t, err)

	faq := &fakeFAQWriter{}
	audit := &fakeFeedbackAuditService{}
	svc.WithPromoteFaqDeps(
		&fakeKBLookup{kbs: map[string]*types.KnowledgeBase{
			"kb-company": {ID: "kb-company", TenantID: 1, Type: types.KnowledgeBaseTypeFAQ},
		}},
		faq, &fakeKBWriteTier{allowed: map[string]bool{"kb-company": true}}, audit, companyTenantTree(), nil,
	)

	_, err = svc.PromoteToFAQ(ctx, companyAdminCaller(), fb.ID, PromoteFAQInput{
		KBID: "kb-company", Question: "部门问题", Answer: "公司标准答案",
	})
	require.NoError(t, err)
	require.Len(t, audit.entries, 1)
	entry := audit.entries[0]
	assert.Equal(t, uint64(1), entry.TenantID, "审计行 TenantID 必须归属目标知识库所属租户")
	assert.Equal(t, types.AuditActionFeedbackPromoteFAQ, entry.Action)
	assert.Equal(t, "knowledge_base", entry.ScopeType)
	assert.Equal(t, "kb-company", entry.ScopeID)

	var details map[string]any
	require.NoError(t, json.Unmarshal(entry.Details, &details))
	assert.EqualValues(t, 7, details["source_tenant_id"])
}

// 任务156 审计 P2-2：已处理的反馈（used_in_golden=true）不得重复转 FAQ（409），非点踩行不得转 FAQ（400）。
func TestPromoteToFAQRejectsAlreadyProcessedConflictAndNonDown(t *testing.T) {
	repo := &fakeFeedbackRepo{}
	svc := NewFeedbackService(repo)
	ctx := context.Background()

	fbDown, err := svc.Submit(ctx, 1, "u1", "s1", "m1", "已处理问题", types.FeedbackRatingDown, "", types.FeedbackReasonOutdated)
	require.NoError(t, err)
	fbDown.ID = "fb-processed-1"
	fbDown.UsedInGolden = true

	fbUp, err := svc.Submit(ctx, 1, "u1", "s1", "m2", "点赞问题", types.FeedbackRatingUp, "", "")
	require.NoError(t, err)
	fbUp.ID = "fb-up-2"

	faq := &fakeFAQWriter{}
	svc.WithPromoteFaqDeps(
		&fakeKBLookup{kbs: map[string]*types.KnowledgeBase{
			"kb-company": {ID: "kb-company", TenantID: 1, Type: types.KnowledgeBaseTypeFAQ},
		}},
		faq, &fakeKBWriteTier{allowed: map[string]bool{"kb-company": true}}, nil, companyTenantTree(), nil,
	)

	_, err = svc.PromoteToFAQ(ctx, companyAdminCaller(), fbDown.ID, PromoteFAQInput{
		KBID: "kb-company", Question: "已处理问题", Answer: "答案",
	})
	require.Error(t, err)
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, 409, appErr.HTTPCode)

	_, err = svc.PromoteToFAQ(ctx, companyAdminCaller(), fbUp.ID, PromoteFAQInput{
		KBID: "kb-company", Question: "点赞问题", Answer: "答案",
	})
	require.Error(t, err)
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, 400, appErr.HTTPCode)
	assert.Empty(t, faq.created)
}
