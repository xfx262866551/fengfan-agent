package router

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
)

// RegisterTenantRoutes 注册空间相关的路由
//
// Tenant-internal RBAC for /tenants/:id:
//   - GET   /:id          Viewer+ (read tenant settings)
//   - PUT   /:id          Owner+ (mutate tenant config)
//   - DELETE /:id         Owner+ (also normally a CanAccessAllTenants op)
//   - GET/POST/PUT/DELETE /:id/api-keys   Owner+ (scoped API key management)
//   - GET    /:id/members            Viewer+ (any member can see who else is in)
//   - POST   /:id/members            Owner+ (only Owner can add new members)
//   - PUT    /:id/members/:user_id   Owner+ (only Owner can change roles)
//   - DELETE /:id/members/:user_id   Owner+ (only Owner can remove members)
//   - POST   /:id/leave              Viewer+ (any member can quit on their own)
//
// All /tenants/:id endpoints share g.PathTenantMatch() at the group
// level: middleware/access.go enforces "URL :id == active tenant"
// (with the cross-tenant superuser carve-out) so an Owner-of-A cannot
// drive operations against tenant B by changing the URL. This used to
// be authorizeTenantAccess in tenant.go and resolveTenantIDFromPath in
// tenant_member.go; collapsing it into one route guard means the
// declaration itself documents the rule.
//
// Cross-tenant superuser endpoints (/tenants/all, /tenants/search) use
// g.CrossTenant(): RequireCrossTenantAccess in access.go combines the
// CanAccessAllTenants user attribute with the cluster-wide
// EnableCrossTenantAccess flag, replacing the 12-line if-block that
// previously opened ListAllTenants and SearchTenants.
//
// JWT behavior for POST /tenants and GET /tenants remains unchanged. Platform
// API keys may create tenants through system_tenants_manage; workspace keys
// remain default-denied on tenant-catalog operations.
func RegisterTenantRoutes(
	r *gin.RouterGroup,
	handler *handler.TenantHandler,
	memberHandler *handler.TenantMemberHandler,
	invitationHandler *handler.TenantInvitationHandler,
	auditLogHandler *handler.AuditLogHandler,
	orgHandler *handler.OrgStructureHandler,
	orgBorrowHandler *handler.OrgBorrowHandler,
	g *rbacGuards,
) {
	// Cross-tenant superuser endpoints — promoted from handler if-blocks
	// to middleware.RequireCrossTenantAccess at the route layer.
	g.apiKeyRoute(r, http.MethodGet, "/tenants/all",
		apiKeyPlatform(types.APIKeyCapabilitySystemTenantsRead, types.APIKeyCapabilitySystemTenantsManage),
		g.CrossTenant(), handler.ListAllTenants)
	g.apiKeyRoute(r, http.MethodGet, "/tenants/search",
		apiKeyPlatform(types.APIKeyCapabilitySystemTenantsRead, types.APIKeyCapabilitySystemTenantsManage),
		g.CrossTenant(), handler.SearchTenants)

	// 空间路由组
	tenantRoutes := r.Group("/tenants")
	{
		// Current-workspace operations cannot select another tenant, including
		// when the caller has cross-tenant privileges. JWT-only for now.
		tenantRoutes.GET("/current", g.Viewer(), handler.GetCurrentWorkspace)
		tenantRoutes.PATCH("/current", g.Owner(), handler.UpdateCurrentWorkspace)
		if memberHandler != nil {
			tenantRoutes.GET("/current/members", g.Viewer(), memberHandler.ListCurrentWorkspaceMembers)
		}
		// 创建空间对所有已登录用户开放：用户可以为自己再开一个工作区，
		// handler 内部会调 EnsureOwner 把调用者写成新空间的 Owner。
		// 跨空间超管走同一个端点，但能携带 storage_quota / status 等
		// 全字段（见 handler.CreateTenant 内部分支）。
		// 安全说明：这里不挂 g.CrossTenant()，因为 self-service 创建
		// 不需要跨空间特权；handler 也不读写 X-Tenant-ID 指向的现有
		// 空间，所以越过 PathTenantMatch 守卫不会扩大攻击面。
		// 创建空间不对 API key 开放（注册在原始 group，默认拒绝）。
		g.apiKeyRoute(tenantRoutes, http.MethodPost, "",
			apiKeyPlatform(types.APIKeyCapabilitySystemTenantsManage), handler.CreateTenant)
		g.apiKeyRoute(tenantRoutes, http.MethodGet, "", apiKeyManageTenantSettings(apiKeyFullAccess()), handler.ListTenants)

		// Generic KV configuration management (tenant-level). Tenant ID
		// is obtained from authentication context; the URL :key is a
		// config key, not a tenant ID, so these stay outside the
		// PathTenantMatch group. Tenant-level surface: full-access keys may
		// call it, and scoped keys need manage_tenant_settings.
		g.apiKeyRoute(tenantRoutes, http.MethodGet, "/kv/:key", apiKeyManageTenantSettings(apiKeyFullAccess()), g.Viewer(), handler.GetTenantKV)
		g.apiKeyRoute(tenantRoutes, http.MethodPut, "/kv/:key", apiKeyManageTenantSettings(apiKeyFullAccess()), g.Admin(), handler.UpdateTenantKV)

		// 组织架构（阶段 1d）：部门与加入申请。部门是「公司级」资源——
		// company-admin 判定要连表查 tenant_members × tenants.parent_id，
		// 路由层角色守卫表达不了，所以只挂 Viewer() 认证下限，真正的 403
		// 由 OrgStructureService.requireCompanyAdmin 落地（A50④）。
		// 开关 enterprise.org_structure（默认 false）关闭时所有端点 403。
		if orgHandler != nil {
			tenantRoutes.GET("/departments", g.Viewer(), orgHandler.ListDepartments)
			// 任务192/A103：按 ID 读单个部门。组织写操作的二次确认卡片需要先
			// 把「即将改的是哪个部门」读出来，因此补一个只读端点。
			tenantRoutes.GET("/departments/:id", g.Viewer(), orgHandler.GetDepartment)
			// 任务70/A61：设部门管理者时选人（公司管理者可读）。
			tenantRoutes.GET("/company-members", g.Viewer(), orgHandler.ListCompanyMembers)
			// 任务62/A55：部门库目录全公司可见（仅元数据；内容仍走权限门）。
			tenantRoutes.GET("/departments/kbs", g.Viewer(), orgHandler.ListDepartmentKBs)
			// 任务192/A103：组织变更在路由层就用 Admin 明示出来（service 的
			// requireCompanyAdmin 仍是权威判定）。这样操作目录的 role 声明
			// 与路由守卫一致，助手不会把公司级组织变更当成员工可用动作。
			tenantRoutes.POST("/departments", g.Admin(), orgHandler.CreateDepartment)
			tenantRoutes.PUT("/departments/:id/status", g.Admin(), orgHandler.SetDepartmentStatus)
			tenantRoutes.GET("/departments/:id/managers", g.Viewer(), orgHandler.ListDepartmentManagers)
			tenantRoutes.POST("/departments/:id/managers", g.Admin(), orgHandler.SetDepartmentManager)
			tenantRoutes.DELETE("/departments/:id/managers/:user_id", g.Admin(), orgHandler.UnsetDepartmentManager)
			tenantRoutes.POST("/departments/:id/members", g.Viewer(), orgHandler.AddDepartmentMember)
			// 加入申请：任何登录用户可提交/查看自己的；列表与审批在公司管理者。
			tenantRoutes.POST("/join-requests", g.Viewer(), orgHandler.CreateJoinRequest)
			tenantRoutes.GET("/join-requests/mine", g.Viewer(), orgHandler.ListMyJoinRequests)
			tenantRoutes.GET("/join-requests", g.Admin(), orgHandler.ListPendingJoinRequests)
			tenantRoutes.POST("/join-requests/:id/review", g.Admin(), orgHandler.ReviewJoinRequest)

			// 借调/分享/再分配（任务63/64）：员工申请、管理者审批与分配、
			// 授权方取消。真正的 403 在 service 层（部门管理者/库主判定）。
			tenantRoutes.POST("/kb-borrow-requests", g.Viewer(), middleware.BorrowSubmitRateLimit(), orgBorrowHandler.CreateBorrowRequest)
			tenantRoutes.GET("/kb-borrow-requests/pending", g.Viewer(), orgBorrowHandler.ListPendingBorrowRequests)
			tenantRoutes.GET("/kb-borrow-requests/mine", g.Viewer(), orgBorrowHandler.ListMyBorrowRequests)
			tenantRoutes.POST("/kb-borrow-requests/:id/review", g.Viewer(), orgBorrowHandler.ReviewBorrowRequest)
			tenantRoutes.GET("/kb-grants/mine", g.Viewer(), orgBorrowHandler.ListMyGrants)
			tenantRoutes.GET("/kb-grants/granted-by-me", g.Viewer(), orgBorrowHandler.ListGrantedByMe)
			tenantRoutes.GET("/kb-grants/department-active", g.Viewer(), orgBorrowHandler.ListDepartmentBorrowGrants)
			tenantRoutes.POST("/kb-grants/:id/assign", g.Viewer(), orgBorrowHandler.AssignDepartmentGrant)
			tenantRoutes.DELETE("/kb-grants/:id", g.Viewer(), orgBorrowHandler.RevokeGrant)
			tenantRoutes.POST("/kb-shares-personal", g.Viewer(), orgBorrowHandler.SharePersonalKB)
		}

		// Per-tenant endpoints share PathTenantMatch at the group level.
		// Most /tenants/:id/* endpoints stay undeclared for API keys by
		// default — tenant lifecycle and key/principal management require
		// full tenant access or JWT ownership. Member/invitation management
		// opts in below through the manage_members capability.
		tenantByID := tenantRoutes.Group("/:id", g.PathTenantMatch())
		{
			g.apiKeyRoute(tenantByID, http.MethodGet, "",
				apiKeyPlatform(types.APIKeyCapabilitySystemTenantsRead, types.APIKeyCapabilitySystemTenantsManage),
				g.Viewer(), handler.GetTenant)
			g.apiKeyRoute(tenantByID, http.MethodPut, "",
				apiKeyPlatform(types.APIKeyCapabilitySystemTenantsManage), g.Owner(), handler.UpdateTenant)
			g.apiKeyRoute(tenantByID, http.MethodDelete, "",
				apiKeyPlatform(types.APIKeyCapabilitySystemTenantsManage), g.Owner(), handler.DeleteTenant)
			tenantByID.GET("/api-keys", g.Owner(), handler.ListAPIKeys)
			tenantByID.POST("/api-keys", g.Owner(), handler.CreateAPIKey)
			tenantByID.PUT("/api-keys/:key_id", g.Owner(), handler.UpdateAPIKey)
			tenantByID.DELETE("/api-keys/:key_id", g.Owner(), handler.DeleteAPIKey)
			tenantByID.GET("/api-principal-config", g.Owner(), handler.GetAPIPrincipalConfig)
			tenantByID.PUT("/api-principal-config", g.Owner(), handler.UpdateAPIPrincipalConfig)
			tenantByID.POST("/api-principal-test-token", g.Owner(), handler.CreateAPIPrincipalTestToken)

			// Tenant member management (PR 3 of #1303). Listing is
			// Viewer+ so any active member can see the roster; mutation
			// is Owner+ because membership changes are the highest-impact
			// tenant op. /:id/leave is Viewer+ — any member can quit on
			// their own; the service still rejects when it would leave
			// the tenant without an Owner.
			if memberHandler != nil {
				g.apiKeyRoute(tenantByID, http.MethodGet, "/members", apiKeyManageMembers(apiKeyFullAccess()), g.Viewer(), memberHandler.ListMembers)
				g.apiKeyRoute(tenantByID, http.MethodPost, "/members", apiKeyManageMembers(apiKeyFullAccess()), g.Owner(), memberHandler.AddMember)
				g.apiKeyRoute(tenantByID, http.MethodPut, "/members/:user_id", apiKeyManageMembers(apiKeyFullAccess()), g.Owner(), memberHandler.UpdateMemberRole)
				tenantByID.PATCH("/members/:user_id/profile", g.Viewer(), memberHandler.UpdateMemberProfile)
				g.apiKeyRoute(tenantByID, http.MethodDelete, "/members/:user_id", apiKeyManageMembers(apiKeyFullAccess()), g.Owner(), memberHandler.RemoveMember)
				tenantByID.POST("/leave", g.Viewer(), memberHandler.LeaveTenant)
			}

			// Tenant invitation flow. The UI-driven "Invite Member"
			// button hits POST /invitations rather than POST /members,
			// so the invitee gets to confirm via /me/invitations
			// before any tenant_members row is written. List is
			// Viewer+ so any member can see pending invites in the
			// management view; create/revoke are Owner+ to match the
			// existing /members mutation gates. nil-skip pattern
			// mirrors memberHandler above for environments built
			// without the invitation dependency wired.
			if invitationHandler != nil {
				g.apiKeyRoute(tenantByID, http.MethodGet, "/invitations", apiKeyManageMembers(apiKeyFullAccess()), g.Viewer(), invitationHandler.ListTenantInvitations)
				g.apiKeyRoute(tenantByID, http.MethodPost, "/invitations", apiKeyManageMembers(apiKeyFullAccess()), g.Owner(), invitationHandler.CreateInvitation)
				g.apiKeyRoute(tenantByID, http.MethodDelete, "/invitations/:inv_id", apiKeyManageMembers(apiKeyFullAccess()), g.Owner(), invitationHandler.RevokeInvitation)
				// Share-link create lives under /invite-links so the URL
				// reads as "create a link" rather than another flavour
				// of /invitations; the underlying row still lives in the
				// tenant_invitations table and shows up in the GET above.
				g.apiKeyRoute(tenantByID, http.MethodPost, "/invite-links", apiKeyManageMembers(apiKeyFullAccess()), g.Owner(), invitationHandler.CreateInviteLink)
			}

			// Audit log feed (PR 6 of #1303). Admin+ so denied-action
			// histories don't surface to ordinary members; the
			// PathTenantMatch group already prevents cross-tenant
			// reads. nil-skip mirrors the memberHandler pattern above
			// for environments wired without the audit dependency.
			if auditLogHandler != nil {
				// 审计查看门槛（任务20）：auditor 及以上（viewer/contributor 不可见）。
				tenantByID.GET("/audit-log", g.Auditor(), auditLogHandler.ListTenantAuditLog)
				tenantByID.GET("/audit-log/export", g.Auditor(), middleware.ExportDownloadRateLimit(), auditLogHandler.ExportTenantAuditLog)
				tenantByID.POST("/audit-log/purge", g.Admin(), auditLogHandler.PurgeTenantAuditLog)
			}
		}
	}
}

// RegisterMyInvitationRoutes wires the per-user invitation inbox under
// /me/invitations. The v1 group already applies middleware.Auth so we
// don't need a role gate here — the service enforces "only the invitee
// can accept/decline". The list endpoint mounts under /me to make the
// "show me MY invitations" semantics obvious in URLs and logs (vs the
// tenant-scoped /tenants/:id/invitations which lists ALL invitations
// for the tenant). pending-count is a separate, ultra-light endpoint
// the avatar-row badge polls; splitting it off so polling doesn't
// transfer the full list every cycle.
//
// invitationHandler may be nil in environments built without the
// invitation dependency wired; that's a no-op registration which is
// preferable to a startup crash.
func RegisterMyInvitationRoutes(r *gin.RouterGroup, invitationHandler *handler.TenantInvitationHandler) {
	if invitationHandler == nil {
		return
	}
	me := r.Group("/me")
	{
		me.GET("/invitations", invitationHandler.ListMyInvitations)
		me.GET("/invitations/pending-count", invitationHandler.CountMyPendingInvitations)
		me.POST("/invitations/:inv_id/accept", invitationHandler.AcceptMyInvitation)
		me.POST("/invitations/:inv_id/decline", invitationHandler.DeclineMyInvitation)
		// 已登录用户用共享链接 token 加入空间（对应 register-by-invite，但不建新账号）。
		me.POST("/invitations/accept-by-token", middleware.PublicAuthRateLimit(), invitationHandler.AcceptMyInvitationByToken)
	}
}

// RegisterMyEnvVarRoutes wires the caller's own environment variables under
// /me/env-vars. The v1 group already applies middleware.Auth, and no role gate
// is added on purpose: these are the caller's own values, and the service
// derives whose they are from the context rather than the request.
//
// This deliberately does not reuse /sandbox-configs/:id/skills*, which is
// Admin+ even for reads (see routes_infra.go): an upload there drives a root
// shell whose output is baked into the image, and the listing names what that
// image carries. This endpoint returns declarations and set/unset status only.
//
// h may be nil in environments built without the dependency wired; a no-op
// registration is preferable to a startup crash, as with the invitation inbox.
func RegisterMyEnvVarRoutes(r *gin.RouterGroup, h *handler.MeEnvVarHandler) {
	if h == nil {
		return
	}
	me := r.Group("/me/env-vars")
	{
		me.GET("", h.List)
		me.PUT("/skill", h.SetSkill)
		me.DELETE("/skill", h.DeleteSkill)
		me.PUT("/sandbox", h.SetSandbox)
		me.DELETE("/sandbox", h.DeleteSandbox)
	}
}

// RegisterMyCredentialVaultRoutes wires the caller's saved logins under
// /me/credential-vault. Like /me/env-vars it has no role gate: the values are
// the caller's own, and the service derives the owner from the context.
// No endpoint returns a password. Undeclared for API keys (default-deny).
func RegisterMyCredentialVaultRoutes(r *gin.RouterGroup, h *handler.CredentialVaultHandler) {
	if h == nil {
		return
	}
	me := r.Group("/me/credential-vault")
	{
		me.GET("", h.List)
		me.POST("", h.Create)
		me.PATCH("/:id", h.Update)
		me.DELETE("/:id", h.Delete)
	}
}

// RegisterAuthRoutes registers authentication routes
// RegisterDingTalkSSORoutes 钉钉扫码登录（M1 任务10 / A6）。
//
// 独立注册函数而不是塞进 RegisterAuthRoutes：后者的签名被多处调用，
// 加参数会波及既有测试；这里只需要一个可选依赖。
// handler 为 nil（未配 DINGTALK_APP_KEY/SECRET）时仍注册 config：
// 登录页需要它能回答"有没有开扫码登录"，404 会让前端无法区分
// "未启用"与"路由不存在"。授权与回调只在启用时注册。
func RegisterDingTalkSSORoutes(r *gin.RouterGroup, h *handler.DingTalkSSOHandler) {
	// nil 指针的方法调用是安全的（Config 内部判 enabled），这里显式兜底。
	var cfgHandler *handler.DingTalkSSOHandler
	if h != nil {
		cfgHandler = h
	}
	r.GET("/auth/dingtalk/config", func(c *gin.Context) {
		if cfgHandler == nil {
			c.JSON(http.StatusOK, gin.H{"success": true, "enabled": false})
			return
		}
		cfgHandler.Config(c)
	})
	if h == nil || !h.Enabled() {
		return
	}
	// 授权与回调是未认证入口，按 IP 限流（与 share-link 同源）。
	rl := middleware.PublicAuthRateLimit()
	r.GET("/auth/dingtalk/url", rl, h.AuthorizeURL)
	r.POST("/auth/dingtalk/callback", rl, h.Callback)
	// 已登录用户扫码绑定：挂载在全局 Auth 中间件之后，校验当前登录态后执行 1 对 1 绑定。
	r.POST("/auth/dingtalk/bind", h.BindCallback)
}

// RegisterIMSSORoutes 飞书 / 企业微信扫码登录（任务188/A99）。
//
// 与钉钉的注册策略一致：**config 恒注册**（登录页要能问"这个渠道开没开"，
// 404 会让前端无法区分"未启用"与"路由不存在"），授权/回调/绑定只在启用时注册。
// 三个渠道的端点形状完全相同（`/auth/{provider}/{config,url,callback,bind}`），
// 因此这里用同一段逻辑遍历注册，避免三份注册代码各自漂移。
func RegisterIMSSORoutes(r *gin.RouterGroup, handlers ...*handler.IMSSOHandler) {
	for _, h := range handlers {
		// 渠道名必须能从 handler 上取到；nil handler 的 Provider() 返回空串，
		// 此时跳过——没有渠道名就无法确定路由前缀。
		provider := ""
		if h != nil {
			provider = h.Provider()
		}
		if provider == "" {
			continue
		}
		prefix := "/auth/" + provider
		if h == nil || !h.Enabled() {
			r.GET(prefix+"/config", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true, "enabled": false, "provider": provider,
				})
			})
			continue
		}
		r.GET(prefix+"/config", h.Config)
		// 授权与回调是未认证入口，按 IP 限流（与钉钉/分享链接同源）。
		rl := middleware.PublicAuthRateLimit()
		r.GET(prefix+"/url", rl, h.AuthorizeURL)
		r.POST(prefix+"/callback", rl, h.Callback)
		// 已登录用户扫码绑定：挂在全局 Auth 中间件之后，校验登录态后 1 对 1 绑定。
		r.POST(prefix+"/bind", h.BindCallback)
	}
}

// RegisterMyExternalIdentityRoutes 注册当前登录用户的外部账号绑定自管理路由（任务132）。
func RegisterMyExternalIdentityRoutes(r *gin.RouterGroup, h *handler.ExternalIdentityHandler) {
	if h == nil {
		return
	}
	r.GET("/auth/external-identities/mine", h.ListMine)
	r.DELETE("/auth/external-identities/mine/:source", h.UnbindMine)
}

func RegisterAuthRoutes(r *gin.RouterGroup, handler *handler.AuthHandler, g *rbacGuards) {
	publicAuthRL := middleware.PublicAuthRateLimit()
	r.POST("/auth/register", publicAuthRL, handler.Register)
	// Share-link surfaces are unauthenticated and accept a plaintext
	// token from the caller; rate-limit by IP to bound brute-force /
	// enumeration / abuse traffic. Limiter is shared across both
	// endpoints (see middleware/auth_public_ratelimit.go) so total
	// budget per IP is intuitive.
	r.POST("/auth/register-by-invite", publicAuthRL, handler.RegisterByInvite)
	r.POST("/auth/invitations/lookup", publicAuthRL, handler.LookupInvitationByToken)
	// 账号系统 P0：login 加来源 IP 限流（此前完全没有 limiter）。
	// 定向爆破由 service.LoginGuard 的账号级锁定负责；这里只压单 IP 洪水。
	r.POST("/auth/login", middleware.LoginRateLimit(), handler.Login)
	r.POST("/auth/auto-setup", handler.AutoSetup)
	r.GET("/auth/config", handler.GetAuthConfig)
	r.POST("/auth/switch-tenant", handler.SwitchTenant)
	r.GET("/auth/oidc/config", handler.GetOIDCConfig)
	r.GET("/auth/oidc/url", handler.GetOIDCAuthorizationURL)
	r.GET("/auth/oidc/callback", handler.OIDCRedirectCallback)
	// /auth/oidc/start：直连 302 跳转到 OIDC 提供方，供前端无法走 JS 拉取 URL 的场景直接发起登录
	r.GET("/auth/oidc/start", handler.OIDCStart)
	r.POST("/auth/refresh", handler.RefreshToken)
	r.GET("/auth/validate", handler.ValidateToken)
	r.POST("/auth/logout", handler.Logout)
	// auth/me returns only the caller's own identity/profile, so it is safe
	// for any valid API key. Chat clients / MCP call it to discover "who am I";
	// leaving it default-deny was why scoped keys got a 403 here.
	g.apiKeyRoute(r, http.MethodGet, "/auth/me", apiKeyAny(), handler.GetCurrentUser)
	r.PUT("/auth/me/preferences", handler.UpdateMyPreferences)
	r.POST("/auth/change-password", middleware.ChangePasswordRateLimit(), handler.ChangePassword)
}

// RegisterSystemRoutes registers system information routes
//
// Reads (GetSystemInfo / ListParserEngines / GetStorageEngineStatus)
// are gated to Viewer+ — any tenant member can see "is the parser
// reachable". The /*-check / /reconnect endpoints actively probe
// remote services with tenant credentials and could trigger network
// fanout, so they're Admin+.
func RegisterSystemRoutes(
	r *gin.RouterGroup,
	handler *handler.SystemHandler,
	g *rbacGuards,
) {
	// JWT-only: this pops a native dialog on the Lite machine. API keys must
	// not trigger it. Undeclared for the API-key gate, so keys are denied.
	r.POST("/system/host-project-dir", g.Viewer(), handler.PickHostProjectDir)

	systemRoutes := g.apiKeyGroup(r.Group("/system"), apiKeyManageVectorStores(apiKeyFullAccess()))
	{
		systemRoutes.With(apiKeyAny()).GET("/capabilities", g.Viewer(), handler.GetDeploymentCapabilities)
		systemRoutes.GET("/info", g.Viewer(), handler.GetSystemInfo)
		systemRoutes.GET("/parser-engines", g.Viewer(), handler.ListParserEngines)
		systemRoutes.POST("/parser-engines/check", g.Admin(), handler.CheckParserEngines)
		systemRoutes.POST("/docreader/reconnect", g.Admin(), handler.ReconnectDocReader)
		systemRoutes.GET("/storage-engine-status", g.Viewer(), handler.GetStorageEngineStatus)
		systemRoutes.POST("/storage-engine-check", g.Admin(), handler.CheckStorageEngine)
		systemRoutes.POST("/sandbox-check", g.Admin(), handler.CheckSandboxConfig)
	}
}

// RegisterSystemAdminRoutes registers system administration routes.
//
// All endpoints under this group are gated to SystemAdmin users (i.e.
// User.IsSystemAdmin == true). These are platform-wide operations
// independent of per-tenant Owner/Admin/Contributor/Viewer roles —
// they let org-level superusers grant/revoke system-admin status and,
// in later milestones, will host global settings, built-in models, and
// cross-tenant observability.
//
// Mounted under /api/v1/system/admin/* so the URL scheme stays aligned
// with the existing /api/v1/system/info family. Front-end clients live
// in frontend/src/api/system/index.ts.
//
// auditLogHandler may be nil in environments wired without the audit
// dependency; the /audit-log subroute is then omitted. This mirrors
// the optional wiring in RegisterTenantRoutes.
func RegisterSystemAdminRoutes(
	r *gin.RouterGroup,
	handler *handler.SystemHandler,
	auditLogHandler *handler.AuditLogHandler,
	g *rbacGuards,
) {
	// Apply SystemAdmin() at the group level — every route below inherits
	// the guard, so adding new endpoints can't accidentally drop the gate.
	adminRoutes := r.Group("/system/admin", g.SystemAdmin())
	{
		// Catalog mutation is reserved to authenticated system-admin users.
		// API keys remain default-denied by the API-key gate.
		adminRoutes.GET("/model-catalog", handler.GetModelCatalog)
		adminRoutes.POST("/model-catalog/preview", handler.PreviewModelCatalog)
		adminRoutes.PUT("/model-catalog", handler.PublishModelCatalog)

		// P0: SystemAdmin role management
		adminRoutes.POST("/promote", handler.PromoteUserToSystemAdmin)
		adminRoutes.POST("/revoke", handler.RevokeSystemAdmin)
		adminRoutes.GET("/list", handler.ListSystemAdmins)
		adminRoutes.GET("/users", handler.ListUsers)
		adminRoutes.POST("/users/status", handler.SetUserStatus)
		adminRoutes.POST("/users/reset-password", handler.ResetUserPassword)
		adminRoutes.POST("/users/create", handler.CreateSystemUser)
		// A36③：个人存储额度按人查询/调控（降额不删内容，调整留审计）。
		adminRoutes.GET("/users/:user_id/storage-quota", handler.GetUserStorageQuota)
		adminRoutes.PUT("/users/:user_id/storage-quota", handler.SetUserStorageQuota)
		adminRoutes.GET("/api-keys", handler.ListPlatformAPIKeys)
		adminRoutes.POST("/api-keys", handler.CreatePlatformAPIKey)
		adminRoutes.DELETE("/api-keys/:key_id", handler.DeletePlatformAPIKey)

		adminRoutes.GET("/settings-summary", handler.ListSystemSettingSummaries)

		// P1: platform-wide system settings (DB-backed runtime tunables).
		// Reads return raw model rows / arrays (no `gin.H{"data":...}`
		// wrapping), matching the project's axios interceptor convention
		// — see frontend/src/utils/request.ts:97.
		g.apiKeyRoute(adminRoutes, http.MethodGet, "/settings",
			apiKeyPlatform(types.APIKeyCapabilitySystemSettingsRead, types.APIKeyCapabilitySystemSettingsManage),
			handler.ListSystemSettings)
		g.apiKeyRoute(adminRoutes, http.MethodGet, "/settings/:key",
			apiKeyPlatform(types.APIKeyCapabilitySystemSettingsRead, types.APIKeyCapabilitySystemSettingsManage),
			handler.GetSystemSetting)
		g.apiKeyRoute(adminRoutes, http.MethodPut, "/settings/:key",
			apiKeyPlatform(types.APIKeyCapabilitySystemSettingsManage), handler.UpdateSystemSetting)
		g.apiKeyRoute(adminRoutes, http.MethodDelete, "/settings/:key",
			apiKeyPlatform(types.APIKeyCapabilitySystemSettingsManage), handler.ResetSystemSetting)

		// Runtime operations: live asynq queue depths, safe task projections,
		// and state-checked task actions for the SystemAdmin dashboard. Lite
		// mode returns available=false.
		g.apiKeyRoute(adminRoutes, http.MethodGet, "/runtime/queues",
			apiKeyPlatform(types.APIKeyCapabilitySystemRuntimeRead, types.APIKeyCapabilitySystemRuntimeManage),
			handler.GetRuntimeQueues)
		g.apiKeyRoute(adminRoutes, http.MethodGet, "/runtime/documents",
			apiKeyPlatform(types.APIKeyCapabilitySystemRuntimeRead, types.APIKeyCapabilitySystemRuntimeManage),
			handler.ListDocumentProgress)
		g.apiKeyRoute(adminRoutes, http.MethodGet, "/runtime/documents/:knowledge_id",
			apiKeyPlatform(types.APIKeyCapabilitySystemRuntimeRead, types.APIKeyCapabilitySystemRuntimeManage),
			handler.GetDocumentProgress)
		g.apiKeyRoute(adminRoutes, http.MethodPost, "/runtime/documents/wiki-start",
			apiKeyPlatform(types.APIKeyCapabilitySystemRuntimeManage), handler.StartDocumentWiki)
		g.apiKeyRoute(adminRoutes, http.MethodGet, "/runtime/queues/:queue/tasks",
			apiKeyPlatform(types.APIKeyCapabilitySystemRuntimeRead, types.APIKeyCapabilitySystemRuntimeManage),
			handler.ListRuntimeTasks)
		g.apiKeyRoute(adminRoutes, http.MethodPost, "/runtime/queues/:queue/tasks/:task_id/actions/:action",
			apiKeyPlatform(types.APIKeyCapabilitySystemRuntimeManage), handler.MutateRuntimeTask)
		g.apiKeyRoute(adminRoutes, http.MethodDelete, "/runtime/queues/:queue/archived",
			apiKeyPlatform(types.APIKeyCapabilitySystemRuntimeManage), handler.PurgeArchivedRuntimeTasks)

		// Bulk action — write the current default-quota setting onto
		// every existing tenant. Lives under /tenants instead of
		// /settings because it changes tenants, not the setting row.
		g.apiKeyRoute(adminRoutes, http.MethodPost, "/tenants/apply-default-storage-quota",
			apiKeyPlatform(types.APIKeyCapabilitySystemTenantsManage),
			handler.ApplyDefaultStorageQuotaToAllTenants)

		// Platform-wide audit feed (tenant_id=0 rows). Covers
		// system.setting_changed / system.admin_promoted /
		// system.admin_revoked etc. — events written by the routes
		// above. Without this endpoint those audit rows would have
		// no UI surface (per-tenant ListTenantAuditLog filters them
		// out by tenant_id). Optional: skip when audit deps are
		// absent, matching RegisterTenantRoutes' /audit-log handling.
		if auditLogHandler != nil {
			g.apiKeyRoute(adminRoutes, http.MethodGet, "/audit-log",
				apiKeyPlatform(types.APIKeyCapabilitySystemAuditRead), auditLogHandler.ListSystemAuditLog)
			g.apiKeyRoute(adminRoutes, http.MethodGet, "/audit-log/export",
				apiKeyPlatform(types.APIKeyCapabilitySystemAuditRead),
				middleware.ExportDownloadRateLimit(), auditLogHandler.ExportSystemAuditLog)
			adminRoutes.POST("/audit-log/purge", auditLogHandler.PurgeSystemAuditLog)
		}
	}
}
