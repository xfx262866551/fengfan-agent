package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/im/approvalcard"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const defaultApprovalCardTTL = 7 * 24 * time.Hour

var (
	ErrApprovalUnauthorized    = errors.New("im approval: unauthorized callback")
	ErrApprovalForbidden       = errors.New("im approval: forbidden approver")
	ErrApprovalCardNotFound    = errors.New("im approval: card not found")
	ErrApprovalAlreadyConsumed = errors.New("im approval: card already consumed")
	ErrApprovalCardExpired     = errors.New("im approval: card expired")
	ErrApprovalBadRequest      = errors.New("im approval: invalid callback payload")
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
	db             *gorm.DB
	cardRepo       repository.IMApprovalCardRepository
	identityRepo   interfaces.ExternalIdentityRepository
	userRepo       interfaces.UserRepository
	tenantRepo     interfaces.TenantRepository
	memberSvc      interfaces.TenantMemberService
	orgSvc         interfaces.OrgStructureService
	borrowSvc      interfaces.KBBorrowService
	docWorkflowSvc DocumentWorkflowService
	auditSvc       interfaces.AuditLogService
	secretResolver ApprovalSecretResolver
	cardSender     ApprovalCardSender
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
	}
	svc.secretResolver = svc.defaultResolveSecrets
	svc.cardSender = &defaultApprovalCardSender{db: db}
	return svc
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

// DispatchApprovalCard generates high-entropy action_nonce(s), stores im_approval_cards rows,
// and dispatches interactive cards to active channels, falling back cleanly to plain text
// without failing or rolling back the business request.
func (s *IMApprovalCardService) DispatchApprovalCard(ctx context.Context, req DispatchApprovalCardRequest) error {
	if s == nil || s.cardRepo == nil || strings.TrimSpace(req.BusinessID) == "" || strings.TrimSpace(req.ApprovalType) == "" {
		return nil
	}
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	channels := req.Channels
	if len(channels) == 0 {
		channels = s.detectTargetChannels(ctx, req.TenantID)
	}
	if len(channels) == 0 {
		fallbackSpec := types.IMApprovalCardSpec{
			ApprovalType:  req.ApprovalType,
			BusinessID:    req.BusinessID,
			TenantID:      req.TenantID,
			Title:         req.Title,
			Summary:       req.Summary,
			ApplicantName: req.ApplicantName,
			DetailURL:     req.DetailURL,
		}
		if s.cardSender != nil {
			_ = s.cardSender.SendPlainTextFallback(ctx, "", fallbackSpec, approvalcard.BuildApprovalPlainTextFallback(fallbackSpec))
		}
		return nil
	}

	callbackBase := strings.TrimSpace(os.Getenv("WEKNORA_PUBLIC_BASE_URL"))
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
			TenantID:     req.TenantID,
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
			TenantID:      req.TenantID,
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
				_ = s.cardSender.SendPlainTextFallback(ctx, ch, spec, approvalcard.BuildApprovalPlainTextFallback(spec))
			}
			continue
		}
		if s.cardSender != nil {
			if err := s.cardSender.SendInteractiveCard(ctx, ch, spec, payload); err != nil {
				logger.Warnf(ctx, "[im-approval] card push failed channel=%s biz=%s (falling back to plain text): %v", ch, req.BusinessID, err)
				_ = s.cardSender.SendPlainTextFallback(ctx, ch, spec, approvalcard.BuildApprovalPlainTextFallback(spec))
			}
		}
	}
	return nil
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

	secrets := approvalcard.ApprovalChannelSecrets{}
	if s.secretResolver != nil {
		resolved, err := s.secretResolver(ctx, ch)
		if err != nil {
			logger.Warnf(ctx, "[im-approval] resolve secrets error channel=%s err=%v", ch, err)
		} else {
			secrets = resolved
		}
	}
	parsed, err := approvalcard.VerifyAndParseApprovalCallback(ch, rawReq, secrets)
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
	if card.Status == types.IMApprovalStatusConsumed || card.Status == types.IMApprovalStatusProcessing {
		return nil, ErrApprovalAlreadyConsumed
	}
	if card.Status == types.IMApprovalStatusExpired || !card.ExpiresAt.After(now) {
		_ = s.cardRepo.MarkExpired(ctx, card.ActionNonce, now)
		return nil, ErrApprovalCardExpired
	}

	caller, bizCtx, err := s.authorizeAndBuildContext(ctx, user, card)
	if err != nil {
		return nil, err
	}

	claimed, err := s.cardRepo.ClaimPending(ctx, card.ActionNonce, now)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, ErrApprovalAlreadyConsumed
	}

	approve := parsed.Decision == types.IMApprovalDecisionApprove
	execErr := s.executeBusinessApproval(bizCtx, caller, card, approve)
	if execErr != nil {
		if isAlreadyHandledBusinessError(execErr) {
			_ = s.cardRepo.MarkConsumed(ctx, card.ActionNonce, parsed.Decision, user.ID, time.Now())
			return nil, ErrApprovalAlreadyConsumed
		}
		_ = s.cardRepo.ReleaseClaim(ctx, card.ActionNonce, time.Now())
		return nil, mapBusinessExecutionError(execErr)
	}

	if err := s.cardRepo.MarkConsumed(ctx, card.ActionNonce, parsed.Decision, user.ID, now); err != nil {
		return nil, err
	}

	s.recordCallbackAudit(ctx, caller, card, parsed.Decision)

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
		_, err := s.borrowSvc.ReviewBorrowRequest(ctx, caller, card.BusinessID, approve, types.KBBorrowTargetSelf, nil, "IM 卡片审批")
		return err

	case types.IMApprovalTypeDocumentWorkflow:
		if s.docWorkflowSvc == nil {
			return errors.New("im approval: document workflow service unavailable")
		}
		_, err := s.docWorkflowSvc.Review(ctx, card.BusinessID, approve, "IM 卡片审批")
		return err

	default:
		return ErrApprovalBadRequest
	}
}

func isAlreadyHandledBusinessError(err error) bool {
	if err == nil {
		return false
	}
	if appErr, ok := werrors.IsAppError(err); ok && appErr.Code == werrors.ErrConflict {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not under review") ||
		strings.Contains(msg, "已处理") ||
		strings.Contains(msg, "已审批")
}

func mapBusinessExecutionError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrDocForbidden) {
		return ErrApprovalForbidden
	}
	if appErr, ok := werrors.IsAppError(err); ok {
		switch appErr.Code {
		case werrors.ErrForbidden:
			return ErrApprovalForbidden
		case werrors.ErrNotFound:
			return ErrApprovalCardNotFound
		case werrors.ErrConflict:
			return ErrApprovalAlreadyConsumed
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
	if auditTenantID == 0 {
		auditTenantID = caller.TenantID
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
		ScopeType:     "im_approval",
		ScopeID:       card.BusinessID,
		TargetType:    card.ApprovalType,
		TargetID:      card.BusinessID,
		RequestPath:   "/api/v1/im/callbacks/" + card.Channel + "/approval",
		RequestMethod: http.MethodPost,
		Outcome:       types.AuditOutcomeSuccess,
		Details:       types.JSON(detailsBytes),
	})
}

func (s *IMApprovalCardService) detectTargetChannels(ctx context.Context, tenantID uint64) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(ch string) {
		ch = strings.ToLower(strings.TrimSpace(ch))
		if (ch == types.IMApprovalChannelDingTalk || ch == types.IMApprovalChannelFeishu || ch == types.IMApprovalChannelWeCom) && !seen[ch] {
			seen[ch] = true
			out = append(out, ch)
		}
	}

	if s.db != nil {
		var rows []imChannelRow
		q := s.db.WithContext(ctx).Table("im_channels").Where("enabled = ? AND deleted_at IS NULL", true)
		if tenantID > 0 {
			q = q.Where("tenant_id = ?", tenantID)
		}
		if err := q.Find(&rows).Error; err == nil {
			for _, r := range rows {
				add(r.Platform)
			}
		}
	}

	if strings.TrimSpace(os.Getenv("DINGTALK_APPROVAL_WEBHOOK_URL")) != "" ||
		strings.TrimSpace(os.Getenv("DINGTALK_APPROVAL_CALLBACK_SECRET")) != "" {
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

func (s *IMApprovalCardService) defaultResolveSecrets(
	ctx context.Context, channel string,
) (approvalcard.ApprovalChannelSecrets, error) {
	secrets := approvalcard.ApprovalChannelSecrets{
		DingTalkSecret: firstNonEmptyStr(
			os.Getenv("DINGTALK_APPROVAL_CALLBACK_SECRET"),
			os.Getenv("DINGTALK_APP_SECRET"),
			os.Getenv("DINGTALK_SSO_CLIENT_SECRET"),
		),
		FeishuEncryptKey:        strings.TrimSpace(os.Getenv("FEISHU_ENCRYPT_KEY")),
		FeishuVerificationToken: strings.TrimSpace(os.Getenv("FEISHU_VERIFICATION_TOKEN")),
		WeComToken:              strings.TrimSpace(os.Getenv("WECOM_TOKEN")),
		WeComEncodingAESKey:     strings.TrimSpace(os.Getenv("WECOM_ENCODING_AES_KEY")),
		WeComCorpID:             strings.TrimSpace(os.Getenv("WECOM_CORP_ID")),
	}
	if s.db == nil {
		return secrets, nil
	}
	var rows []imChannelRow
	if err := s.db.WithContext(ctx).Table("im_channels").
		Where("platform = ? AND enabled = ? AND deleted_at IS NULL", channel, true).
		Order("updated_at DESC").
		Limit(5).
		Find(&rows).Error; err != nil {
		return secrets, nil
	}
	for _, row := range rows {
		var creds map[string]any
		if len(row.Credentials) == 0 || json.Unmarshal([]byte(row.Credentials), &creds) != nil {
			continue
		}
		switch channel {
		case types.IMApprovalChannelDingTalk:
			if secrets.DingTalkSecret == "" {
				secrets.DingTalkSecret = firstNonEmptyStr(
					credString(creds, "callback_secret"),
					credString(creds, "app_secret"),
					credString(creds, "client_secret"),
				)
			}
		case types.IMApprovalChannelFeishu:
			if secrets.FeishuEncryptKey == "" {
				secrets.FeishuEncryptKey = credString(creds, "encrypt_key")
			}
			if secrets.FeishuVerificationToken == "" {
				secrets.FeishuVerificationToken = credString(creds, "verification_token")
			}
		case types.IMApprovalChannelWeCom:
			if secrets.WeComToken == "" {
				secrets.WeComToken = credString(creds, "token")
			}
			if secrets.WeComEncodingAESKey == "" {
				secrets.WeComEncodingAESKey = credString(creds, "encoding_aes_key")
			}
			if secrets.WeComCorpID == "" {
				secrets.WeComCorpID = credString(creds, "corp_id")
			}
		}
	}
	return secrets, nil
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

type defaultApprovalCardSender struct {
	db *gorm.DB
}

func (d *defaultApprovalCardSender) resolveWebhookURL(ctx context.Context, channel string, tenantID uint64) string {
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
	var rows []imChannelRow
	q := d.db.WithContext(ctx).Table("im_channels").Where("platform = ? AND enabled = ? AND deleted_at IS NULL", channel, true)
	if tenantID > 0 {
		q = q.Where("tenant_id = ?", tenantID)
	}
	if err := q.Order("updated_at DESC").Limit(5).Find(&rows).Error; err != nil {
		return ""
	}
	for _, r := range rows {
		var creds map[string]any
		if len(r.Credentials) == 0 || json.Unmarshal([]byte(r.Credentials), &creds) != nil {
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

func (d *defaultApprovalCardSender) SendInteractiveCard(
	ctx context.Context, channel string, spec types.IMApprovalCardSpec, payload map[string]any,
) error {
	webhookURL := d.resolveWebhookURL(ctx, channel, spec.TenantID)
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
	cfg := secutils.DefaultSSRFSafeHTTPClientConfig()
	cfg.Timeout = 5 * time.Second
	resp, err := secutils.NewSSRFSafeHTTPClient(cfg).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("im webhook returned status %d", resp.StatusCode)
	}
	return nil
}

func (d *defaultApprovalCardSender) SendPlainTextFallback(
	ctx context.Context, channel string, spec types.IMApprovalCardSpec, text string,
) error {
	webhookURL := d.resolveWebhookURL(ctx, channel, spec.TenantID)
	if webhookURL == "" {
		logger.Infof(ctx, "[im-approval-fallback] channel=%s type=%s biz=%s deliver=false (fallback log): %s",
			channel, spec.ApprovalType, spec.BusinessID, strings.ReplaceAll(text, "\n", " | "))
		return nil
	}
	body, _ := json.Marshal(map[string]any{
		"msgtype": "text",
		"text":    map[string]any{"content": text},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	cfg := secutils.DefaultSSRFSafeHTTPClientConfig()
	cfg.Timeout = 5 * time.Second
	resp, err := secutils.NewSSRFSafeHTTPClient(cfg).Do(req)
	if err != nil {
		logger.Warnf(ctx, "[im-approval-fallback] plain text send failed channel=%s err=%v", channel, err)
		return nil
	}
	defer resp.Body.Close()
	return nil
}
