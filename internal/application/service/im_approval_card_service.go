package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/im/approvalcard"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	defaultApprovalCardTTL       = 7 * 24 * time.Hour
	approvalFinalizeTimeout      = 5 * time.Second
	approvalAsyncDeliveryTime    = 10 * time.Second
	approvalAsyncDeliveryMaxConc = 16
	approvalResponsePreviewCap   = 64 * 1024
)

var (
	ErrApprovalUnauthorized     = errors.New("im approval: unauthorized callback")
	ErrApprovalForbidden        = errors.New("im approval: forbidden approver")
	ErrApprovalCardNotFound     = errors.New("im approval: card not found")
	ErrApprovalAlreadyConsumed  = errors.New("im approval: card already consumed")
	ErrApprovalCardExpired      = errors.New("im approval: card expired")
	ErrApprovalBadRequest       = errors.New("im approval: invalid callback payload")
	ErrApprovalBusinessConflict = errors.New("im approval: business state conflict")
)

type imChannelRow struct {
	Platform    string     `gorm:"column:platform"`
	Enabled     bool       `gorm:"column:enabled"`
	TenantID    uint64     `gorm:"column:tenant_id"`
	Credentials types.JSON `gorm:"column:credentials"`
}

// IMApprovalCardDispatcher dispatches interactive IM approval cards with plain-text fallback.
type IMApprovalCardDispatcher interface {
	DispatchApprovalCard(ctx context.Context, req DispatchApprovalCardRequest) error
}

// DispatchApprovalCardRequest describes a business approval notification to send to IM channels.
type DispatchApprovalCardRequest struct {
	ApprovalType  string
	BusinessID    string
	TenantID      uint64
	Title         string
	Summary       string
	ApplicantName string
	DetailURL     string
	Channels      []string
	Now           time.Time
}

// ApprovalCardSender sends interactive card payloads or plain-text fallbacks to an IM endpoint.
type ApprovalCardSender interface {
	SendInteractiveCard(ctx context.Context, channel string, spec types.IMApprovalCardSpec, payload map[string]any) error
	SendPlainTextFallback(ctx context.Context, channel string, spec types.IMApprovalCardSpec, text string) error
}

// ApprovalSecretResolver resolves channel signature/crypto secrets for a given IM channel.
type ApprovalSecretResolver func(ctx context.Context, channel string) (approvalcard.ApprovalChannelSecrets, error)

// IMApprovalCardService orchestrates interactive IM approval card creation, delivery with
// plain-text fallback, and four-gate zero-trust replay-protected callbacks (任务159/A85).
type IMApprovalCardService struct {
	db               *gorm.DB
	cardRepo         repository.IMApprovalCardRepository
	identityRepo     interfaces.ExternalIdentityRepository
	userRepo         interfaces.UserRepository
	tenantRepo       interfaces.TenantRepository
	memberSvc        interfaces.TenantMemberService
	orgSvc           interfaces.OrgStructureService
	borrowSvc        interfaces.KBBorrowService
	docWorkflowSvc   DocumentWorkflowService
	directiveSvc     *SupervisorDirectiveService
	agentWorkflowSvc *AgentWorkflowService
	auditSvc         interfaces.AuditLogService
	secretResolver   ApprovalSecretResolver
	cardSender       ApprovalCardSender
	deliverWG        sync.WaitGroup
	deliverSem       chan struct{}
}

// NewIMApprovalCardService constructs IMApprovalCardService.
func NewIMApprovalCardService(
	db *gorm.DB,
	cardRepo repository.IMApprovalCardRepository,
	identityRepo interfaces.ExternalIdentityRepository,
	userRepo interfaces.UserRepository,
	tenantRepo interfaces.TenantRepository,
	memberSvc interfaces.TenantMemberService,
	orgSvc interfaces.OrgStructureService,
	borrowSvc interfaces.KBBorrowService,
	docWorkflowSvc DocumentWorkflowService,
	auditSvc interfaces.AuditLogService,
) *IMApprovalCardService {
	cfg := secutils.DefaultSSRFSafeHTTPClientConfig()
	cfg.Timeout = 5 * time.Second
	svc := &IMApprovalCardService{
		db:             db,
		cardRepo:       cardRepo,
		identityRepo:   identityRepo,
		userRepo:       userRepo,
		tenantRepo:     tenantRepo,
		memberSvc:      memberSvc,
		orgSvc:         orgSvc,
		borrowSvc:      borrowSvc,
		docWorkflowSvc: docWorkflowSvc,
		auditSvc:       auditSvc,
		deliverSem:     make(chan struct{}, approvalAsyncDeliveryMaxConc),
	}
	svc.secretResolver = svc.defaultResolveSecrets
	svc.cardSender = &defaultApprovalCardSender{
		db:         db,
		tenantRepo: tenantRepo,
		httpClient: secutils.NewSSRFSafeHTTPClient(cfg),
	}
	return svc
}

// WaitDeliveries waits for all background async card/fallback deliveries to complete (for tests).
func (s *IMApprovalCardService) WaitDeliveries() {
	if s == nil {
		return
	}
	s.deliverWG.Wait()
}

// WithSecretResolver overrides the channel secret resolver (for unit tests).
func (s *IMApprovalCardService) WithSecretResolver(fn ApprovalSecretResolver) *IMApprovalCardService {
	if fn != nil {
		s.secretResolver = fn
	}
	return s
}

// WithCardSender overrides the interactive card / fallback sender (for unit tests).
func (s *IMApprovalCardService) WithCardSender(sender ApprovalCardSender) *IMApprovalCardService {
	if sender != nil {
		s.cardSender = sender
	}
	return s
}

// WithDirectiveService 装配上级批示卡的业务处理器（任务181/A92）。
//
// 走 setter 而不是构造函数参数：容器里 IMApprovalCardService 先于
// SupervisorDirectiveService 解析，加参数会形成启动期环。nil = 不支持批示卡。
func (s *IMApprovalCardService) WithDirectiveService(svc *SupervisorDirectiveService) *IMApprovalCardService {
	if svc != nil {
		s.directiveSvc = svc
	}
	return s
}

// WithAgentWorkflowService wires S1 visual agent workflow approval execution onto IM interactive cards.
func (s *IMApprovalCardService) WithAgentWorkflowService(svc *AgentWorkflowService) *IMApprovalCardService {
	if s != nil && svc != nil {
		s.agentWorkflowSvc = svc
	}
	return s
}

// DispatchApprovalCard generates high-entropy action_nonce(s), stores im_approval_cards rows
// synchronously, and dispatches interactive cards asynchronously (with plain-text fallback)
// using a detached bounded-timeout goroutine so business requests are never blocked.
func (s *IMApprovalCardService) DispatchApprovalCard(ctx context.Context, req DispatchApprovalCardRequest) error {
	if s == nil || s.cardRepo == nil || strings.TrimSpace(req.BusinessID) == "" || strings.TrimSpace(req.ApprovalType) == "" {
		return nil
	}
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	targetTenantID := req.TenantID
	if req.ApprovalType == types.IMApprovalTypeJoinRequest {
		targetTenantID = s.companyRootTenantID(ctx)
	}
	channels := req.Channels
	if len(channels) == 0 {
		channels = s.detectTargetChannelsFor(ctx, req.ApprovalType, targetTenantID)
	}
	if len(channels) == 0 {
		fallbackSpec := types.IMApprovalCardSpec{
			ApprovalType:  req.ApprovalType,
			BusinessID:    req.BusinessID,
			TenantID:      targetTenantID,
			Title:         req.Title,
			Summary:       req.Summary,
			ApplicantName: req.ApplicantName,
			DetailURL:     req.DetailURL,
		}
		if s.cardSender != nil {
			s.launchAsyncDelivery(ctx, "", fallbackSpec, nil)
		}
		return nil
	}

	callbackBase := secutils.ResolvePublicBaseURL()
	expiresAt := now.Add(defaultApprovalCardTTL)
	for _, ch := range channels {
		ch = strings.ToLower(strings.TrimSpace(ch))
		if ch != types.IMApprovalChannelDingTalk && ch != types.IMApprovalChannelFeishu && ch != types.IMApprovalChannelWeCom {
			continue
		}
		nonce, err := generateApprovalNonce()
		if err != nil {
			logger.Warnf(ctx, "[im-approval] generate nonce failed: %v", err)
			continue
		}
		card := &types.IMApprovalCard{
			ID:           uuid.NewString(),
			ActionNonce:  nonce,
			Channel:      ch,
			ApprovalType: req.ApprovalType,
			BusinessID:   req.BusinessID,
			TenantID:     targetTenantID,
			Status:       types.IMApprovalStatusPending,
			ExpiresAt:    expiresAt,
		}
		if err := s.cardRepo.Create(ctx, card); err != nil {
			logger.Warnf(ctx, "[im-approval] persist card failed channel=%s biz=%s err=%v", ch, req.BusinessID, err)
			continue
		}

		cbURL := ""
		if callbackBase != "" {
			cbURL = strings.TrimRight(callbackBase, "/") + "/api/v1/im/callbacks/" + ch + "/approval"
		}
		spec := types.IMApprovalCardSpec{
			ActionNonce:   nonce,
			Channel:       ch,
			ApprovalType:  req.ApprovalType,
			BusinessID:    req.BusinessID,
			TenantID:      targetTenantID,
			Title:         req.Title,
			Summary:       req.Summary,
			ApplicantName: req.ApplicantName,
			DetailURL:     req.DetailURL,
			CallbackURL:   cbURL,
			ExpiresAt:     expiresAt,
		}
		payload, err := approvalcard.BuildApprovalCardPayload(spec)
		if err != nil {
			logger.Warnf(ctx, "[im-approval] build card payload failed channel=%s err=%v", ch, err)
			if s.cardSender != nil {
				s.launchAsyncDelivery(ctx, ch, spec, nil)
			}
			continue
		}
		if s.cardSender != nil {
			s.launchAsyncDelivery(ctx, ch, spec, payload)
		}
	}
	return nil
}

func (s *IMApprovalCardService) launchAsyncDelivery(
	parentCtx context.Context, channel string, spec types.IMApprovalCardSpec, payload map[string]any,
) {
	sender := s.cardSender
	if sender == nil {
		return
	}
	baseCtx := context.Background()
	if parentCtx != nil {
		baseCtx = context.WithoutCancel(parentCtx)
	}
	s.deliverWG.Add(1)
	go func() {
		defer s.deliverWG.Done()
		deliveryCtx, cancel := context.WithTimeout(baseCtx, approvalAsyncDeliveryTime)
		defer cancel()
		if s.deliverSem != nil {
			select {
			case s.deliverSem <- struct{}{}:
				defer func() { <-s.deliverSem }()
			case <-deliveryCtx.Done():
				logger.Warnf(deliveryCtx, "[im-approval] async delivery concurrency gate timed out channel=%s biz=%s",
					channel, spec.BusinessID)
				return
			}
		}
		defer func() {
			if r := recover(); r != nil {
				logger.Errorf(deliveryCtx, "[im-approval] async delivery panic recovered channel=%s biz=%s panic=%v",
					channel, spec.BusinessID, r)
			}
		}()

		if payload != nil {
			if err := sender.SendInteractiveCard(deliveryCtx, channel, spec, payload); err == nil {
				return
			} else {
				logger.Warnf(deliveryCtx, "[im-approval] card push failed channel=%s biz=%s (falling back to plain text): %v",
					channel, spec.BusinessID, err)
			}
		}
		_ = sender.SendPlainTextFallback(deliveryCtx, channel, spec, approvalcard.BuildApprovalPlainTextFallback(spec))
	}()
}

// HandleCallback executes the strict 4-step zero-trust approval callback pipeline.
func (s *IMApprovalCardService) HandleCallback(
	ctx context.Context, channel string, rawReq *approvalcard.ApprovalCallbackRawRequest,
) (*types.IMApprovalCallbackResult, error) {
	if s == nil || rawReq == nil {
		return nil, ErrApprovalBadRequest
	}
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch != types.IMApprovalChannelDingTalk && ch != types.IMApprovalChannelFeishu && ch != types.IMApprovalChannelWeCom {
		return nil, ErrApprovalBadRequest
	}
	now := rawReq.Now
	if now.IsZero() {
		now = time.Now()
	}

	var (
		parsed *approvalcard.ParsedApprovalCallback
		err    error
	)
	if s.secretResolver != nil {
		if resolved, rErr := s.secretResolver(ctx, ch); rErr != nil {
			logger.Warnf(ctx, "[im-approval] resolve secrets error channel=%s err=%v", ch, rErr)
			err = approvalcard.ErrApprovalCallbackUnauthorized
		} else {
			parsed, err = approvalcard.VerifyAndParseApprovalCallback(ch, rawReq, resolved)
		}
	} else {
		parsed, err = approvalcard.VerifyAndParseApprovalCallback(ch, rawReq, approvalcard.ApprovalChannelSecrets{})
	}
	// PROD-P1-02: If root/env secrets did not match, try enabled department-scoped im_channels
	// ONLY when the callback targets an existing non-join_request card owned by that EXACT channel tenant.
	// This prevents any department admin from hijacking company-root callbacks, cross-department cards,
	// or probing non-existent nonces (preserving strict cross-tenant isolation).
	if err != nil && errors.Is(err, approvalcard.ErrApprovalCallbackUnauthorized) && s.db != nil && s.cardRepo != nil {
		for _, cand := range s.collectChannelSecretCandidates(ctx, ch) {
			p, pErr := approvalcard.VerifyAndParseApprovalCallback(ch, rawReq, cand.secrets)
			if pErr != nil || p == nil || p.IsChallenge || strings.TrimSpace(p.ActionNonce) == "" {
				continue
			}
			card, cErr := s.cardRepo.GetByNonce(ctx, p.ActionNonce)
			if cErr != nil || card == nil {
				continue
			}
			if card.ApprovalType == types.IMApprovalTypeJoinRequest || card.TenantID == 0 || card.TenantID != cand.tenantID {
				continue
			}
			parsed, err = p, nil
			break
		}
	}
	if err != nil {
		if errors.Is(err, approvalcard.ErrApprovalCallbackUnauthorized) {
			return nil, ErrApprovalUnauthorized
		}
		return nil, ErrApprovalBadRequest
	}
	if parsed.IsChallenge {
		return &types.IMApprovalCallbackResult{
			Channel:   ch,
			Challenge: parsed.Challenge,
		}, nil
	}

	user, err := s.resolveActiveInternalUser(ctx, ch, parsed.ExternalUserID, parsed.UnionID)
	if err != nil {
		return nil, err
	}

	card, err := s.cardRepo.GetByNonce(ctx, parsed.ActionNonce)
	if err != nil {
		if errors.Is(err, repository.ErrIMApprovalCardNotFound) {
			return nil, ErrApprovalCardNotFound
		}
		return nil, err
	}
	if !strings.EqualFold(card.Channel, ch) {
		return nil, ErrApprovalForbidden
	}
	if card.Status == types.IMApprovalStatusConsumed ||
		(card.Status == types.IMApprovalStatusProcessing && card.UpdatedAt.After(now.Add(-repository.DefaultApprovalClaimLeaseTTL))) {
		return nil, ErrApprovalAlreadyConsumed
	}
	if card.Status == types.IMApprovalStatusExpired || !card.ExpiresAt.After(now) {
		finCtx, finCancel := detachedFinalizeContext(ctx)
		_ = s.cardRepo.MarkExpired(finCtx, card.ActionNonce, now)
		finCancel()
		return nil, ErrApprovalCardExpired
	}

	caller, bizCtx, err := s.authorizeAndBuildContext(ctx, user, card)
	if err != nil {
		return nil, err
	}

	claimed, err := s.cardRepo.ClaimPending(ctx, card.ActionNonce, ch, now)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, ErrApprovalAlreadyConsumed
	}

	approve := parsed.Decision == types.IMApprovalDecisionApprove
	execErr := s.executeBusinessApproval(bizCtx, caller, card, approve)
	if execErr != nil {
		finCtx, finCancel := detachedFinalizeContext(ctx)
		defer finCancel()
		if isAlreadyHandledBusinessError(execErr) {
			_ = s.cardRepo.MarkConsumed(finCtx, card.ActionNonce, types.IMApprovalDecisionAlreadyHandled, user.ID, time.Now())
			return nil, ErrApprovalAlreadyConsumed
		}
		_ = s.cardRepo.ReleaseClaim(finCtx, card.ActionNonce, time.Now())
		return nil, mapBusinessExecutionError(execErr)
	}

	finCtx, finCancel := detachedFinalizeContext(ctx)
	defer finCancel()
	if err := s.cardRepo.MarkConsumed(finCtx, card.ActionNonce, parsed.Decision, user.ID, now); err != nil {
		return nil, err
	}

	s.recordCallbackAudit(finCtx, caller, card, parsed.Decision)

	return &types.IMApprovalCallbackResult{
		Channel:      ch,
		ApprovalType: card.ApprovalType,
		BusinessID:   card.BusinessID,
		Decision:     parsed.Decision,
		ActorUserID:  user.ID,
		Status:       types.IMApprovalStatusConsumed,
	}, nil
}

func (s *IMApprovalCardService) resolveActiveInternalUser(
	ctx context.Context, channel, externalUserID, unionID string,
) (*types.User, error) {
	if s.identityRepo == nil || s.userRepo == nil {
		return nil, ErrApprovalForbidden
	}
	var identity *types.ExternalIdentity
	var err error
	if externalUserID != "" {
		identity, err = s.identityRepo.FindByExternalUserID(ctx, channel, externalUserID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	if identity == nil && unionID != "" {
		identity, err = s.identityRepo.FindByUnionID(ctx, channel, unionID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	if identity == nil || strings.TrimSpace(identity.UserID) == "" {
		return nil, ErrApprovalForbidden
	}
	user, err := s.userRepo.GetUserByID(ctx, identity.UserID)
	if err != nil || user == nil || !user.IsActive {
		return nil, ErrApprovalForbidden
	}
	return user, nil
}

func (s *IMApprovalCardService) authorizeAndBuildContext(
	ctx context.Context, user *types.User, card *types.IMApprovalCard,
) (types.Caller, context.Context, error) {
	if user == nil || card == nil || !user.IsActive {
		return types.Caller{}, nil, ErrApprovalForbidden
	}

	var memberships []*types.TenantMember
	if s.memberSvc != nil {
		rows, err := s.memberSvc.ListByUser(ctx, user.ID)
		if err != nil {
			return types.Caller{}, nil, err
		}
		memberships = rows
	}

	var companyRoot *types.Tenant
	if s.tenantRepo != nil {
		if root, err := s.tenantRepo.GetCompanyRootTenant(ctx); err == nil && root != nil {
			companyRoot = root
		}
	}

	findActiveMembership := func(tenantID uint64) *types.TenantMember {
		for _, m := range memberships {
			if m != nil && m.TenantID == tenantID && m.Status == types.TenantMemberStatusActive {
				return m
			}
		}
		return nil
	}

	var effectiveTenantID uint64
	var effectiveRole types.TenantRole

	switch card.ApprovalType {
	case types.IMApprovalTypeJoinRequest:
		if companyRoot != nil {
			if m := findActiveMembership(companyRoot.ID); m != nil && (m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
				effectiveTenantID = companyRoot.ID
				effectiveRole = m.Role
			}
		}
		if effectiveRole == "" && user.IsSystemAdmin {
			if companyRoot != nil {
				effectiveTenantID = companyRoot.ID
			} else {
				effectiveTenantID = card.TenantID
			}
			effectiveRole = types.TenantRoleOwner
		}
		if effectiveRole == "" {
			return types.Caller{}, nil, ErrApprovalForbidden
		}

	case types.IMApprovalTypeBorrowRequest:
		if card.TenantID > 0 {
			if m := findActiveMembership(card.TenantID); m != nil && (m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
				effectiveTenantID = card.TenantID
				effectiveRole = m.Role
			}
		}
		// PROD-P1-08: Company Root Admins & System Admins can also approve child-department borrow requests.
		if effectiveRole == "" && companyRoot != nil {
			if m := findActiveMembership(companyRoot.ID); m != nil && (m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
				effectiveTenantID = companyRoot.ID
				effectiveRole = m.Role
			}
		}
		if effectiveRole == "" && user.IsSystemAdmin {
			effectiveTenantID = card.TenantID
			if effectiveTenantID == 0 && companyRoot != nil {
				effectiveTenantID = companyRoot.ID
			}
			effectiveRole = types.TenantRoleOwner
		}
		if effectiveRole == "" {
			return types.Caller{}, nil, ErrApprovalForbidden
		}

	case types.IMApprovalTypeDocumentWorkflow:
		if card.TenantID > 0 {
			if m := findActiveMembership(card.TenantID); m != nil && (m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
				effectiveTenantID = card.TenantID
				effectiveRole = m.Role
			}
		}
		if effectiveRole == "" && companyRoot != nil {
			if m := findActiveMembership(companyRoot.ID); m != nil && (m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
				effectiveTenantID = companyRoot.ID
				effectiveRole = m.Role
			}
		}
		if effectiveRole == "" && user.IsSystemAdmin {
			effectiveTenantID = card.TenantID
			if effectiveTenantID == 0 && companyRoot != nil {
				effectiveTenantID = companyRoot.ID
			}
			effectiveRole = types.TenantRoleOwner
		}
		if effectiveRole == "" {
			return types.Caller{}, nil, ErrApprovalForbidden
		}

	case types.IMApprovalTypeSupervisorDirective:
		// 任务181/A92 返工 P1-5②：批示卡的回执人是**收件员工本人**，不是
		// 审批人。所以这里不要求 owner/admin，只要求他在卡片指向的部门里有
		// 一条活跃成员行；「必须是收件人」由 ApplyIMCallback 再核一次
		//（冒充他人 403），两者缺一不可。
		if card.TenantID > 0 {
			if m := findActiveMembership(card.TenantID); m != nil {
				effectiveTenantID = card.TenantID
				effectiveRole = m.Role
			}
		}
		if effectiveRole == "" {
			return types.Caller{}, nil, ErrApprovalForbidden
		}

	case types.IMApprovalTypeAgentWorkflow:
		// S1 人工审批节点：支持指定审批人（Contributor 及以上）或默认管理员，细粒度节点级审批人与禁自审在 ReviewByExecutionID 复核。
		if card.TenantID > 0 {
			if m := findActiveMembership(card.TenantID); m != nil && m.Role.HasPermission(types.TenantRoleContributor) {
				effectiveTenantID = card.TenantID
				effectiveRole = m.Role
			}
		}
		if effectiveRole == "" && user.IsSystemAdmin {
			effectiveTenantID = card.TenantID
			effectiveRole = types.TenantRoleOwner
		}
		if effectiveRole == "" {
			return types.Caller{}, nil, ErrApprovalForbidden
		}

	default:
		return types.Caller{}, nil, ErrApprovalBadRequest
	}

	caller := types.Caller{
		UserID:   user.ID,
		TenantID: effectiveTenantID,
		Role:     effectiveRole,
	}

	bizCtx := types.WithCaller(ctx, caller)
	bizCtx = context.WithValue(bizCtx, types.UserIDContextKey, user.ID)
	bizCtx = context.WithValue(bizCtx, types.UserContextKey, user)
	bizCtx = context.WithValue(bizCtx, types.TenantIDContextKey, effectiveTenantID)
	bizCtx = context.WithValue(bizCtx, types.TenantRoleContextKey, effectiveRole)
	bizCtx = context.WithValue(bizCtx, types.SystemAdminContextKey, user.IsSystemAdmin)
	if s.tenantRepo != nil && effectiveTenantID > 0 {
		if t, err := s.tenantRepo.GetTenantByID(ctx, effectiveTenantID); err == nil && t != nil {
			bizCtx = context.WithValue(bizCtx, types.TenantInfoContextKey, t)
		}
	}
	return caller, bizCtx, nil
}

func (s *IMApprovalCardService) executeBusinessApproval(
	ctx context.Context, caller types.Caller, card *types.IMApprovalCard, approve bool,
) error {
	switch card.ApprovalType {
	case types.IMApprovalTypeJoinRequest:
		if s.orgSvc == nil {
			return errors.New("im approval: org structure service unavailable")
		}
		_, err := s.orgSvc.ReviewJoinRequest(ctx, caller, card.BusinessID, approve)
		return err

	case types.IMApprovalTypeBorrowRequest:
		if s.borrowSvc == nil {
			return errors.New("im approval: kb borrow service unavailable")
		}
		// PROD-P1-02: Respect the borrow request's requested target (self vs department) when set.
		target := types.KBBorrowTargetSelf
		if s.db != nil && card.BusinessID != "" {
			var reqRow types.KBBorrowRequest
			if qErr := s.db.WithContext(ctx).Select("target").Where("id = ?", card.BusinessID).First(&reqRow).Error; qErr == nil &&
				reqRow.Target != nil && *reqRow.Target == types.KBBorrowTargetDepartment {
				target = types.KBBorrowTargetDepartment
			}
		}
		_, err := s.borrowSvc.ReviewBorrowRequest(ctx, caller, card.BusinessID, approve, target, nil, "IM 卡片审批")
		return err

	case types.IMApprovalTypeDocumentWorkflow:
		if s.docWorkflowSvc == nil {
			return errors.New("im approval: document workflow service unavailable")
		}
		_, err := s.docWorkflowSvc.Review(ctx, card.BusinessID, approve, "IM 卡片审批")
		return err

	case types.IMApprovalTypeSupervisorDirective:
		// 任务181/A92 返工 P1-5②：上级批示卡的回执落到同一条状态机。
		//
		// 这里**只**负责「已验签的回执 → 业务推进」这一段：四步验签、
		// 外部身份映射、action_nonce 一次性消费都在 HandleCallback 里已完成。
		// ApplyIMCallback 会再校验一次「回执人必须是收件人」（冒充他人 403）。
		if s.directiveSvc == nil {
			return errors.New("im approval: supervisor directive service unavailable")
		}
		// 批示卡只有「知悉」一个合法动作；reject 不是指令语义，按坏请求拒绝
		//（上层会 ReleaseClaim，员工可以重新点）。
		if !approve {
			return ErrApprovalBadRequest
		}
		channel := types.DirectiveChannel(strings.ToLower(strings.TrimSpace(card.Channel)))
		if !types.IsValidDirectiveChannel(channel) {
			channel = types.DirectiveChannelWebSSE
		}
		_, err := s.directiveSvc.ApplyIMCallback(ctx, DirectiveIMCallbackOutcome{
			DirectiveID: card.BusinessID,
			ActorUserID: caller.UserID,
			Channel:     channel,
		})
		return err

	case types.IMApprovalTypeAgentWorkflow:
		if s.agentWorkflowSvc == nil {
			return errors.New("im approval: agent workflow service unavailable")
		}
		return s.agentWorkflowSvc.ReviewByExecutionID(ctx, caller.TenantID, caller.UserID, card.BusinessID, approve, "IM 卡片审批")

	default:
		return ErrApprovalBadRequest
	}
}

func detachedFinalizeContext(ctx context.Context) (context.Context, context.CancelFunc) {
	base := context.Background()
	if ctx != nil {
		base = context.WithoutCancel(ctx)
	}
	return context.WithTimeout(base, approvalFinalizeTimeout)
}

func isAlreadyHandledBusinessError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, repository.ErrWorkflowApprovalState) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not under review") ||
		strings.Contains(msg, "version changed meanwhile") ||
		strings.Contains(msg, "该申请已处理过") ||
		strings.Contains(msg, "已处理") ||
		strings.Contains(msg, "已审批") ||
		strings.Contains(msg, "already handled") ||
		strings.Contains(msg, "already reviewed") ||
		// 任务181/A92：指令已在站内（或另一张卡）推进过，IM 回执是重复动作。
		// 按「已处理」收口 → nonce 标记 consumed，不让他反复点。
		strings.Contains(msg, "state transition not allowed")
}

func mapBusinessExecutionError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrDocForbidden) {
		return ErrApprovalForbidden
	}
	if errors.Is(err, ErrDocNotFound) {
		return ErrApprovalCardNotFound
	}
	if appErr, ok := werrors.IsAppError(err); ok {
		switch appErr.Code {
		case werrors.ErrForbidden:
			return ErrApprovalForbidden
		case werrors.ErrNotFound:
			return ErrApprovalCardNotFound
		case werrors.ErrConflict:
			return fmt.Errorf("%w: %s", ErrApprovalBusinessConflict, appErr.Message)
		}
	}
	return err
}

func (s *IMApprovalCardService) recordCallbackAudit(
	ctx context.Context, caller types.Caller, card *types.IMApprovalCard, decision string,
) {
	if s.auditSvc == nil || card == nil {
		return
	}
	auditTenantID := card.TenantID
	if card.ApprovalType == types.IMApprovalTypeJoinRequest || auditTenantID == 0 {
		if caller.TenantID > 0 {
			auditTenantID = caller.TenantID
		}
	}
	detailsBytes, _ := json.Marshal(map[string]any{
		"via":           "im_card",
		"channel":       card.Channel,
		"approval_type": card.ApprovalType,
		"business_id":   card.BusinessID,
		"decision":      decision,
		"action_nonce":  card.ActionNonce,
	})
	_ = s.auditSvc.Log(ctx, &types.AuditLog{
		TenantID:      auditTenantID,
		ActorUserID:   caller.UserID,
		ActorRole:     string(caller.Role),
		Action:        types.AuditActionIMApprovalCardActed,
		ScopeType:     "",
		ScopeID:       "",
		TargetType:    card.ApprovalType,
		TargetID:      card.BusinessID,
		RequestPath:   "/api/v1/im/callbacks/" + card.Channel + "/approval",
		RequestMethod: http.MethodPost,
		Outcome:       types.AuditOutcomeSuccess,
		Details:       types.JSON(detailsBytes),
	})
}

func (s *IMApprovalCardService) companyRootTenantID(ctx context.Context) uint64 {
	if s == nil || s.tenantRepo == nil {
		return 0
	}
	if root, err := s.tenantRepo.GetCompanyRootTenant(ctx); err == nil && root != nil && root.ID > 0 {
		return root.ID
	}
	return 0
}

func (s *IMApprovalCardService) detectTargetChannels(ctx context.Context, tenantID uint64) []string {
	return s.detectTargetChannelsFor(ctx, "", tenantID)
}

func (s *IMApprovalCardService) detectTargetChannelsFor(ctx context.Context, approvalType string, tenantID uint64) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(ch string) {
		ch = strings.ToLower(strings.TrimSpace(ch))
		if (ch == types.IMApprovalChannelDingTalk || ch == types.IMApprovalChannelFeishu || ch == types.IMApprovalChannelWeCom) && !seen[ch] {
			seen[ch] = true
			out = append(out, ch)
		}
	}

	approvalChannels := []string{
		types.IMApprovalChannelDingTalk,
		types.IMApprovalChannelFeishu,
		types.IMApprovalChannelWeCom,
	}

	if s.db != nil {
		queryTenant := func(tid uint64) int {
			if tid == 0 {
				return 0
			}
			var rows []imChannelRow
			err := s.db.WithContext(ctx).Table("im_channels").
				Where("tenant_id = ? AND platform IN ? AND enabled = ? AND deleted_at IS NULL", tid, approvalChannels, true).
				Find(&rows).Error
			if err != nil {
				return 0
			}
			for _, r := range rows {
				add(r.Platform)
			}
			return len(rows)
		}

		rootID := s.companyRootTenantID(ctx)
		if approvalType == types.IMApprovalTypeJoinRequest {
			queryTenant(rootID)
		} else {
			matched := queryTenant(tenantID)
			if matched == 0 && rootID > 0 && rootID != tenantID {
				queryTenant(rootID)
			}
		}
	}

	if strings.TrimSpace(os.Getenv("DINGTALK_APPROVAL_WEBHOOK_URL")) != "" ||
		strings.TrimSpace(os.Getenv("DINGTALK_APPROVAL_CALLBACK_SECRET")) != "" ||
		(firstNonEmptyStr(os.Getenv("DINGTALK_APPROVAL_CALLBACK_TOKEN"), os.Getenv("DINGTALK_CALLBACK_TOKEN")) != "" &&
			firstNonEmptyStr(os.Getenv("DINGTALK_APPROVAL_ENCODING_AES_KEY"), os.Getenv("DINGTALK_CALLBACK_AES_KEY")) != "") {
		add(types.IMApprovalChannelDingTalk)
	}
	if strings.TrimSpace(os.Getenv("FEISHU_APPROVAL_WEBHOOK_URL")) != "" ||
		strings.TrimSpace(os.Getenv("FEISHU_VERIFICATION_TOKEN")) != "" ||
		strings.TrimSpace(os.Getenv("FEISHU_ENCRYPT_KEY")) != "" {
		add(types.IMApprovalChannelFeishu)
	}
	if strings.TrimSpace(os.Getenv("WECOM_APPROVAL_WEBHOOK_URL")) != "" ||
		strings.TrimSpace(os.Getenv("WECOM_TOKEN")) != "" {
		add(types.IMApprovalChannelWeCom)
	}
	return out
}

func isCompleteChannelSecrets(channel string, secrets approvalcard.ApprovalChannelSecrets) bool {
	switch channel {
	case types.IMApprovalChannelDingTalk:
		return strings.TrimSpace(secrets.DingTalkSecret) != "" ||
			(strings.TrimSpace(secrets.DingTalkToken) != "" && strings.TrimSpace(secrets.DingTalkEncodingAESKey) != "")
	case types.IMApprovalChannelFeishu:
		return strings.TrimSpace(secrets.FeishuEncryptKey) != "" || strings.TrimSpace(secrets.FeishuVerificationToken) != ""
	case types.IMApprovalChannelWeCom:
		return strings.TrimSpace(secrets.WeComToken) != "" &&
			strings.TrimSpace(secrets.WeComEncodingAESKey) != "" &&
			strings.TrimSpace(secrets.WeComCorpID) != ""
	default:
		return false
	}
}

func (s *IMApprovalCardService) defaultResolveSecrets(
	ctx context.Context, channel string,
) (approvalcard.ApprovalChannelSecrets, error) {
	envSecrets := approvalcard.ApprovalChannelSecrets{
		DingTalkSecret: firstNonEmptyStr(
			os.Getenv("DINGTALK_APPROVAL_CALLBACK_SECRET"),
			os.Getenv("DINGTALK_APP_SECRET"),
		),
		DingTalkToken: firstNonEmptyStr(
			os.Getenv("DINGTALK_APPROVAL_CALLBACK_TOKEN"),
			os.Getenv("DINGTALK_CALLBACK_TOKEN"),
		),
		DingTalkEncodingAESKey: firstNonEmptyStr(
			os.Getenv("DINGTALK_APPROVAL_ENCODING_AES_KEY"),
			os.Getenv("DINGTALK_CALLBACK_AES_KEY"),
		),
		DingTalkCorpID:          strings.TrimSpace(os.Getenv("DINGTALK_CORP_ID")),
		FeishuEncryptKey:        strings.TrimSpace(os.Getenv("FEISHU_ENCRYPT_KEY")),
		FeishuVerificationToken: strings.TrimSpace(os.Getenv("FEISHU_VERIFICATION_TOKEN")),
		WeComToken:              strings.TrimSpace(os.Getenv("WECOM_TOKEN")),
		WeComEncodingAESKey:     strings.TrimSpace(os.Getenv("WECOM_ENCODING_AES_KEY")),
		WeComCorpID:             strings.TrimSpace(os.Getenv("WECOM_CORP_ID")),
	}
	if isCompleteChannelSecrets(channel, envSecrets) {
		return envSecrets, nil
	}
	rootID := s.companyRootTenantID(ctx)
	if s.db == nil || rootID == 0 {
		return approvalcard.ApprovalChannelSecrets{}, nil
	}
	var rows []imChannelRow
	if err := s.db.WithContext(ctx).Table("im_channels").
		Where("tenant_id = ? AND platform = ? AND enabled = ? AND deleted_at IS NULL", rootID, channel, true).
		Order("updated_at DESC").
		Limit(20).
		Find(&rows).Error; err != nil {
		return approvalcard.ApprovalChannelSecrets{}, nil
	}
	for _, row := range rows {
		rawCreds := types.JSON(row.Credentials)
		if plain, decErr := im.DecryptChannelCredentials(rawCreds); decErr == nil {
			rawCreds = plain
		}
		var creds map[string]any
		if len(rawCreds) == 0 || json.Unmarshal(rawCreds, &creds) != nil {
			continue
		}
		candidate := extractApprovalChannelSecrets(channel, creds)
		if isCompleteChannelSecrets(channel, candidate) {
			return candidate, nil
		}
	}
	return approvalcard.ApprovalChannelSecrets{}, nil
}

type channelSecretCandidate struct {
	tenantID uint64
	secrets  approvalcard.ApprovalChannelSecrets
}

func (s *IMApprovalCardService) collectChannelSecretCandidates(
	ctx context.Context, channel string,
) []channelSecretCandidate {
	if s == nil || s.db == nil {
		return nil
	}
	var rows []imChannelRow
	if err := s.db.WithContext(ctx).Table("im_channels").
		Where("platform = ? AND enabled = ? AND deleted_at IS NULL", channel, true).
		Order("updated_at DESC").
		Limit(50).
		Find(&rows).Error; err != nil {
		return nil
	}
	out := make([]channelSecretCandidate, 0, len(rows))
	for _, row := range rows {
		if row.TenantID == 0 {
			continue
		}
		rawCreds := types.JSON(row.Credentials)
		if plain, decErr := im.DecryptChannelCredentials(rawCreds); decErr == nil {
			rawCreds = plain
		}
		var creds map[string]any
		if len(rawCreds) == 0 || json.Unmarshal(rawCreds, &creds) != nil {
			continue
		}
		cand := extractApprovalChannelSecrets(channel, creds)
		if isCompleteChannelSecrets(channel, cand) {
			out = append(out, channelSecretCandidate{
				tenantID: row.TenantID,
				secrets:  cand,
			})
		}
	}
	return out
}

func extractApprovalChannelSecrets(channel string, creds map[string]any) approvalcard.ApprovalChannelSecrets {
	switch channel {
	case types.IMApprovalChannelDingTalk:
		return approvalcard.ApprovalChannelSecrets{
			DingTalkSecret: firstNonEmptyStr(
				credString(creds, "callback_secret"),
				credString(creds, "app_secret"),
				credString(creds, "client_secret"),
			),
			DingTalkToken: firstNonEmptyStr(
				credString(creds, "callback_token"),
				credString(creds, "token"),
			),
			DingTalkEncodingAESKey: firstNonEmptyStr(
				credString(creds, "encoding_aes_key"),
				credString(creds, "aes_key"),
			),
			DingTalkCorpID: credString(creds, "corp_id"),
		}
	case types.IMApprovalChannelFeishu:
		return approvalcard.ApprovalChannelSecrets{
			FeishuEncryptKey:        credString(creds, "encrypt_key"),
			FeishuVerificationToken: credString(creds, "verification_token"),
		}
	case types.IMApprovalChannelWeCom:
		return approvalcard.ApprovalChannelSecrets{
			WeComToken:          credString(creds, "token"),
			WeComEncodingAESKey: credString(creds, "encoding_aes_key"),
			WeComCorpID:         credString(creds, "corp_id"),
		}
	}
	return approvalcard.ApprovalChannelSecrets{}
}

func credString(creds map[string]any, key string) string {
	if creds == nil {
		return ""
	}
	if v, ok := creds[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func generateApprovalNonce() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func resolveApprovalApplicantName(ctx context.Context, userID string, userRepo interfaces.UserRepository) string {
	userID = strings.TrimSpace(userID)
	if userRepo != nil && userID != "" {
		if u, err := userRepo.GetUserByID(ctx, userID); err == nil && u != nil {
			if name := firstNonEmptyStr(u.Username, u.Email); name != "" {
				return name
			}
		}
	}
	if ctx != nil {
		if u, ok := ctx.Value(types.UserContextKey).(*types.User); ok && u != nil && (userID == "" || u.ID == userID) {
			if name := firstNonEmptyStr(u.Username, u.Email); name != "" {
				return name
			}
		}
	}
	return userID
}

type defaultApprovalCardSender struct {
	db         *gorm.DB
	tenantRepo interfaces.TenantRepository
	httpClient *http.Client
}

func (d *defaultApprovalCardSender) client() *http.Client {
	if d != nil && d.httpClient != nil {
		return d.httpClient
	}
	cfg := secutils.DefaultSSRFSafeHTTPClientConfig()
	cfg.Timeout = 5 * time.Second
	return secutils.NewSSRFSafeHTTPClient(cfg)
}

func (d *defaultApprovalCardSender) resolveWebhookURL(ctx context.Context, channel, approvalType string, tenantID uint64) string {
	switch channel {
	case types.IMApprovalChannelDingTalk:
		if u := strings.TrimSpace(os.Getenv("DINGTALK_APPROVAL_WEBHOOK_URL")); u != "" {
			return u
		}
	case types.IMApprovalChannelFeishu:
		if u := strings.TrimSpace(os.Getenv("FEISHU_APPROVAL_WEBHOOK_URL")); u != "" {
			return u
		}
	case types.IMApprovalChannelWeCom:
		if u := strings.TrimSpace(os.Getenv("WECOM_APPROVAL_WEBHOOK_URL")); u != "" {
			return u
		}
	}
	if d.db == nil {
		return ""
	}
	lookup := func(tid uint64) string {
		if tid == 0 {
			return ""
		}
		var rows []imChannelRow
		err := d.db.WithContext(ctx).Table("im_channels").
			Where("tenant_id = ? AND platform = ? AND enabled = ? AND deleted_at IS NULL", tid, channel, true).
			Order("updated_at DESC").
			Limit(5).
			Find(&rows).Error
		if err != nil {
			return ""
		}
		for _, r := range rows {
			rawCreds := types.JSON(r.Credentials)
			if plain, decErr := im.DecryptChannelCredentials(rawCreds); decErr == nil {
				rawCreds = plain
			}
			var creds map[string]any
			if len(rawCreds) == 0 || json.Unmarshal(rawCreds, &creds) != nil {
				continue
			}
			if u := firstNonEmptyStr(
				credString(creds, "approval_webhook_url"),
				credString(creds, "webhook_url"),
			); u != "" {
				return u
			}
		}
		return ""
	}

	var rootID uint64
	if d.tenantRepo != nil {
		if root, err := d.tenantRepo.GetCompanyRootTenant(ctx); err == nil && root != nil && root.ID > 0 {
			rootID = root.ID
		}
	}
	if approvalType == types.IMApprovalTypeJoinRequest {
		return lookup(rootID)
	}
	if u := lookup(tenantID); u != "" {
		return u
	}
	if rootID > 0 && rootID != tenantID {
		return lookup(rootID)
	}
	return ""
}

func (d *defaultApprovalCardSender) SendInteractiveCard(
	ctx context.Context, channel string, spec types.IMApprovalCardSpec, payload map[string]any,
) error {
	webhookURL := d.resolveWebhookURL(ctx, channel, spec.ApprovalType, spec.TenantID)
	if webhookURL == "" {
		return fmt.Errorf("no interactive webhook URL configured for channel %s", channel)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := d.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, approvalResponsePreviewCap))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("im webhook returned status %d", resp.StatusCode)
	}
	if len(bytes.TrimSpace(respBytes)) > 0 {
		var apiResp struct {
			ErrCode    *int   `json:"errcode"`
			ErrMsg     string `json:"errmsg"`
			Code       *int   `json:"code"`
			Msg        string `json:"msg"`
			StatusCode *int   `json:"StatusCode"`
		}
		if json.Unmarshal(respBytes, &apiResp) == nil {
			if apiResp.ErrCode != nil && *apiResp.ErrCode != 0 {
				return fmt.Errorf("im webhook errcode=%d errmsg=%s", *apiResp.ErrCode, apiResp.ErrMsg)
			}
			if apiResp.Code != nil && *apiResp.Code != 0 {
				return fmt.Errorf("im webhook code=%d msg=%s", *apiResp.Code, apiResp.Msg)
			}
			if apiResp.StatusCode != nil && *apiResp.StatusCode != 0 {
				return fmt.Errorf("im webhook StatusCode=%d msg=%s", *apiResp.StatusCode, apiResp.Msg)
			}
		}
	}
	return nil
}

func (d *defaultApprovalCardSender) SendPlainTextFallback(
	ctx context.Context, channel string, spec types.IMApprovalCardSpec, text string,
) error {
	webhookURL := d.resolveWebhookURL(ctx, channel, spec.ApprovalType, spec.TenantID)
	if webhookURL == "" {
		logger.Infof(ctx, "[im-approval-fallback] channel=%s type=%s biz=%s deliver=false (fallback log): %s",
			channel, spec.ApprovalType, spec.BusinessID, strings.ReplaceAll(text, "\n", " | "))
		return nil
	}
	var payload map[string]any
	if strings.EqualFold(strings.TrimSpace(channel), types.IMApprovalChannelFeishu) {
		payload = map[string]any{
			"msg_type": "text",
			"content":  map[string]any{"text": text},
		}
	} else {
		payload = map[string]any{
			"msgtype": "text",
			"text":    map[string]any{"content": text},
		}
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := d.client().Do(req)
	if err != nil {
		logger.Warnf(ctx, "[im-approval-fallback] plain text send failed channel=%s err=%v", channel, err)
		return nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, approvalResponsePreviewCap))
	_ = resp.Body.Close()
	return nil
}
