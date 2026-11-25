package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ErrInvalidFeedback 反馈参数非法（rating 非 up/down 或问题为空）。
var ErrInvalidFeedback = errors.New("feedback: rating must be up or down and question is required")

// ErrInvalidFeedbackReason 点踩原因不在白名单内（任务156/A82）。
var ErrInvalidFeedbackReason = errors.New("feedback: reason must be one of " +
	"outdated/missing_citation/wrong_scope/irrelevant/other")

// FeedbackService 答案反馈（点踩/点赞）与黄金集候选（tasks.md 任务27），
// 以及任务156/A82 的知识质量运营闭环（待处理队列 + 一键转 FAQ）。
type FeedbackService struct {
	repo interfaces.MessageFeedbackRepository
	// kbWriteTier 校验目标库可写（A32 层级写判定）。转 FAQ 前必须过这一关，
	// 否则公司管理员能把内容写进他只读的库。
	kbWriteTier KBTierWriteChecker
	kbService   promoteKBLookup
	faqService  promoteFAQWriter
	audit       interfaces.AuditLogService
	// tenants 用于判定「公司根管理员」：治理队列与转 FAQ 只对公司管理员开放，
	// 而路由守卫只表达"本租户是否 admin"，部门管理员在自己的子租户里正是
	// admin，所以这条必须先在这里判。
	tenants knowledgeQualityTenantLookup
	// grantWriter 为下游 RequireKBWrite 授出目标库的写 grant。
	grantWriter kbWriteGranter
}

// promoteKBLookup 是转 FAQ 需要的最小知识库能力。用窄接口而不是整个
// KnowledgeBaseService：这里只要"按调用者可见性取一个库"，而那个接口有
// 二十来个方法，测试无须为其全部造桩。
type promoteKBLookup interface {
	GetKnowledgeBaseByIDForCaller(ctx context.Context, id string) (*types.KnowledgeBase, error)
}

// promoteFAQWriter 是转 FAQ 需要的最小知识能力。
type promoteFAQWriter interface {
	CreateFAQEntry(ctx context.Context, kbID string, payload *types.FAQEntryPayload) (*types.FAQEntry, error)
}

// kbWriteGranter 把「调用者对该库有写权限」这一事实写进上下文，供下游
// RequireKBWrite 消费。生产实现基于 access.ResolveKB。
type kbWriteGranter interface {
	GrantKBWrite(ctx context.Context, caller types.Caller, kb *types.KnowledgeBase) (context.Context, error)
}

// KBTierWriteChecker mirrors access.KBWriteTierChecker without importing the
// access package from the service layer.
type KBTierWriteChecker interface {
	CheckWritableForKB(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
}

// NewFeedbackService constructs the service.
func NewFeedbackService(repo interfaces.MessageFeedbackRepository) *FeedbackService {
	return &FeedbackService{repo: repo}
}

// WithPromoteFaqDeps wires the dependencies used by PromoteToFAQ. Optional:
// when any of them is nil the promote endpoint reports 503 instead of writing
// an unaudited FAQ.
func (s *FeedbackService) WithPromoteFaqDeps(
	kbService promoteKBLookup,
	faqService promoteFAQWriter,
	writeTier KBTierWriteChecker,
	audit interfaces.AuditLogService,
	tenants knowledgeQualityTenantLookup,
	grantWriter kbWriteGranter,
) *FeedbackService {
	s.kbService = kbService
	s.faqService = faqService
	s.kbWriteTier = writeTier
	s.audit = audit
	s.tenants = tenants
	s.grantWriter = grantWriter
	return s
}

// Submit records one answer feedback. Down votes with a question become
// golden-set candidates.
//
// reason 只对点踩有意义；点赞传了也照存（便于统计误点），但只校验白名单。
// 空串合法：旧客户端不带该字段时落库为未分类。
func (s *FeedbackService) Submit(
	ctx context.Context, tenantID uint64, userID, sessionID, messageID, question, rating, comment, reason string,
) (*types.MessageFeedback, error) {
	rating = strings.ToLower(strings.TrimSpace(rating))
	question = strings.TrimSpace(question)
	reason = strings.ToLower(strings.TrimSpace(reason))
	if (rating != types.FeedbackRatingUp && rating != types.FeedbackRatingDown) || question == "" {
		return nil, ErrInvalidFeedback
	}
	if !types.IsValidFeedbackReason(reason) {
		return nil, ErrInvalidFeedbackReason
	}
	fb := &types.MessageFeedback{
		TenantID: tenantID, UserID: userID,
		SessionID: sessionID, MessageID: messageID,
		Question: question, Rating: rating, Comment: comment, Reason: reason,
	}

	// 同一 (tenant,user,message) 只保留一条：已存在则就地更新判据，避免运营
	// 队列被重复提交放大（任务156返工 P1-1）。
	//
	// 唯一索引 uq_message_feedback_user_message 是并发下的最终防线，这里的
	// 先查只是让常见路径少一次唯一冲突异常。
	//
	// messageID == "" 时跳过先查后写：空串没有「同一条消息」的语义，且不受
	// 唯一约束管辖（历史数据里就有空串行）。
	if messageID != "" {
		existing, err := s.repo.GetByUserAndMessage(ctx, tenantID, userID, messageID)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			existing.Rating = rating
			existing.Reason = reason
			existing.Comment = comment
			// 空 question 不覆盖已有值：有些客户端只在首次提交时带 question。
			if question != "" {
				existing.Question = question
			}
			// Update 只写 rating/reason/comment/question，不会重置
			// used_in_golden（否则同一条会被重复导出黄金集）也不会改
			// created_at（首次反馈时间保持权威）。
			if err := s.repo.Update(ctx, existing); err != nil {
				return nil, err
			}
			return existing, nil
		}
	}

	if err := s.repo.Create(ctx, fb); err != nil {
		// 并发下两个请求可能同时通过上面的先查：唯一索引会让后者失败。
		// 此时退化为更新，把用户这次的判断落到已存在的那一行上。
		if messageID != "" && isDuplicateKeyError(err) {
			existing, getErr := s.repo.GetByUserAndMessage(ctx, tenantID, userID, messageID)
			if getErr != nil {
				return nil, getErr
			}
			if existing != nil {
				existing.Rating = rating
				existing.Reason = reason
				existing.Comment = comment
				if question != "" {
					existing.Question = question
				}
				if updateErr := s.repo.Update(ctx, existing); updateErr != nil {
					return nil, updateErr
				}
				return existing, nil
			}
		}
		return nil, err
	}
	return fb, nil
}

// isDuplicateKeyError 判断错误是否为唯一约束冲突。
//
// 用字符串匹配而不是驱动错误码：PostgreSQL（pq/pgx）与 SQLite 的错误类型
// 不同，而这条路径只做「冲突则退化为更新」，误判成 false 也只是把错误原样
// 返回给调用方，不会造成错误写入。
func isDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "sqlite_constraint_unique")
}

// GoldenCandidates returns the tenant's not-yet-exported disliked questions.
func (s *FeedbackService) GoldenCandidates(
	ctx context.Context, tenantID uint64, limit int,
) ([]*types.MessageFeedback, error) {
	return s.repo.ListDisliked(ctx, tenantID, limit)
}

// MarkExported flags candidates after the eval runner appended them.
// tenantID scopes the write to the workspace the candidates came from.
func (s *FeedbackService) MarkExported(ctx context.Context, tenantID uint64, ids []string) error {
	return s.repo.MarkUsedInGolden(ctx, tenantID, ids)
}

// PendingQueue is one page of the operations queue plus the reason buckets.
type PendingQueue struct {
	Items        []*types.MessageFeedback `json:"items"`
	Total        int64                    `json:"total"`
	Limit        int                      `json:"limit"`
	Offset       int                      `json:"offset"`
	ReasonCounts map[string]int64         `json:"reason_counts"`
}

// PendingDown 返回待处理点踩队列（任务156/A82）。
//
// 队列是**公司范围**的：作用域取公司根租户 + 全部子部门，而不是调用者当前
// 所在的那一个租户。这与 §4 ⑥ 的权限口径配套——只有公司根管理员才能调用，
// 所以他本来就有权看全公司。
//
// reason 为空表示不过滤；非法 reason 由调用方（handler）先行校验。
func (s *FeedbackService) PendingDown(
	ctx context.Context, caller types.Caller, reason string, limit, offset int,
) (*PendingQueue, error) {
	reason = strings.ToLower(strings.TrimSpace(reason))
	if reason != "" && !types.IsValidFeedbackReason(reason) {
		return nil, ErrInvalidFeedbackReason
	}
	scopeTenants, err := resolveCompanyScopeTenants(ctx, s.tenants, caller)
	if err != nil {
		return nil, err
	}
	rows, total, counts, err := s.repo.ListPendingDown(ctx, scopeTenants, reason, limit, offset)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []*types.MessageFeedback{}
	}
	if counts == nil {
		counts = map[string]int64{}
	}
	// 空串桶（未分类）也回给前端，便于运维看到"还有多少没打原因"。
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return &PendingQueue{
		Items: rows, Total: total, Limit: limit, Offset: offset, ReasonCounts: counts,
	}, nil
}

// PromoteFAQInput 是一键转 FAQ 的入参。
type PromoteFAQInput struct {
	KBID     string
	Question string
	Answer   string
}

// PromoteFAQResult 是转 FAQ 成功后的回执。
type PromoteFAQResult struct {
	FeedbackID      string `json:"feedback_id"`
	KnowledgeBaseID string `json:"knowledge_base_id"`
	FAQEntryID      int64  `json:"faq_entry_id"`
	Question        string `json:"question"`
}

// PromoteToFAQ 把一条点踩转成目标库的 FAQ 条目（任务156/A82）。
//
// 顺序是刻意的：先判公司管理员 → 解析反馈行（公司范围内）→ 校验目标库可写
// → 最后才写入。
//   - 跳过 CheckWritableForKB 会让管理员把内容写进只读库（越权写入）；
//   - 先写库后置标记会出现"转成功但没记录"，重试就会写出重复 FAQ。
//
// 写入成功后把 used_in_golden 置 TRUE 复用既有语义（已处理），并落
// audit_logs（feedback.promote_faq）。
func (s *FeedbackService) PromoteToFAQ(
	ctx context.Context, caller types.Caller, feedbackID string, in PromoteFAQInput,
) (*PromoteFAQResult, error) {
	if s.faqService == nil || s.kbService == nil {
		return nil, werrors.NewServiceUnavailableError("FAQ 转换依赖未接线")
	}
	feedbackID = strings.TrimSpace(feedbackID)
	kbID := strings.TrimSpace(in.KBID)
	question := strings.TrimSpace(in.Question)
	answer := strings.TrimSpace(in.Answer)
	if feedbackID == "" || kbID == "" || question == "" || answer == "" {
		return nil, werrors.NewBadRequestError("feedback_id、kb_id、question、answer 均为必填")
	}

	// 治理动作只对公司根管理员开放（部门管理员在自己子租户里也是 admin，
	// 路由守卫挡不住）。
	scopeTenants, err := resolveCompanyScopeTenants(ctx, s.tenants, caller)
	if err != nil {
		return nil, err
	}

	feedback, err := s.findFeedbackInScope(ctx, scopeTenants, feedbackID)
	if err != nil {
		return nil, err
	}
	if feedback == nil {
		return nil, werrors.NewNotFoundError("反馈记录不存在")
	}
	if feedback.Rating != types.FeedbackRatingDown {
		return nil, werrors.NewBadRequestError("仅点踩反馈支持转为 FAQ")
	}
	if feedback.UsedInGolden {
		return nil, werrors.NewConflictError("该反馈已处理，请勿重复转为 FAQ")
	}

	kb, err := s.kbService.GetKnowledgeBaseByIDForCaller(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if kb == nil {
		return nil, werrors.NewNotFoundError("目标知识库不存在")
	}
	// 目标库必须落在公司范围内：跨租户共享库即使对调用者可读也不作为
	// 转 FAQ 目标，避免内容流向别的租户。
	if !slices.Contains(scopeTenants, kb.TenantID) {
		return nil, werrors.NewForbiddenError("目标知识库不属于本公司")
	}

	// 硬要求：写入前校验目标库可写，否则越权写入只读库。
	if s.kbWriteTier != nil {
		ok, err := s.kbWriteTier.CheckWritableForKB(ctx, kb.ID, kb.TenantID)
		if err != nil {
			logger.ErrorWithFields(ctx, err, map[string]interface{}{"kb_id": kb.ID})
			return nil, werrors.NewServiceUnavailableError("无法校验知识库写权限")
		}
		if !ok {
			return nil, werrors.NewForbiddenError("无权写入目标知识库")
		}
	}

	// CreateFAQEntry 内部走 RequireKBWrite，要求上下文里带这个库的写 grant。
	// 转 FAQ 是服务层直调、不经过 KBAccess 中间件，所以这里必须自己把 grant
	// 授出来——否则再合法的管理员也会撞「无权修改该知识库」。
	writeCtx := ctx
	if s.grantWriter != nil {
		granted, grantErr := s.grantWriter.GrantKBWrite(writeCtx, caller, kb)
		if grantErr != nil {
			return nil, grantErr
		}
		writeCtx = granted
	}

	entry, err := s.faqService.CreateFAQEntry(writeCtx, kb.ID, &types.FAQEntryPayload{
		StandardQuestion: question,
		Answers:          []string{answer},
	})
	if err != nil {
		return nil, err
	}

	// 反馈行属于哪个租户就标记哪个租户的行，避免跨租户 id 被误标。
	if err := s.repo.MarkUsedInGolden(ctx, feedback.TenantID, []string{feedback.ID}); err != nil {
		// FAQ 已写入，标记失败不回滚：宁可下次同步时按 question 去重，也不
		// 把已经落库的 FAQ 删掉。错误必须记日志便于人工收口。
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"feedback_id": feedback.ID, "kb_id": kb.ID,
		})
		return nil, err
	}

	// 审计必须归属目标知识库所属租户，保证跨部门点踩转入公司 FAQ 库后，
	// 目标知识库活动流（GET /knowledge-bases/{kb.ID}/activity）准确可见，同时保留 source_tenant_id 溯源。
	s.recordPromoteAudit(ctx, kb.TenantID, caller.UserID, feedback, kb, question)

	result := &PromoteFAQResult{
		FeedbackID:      feedback.ID,
		KnowledgeBaseID: kb.ID,
		Question:        question,
	}
	if entry != nil {
		result.FAQEntryID = entry.ID
	}
	return result, nil
}

// findFeedbackInScope 在给定的公司租户集合内按 id 找反馈行。
//
// 反馈 id 是全局唯一 UUID，但一条 id 可能属于公司内的另一个部门，所以
// 不能只按调用者当前租户查——那样公司管理员在根租户下看不到部门的点踩。
// 逐租户查是有意为之：仓储的 GetByID 带租户谓词，正是为了不让一个租户
// 的 id 去碰另一个租户的行。
func (s *FeedbackService) findFeedbackInScope(
	ctx context.Context, scopeTenants []uint64, feedbackID string,
) (*types.MessageFeedback, error) {
	for _, tenantID := range scopeTenants {
		found, err := s.repo.GetByID(ctx, tenantID, feedbackID)
		if err != nil {
			return nil, err
		}
		if found != nil {
			return found, nil
		}
	}
	return nil, nil
}

// recordPromoteAudit best-effort 写审计：审计失败不回滚业务（与既有
// audit_log 调用方的约定一致），但要留下错误日志。
func (s *FeedbackService) recordPromoteAudit(
	ctx context.Context, tenantID uint64, callerUserID string,
	feedback *types.MessageFeedback, kb *types.KnowledgeBase, question string,
) {
	if s.audit == nil {
		return
	}
	details, marshalErr := json.Marshal(map[string]interface{}{
		"feedback_id":      feedback.ID,
		"source_tenant_id": feedback.TenantID,
		"source_rating":    feedback.Rating,
		"source_reason":    feedback.Reason,
		"knowledge_base":   kb.ID,
		"question_len":     len(question),
	})
	if marshalErr != nil {
		logger.ErrorWithFields(ctx, marshalErr, map[string]interface{}{"feedback_id": feedback.ID})
		return
	}
	entry := &types.AuditLog{
		TenantID:    tenantID,
		ActorRole:   string(types.CallerFromContext(ctx).Role),
		ActorUserID: callerUserID,
		Action:      types.AuditActionFeedbackPromoteFAQ,
		ScopeType:   "knowledge_base",
		ScopeID:     kb.ID,
		Outcome:     types.AuditOutcomeSuccess,
		TargetType:  "message_feedback",
		TargetID:    feedback.ID,
		Details:     types.JSON(details),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"audit_action": types.AuditActionFeedbackPromoteFAQ,
			"feedback_id":  feedback.ID,
		})
	}
}
