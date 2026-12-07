package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

var (
	ErrAgentShareNotFound      = errors.New("agent share not found")
	ErrAgentSharePermission    = errors.New("permission denied for this share operation")
	ErrAgentNotFoundForShare   = errors.New("agent not found")
	ErrNotAgentOwner           = errors.New("only agent owner can share")
	ErrOrgRoleCannotShareAgent = errors.New("only editors and admins can share agents to this organization")
	// ErrBuiltinAgentNotShareable is returned for built-in agents: every
	// workspace has its own copy under the same ID, so a shared built-in would
	// be indistinguishable from the receiver's own agent.
	ErrBuiltinAgentNotShareable = errors.New("built-in agents cannot be shared")
	ErrAgentNotConfigured       = errors.New(
		"agent is not fully configured (missing required chat model, or rerank model when the search_knowledge " +
			"tool is enabled)",
	)
)

// agentRequiresRerankModel returns true when the agent's configured scope and
// tools will actually invoke the reranker at runtime. An agent whose knowledge
// base scope is explicitly disabled cannot run search_knowledge, so it does not
// need a rerank model even if that tool remains in AllowedTools.
//
// This mirrors the runtime check in session_agent_qa.go: only
// `search_knowledge` with an enabled knowledge-base scope uses the reranker.
// Wiki-first agents (wiki_search / wiki_read_page / …) never call it and
// therefore don't need a rerank model configured, even when knowledge bases
// are attached.
//
// When AllowedTools was never set the runtime uses
// tools.DefaultAllowedTools(), which includes search_knowledge, so that case
// requires the reranker; an empty list registers no tool and does not.
func agentRequiresRerankModel(agent *types.CustomAgent) bool {
	if agent == nil {
		return false
	}
	if agent.Config.KBSelectionMode == "none" {
		return false
	}
	for _, t := range tools.EffectiveAllowedTools(agent.Config.AllowedTools) {
		if tools.SuccessorToolName(t) == tools.ToolSearchKnowledge {
			return true
		}
	}
	return false
}

// pickWorkspaceRerankModelID chooses the rerank model for an agent that
// cannot be configured with one: the workspace's default active rerank
// model, else its first active one, else none.
func pickWorkspaceRerankModelID(models []*types.Model) string {
	if model := types.PickDefaultModel(models, types.ModelTypeRerank); model != nil {
		return model.ID
	}
	return ""
}

// pickWorkspaceVLMModelID 任务171/A67：vlm_model_id 留空时选公司默认 VLM
// （DefaultFor → is_default → 第一个可用）。与 pickWorkspaceRerankModelID 同口径；
// 取不到时返回空串，由调用方按「无识图能力」继续，不阻断问答。
func pickWorkspaceVLMModelID(models []*types.Model) string {
	if model := types.PickDefaultModel(models, types.ModelTypeVLLM); model != nil {
		return model.ID
	}
	return ""
}

// isBuiltinAgent guards sharing. Shares of built-in agents created before
// ErrBuiltinAgentNotShareable are hidden from receivers and never resolved,
// since the ID collides with the receiver's own built-in agent; the source
// tenant still lists its row so it can remove it.
func isBuiltinAgent(agent *types.CustomAgent) bool {
	return agent != nil && (agent.IsBuiltin || types.IsBuiltinAgentID(agent.ID))
}

// receiverAgentView is the copy of a shared agent that other workspaces see.
// Receivers use the agent's capabilities and resource scope (models, KBs, MCP,
// web search), but its prompts are the owner's work and the creator's user
// ID identifies a person in another workspace, so both are withheld. Runs
// load the agent separately (GetSharedAgentForTenant) and are unaffected.
func receiverAgentView(agent *types.CustomAgent) *types.CustomAgent {
	if agent == nil {
		return nil
	}
	view := *agent
	view.CreatedBy = ""
	view.Config.SystemPrompt = ""
	view.Config.SystemPromptID = ""
	view.Config.ContextTemplate = ""
	view.Config.ContextTemplateID = ""
	view.Config.RewritePromptSystem = ""
	view.Config.RewritePromptUser = ""
	view.Config.FallbackPrompt = ""
	view.Config.IntentPrompts = nil
	if suggestions := view.Config.QuestionSuggestions; suggestions != nil {
		// Starter questions are shown to receivers anyway; the instruction
		// for generating follow-ups is a prompt like the others.
		copied := *suggestions
		copied.FollowUps.AdditionalInstruction = ""
		view.Config.QuestionSuggestions = &copied
	}
	return &view
}

// agentShareService implements AgentShareService.
//
// Plan 3 of #1303: visibility and access checks key on the caller's
// tenant. callerTenantRole flows through every read path so the 3-D
// cap (tenant Viewer → at most OrgRoleViewer) lands consistently.
type agentShareService struct {
	shareRepo             interfaces.AgentShareRepository
	disabledRepo          interfaces.TenantDisabledSharedAgentRepository
	orgRepo               interfaces.OrganizationRepository
	agentRepo             interfaces.CustomAgentRepository
	userRepo              interfaces.UserRepository
	webSearchProviderRepo interfaces.WebSearchProviderRepository
	kbRepo                interfaces.KnowledgeBaseRepository
	tenantRepo            interfaces.TenantRepository
	// modelService 任务171/A67：共享前判断空模型 ID 的智能体能否在公司/空间
	// 里解析到默认模型。nil 时跳过该判断（部分装配的测试）。
	modelService interfaces.ModelService
}

// AgentShareTenantWirable wires TenantRepository into AgentShareService without anonymous interface assertions.
type AgentShareTenantWirable interface {
	WireTenantRepository(repo interfaces.TenantRepository)
}

func (s *agentShareService) WireTenantRepository(repo interfaces.TenantRepository) {
	if s != nil {
		s.tenantRepo = repo
	}
}

// WireAgentShareTenantRepository injects TenantRepository so disabled departments cannot serve shared agents.
func WireAgentShareTenantRepository(svc interfaces.AgentShareService, repo interfaces.TenantRepository) {
	if w, ok := svc.(AgentShareTenantWirable); ok {
		w.WireTenantRepository(repo)
	}
}

func (s *agentShareService) isSourceTenantDisabled(
	ctx context.Context, sourceTenantID uint64, cache map[uint64]bool,
) bool {
	if s == nil || s.tenantRepo == nil || sourceTenantID == 0 {
		return false
	}
	if cache != nil {
		if disabled, ok := cache[sourceTenantID]; ok {
			return disabled
		}
	}
	t, err := s.tenantRepo.GetTenantByID(ctx, sourceTenantID)
	disabled := err == nil && t != nil &&
		strings.EqualFold(strings.TrimSpace(t.Status), types.DepartmentStatusDisabled)
	if cache != nil {
		cache[sourceTenantID] = disabled
	}
	return disabled
}

// NewAgentShareService creates a new agent share service
func NewAgentShareService(
	shareRepo interfaces.AgentShareRepository,
	disabledRepo interfaces.TenantDisabledSharedAgentRepository,
	orgRepo interfaces.OrganizationRepository,
	agentRepo interfaces.CustomAgentRepository,
	userRepo interfaces.UserRepository,
	webSearchProviderRepo interfaces.WebSearchProviderRepository,
	kbRepo interfaces.KnowledgeBaseRepository,
	modelService interfaces.ModelService,
) interfaces.AgentShareService {
	return &agentShareService{
		shareRepo:             shareRepo,
		disabledRepo:          disabledRepo,
		orgRepo:               orgRepo,
		agentRepo:             agentRepo,
		userRepo:              userRepo,
		webSearchProviderRepo: webSearchProviderRepo,
		kbRepo:                kbRepo,
		modelService:          modelService,
	}
}

// checkAgentModelsResolvableForShare 任务171/A67：智能体的模型 ID 可以为空
// （去模型化，空值 = 跟随公司默认模型与容灾池）。共享给外部组织时，接收方跑在
// 源租户的工作区里，所以只要源租户还解析得出默认对话模型（以及启用检索时的
// 重排模型）就放行；两者皆无才报 ErrAgentNotConfigured——否则等于把一个跑不起来
// 的智能体共享出去。
func checkAgentModelsResolvableForShare(
	ctx context.Context, modelService interfaces.ModelService, agent *types.CustomAgent,
) error {
	if agent == nil || modelService == nil {
		return nil
	}
	chatModelID := agent.Config.ModelID
	rerankModelID := agent.Config.RerankModelID
	if chatModelID != "" && (!agentRequiresRerankModel(agent) || rerankModelID != "") {
		// 两类模型都已显式钉好，无需再看公司默认。
		return nil
	}
	// 模型的归属租户是智能体自己的租户（共享智能体跑在源工作区）。
	modelCtx := types.WithExecutionTenant(ctx, agent.TenantID)
	if chatModelID == "" {
		model, err := modelService.GetChatModel(modelCtx, "")
		if err != nil || model == nil {
			return ErrAgentNotConfigured
		}
	}
	if agentRequiresRerankModel(agent) && rerankModelID == "" {
		models, err := modelService.ListModels(modelCtx)
		if err != nil {
			return ErrAgentNotConfigured
		}
		if pickWorkspaceRerankModelID(models) == "" {
			return ErrAgentNotConfigured
		}
	}
	return nil
}

func (s *agentShareService) sharedAgentInfo(
	ctx context.Context,
	share *types.AgentShare,
	effective types.OrgMemberRole,
	webSearchReadyCache map[string]bool,
) *types.SharedAgentInfo {
	info := &types.SharedAgentInfo{
		Agent:          share.Agent,
		ShareID:        share.ID,
		OrganizationID: share.OrganizationID,
		Permission:     effective,
		SourceTenantID: share.SourceTenantID,
		SharedAt:       share.CreatedAt,
		SharedByUserID: share.SharedByUserID,
	}
	if share.Agent != nil {
		types.ApplyBuiltinAgentLocalization(ctx, share.Agent)
	}
	if share.Organization != nil {
		info.OrgName = share.Organization.Name
	}
	if share.SharedByUserID != "" && s.userRepo != nil {
		if u, err := s.userRepo.GetUserByID(ctx, share.SharedByUserID); err == nil && u != nil {
			info.SharedByUsername = u.Username
		}
	}
	cacheKey := fmt.Sprintf("%d:%t:%s", share.SourceTenantID, share.Agent.Config.WebSearchEnabled, share.Agent.Config.WebSearchProviderID)
	if ready, ok := webSearchReadyCache[cacheKey]; ok {
		info.WebSearchReady = ready
	} else {
		info.WebSearchReady = s.isAgentWebSearchReady(ctx, share.Agent, share.SourceTenantID)
		webSearchReadyCache[cacheKey] = info.WebSearchReady
	}
	return info
}

// isAgentWebSearchReady resolves only an availability bit in the source
// workspace. Returning source provider rows would leak configuration, while
// comparing provider IDs with the receiver workspace produces false negatives.
func (s *agentShareService) isAgentWebSearchReady(
	ctx context.Context,
	agent *types.CustomAgent,
	sourceTenantID uint64,
) bool {
	if agent == nil || !agent.Config.WebSearchEnabled || s.webSearchProviderRepo == nil {
		return false
	}
	var provider *types.WebSearchProviderEntity
	var err error
	if agent.Config.WebSearchProviderID != "" {
		provider, err = s.webSearchProviderRepo.GetByID(ctx, sourceTenantID, agent.Config.WebSearchProviderID)
	} else {
		provider, err = s.webSearchProviderRepo.GetDefault(ctx, sourceTenantID)
	}
	return err == nil && provider != nil
}

// ShareAgent shares an agent to an organization. Permission is forced to
// OrgRoleViewer (cross-tenant agent edit is not part of v1).
func (s *agentShareService) ShareAgent(ctx context.Context, agentID string, orgID string, userID string, tenantID uint64, permission types.OrgMemberRole) (*types.AgentShare, error) {
	logger.Infof(ctx, "Sharing agent %s to organization %s", agentID, orgID)

	agent, err := s.agentRepo.GetAgentByID(ctx, agentID, tenantID)
	if err != nil || agent == nil {
		return nil, ErrAgentNotFoundForShare
	}
	if agent.TenantID != tenantID {
		return nil, ErrNotAgentOwner
	}
	if isBuiltinAgent(agent) {
		return nil, ErrBuiltinAgentNotShareable
	}
	// 任务171/A67：private 智能体是创建者的个人资产，不跨组织共享。想共享
	// 必须先由 Admin/Owner 把它转成 department——那时它已经是部门共识资产，
	// 共享决策由有权限的人做出，而不是由个人草稿的持有人做出。
	if agent.Visibility == types.AgentVisibilityPrivate {
		return nil, werrors.NewForbiddenError("个人私密智能体不可跨组织共享，请先转为部门共享")
	}
	if err := checkAgentKBScopeShareable(ctx, s.kbRepo.GetKnowledgeBaseByIDs, nil, agent, userID); err != nil {
		return nil, err
	}

	// 任务171/A67 去模型化：空 model_id / rerank_model_id 不再是「未配置」——
	// 智能体可以跟随公司默认模型与容灾池运行。只有公司/空间里连默认模型都没有
	// 时，共享出去才会让接收方拿到一个跑不起来的智能体，那才拒绝。
	if err := checkAgentModelsResolvableForShare(ctx, s.modelService, agent); err != nil {
		return nil, err
	}

	_, err = s.orgRepo.GetByID(ctx, orgID)
	if err != nil {
		if errors.Is(err, repository.ErrOrganizationNotFound) {
			return nil, ErrOrgNotFound
		}
		return nil, err
	}

	// Caller's tenant must be an org member with editor+ role to share.
	tm, err := s.orgRepo.GetTenantMember(ctx, orgID, tenantID)
	if err != nil {
		if errors.Is(err, repository.ErrOrgMemberNotFound) {
			return nil, ErrTenantNotInOrg
		}
		return nil, err
	}
	if !tm.Role.HasPermission(types.OrgRoleEditor) {
		return nil, ErrOrgRoleCannotShareAgent
	}

	// 智能体共享仅支持只读
	permission = types.OrgRoleViewer

	share := &types.AgentShare{
		ID:             uuid.New().String(),
		AgentID:        agentID,
		OrganizationID: orgID,
		SharedByUserID: userID,
		SourceTenantID: tenantID,
		Permission:     permission,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}

	if err := s.shareRepo.Create(ctx, share); err != nil {
		if errors.Is(err, repository.ErrAgentShareAlreadyExists) {
			existing, err := s.shareRepo.GetByAgentAndOrg(ctx, agentID, orgID)
			if err != nil {
				return nil, err
			}
			existing.Permission = types.OrgRoleViewer
			existing.UpdatedAt = time.Now()
			if err := s.shareRepo.Update(ctx, existing); err != nil {
				return nil, err
			}
			return existing, nil
		}
		return nil, err
	}

	logger.Infof(ctx, "Agent %s shared successfully to organization %s", agentID, orgID)
	return share, nil
}

// RemoveShare removes an agent share. Same authorization as KB shares; see
// canManageShare.
func (s *agentShareService) RemoveShare(ctx context.Context, shareID string, userID string, tenantID uint64) error {
	share, err := s.shareRepo.GetByID(ctx, shareID)
	if err != nil {
		if errors.Is(err, repository.ErrAgentShareNotFound) {
			return ErrAgentShareNotFound
		}
		return err
	}
	record := shareRecord{
		sharedByUserID: share.SharedByUserID, sourceTenantID: share.SourceTenantID,
		orgID: share.OrganizationID, permission: share.Permission,
	}
	if !canManageShare(ctx, s.orgRepo, record, "", userID, tenantID) {
		return ErrAgentSharePermission
	}
	return s.shareRepo.Delete(ctx, shareID)
}

// ListSharesByAgent lists all shares for an agent owned by tenantID.
//
// Ownership is enforced here (not only at the route layer): the caller must
// own the agent, mirroring ListSharesByKnowledgeBase. This is the sole guard
// for API-key principals, whose route-level OwnedAgentOrAdmin check
// short-circuits — without this, a full-access key could enumerate any
// tenant's agent shares by ID (cross-tenant IDOR).
func (s *agentShareService) ListSharesByAgent(
	ctx context.Context, agentID string, tenantID uint64,
) ([]*types.AgentShare, error) {
	agent, err := s.agentRepo.GetAgentByID(ctx, agentID, tenantID)
	if err != nil || agent == nil {
		return nil, ErrAgentNotFoundForShare
	}
	if agent.TenantID != tenantID {
		return nil, ErrNotAgentOwner
	}
	return s.shareRepo.ListByAgent(ctx, agentID)
}

// ListSharesByOrganization lists all agent shares for an organization
func (s *agentShareService) ListSharesByOrganization(ctx context.Context, orgID string) ([]*types.AgentShare, error) {
	return s.shareRepo.ListByOrganization(ctx, orgID)
}

// ListSharedAgents lists agents reachable from the caller's tenant.
func (s *agentShareService) ListSharedAgents(ctx context.Context, tenantID uint64, callerTenantRole types.TenantRole) ([]*types.SharedAgentInfo, error) {
	shares, err := s.shareRepo.ListSharedAgentsForTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	agentInfoMap := make(map[string]*types.SharedAgentInfo)
	webSearchReadyCache := make(map[string]bool)
	disabledTenantCache := make(map[uint64]bool)
	for _, share := range shares {
		if share.SourceTenantID == tenantID {
			continue
		}
		if s.isSourceTenantDisabled(ctx, share.SourceTenantID, disabledTenantCache) {
			continue
		}
		if share.Agent == nil || isBuiltinAgent(share.Agent) {
			continue
		}
		tm, err := s.orgRepo.GetTenantMember(ctx, share.OrganizationID, tenantID)
		if err != nil {
			continue
		}
		effective := types.MinOrgRole(share.Permission, tm.Role)
		effective = applyTenantRoleCap(effective, callerTenantRole)
		info := s.sharedAgentInfo(ctx, share, effective, webSearchReadyCache)
		info.Agent = receiverAgentView(info.Agent)
		key := fmt.Sprintf("%s_%d", share.AgentID, share.SourceTenantID)
		existing, exists := agentInfoMap[key]
		if !exists {
			agentInfoMap[key] = info
		} else if effective.HasPermission(existing.Permission) && effective != existing.Permission {
			agentInfoMap[key] = info
		}
	}

	result := make([]*types.SharedAgentInfo, 0, len(agentInfoMap))
	for _, info := range agentInfoMap {
		result = append(result, info)
	}

	// Set DisabledByMe from tenant_disabled_shared_agents for current tenant
	if s.disabledRepo == nil {
		return result, nil
	}
	disabledList, err := s.disabledRepo.ListByTenantID(ctx, tenantID)
	if err != nil {
		return result, nil
	}
	disabledSet := make(map[string]bool)
	for _, d := range disabledList {
		disabledSet[fmt.Sprintf("%s_%d", d.AgentID, d.SourceTenantID)] = true
	}
	for _, info := range result {
		if info.Agent != nil {
			key := fmt.Sprintf("%s_%d", info.Agent.ID, info.SourceTenantID)
			info.DisabledByMe = disabledSet[key]
		}
	}
	return result, nil
}

// ListSharedAgentsInOrganization returns all agents shared to the given
// organization (including those shared by the caller's tenant), for list-page
// display when a space is selected.
func (s *agentShareService) ListSharedAgentsInOrganization(ctx context.Context, orgID string, tenantID uint64, callerTenantRole types.TenantRole) ([]*types.OrganizationSharedAgentItem, error) {
	tm, err := s.orgRepo.GetTenantMember(ctx, orgID, tenantID)
	if err != nil {
		if errors.Is(err, repository.ErrOrgMemberNotFound) {
			return nil, ErrTenantNotInOrg
		}
		return nil, err
	}

	shares, err := s.shareRepo.ListByOrganization(ctx, orgID)
	if err != nil {
		return nil, err
	}

	result := make([]*types.OrganizationSharedAgentItem, 0, len(shares))
	webSearchReadyCache := make(map[string]bool)
	disabledTenantCache := make(map[uint64]bool)
	for _, share := range shares {
		if share.Agent == nil || (share.SourceTenantID != tenantID && isBuiltinAgent(share.Agent)) {
			continue
		}
		if share.SourceTenantID != tenantID && s.isSourceTenantDisabled(ctx, share.SourceTenantID, disabledTenantCache) {
			continue
		}

		effective := types.MinOrgRole(share.Permission, tm.Role)
		effective = applyTenantRoleCap(effective, callerTenantRole)

		info := s.sharedAgentInfo(ctx, share, effective, webSearchReadyCache)
		if share.SourceTenantID != tenantID {
			info.Agent = receiverAgentView(info.Agent)
		}

		item := &types.OrganizationSharedAgentItem{
			SharedAgentInfo: *info,
			IsMine:          share.SourceTenantID == tenantID,
		}
		result = append(result, item)
	}

	disabledList, err := s.disabledRepo.ListByTenantID(ctx, tenantID)
	if err == nil {
		disabledSet := make(map[string]bool)
		for _, d := range disabledList {
			disabledSet[fmt.Sprintf("%s_%d", d.AgentID, d.SourceTenantID)] = true
		}
		for _, item := range result {
			if item.Agent != nil && !item.IsMine {
				key := fmt.Sprintf("%s_%d", item.Agent.ID, item.SourceTenantID)
				item.DisabledByMe = disabledSet[key]
			}
		}
	}
	return result, nil
}

// ListSharedAgentsInOrganizations returns per-org agent lists (batch); only
// orgs where the caller's tenant is a member.
func (s *agentShareService) ListSharedAgentsInOrganizations(ctx context.Context, orgIDs []string, tenantID uint64, callerTenantRole types.TenantRole) (map[string][]*types.OrganizationSharedAgentItem, error) {
	out := make(map[string][]*types.OrganizationSharedAgentItem)
	if len(orgIDs) == 0 {
		return out, nil
	}
	members, err := s.orgRepo.ListTenantMembersByTenantForOrgs(ctx, tenantID, orgIDs)
	if err != nil {
		return nil, err
	}
	shares, err := s.shareRepo.ListByOrganizations(ctx, orgIDs)
	if err != nil {
		return nil, err
	}
	byOrg := make(map[string][]*types.AgentShare)
	for _, share := range shares {
		if share != nil && members[share.OrganizationID] != nil {
			byOrg[share.OrganizationID] = append(byOrg[share.OrganizationID], share)
		}
	}
	disabledSet := make(map[string]bool)
	if disabledList, err := s.disabledRepo.ListByTenantID(ctx, tenantID); err == nil {
		for _, d := range disabledList {
			disabledSet[fmt.Sprintf("%s_%d", d.AgentID, d.SourceTenantID)] = true
		}
	}
	webSearchReadyCache := make(map[string]bool)
	disabledTenantCache := make(map[uint64]bool)
	for orgID, list := range byOrg {
		tm := members[orgID]
		result := make([]*types.OrganizationSharedAgentItem, 0, len(list))
		for _, share := range list {
			if share.Agent == nil || (share.SourceTenantID != tenantID && isBuiltinAgent(share.Agent)) {
				continue
			}
			if share.SourceTenantID != tenantID && s.isSourceTenantDisabled(ctx, share.SourceTenantID, disabledTenantCache) {
				continue
			}
			effective := types.MinOrgRole(share.Permission, tm.Role)
			effective = applyTenantRoleCap(effective, callerTenantRole)
			info := s.sharedAgentInfo(ctx, share, effective, webSearchReadyCache)
			if share.SourceTenantID != tenantID {
				info.Agent = receiverAgentView(info.Agent)
			}
			item := &types.OrganizationSharedAgentItem{
				SharedAgentInfo: *info,
				IsMine:          share.SourceTenantID == tenantID,
			}
			if item.Agent != nil && !item.IsMine {
				item.DisabledByMe = disabledSet[fmt.Sprintf("%s_%d", item.Agent.ID, item.SourceTenantID)]
			}
			result = append(result, item)
		}
		out[orgID] = result
	}
	return out, nil
}

// CountByOrganizations returns share counts per organization (for list sidebar); excludes deleted agents
func (s *agentShareService) CountByOrganizations(ctx context.Context, orgIDs []string) (map[string]int64, error) {
	return s.shareRepo.CountByOrganizations(ctx, orgIDs)
}

// SetSharedAgentDisabledByMe adds or removes (tenantID, agentID, sourceTenantID) from tenant_disabled_shared_agents.
func (s *agentShareService) SetSharedAgentDisabledByMe(ctx context.Context, tenantID uint64, agentID string, sourceTenantID uint64, disabled bool) error {
	if disabled {
		return s.disabledRepo.Add(ctx, tenantID, agentID, sourceTenantID)
	}
	return s.disabledRepo.Remove(ctx, tenantID, agentID, sourceTenantID)
}

// GetSharedAgentForTenant returns the shared agent by agentID if the caller's
// tenant has access; source tenant is resolved from the share. One share
// lookup + one agent lookup.
//
// callerTenantRole is currently only used for symmetry / future caps on
// agent execution (e.g. tenant Viewers might be banned from
// state-changing tool calls in a follow-up).
func (s *agentShareService) GetSharedAgentForTenant(
	ctx context.Context,
	tenantID uint64,
	callerTenantRole types.TenantRole,
	agentID string,
	sourceTenantID ...uint64,
) (*types.CustomAgent, error) {
	if agentID == "" || types.IsBuiltinAgentID(agentID) {
		return nil, ErrAgentShareNotFound
	}
	if len(sourceTenantID) > 0 && sourceTenantID[0] != 0 {
		if sourceTenantID[0] == tenantID {
			return nil, ErrAgentShareNotFound
		}
		share, err := s.shareRepo.GetShareByAgentIDAndSourceForTenant(ctx, tenantID, agentID, sourceTenantID[0])
		if err != nil {
			if errors.Is(err, repository.ErrAgentShareNotFound) {
				return nil, ErrAgentSharePermission
			}
			return nil, err
		}
		if s.isSourceTenantDisabled(ctx, share.SourceTenantID, nil) {
			return nil, ErrAgentSharePermission
		}
		agent, err := s.agentRepo.GetAgentByID(ctx, agentID, share.SourceTenantID)
		if err != nil || agent == nil || isBuiltinAgent(agent) {
			return nil, ErrAgentNotFoundForShare
		}
		types.ApplyBuiltinAgentLocalization(ctx, agent)
		_ = callerTenantRole
		return agent, nil
	}
	share, err := s.shareRepo.GetShareByAgentIDForTenant(ctx, tenantID, agentID, tenantID)
	if err != nil {
		if errors.Is(err, repository.ErrAgentShareNotFound) {
			return nil, ErrAgentSharePermission
		}
		return nil, err
	}
	if s.isSourceTenantDisabled(ctx, share.SourceTenantID, nil) {
		return nil, ErrAgentSharePermission
	}
	agent, err := s.agentRepo.GetAgentByID(ctx, agentID, share.SourceTenantID)
	if err != nil {
		if errors.Is(err, repository.ErrCustomAgentNotFound) {
			return nil, ErrAgentNotFoundForShare
		}
		return nil, err
	}
	if isBuiltinAgent(agent) {
		return nil, ErrAgentNotFoundForShare
	}
	types.ApplyBuiltinAgentLocalization(ctx, agent)
	_ = callerTenantRole
	return agent, nil
}

// TenantCanAccessKBViaSomeSharedAgent returns true if the caller's tenant has
// at least one shared agent that can access the given KB (used when opening KB
// detail from "通过智能体可见" list without agent_id).
func (s *agentShareService) TenantCanAccessKBViaSomeSharedAgent(ctx context.Context, tenantID uint64, callerTenantRole types.TenantRole, kb *types.KnowledgeBase) (bool, error) {
	if kb == nil || kb.ID == "" {
		return false, nil
	}
	list, err := s.ListSharedAgents(ctx, tenantID, callerTenantRole)
	if err != nil || len(list) == 0 {
		return false, err
	}
	for _, info := range list {
		if types.SharedAgentIncludesKB(info.Agent, kb) {
			return true, nil
		}
	}
	return false, nil
}

// GetShare gets an agent share by ID
func (s *agentShareService) GetShare(ctx context.Context, shareID string) (*types.AgentShare, error) {
	share, err := s.shareRepo.GetByID(ctx, shareID)
	if err != nil {
		if errors.Is(err, repository.ErrAgentShareNotFound) {
			return nil, ErrAgentShareNotFound
		}
		return nil, err
	}
	return share, nil
}

// GetShareByAgentAndOrg gets an agent share by agent ID and organization ID
func (s *agentShareService) GetShareByAgentAndOrg(ctx context.Context, agentID string, orgID string) (*types.AgentShare, error) {
	share, err := s.shareRepo.GetByAgentAndOrg(ctx, agentID, orgID)
	if err != nil {
		if errors.Is(err, repository.ErrAgentShareNotFound) {
			return nil, ErrAgentShareNotFound
		}
		return nil, err
	}
	return share, nil
}

// GetShareByAgentIDForTenant returns one share for the given agentID that the
// tenant can reach, excluding source_tenant_id == excludeTenantID.
func (s *agentShareService) GetShareByAgentIDForTenant(ctx context.Context, tenantID uint64, agentID string, excludeTenantID uint64) (*types.AgentShare, error) {
	return s.shareRepo.GetShareByAgentIDForTenant(ctx, tenantID, agentID, excludeTenantID)
}
