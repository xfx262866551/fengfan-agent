package router

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/session"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// registerOperationAreas registers the real route tables the catalog points
// into.
func registerOperationAreas(v1 *gin.RouterGroup, g *rbacGuards) {
	// 任务192/A103：过期策略与只读门户是知识库组的可选面板，目录里有它们
	// 的操作，因此测试要挂完整版本（含 expiry / portal handler）。
	RegisterKnowledgeBaseRoutesFull(v1, &handler.KnowledgeBaseHandler{},
		&handler.ExpiryPolicyHandler{}, &handler.WikiPortalHandler{}, g)
	RegisterKnowledgeBaseActivityRoutes(v1, &handler.AuditLogHandler{}, g)
	RegisterKnowledgeRoutes(v1, &handler.KnowledgeHandler{}, g)
	RegisterWikiPageRoutes(v1, &handler.WikiPageHandler{}, g)
	RegisterChunkRoutes(v1, &handler.ChunkHandler{}, g)
	RegisterKnowledgeTagRoutes(v1, &handler.TagHandler{}, g)
	RegisterOrganizationRoutes(v1, &handler.OrganizationHandler{}, g)
	RegisterFAQRoutes(v1, &handler.FAQHandler{}, g)
	RegisterCustomAgentRoutes(v1, &handler.CustomAgentHandler{}, g)
	RegisterSkillRoutes(v1, &handler.SkillHandler{}, g)
	RegisterModelRoutes(v1, &handler.ModelHandler{}, &handler.ModelCredentialsHandler{}, g)
	RegisterMCPServiceRoutes(v1, &handler.MCPServiceHandler{}, &handler.MCPCredentialsHandler{},
		&handler.MCPOAuthHandler{}, g)
	RegisterSandboxConfigRoutes(v1, &handler.SandboxConfigHandler{}, &handler.SandboxSkillHandler{}, g)
	RegisterSessionRoutes(v1, &session.Handler{}, nil, g)
	RegisterMessageRoutes(v1, &handler.MessageHandler{}, g)
	RegisterSystemRoutes(v1, &handler.SystemHandler{}, g)
	RegisterSystemAdminRoutes(v1, &handler.SystemHandler{}, nil, g)
	// 任务192/A103：组织/成员/邀请/借调路由要用真实的 handler 指针注册，
	// 否则组织相关的目录操作在「路由存在性」与「角色比对」里全是 missing。
	RegisterTenantRoutes(v1, &handler.TenantHandler{}, &handler.TenantMemberHandler{},
		&handler.TenantInvitationHandler{}, &handler.AuditLogHandler{},
		&handler.OrgStructureHandler{}, &handler.OrgBorrowHandler{}, g)
	RegisterWebSearchProviderRoutes(
		v1,
		&handler.WebSearchProviderHandler{},
		&handler.WebSearchProviderCredentialsHandler{},
		g,
	)
	RegisterDataSourceRoutes(v1, &handler.DataSourceHandler{}, &handler.DataSourceCredentialsHandler{}, g)
	RegisterAutomationRoutes(v1, &handler.AutomationHandler{}, g)
	// 任务192/A103：企业平台 11 组业务路由。目录里新增的 office/directives/
	// document-workflows/operations/analytics/feedback/memories/budget-quotas/
	// external-data-sources/external-identities/im-sync/prompt-templates 等都
	// 挂在这里；不注册它们，MissingRoutes 与角色比对都无从校验。
	registerEnterpriseOperationAreas(v1, g)
}

// TestBuiltinOperationsMatchRegisteredRoutes requires every operation to
// resolve, so a renamed or removed route fails here rather than at startup.
func TestBuiltinOperationsMatchRegisteredRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	g := newRBACGuards(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	registerOperationAreas(engine.Group("/api/v1"), g)

	if missing := missingOperationRoutes(engine, operations.Builtin()); len(missing) > 0 {
		t.Fatalf("operations without a route: %v", missing)
	}
}

// TestBuiltinOperationRolesMatchRouteGuards calls every operation's route
// with RBAC enforced, as each workspace role, and requires the lowest role
// the guards let through to be the operation's declared Role. The caller
// created every resource, so ownership guards decide by role the way they do
// on the caller's own knowledge base, including a creator since demoted to
// viewer. Anything after the guards (KB access, the handler itself) may
// fail, which still counts as passing the role.
func TestBuiltinOperationRolesMatchRouteGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enforce := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforce}}
	const userID = "probe-user"
	owner := func(*gin.Context) (string, error) { return userID, nil }
	g := &rbacGuards{
		cfg:                    cfg,
		kbCreator:              owner,
		agentCreator:           owner,
		kbCreatorFromKbIDParam: owner,
		knowledgeKBCreator:     owner,
		chunkKBCreator:         owner,
		chunkKBCreatorFromID:   owner,
		wikiKBCreator:          owner,
	}

	var role types.TenantRole
	var systemAdmin bool
	engine := gin.New()
	engine.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) {
		c.AbortWithStatus(http.StatusInternalServerError)
	}))
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 1, UserID: userID, Role: role})
		// 任务192/A103：生产环境的 auth 中间件同时写 TenantIDContextKey 与
		// Caller；RequirePathTenantMatch 读的是前者。只设 Caller 会让所有
		// /tenants/:id/* 路由在守卫里 fail-closed 成 401 后被 handler 兜底
		// 成 200，角色比对因此失真（实测 ops.* 被判成「viewer 也放行」）。
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(1))
		ctx = context.WithValue(ctx, types.SystemAdminContextKey, systemAdmin)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	registerOperationAreas(engine.Group("/api/v1"), g)

	ladder := []types.TenantRole{
		types.TenantRoleViewer, types.TenantRoleContributor, types.TenantRoleAdmin, types.TenantRoleOwner,
	}
	for _, op := range operations.Builtin().All() {
		if op.SystemAdmin {
			for _, enforce = range []bool{true, false} {
				for _, role = range ladder {
					systemAdmin = false
					if !deniedByRole(engine, op) {
						t.Errorf("%s lets non-system-admin %s through (RBAC=%v)", op.ID, role, enforce)
					}
					systemAdmin = true
					if deniedByRole(engine, op) {
						t.Errorf("%s denies system admin %s", op.ID, role)
					}
				}
			}
			enforce, systemAdmin = true, false
			continue
		}
		var lowest types.TenantRole
		for _, role = range ladder {
			if !deniedByRole(engine, op) {
				lowest = role
				break
			}
		}
		if lowest != op.Role {
			t.Errorf("%s (%s %s): guards let %q through first, catalog declares %q; "+
				`set "role" in its x-agent annotation`, op.ID, op.Method, op.Route, lowest, op.Role)
		}
	}
}

// deniedByRole reports whether the route guards turn the caller away.
// probeTenantID is the workspace id the probe request uses. It matches the
// tenant the test context carries, so path-tenant guards pass and the role
// guard is what decides — which is the whole point of this comparison.
const probeTenantID = "1"

func deniedByRole(engine *gin.Engine, op operations.Operation) bool {
	segments := strings.Split(op.Route, "/")
	for i, seg := range segments {
		if strings.HasPrefix(seg, ":") || strings.HasPrefix(seg, "*") {
			// 租户路径参数必须是合法数字：RequirePathTenantMatch 对非数字
			// 直接 400，探针会被算成「守卫没拒」而与角色无关。其它参数用
			// 可辨识的占位值即可。
			if seg == ":id" {
				segments[i] = probeTenantID
				continue
			}
			segments[i] = "probe-" + seg[1:]
		}
	}
	var body io.Reader
	if op.Method != http.MethodGet {
		body = strings.NewReader("{}")
	}
	req := httptest.NewRequest(op.Method, strings.Join(segments, "/"), body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		return false
	}
	text := rec.Body.String()
	return strings.Contains(
		text,
		"insufficient workspace role",
	) || strings.Contains(
		text,
		"must own the resource",
	) || strings.Contains(
		text,
		"system administrator required",
	)
}

func TestAssertOperationRoutesExistPanicsOnDrift(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/api/v1/knowledge/:id", func(*gin.Context) {})

	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic for operations whose routes are not registered")
		}
	}()
	assertOperationRoutesExist(engine, operations.Builtin())
}
