package im

import (
	"context"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	imDenyMsgUnmapped = "⚠️ 您的 IM 账号尚未绑定企业内部账号，无法访问内部知识库。请先使用企业单点登录（SSO）或在网页端「个人设置 → 账号绑定」完成绑定后再试。"
	imDenyMsgInactive = "⚠️ 您的企业账号已停用或权限已回收，无法通过 IM 机器人访问内部资源。"
	imDenyMsgNoDept   = "⚠️ 您当前尚未加入任何部门，暂无法使用内部知识问答。请先登录网页端申请加入所属部门并等待管理员审批。"
	imDenyMsgFrozen   = "⚠️ 您所属的部门或当前机器人所属部门已停用，相关知识库与问答服务已冻结。"
	imDenyMsgCross    = "⚠️ 该机器人为其他部门专属渠道，您不在该部门成员范围内，无权访问。"
	imDenyMsgError    = "⚠️ 身份权限核验暂时不可用，请稍后再试。"
)

// enterpriseIdentityBridge 实现 ZeroTrustIdentityBridge（任务204/A110）：
//  1. 强制外部身份映射（external_identities，兼容 lark->feishu、wxwork->wecom）；
//  2. 实时查 users.is_active（离职停用秒级阻断）；
//  3. 实时查 tenant_members + tenants.status（废除硬编码 Contributor，按真实所属部门与真实角色授权）。
type enterpriseIdentityBridge struct {
	identities interfaces.ExternalIdentityRepository
	users      interfaces.UserRepository
	members    interfaces.TenantMemberRepository
	tenants    interfaces.TenantRepository
	settings   interfaces.SystemSettingService
}

// NewEnterpriseIdentityBridge 构造生产侧 IM 零信任身份桥（供 container.go 直接具名装配，零匿名断言）。
func NewEnterpriseIdentityBridge(
	identities interfaces.ExternalIdentityRepository,
	users interfaces.UserRepository,
	members interfaces.TenantMemberRepository,
	tenants interfaces.TenantRepository,
	settings interfaces.SystemSettingService,
) ZeroTrustIdentityBridge {
	return &enterpriseIdentityBridge{
		identities: identities,
		users:      users,
		members:    members,
		tenants:    tenants,
		settings:   settings,
	}
}

func (b *enterpriseIdentityBridge) isZeroTrustEnabled(ctx context.Context) bool {
	if b == nil || b.settings == nil {
		return true
	}
	return b.settings.GetBool(ctx, types.IMZeroTrustSettingKey, types.IMZeroTrustEnvName, true)
}

func (b *enterpriseIdentityBridge) ResolveUserID(
	ctx context.Context, source, externalUserID string,
) string {
	userID, _ := b.lookupMappedUserID(ctx, source, externalUserID)
	return userID
}

func (b *enterpriseIdentityBridge) lookupMappedUserID(
	ctx context.Context, rawSource, rawExternalUserID string,
) (string, error) {
	if b == nil || b.identities == nil {
		return "", nil
	}
	extUID := strings.TrimSpace(rawExternalUserID)
	if extUID == "" {
		return "", nil
	}
	for _, candidate := range normalizeIMIdentitySources(rawSource) {
		identity, err := b.identities.FindByExternalUserID(ctx, candidate, extUID)
		if err != nil {
			return "", err
		}
		if identity != nil && strings.TrimSpace(identity.UserID) != "" {
			return strings.TrimSpace(identity.UserID), nil
		}
	}
	return "", nil
}

func normalizeIMIdentitySources(raw string) []string {
	norm := strings.ToLower(strings.TrimSpace(raw))
	switch norm {
	case "":
		return nil
	case "feishu", "lark":
		if norm == "lark" {
			return []string{"lark", "feishu"}
		}
		return []string{"feishu", "lark"}
	case "wecom", "wxwork":
		if norm == "wxwork" {
			return []string{"wxwork", "wecom"}
		}
		return []string{"wecom", "wxwork"}
	default:
		return []string{norm}
	}
}

type resolvedIMMembership struct {
	member *types.TenantMember
	tenant *types.Tenant
}

func (b *enterpriseIdentityBridge) ResolveCaller(
	ctx context.Context, channel *IMChannel, msg *IncomingMessage,
) IdentityResolution {
	zeroTrust := b.isZeroTrustEnabled(ctx)
	if channel == nil || b == nil || b.identities == nil || b.users == nil || b.members == nil || b.tenants == nil {
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			DenyReason:   IMDenyResolverError,
			ReplyMessage: imDenyMsgError,
		}
	}

	rawSource := channel.Platform
	extUID := ""
	if msg != nil {
		if msg.Platform != "" {
			rawSource = string(msg.Platform)
		}
		extUID = strings.TrimSpace(msg.UserID)
	}
	if extUID == "" {
		if !zeroTrust {
			return IdentityResolution{Allowed: true, ZeroTrust: false}
		}
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			DenyReason:   IMDenyUnmappedIdentity,
			ReplyMessage: imDenyMsgUnmapped,
		}
	}

	userID, err := b.lookupMappedUserID(ctx, rawSource, extUID)
	if err != nil {
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			DenyReason:   IMDenyResolverError,
			ReplyMessage: imDenyMsgError,
		}
	}
	if userID == "" {
		if !zeroTrust {
			return IdentityResolution{Allowed: true, ZeroTrust: false}
		}
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			DenyReason:   IMDenyUnmappedIdentity,
			ReplyMessage: imDenyMsgUnmapped,
		}
	}

	// 无论开关如何，已绑定但已离职/冻结的内部账号绝不允许获得访问权或降级回合成账号绕过封禁。
	user, err := b.users.GetUserByID(ctx, userID)
	if err != nil || user == nil || !user.IsActive {
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			UserID:       userID,
			DenyReason:   IMDenyAccountInactive,
			ReplyMessage: imDenyMsgInactive,
		}
	}

	memberRows, err := b.members.ListByUser(ctx, userID)
	if err != nil {
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			UserID:       userID,
			DenyReason:   IMDenyResolverError,
			ReplyMessage: imDenyMsgError,
		}
	}

	idSet := map[uint64]struct{}{channel.TenantID: {}}
	for _, m := range memberRows {
		if m != nil && m.TenantID != 0 {
			idSet[m.TenantID] = struct{}{}
		}
	}
	ids := make([]uint64, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	tenantMap, err := b.tenants.GetTenantsByIDs(ctx, ids)
	if err != nil {
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			UserID:       userID,
			DenyReason:   IMDenyResolverError,
			ReplyMessage: imDenyMsgError,
		}
	}
	rootTenant, rootErr := b.tenants.GetCompanyRootTenant(ctx)
	if rootErr != nil {
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			UserID:       userID,
			DenyReason:   IMDenyResolverError,
			ReplyMessage: imDenyMsgError,
		}
	}
	if rootTenant != nil {
		tenantMap[rootTenant.ID] = rootTenant
	}

	chTenant := tenantMap[channel.TenantID]
	if chTenant == nil {
		chTenant, err = b.tenants.GetTenantByID(ctx, channel.TenantID)
		if err != nil || chTenant == nil {
			return IdentityResolution{
				Allowed:      false,
				ZeroTrust:    true,
				UserID:       userID,
				DenyReason:   IMDenyResolverError,
				ReplyMessage: imDenyMsgError,
			}
		}
		tenantMap[channel.TenantID] = chTenant
	}

	var activeMemberships []resolvedIMMembership
	hasFrozenMembership := false
	var rootAdminMembership *resolvedIMMembership

	for _, m := range memberRows {
		if m == nil || m.TenantID == 0 {
			continue
		}
		t := tenantMap[m.TenantID]
		if t == nil {
			continue
		}
		if t.Status == types.DepartmentStatusDisabled {
			hasFrozenMembership = true
			continue
		}
		rm := resolvedIMMembership{member: m, tenant: t}
		activeMemberships = append(activeMemberships, rm)
		if rootTenant != nil && t.ID == rootTenant.ID &&
			(m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
			rmCopy := rm
			rootAdminMembership = &rmCopy
		}
	}

	// 系统管理员在公司根租户尚未写入显式行时，仍具备根管理员督导身份（与 Web Auth 对齐）。
	if rootAdminMembership == nil && user.IsSystemAdmin && rootTenant != nil &&
		rootTenant.Status != types.DepartmentStatusDisabled {
		rootAdminMembership = &resolvedIMMembership{
			member: &types.TenantMember{UserID: userID, TenantID: rootTenant.ID, Role: types.TenantRoleAdmin},
			tenant: rootTenant,
		}
		if len(activeMemberships) == 0 {
			activeMemberships = append(activeMemberships, *rootAdminMembership)
		}
	}

	// 渠道所属部门已停用冻结：除公司根管理员（A60③）外一律冻结阻断。
	if chTenant.Status == types.DepartmentStatusDisabled {
		if rootAdminMembership != nil {
			return IdentityResolution{
				Allowed:   true,
				ZeroTrust: zeroTrust,
				UserID:    userID,
				Tenant:    rootAdminMembership.tenant,
				TenantID:  rootAdminMembership.tenant.ID,
				Role:      rootAdminMembership.member.Role,
			}
		}
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			UserID:       userID,
			DenyReason:   IMDenyDepartmentFrozen,
			ReplyMessage: imDenyMsgFrozen,
		}
	}

	if len(activeMemberships) == 0 {
		reason := IMDenyNoActiveDepartment
		reply := imDenyMsgNoDept
		if hasFrozenMembership {
			reason = IMDenyDepartmentFrozen
			reply = imDenyMsgFrozen
		}
		return IdentityResolution{
			Allowed:      false,
			ZeroTrust:    true,
			UserID:       userID,
			DenyReason:   reason,
			ReplyMessage: reply,
		}
	}

	// 1) 直属匹配：用户在当前机器人所属租户拥有活跃成员记录 → 直接使用该部门与真实角色。
	for _, rm := range activeMemberships {
		if rm.tenant.ID == channel.TenantID {
			return IdentityResolution{
				Allowed:   true,
				ZeroTrust: zeroTrust,
				UserID:    userID,
				Tenant:    rm.tenant,
				TenantID:  rm.tenant.ID,
				Role:      rm.member.Role,
			}
		}
	}

	// 2) 公司根租户公共机器人（ParentID == nil）：路由到员工真实所属主活跃部门与真实角色。
	isRootChannel := chTenant.ParentID == nil || (rootTenant != nil && channel.TenantID == rootTenant.ID)
	if isRootChannel {
		chosen := pickPrimaryActiveIMMembership(activeMemberships, rootTenant)
		return IdentityResolution{
			Allowed:   true,
			ZeroTrust: zeroTrust,
			UserID:    userID,
			Tenant:    chosen.tenant,
			TenantID:  chosen.tenant.ID,
			Role:      chosen.member.Role,
		}
	}

	// 3) 子部门专属机器人：非本部门成员调用时，仅公司根管理员以根租户身份放行（不赋予子部门同租户捷径），
	// 其他部门员工一律按跨部门越权拦截。
	if rootAdminMembership != nil {
		return IdentityResolution{
			Allowed:   true,
			ZeroTrust: zeroTrust,
			UserID:    userID,
			Tenant:    rootAdminMembership.tenant,
			TenantID:  rootAdminMembership.tenant.ID,
			Role:      rootAdminMembership.member.Role,
		}
	}

	return IdentityResolution{
		Allowed:      false,
		ZeroTrust:    true,
		UserID:       userID,
		DenyReason:   IMDenyCrossDepartmentChannel,
		ReplyMessage: imDenyMsgCross,
	}
}

func imRolePriority(r types.TenantRole) int {
	switch r {
	case types.TenantRoleOwner:
		return 5
	case types.TenantRoleAdmin:
		return 4
	case types.TenantRoleContributor:
		return 3
	case types.TenantRoleAuditor:
		return 2
	case types.TenantRoleViewer:
		return 1
	default:
		return 0
	}
}

func pickPrimaryActiveIMMembership(list []resolvedIMMembership, rootTenant *types.Tenant) resolvedIMMembership {
	type idxItem struct {
		idx        int
		isSubDept  bool
		roleWeight int
		tenantID   uint64
	}
	items := make([]idxItem, len(list))
	for i, v := range list {
		isSub := v.tenant.ParentID != nil && (rootTenant == nil || v.tenant.ID != rootTenant.ID)
		items[i] = idxItem{
			idx:        i,
			isSubDept:  isSub,
			roleWeight: imRolePriority(v.member.Role),
			tenantID:   v.tenant.ID,
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].isSubDept != items[j].isSubDept {
			return items[i].isSubDept
		}
		if items[i].roleWeight != items[j].roleWeight {
			return items[i].roleWeight > items[j].roleWeight
		}
		if items[i].idx != items[j].idx {
			return items[i].idx < items[j].idx
		}
		return items[i].tenantID < items[j].tenantID
	})
	return list[items[0].idx]
}
