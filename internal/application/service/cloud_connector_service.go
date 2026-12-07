package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
)

var (
	ErrCloudConnectorForbidden = errors.New("cloud connector operation forbidden")
	ErrInvalidCloudProvider    = errors.New("unsupported cloud connector provider (must be feishu_docs, dingtalk_docs, wecom_drive, or confluence)")
)

var validCloudProviders = map[string]bool{
	types.CloudProviderFeishuDocs:   true,
	types.CloudProviderDingTalkDocs: true,
	types.CloudProviderWeComDrive:   true,
	types.CloudProviderConfluence:   true,
}

// DocumentACLChecker enforces per-document fine-grained ACL narrowing (`kb_document_acl_rules`)
// on top of workspace/KB-level permissions (Task 218 / A124).
type DocumentACLChecker interface {
	DeniedKnowledgeIDsForCaller(ctx context.Context, kbIDs []string) ([]string, error)
	CanCallerReadKnowledge(ctx context.Context, kbID, knowledgeID string) (bool, error)
}

// DocumentACLWirable is a named wiring interface (zero anonymous interface assertions in container.go).
type DocumentACLWirable interface {
	WireDocumentACLChecker(checker DocumentACLChecker)
}

// DocumentACLRuleTransfer extends DocumentACLChecker with cross-KB clone/move rule propagation
// and restricted document inspection for shared Wiki pipelines (Task 222 / A128).
type DocumentACLRuleTransfer interface {
	CloneDocumentACLRule(
		ctx context.Context, srcKBID, srcKnowledgeID string, dstTenantID uint64, dstKBID, dstKnowledgeID string,
	) error
	MoveDocumentACLRule(
		ctx context.Context, srcKBID, knowledgeID string, dstTenantID uint64, dstKBID string,
	) error
	IsKnowledgeRestricted(ctx context.Context, kbID, knowledgeID string) (bool, error)
}

// CloudDocumentSyncPayload is the normalized remote document item fetched from a cloud connector feed/API.
type CloudDocumentSyncPayload struct {
	ExternalDocID      string   `json:"external_doc_id"`
	Title              string   `json:"title"`
	Content            string   `json:"content"`
	ACLMode            string   `json:"acl_mode"` // inherit | restricted
	AllowedUserIDs     []string `json:"allowed_user_ids,omitempty"`
	AllowedDeptIDs     []uint64 `json:"allowed_dept_ids,omitempty"`
	AllowedExternalIDs []string `json:"allowed_external_ids,omitempty"`
	AllowedRoles       []string `json:"allowed_roles,omitempty"`
}

type cloudSyncFeedResponse struct {
	NextCursor string                     `json:"next_cursor"`
	Documents  []CloudDocumentSyncPayload `json:"documents"`
}

// CloudConnectorDocumentWriter optionally ingests/retires synced Markdown documents into a KnowledgeBase.
type CloudConnectorDocumentWriter interface {
	CreateKnowledgeFromPassageSync(ctx context.Context, kbID string, passage []string, channel string) (*types.Knowledge, error)
	DeleteKnowledge(ctx context.Context, id string) error
}

// CloudConnectorExternalIdentityReader resolves a user's bound IM external identities (Feishu/DingTalk/WeCom).
type CloudConnectorExternalIdentityReader interface {
	ListByUser(ctx context.Context, userID string) ([]*types.ExternalIdentity, error)
}

// CloudConnectorService manages enterprise cloud knowledge connectors and per-document ACL enforcement.
type CloudConnectorService struct {
	repo                  *repository.CloudConnectorRepository
	kbRepo                interfaces.KnowledgeBaseRepository
	kgRepo                interfaces.KnowledgeRepository
	memberService         interfaces.TenantMemberService
	tenantService         interfaces.TenantService
	extIdentityRepo       CloudConnectorExternalIdentityReader
	docWriter             CloudConnectorDocumentWriter
	audit                 interfaces.AuditLogService
	httpClient            *http.Client
	allowLoopbackForTests bool
}

func NewCloudConnectorService(
	repo *repository.CloudConnectorRepository,
	kbRepo interfaces.KnowledgeBaseRepository,
	memberService interfaces.TenantMemberService,
	tenantService interfaces.TenantService,
	audit interfaces.AuditLogService,
) *CloudConnectorService {
	ssrfCfg := secutils.DefaultSSRFSafeHTTPClientConfig()
	ssrfCfg.Timeout = 25 * time.Second
	ssrfCfg.SameOriginRedirectsOnly = true
	return &CloudConnectorService{
		repo:          repo,
		kbRepo:        kbRepo,
		memberService: memberService,
		tenantService: tenantService,
		audit:         audit,
		httpClient:    secutils.NewSSRFSafeHTTPClient(ssrfCfg),
	}
}

func (s *CloudConnectorService) WithKnowledgeRepository(r interfaces.KnowledgeRepository) *CloudConnectorService {
	if s != nil {
		s.kgRepo = r
	}
	return s
}

func (s *CloudConnectorService) WithExternalIdentityReader(r CloudConnectorExternalIdentityReader) {
	if s != nil {
		s.extIdentityRepo = r
	}
}

func (s *CloudConnectorService) WithDocumentWriter(w CloudConnectorDocumentWriter) {
	if s != nil {
		s.docWriter = w
	}
}

type CreateCloudConnectorInput struct {
	KnowledgeBaseID  string                           `json:"knowledge_base_id"`
	Provider         string                           `json:"provider"`
	Name             string                           `json:"name"`
	BaseURL          string                           `json:"base_url"`
	SpaceOrFolderID  string                           `json:"space_or_folder_id"`
	Credentials      *types.CloudConnectorCredentials `json:"credentials,omitempty"`
	SyncIntervalMins int                              `json:"sync_interval_mins"`
	Enabled          *bool                            `json:"enabled,omitempty"`
}

func encryptConnectorCredentials(creds *types.CloudConnectorCredentials) (string, error) {
	if creds == nil {
		return "", nil
	}
	raw, err := json.Marshal(creds)
	if err != nil {
		return "", err
	}
	return secutils.EncryptAESGCM(string(raw), secutils.GetAESKey())
}

func decryptConnectorCredentials(enc string) (*types.CloudConnectorCredentials, error) {
	if strings.TrimSpace(enc) == "" {
		return &types.CloudConnectorCredentials{}, nil
	}
	plain, err := secutils.DecryptAESGCM(enc, secutils.GetAESKey())
	if err != nil {
		return nil, err
	}
	var out types.CloudConnectorCredentials
	if err := json.Unmarshal([]byte(plain), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *CloudConnectorService) validateBaseURL(rawURL string) error {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return nil
	}
	if s.allowLoopbackForTests {
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return errors.New("base_url must use http or https")
		}
		return nil
	}
	return secutils.ValidateURLForSSRF(u)
}

func (s *CloudConnectorService) requireConnectorAdmin(
	ctx context.Context, tenantID uint64, actorID, kbID string,
) (*types.KnowledgeBase, error) {
	if tenantID == 0 {
		return nil, ErrCloudConnectorForbidden
	}
	var kb *types.KnowledgeBase
	if s.kbRepo != nil && strings.TrimSpace(kbID) != "" {
		kbs, err := s.kbRepo.GetKnowledgeBaseByIDs(ctx, []string{strings.TrimSpace(kbID)})
		if err != nil || len(kbs) == 0 || kbs[0] == nil || kbs[0].TenantID != tenantID {
			s.recordConnectorDeniedAudit(ctx, tenantID, actorID, kbID, "kb_tenant_mismatch")
			return nil, ErrCloudConnectorForbidden
		}
		kb = kbs[0]
	}
	subj := s.resolveCallerACLSubject(ctx)
	uid := strings.TrimSpace(actorID)
	if uid == "" {
		uid = subj.userID
	}
	// Personal KB strict isolation (P0-06): only the live creator may read/write connectors or
	// document ACL rules on a personal KB; archived read-only personal KBs (CreatorID == "")
	// and non-owner personal KBs reject even Root/Company/Department/System Admins.
	if kb != nil && kb.Hierarchy == types.KBHierarchyPersonal {
		if kb.CreatorID == "" || uid == "" || kb.CreatorID != uid {
			s.recordConnectorDeniedAudit(ctx, tenantID, uid, kbID, "personal_kb_isolation")
			return nil, ErrCloudConnectorForbidden
		}
		return kb, nil
	}
	if subj.isRootAdmin {
		return kb, nil
	}
	if uid == "" {
		s.recordConnectorDeniedAudit(ctx, tenantID, actorID, kbID, "missing_actor")
		return nil, ErrCloudConnectorForbidden
	}
	if roleInTenant := subj.rolesByTenant[tenantID]; roleInTenant == string(types.TenantRoleOwner) || roleInTenant == string(types.TenantRoleAdmin) {
		return kb, nil
	}
	// Fallback when memberService is nil in lightweight unit tests: honor explicit caller role on matching tenant.
	if s.memberService == nil {
		caller := types.CallerFromContext(ctx)
		if (caller.TenantID == 0 || caller.TenantID == tenantID) &&
			(caller.Role == types.TenantRoleOwner || caller.Role == types.TenantRoleAdmin || caller.Role == "") {
			return kb, nil
		}
	}
	s.recordConnectorDeniedAudit(ctx, tenantID, uid, kbID, "insufficient_role")
	return nil, ErrCloudConnectorForbidden
}

func (s *CloudConnectorService) recordConnectorDeniedAudit(
	ctx context.Context, tenantID uint64, actorID, targetID, reason string,
) {
	if s == nil || s.audit == nil {
		return
	}
	raw, _ := json.Marshal(map[string]any{"reason": reason})
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      types.AuditActionAccessDenied,
		ScopeType:   "knowledge_base",
		TargetType:  "cloud_connector",
		TargetID:    targetID,
		Outcome:     types.AuditOutcomeDenied,
		Details:     types.JSON(raw),
	})
}

func (s *CloudConnectorService) CreateConnector(
	ctx context.Context, tenantID uint64, actorID string, in CreateCloudConnectorInput,
) (*types.CloudKnowledgeConnector, error) {
	provider := strings.ToLower(strings.TrimSpace(in.Provider))
	if !validCloudProviders[provider] {
		return nil, ErrInvalidCloudProvider
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, apperrors.NewBadRequestError("connector name is required")
	}
	kbID := strings.TrimSpace(in.KnowledgeBaseID)
	if kbID == "" {
		return nil, apperrors.NewBadRequestError("knowledge_base_id is required")
	}
	if err := s.validateBaseURL(in.BaseURL); err != nil {
		return nil, apperrors.NewBadRequestError(fmt.Sprintf("invalid base_url: %v", err))
	}
	if _, err := s.requireConnectorAdmin(ctx, tenantID, actorID, kbID); err != nil {
		return nil, err
	}
	enc, err := encryptConnectorCredentials(in.Credentials)
	if err != nil {
		return nil, fmt.Errorf("encrypt connector credentials: %w", err)
	}
	interval := in.SyncIntervalMins
	if interval <= 0 {
		interval = 60
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	row := &types.CloudKnowledgeConnector{
		ID:               uuid.NewString(),
		TenantID:         tenantID,
		KnowledgeBaseID:  kbID,
		Provider:         provider,
		Name:             name,
		BaseURL:          strings.TrimSpace(in.BaseURL),
		SpaceOrFolderID:  strings.TrimSpace(in.SpaceOrFolderID),
		EncryptedConfig:  enc,
		HasCredentials:   enc != "",
		SyncIntervalMins: interval,
		Enabled:          enabled,
		LastSyncStatus:   "idle",
		CreatedBy:        actorID,
	}
	if err := s.repo.CreateConnector(ctx, row); err != nil {
		return nil, err
	}
	s.recordConnectorAudit(ctx, tenantID, actorID, "cloud_connector.created", row.ID, map[string]any{
		"provider": provider, "knowledge_base_id": kbID,
	})
	return row, nil
}

func (s *CloudConnectorService) ListConnectors(
	ctx context.Context, tenantID uint64, kbID string,
) ([]*types.CloudKnowledgeConnector, error) {
	trimmedKB := strings.TrimSpace(kbID)
	if _, err := s.requireConnectorAdmin(ctx, tenantID, "", trimmedKB); err != nil {
		return nil, err
	}
	rows, err := s.repo.ListConnectors(ctx, tenantID, trimmedKB)
	if err != nil || trimmedKB != "" || len(rows) == 0 || s.kbRepo == nil {
		return rows, err
	}
	// Filter out connectors attached to another user's (or archived) personal KB when listing across tenant.
	kbIDSet := make(map[string]struct{}, len(rows))
	kbIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		if r != nil && r.KnowledgeBaseID != "" {
			if _, seen := kbIDSet[r.KnowledgeBaseID]; !seen {
				kbIDSet[r.KnowledgeBaseID] = struct{}{}
				kbIDs = append(kbIDs, r.KnowledgeBaseID)
			}
		}
	}
	kbs, kbErr := s.kbRepo.GetKnowledgeBaseByIDs(ctx, kbIDs)
	if kbErr != nil {
		return nil, kbErr
	}
	kbByID := make(map[string]*types.KnowledgeBase, len(kbs))
	for _, kb := range kbs {
		if kb != nil {
			kbByID[kb.ID] = kb
		}
	}
	uid := s.resolveCallerACLSubject(ctx).userID
	filtered := make([]*types.CloudKnowledgeConnector, 0, len(rows))
	for _, r := range rows {
		if r == nil {
			continue
		}
		kb := kbByID[r.KnowledgeBaseID]
		if kb != nil && kb.Hierarchy == types.KBHierarchyPersonal && (kb.CreatorID == "" || kb.CreatorID != uid) {
			continue
		}
		filtered = append(filtered, r)
	}
	return filtered, nil
}

func (s *CloudConnectorService) DeleteConnector(ctx context.Context, tenantID uint64, actorID, id string) error {
	conn, err := s.repo.GetConnector(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if _, err := s.requireConnectorAdmin(ctx, tenantID, actorID, conn.KnowledgeBaseID); err != nil {
		return err
	}
	if err := s.repo.DeleteConnector(ctx, tenantID, id); err != nil {
		return err
	}
	s.recordConnectorAudit(ctx, tenantID, actorID, "cloud_connector.deleted", id, nil)
	return nil
}

// UpsertDocumentACL sets or updates fine-grained per-document ACL rules inside a knowledge base.
func (s *CloudConnectorService) UpsertDocumentACL(
	ctx context.Context, tenantID uint64, actorID string, rule *types.KBDocumentACLRule,
) (*types.KBDocumentACLRule, error) {
	if rule == nil || strings.TrimSpace(rule.KnowledgeBaseID) == "" || strings.TrimSpace(rule.KnowledgeID) == "" {
		return nil, apperrors.NewBadRequestError("knowledge_base_id and knowledge_id are required")
	}
	if _, err := s.requireConnectorAdmin(ctx, tenantID, actorID, rule.KnowledgeBaseID); err != nil {
		return nil, err
	}
	if s.kgRepo != nil {
		doc, kErr := s.kgRepo.GetKnowledgeByIDOnly(ctx, strings.TrimSpace(rule.KnowledgeID))
		if kErr != nil || doc == nil || doc.KnowledgeBaseID != strings.TrimSpace(rule.KnowledgeBaseID) || doc.TenantID != tenantID {
			return nil, ErrCloudConnectorForbidden
		}
	}
	mode := strings.ToLower(strings.TrimSpace(rule.ACLMode))
	if mode != types.DocumentACLModeRestricted {
		mode = types.DocumentACLModeInherit
	}
	rule.ACLMode = mode
	rule.TenantID = tenantID
	if rule.ID == "" {
		rule.ID = uuid.NewString()
	}
	if err := s.repo.UpsertDocumentACLRule(ctx, rule); err != nil {
		return nil, err
	}
	s.recordConnectorAudit(ctx, tenantID, actorID, "kb.document_acl_updated", rule.KnowledgeID, map[string]any{
		"knowledge_base_id": rule.KnowledgeBaseID, "acl_mode": rule.ACLMode,
	})
	return rule, nil
}

func (s *CloudConnectorService) GetDocumentACL(
	ctx context.Context, tenantID uint64, kbID, knowledgeID string,
) (*types.KBDocumentACLRule, error) {
	if _, err := s.requireConnectorAdmin(ctx, tenantID, "", kbID); err != nil {
		return nil, err
	}
	rule, err := s.repo.GetDocumentACLRule(ctx, kbID, knowledgeID)
	if err != nil {
		return nil, err
	}
	if rule == nil {
		return &types.KBDocumentACLRule{
			TenantID:        tenantID,
			KnowledgeBaseID: kbID,
			KnowledgeID:     knowledgeID,
			ACLMode:         types.DocumentACLModeInherit,
		}, nil
	}
	return rule, nil
}

// SyncConnector runs an incremental sync batch over the SSRF-safe HTTP client (or caller-supplied manifest items),
// persists ingested documents when `docWriter` is wired, mirrors `kb_document_acl_rules`, and updates `sync_cursor`.
func (s *CloudConnectorService) SyncConnector(
	ctx context.Context, tenantID uint64, actorID, connectorID string, inlineDocs []CloudDocumentSyncPayload,
) (*types.CloudKnowledgeConnector, error) {
	conn, err := s.repo.GetConnector(ctx, tenantID, connectorID)
	if err != nil {
		return nil, err
	}
	if _, err := s.requireConnectorAdmin(ctx, tenantID, actorID, conn.KnowledgeBaseID); err != nil {
		return nil, err
	}
	if !conn.Enabled {
		return nil, apperrors.NewBadRequestError("connector is disabled")
	}
	creds, err := decryptConnectorCredentials(conn.EncryptedConfig)
	if err != nil {
		return nil, fmt.Errorf("decrypt connector credentials: %w", err)
	}

	docsToSync := inlineDocs
	nextCursor := conn.SyncCursor
	if len(docsToSync) == 0 && strings.TrimSpace(conn.BaseURL) != "" {
		if err := s.validateBaseURL(conn.BaseURL); err != nil {
			conn.LastSyncStatus = "failed"
			conn.LastSyncError = "SSRF validation rejected base_url"
			_ = s.repo.UpdateConnector(ctx, conn)
			return nil, apperrors.NewBadRequestError(conn.LastSyncError)
		}
		reqURL := strings.TrimRight(conn.BaseURL, "/")
		sep := "?"
		if strings.Contains(reqURL, "?") {
			sep = "&"
		}
		if conn.SpaceOrFolderID != "" {
			reqURL += sep + "space_id=" + url.QueryEscape(conn.SpaceOrFolderID)
			sep = "&"
		}
		if conn.SyncCursor != "" {
			reqURL += sep + "cursor=" + url.QueryEscape(conn.SyncCursor)
		}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if reqErr != nil {
			return nil, reqErr
		}
		if creds.APIToken != "" {
			req.Header.Set("Authorization", "Bearer "+creds.APIToken)
		} else if creds.Username != "" && creds.AppSecret != "" {
			req.SetBasicAuth(creds.Username, creds.AppSecret)
		}
		resp, doErr := s.httpClient.Do(req)
		if doErr != nil {
			conn.LastSyncStatus = "failed"
			conn.LastSyncError = secutils.SanitizeForLog(doErr.Error())
			_ = s.repo.UpdateConnector(ctx, conn)
			return nil, fmt.Errorf("cloud connector sync request failed: %w", doErr)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			conn.LastSyncStatus = "failed"
			conn.LastSyncError = fmt.Sprintf("upstream HTTP %d", resp.StatusCode)
			_ = s.repo.UpdateConnector(ctx, conn)
			return nil, fmt.Errorf("cloud connector upstream returned HTTP %d", resp.StatusCode)
		}
		var feed cloudSyncFeedResponse
		if decErr := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&feed); decErr != nil {
			conn.LastSyncStatus = "failed"
			conn.LastSyncError = "invalid upstream JSON feed"
			_ = s.repo.UpdateConnector(ctx, conn)
			return nil, fmt.Errorf("decode cloud sync feed: %w", decErr)
		}
		docsToSync = feed.Documents
		if feed.NextCursor != "" {
			nextCursor = feed.NextCursor
		}
	}

	syncedCount := 0
	execCtx := types.WithExecutionTenant(ctx, tenantID)
	for _, doc := range docsToSync {
		extID := strings.TrimSpace(doc.ExternalDocID)
		var prevRule *types.KBDocumentACLRule
		if extID != "" {
			prevRule, _ = s.repo.GetDocumentACLRuleByExternalDoc(ctx, conn.KnowledgeBaseID, conn.Provider, extID)
		}
		knowledgeID := extID
		if prevRule != nil && prevRule.KnowledgeID != "" {
			knowledgeID = prevRule.KnowledgeID
		}
		if s.docWriter != nil && strings.TrimSpace(doc.Content) != "" {
			passage := doc.Content
			if strings.TrimSpace(doc.Title) != "" {
				passage = "# " + strings.TrimSpace(doc.Title) + "\n\n" + passage
			}
			created, wErr := s.docWriter.CreateKnowledgeFromPassageSync(execCtx, conn.KnowledgeBaseID, []string{passage}, conn.Provider)
			if wErr != nil {
				logger.Warnf(ctx, "cloud connector %s failed to ingest doc %q: %v", conn.ID, doc.Title, wErr)
				continue
			}
			if created != nil && created.ID != "" {
				// Retire previous Knowledge copy so an earlier `inherit` version never survives an ACL tightening!
				if prevRule != nil && prevRule.KnowledgeID != "" && prevRule.KnowledgeID != created.ID {
					_ = s.docWriter.DeleteKnowledge(execCtx, prevRule.KnowledgeID)
					_ = s.repo.DeleteDocumentACLRule(ctx, conn.KnowledgeBaseID, prevRule.KnowledgeID)
				}
				knowledgeID = created.ID
			}
		} else if s.kgRepo != nil && knowledgeID != "" {
			existingDoc, kErr := s.kgRepo.GetKnowledgeByIDOnly(ctx, knowledgeID)
			if kErr != nil || existingDoc == nil || existingDoc.KnowledgeBaseID != conn.KnowledgeBaseID || existingDoc.TenantID != tenantID {
				continue
			}
		}
		if knowledgeID == "" {
			continue
		}
		mode := strings.ToLower(strings.TrimSpace(doc.ACLMode))
		if mode != types.DocumentACLModeRestricted {
			mode = types.DocumentACLModeInherit
		}
		aclRule := &types.KBDocumentACLRule{
			ID:                 uuid.NewString(),
			TenantID:           tenantID,
			KnowledgeBaseID:    conn.KnowledgeBaseID,
			KnowledgeID:        knowledgeID,
			ACLMode:            mode,
			AllowedUserIDs:     types.StringSliceJSON(doc.AllowedUserIDs),
			AllowedDeptIDs:     types.Uint64SliceJSON(doc.AllowedDeptIDs),
			AllowedExternalIDs: types.StringSliceJSON(doc.AllowedExternalIDs),
			AllowedRoles:       types.StringSliceJSON(doc.AllowedRoles),
			SourceProvider:     conn.Provider,
			ExternalDocID:      doc.ExternalDocID,
		}
		if uErr := s.repo.UpsertDocumentACLRule(ctx, aclRule); uErr != nil {
			return nil, uErr
		}
		syncedCount++
	}

	now := time.Now()
	conn.SyncCursor = nextCursor
	conn.LastSyncStatus = "succeeded"
	conn.LastSyncError = ""
	conn.LastSyncedDocs = syncedCount
	conn.LastSyncedAt = &now
	if err := s.repo.UpdateConnector(ctx, conn); err != nil {
		return nil, err
	}
	conn.HasCredentials = conn.EncryptedConfig != ""
	s.recordConnectorAudit(ctx, tenantID, actorID, "cloud_connector.synced", conn.ID, map[string]any{
		"provider": conn.Provider, "synced_docs": syncedCount,
	})
	return conn, nil
}

type callerACLSubject struct {
	userID        string
	isRootAdmin   bool
	deptIDs       map[uint64]struct{}
	rolesByTenant map[uint64]string
	externalIDSet map[string]struct{}
}

func (s *CloudConnectorService) resolveCallerACLSubject(ctx context.Context) callerACLSubject {
	subj := callerACLSubject{
		deptIDs:       make(map[uint64]struct{}),
		rolesByTenant: make(map[uint64]string),
		externalIDSet: make(map[string]struct{}),
	}
	caller := types.CallerFromContext(ctx)
	subj.userID = caller.UserID
	if types.IsSystemAdminFromContext(ctx) {
		subj.isRootAdmin = true
	}
	if user, ok := ctx.Value(types.UserContextKey).(*types.User); ok && user != nil {
		if subj.userID == "" {
			subj.userID = user.ID
		}
		if user.IsSystemAdmin || user.CanAccessAllTenants {
			subj.isRootAdmin = true
		}
	}
	if subj.userID == "" {
		if uid, ok := types.UserIDFromContext(ctx); ok && uid != "" && !types.IsSyntheticUserID(uid) {
			subj.userID = uid
		}
	}
	if caller.TenantID != 0 {
		subj.deptIDs[caller.TenantID] = struct{}{}
		if caller.Role != "" {
			subj.rolesByTenant[caller.TenantID] = strings.ToLower(string(caller.Role))
		}
	}
	// Only honor TenantRoleFromContext on the caller's own workspace (never on a cross-tenant
	// WithExecutionTenant override, which retains the home workspace's role key).
	if execTenant, ok := types.TenantIDFromContext(ctx); ok && execTenant != 0 &&
		(caller.TenantID == 0 || execTenant == caller.TenantID) {
		if role := types.TenantRoleFromContext(ctx); role != "" && subj.rolesByTenant[execTenant] == "" {
			subj.rolesByTenant[execTenant] = strings.ToLower(string(role))
		}
	}

	if subj.userID != "" && s.memberService != nil {
		if memberships, err := s.memberService.ListByUser(ctx, subj.userID); err == nil {
			var rootID uint64
			if s.tenantService != nil {
				if root, rErr := s.tenantService.GetCompanyRootTenant(ctx); rErr == nil && root != nil {
					rootID = root.ID
				}
			}
			for _, m := range memberships {
				if m == nil || m.Status != types.TenantMemberStatusActive {
					continue
				}
				subj.deptIDs[m.TenantID] = struct{}{}
				subj.rolesByTenant[m.TenantID] = strings.ToLower(string(m.Role))
				if rootID != 0 && m.TenantID == rootID &&
					(m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
					subj.isRootAdmin = true
				}
			}
		}
	}
	if subj.userID != "" && s.extIdentityRepo != nil {
		if exts, err := s.extIdentityRepo.ListByUser(ctx, subj.userID); err == nil {
			for _, ext := range exts {
				if ext == nil {
					continue
				}
				if ext.ExternalUserID != "" {
					subj.externalIDSet[ext.ExternalUserID] = struct{}{}
					subj.externalIDSet[ext.Source+":"+ext.ExternalUserID] = struct{}{}
				}
				if ext.ExternalUnionID != "" {
					subj.externalIDSet[ext.ExternalUnionID] = struct{}{}
				}
			}
		}
	}
	return subj
}

func ruleMatchesSubject(rule *types.KBDocumentACLRule, subj callerACLSubject) bool {
	if rule == nil || rule.ACLMode != types.DocumentACLModeRestricted {
		return true
	}
	if subj.userID == "" {
		return false
	}
	for _, uid := range rule.AllowedUserIDs {
		if uid == subj.userID {
			return true
		}
	}
	for _, did := range rule.AllowedDeptIDs {
		if _, ok := subj.deptIDs[did]; ok {
			return true
		}
	}
	for _, extID := range rule.AllowedExternalIDs {
		if _, ok := subj.externalIDSet[extID]; ok {
			return true
		}
	}
	// Scope role match strictly to the document's owning tenant (`rule.TenantID`) to prevent
	// an Admin of Department B from matching `AllowedRoles: ["admin"]` on Department A's document.
	roleInDocTenant := subj.rolesByTenant[rule.TenantID]
	if roleInDocTenant != "" {
		for _, r := range rule.AllowedRoles {
			if strings.ToLower(strings.TrimSpace(r)) == roleInDocTenant {
				return true
			}
		}
	}
	return false
}

// DeniedKnowledgeIDsForCaller returns all `knowledge_id`s inside `kbIDs` whose `kb_document_acl_rules`
// are `restricted` and do NOT match the current caller. Fail-closed: any DB error is returned to abort retrieval.
func (s *CloudConnectorService) DeniedKnowledgeIDsForCaller(
	ctx context.Context, kbIDs []string,
) ([]string, error) {
	if s == nil || s.repo == nil || len(kbIDs) == 0 {
		return nil, nil
	}
	rules, err := s.repo.ListRestrictedRulesByKBIDs(ctx, kbIDs)
	if err != nil {
		return nil, fmt.Errorf("query document ACL rules: %w", err)
	}
	if len(rules) == 0 {
		return nil, nil
	}
	subj := s.resolveCallerACLSubject(ctx)
	var denied []string
	seen := make(map[string]struct{})
	for _, r := range rules {
		if r == nil || r.KnowledgeID == "" {
			continue
		}
		if !ruleMatchesSubject(r, subj) {
			if _, dup := seen[r.KnowledgeID]; !dup {
				seen[r.KnowledgeID] = struct{}{}
				denied = append(denied, r.KnowledgeID)
			}
		}
	}
	return denied, nil
}

// CanCallerReadKnowledge checks whether the current caller passes any `restricted` document ACL rule for `(kbID, knowledgeID)`.
func (s *CloudConnectorService) CanCallerReadKnowledge(
	ctx context.Context, kbID, knowledgeID string,
) (bool, error) {
	if s == nil || s.repo == nil || kbID == "" || knowledgeID == "" {
		return true, nil
	}
	rule, err := s.repo.GetDocumentACLRule(ctx, kbID, knowledgeID)
	if err != nil {
		return false, err
	}
	if rule == nil || rule.ACLMode != types.DocumentACLModeRestricted {
		return true, nil
	}
	subj := s.resolveCallerACLSubject(ctx)
	return ruleMatchesSubject(rule, subj), nil
}

// CloneDocumentACLRule copies any existing document ACL rule from (srcKBID, srcKnowledgeID)
// onto (dstTenantID, dstKBID, dstKnowledgeID) so restricted documents stay restricted after KB clone.
func (s *CloudConnectorService) CloneDocumentACLRule(
	ctx context.Context, srcKBID, srcKnowledgeID string, dstTenantID uint64, dstKBID, dstKnowledgeID string,
) error {
	if s == nil || s.repo == nil || srcKBID == "" || srcKnowledgeID == "" || dstKBID == "" || dstKnowledgeID == "" {
		return nil
	}
	rule, err := s.repo.GetDocumentACLRule(ctx, srcKBID, srcKnowledgeID)
	if err != nil || rule == nil {
		return err
	}
	tenantID := dstTenantID
	if tenantID == 0 {
		tenantID = rule.TenantID
	}
	cloned := &types.KBDocumentACLRule{
		ID:                 uuid.NewString(),
		TenantID:           tenantID,
		KnowledgeBaseID:    dstKBID,
		KnowledgeID:        dstKnowledgeID,
		ACLMode:            rule.ACLMode,
		AllowedUserIDs:     append(types.StringSliceJSON(nil), rule.AllowedUserIDs...),
		AllowedDeptIDs:     append(types.Uint64SliceJSON(nil), rule.AllowedDeptIDs...),
		AllowedExternalIDs: append(types.StringSliceJSON(nil), rule.AllowedExternalIDs...),
		AllowedRoles:       append(types.StringSliceJSON(nil), rule.AllowedRoles...),
		SourceProvider:     rule.SourceProvider,
		ExternalDocID:      rule.ExternalDocID,
	}
	return s.repo.UpsertDocumentACLRule(ctx, cloned)
}

// MoveDocumentACLRule updates kb_document_acl_rules.knowledge_base_id (and tenant_id) when a document moves across KBs.
func (s *CloudConnectorService) MoveDocumentACLRule(
	ctx context.Context, srcKBID, knowledgeID string, dstTenantID uint64, dstKBID string,
) error {
	if s == nil || s.repo == nil || srcKBID == "" || dstKBID == "" || knowledgeID == "" {
		return nil
	}
	return s.repo.MoveDocumentACLRule(ctx, srcKBID, knowledgeID, dstTenantID, dstKBID)
}

// IsKnowledgeRestricted reports whether (kbID, knowledgeID) carries a restricted document ACL rule.
func (s *CloudConnectorService) IsKnowledgeRestricted(ctx context.Context, kbID, knowledgeID string) (bool, error) {
	if s == nil || s.repo == nil || kbID == "" || knowledgeID == "" {
		return false, nil
	}
	rule, err := s.repo.GetDocumentACLRule(ctx, kbID, knowledgeID)
	if err != nil {
		return false, err
	}
	return rule != nil && rule.ACLMode == types.DocumentACLModeRestricted, nil
}

func (s *CloudConnectorService) recordConnectorAudit(
	ctx context.Context, tenantID uint64, actorID, action, targetID string, meta map[string]any,
) {
	if s == nil || s.audit == nil {
		return
	}
	raw, _ := json.Marshal(meta)
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      types.AuditAction(action),
		ScopeType:   "knowledge_base",
		TargetType:  "cloud_connector",
		TargetID:    targetID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     types.JSON(raw),
	})
}
