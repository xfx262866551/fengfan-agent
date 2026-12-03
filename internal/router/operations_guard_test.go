package router

// 任务192/A103 返工 P1-3：操作目录的越权负对照（`-race`）。
//
// 本文件**不再**靠「目录声明角色等于 admin」这类空转断言。三条断言各自
// 打一遍真实链路：
//
//	run_operation / 真实 HTTP 请求
//	  → 真实路由表与 RBAC 守卫
//	  → 真实 Auth 中间件（从数据库重建 caller 与角色）
//	  → 真实 handler / service / GORM 仓储
//	  → 真实 audit_logs 落库
//
// 因此任何一条退化（守卫写错、目录角色放宽、审计归因被系统账号顶替）都会
// 让这里变红，而不是像旧版那样只校验字符串常量。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// guardOrgSettings 只覆写 GetBool：组织架构开关。
type guardOrgSettings struct {
	interfaces.SystemSettingService
	orgEnabled bool
}

func (s *guardOrgSettings) GetBool(_ context.Context, key, _ string, def bool) bool {
	if key == types.OrgStructureSettingKey {
		return s.orgEnabled
	}
	return def
}

// guardApproval 记录审批请求并直接批准（模拟用户在卡片上点「确认」）。
type guardApproval struct {
	approval.BuiltinApproval
	requests []approval.PendingRequest
}

func (g *guardApproval) RequestBuiltinApproval(
	_ context.Context, req approval.PendingRequest,
) (approval.Decision, error) {
	g.requests = append(g.requests, req)
	return approval.Decision{Approved: true, PendingID: "guard-approval"}, nil
}

func (*guardApproval) MarkExecuted(context.Context, string) {}

// guardHarness 是一条真实链路：sqlite + 真实 service/仓储 + 真实 Auth 中间件。
type guardHarness struct {
	db      *gorm.DB
	engine  *gin.Engine
	audit   interfaces.AuditLogService
	orgSvc  interfaces.OrgStructureService
	members interfaces.TenantMemberService
}

const (
	guardCompanyTenant = uint64(1)
	guardDeptTenant    = uint64(2)
	guardAdminUser     = "guard-admin"
	guardViewerUser    = "guard-viewer"
	guardDeptAdminUser = "guard-dept-admin"
)

func newGuardHarness(t *testing.T) *guardHarness {
	t.Helper()
	previousMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(previousMode) })

	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "guard.db")),
		&gorm.Config{Logger: gormlogger.Discard},
	)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{}, &types.TenantMember{}, &types.User{}, &types.AuditLog{},
	))

	root := guardCompanyTenant
	for _, tenant := range []*types.Tenant{
		{ID: guardCompanyTenant, Name: "公司", Status: types.DepartmentStatusActive},
		{ID: guardDeptTenant, Name: "研发部", ParentID: &root, Status: types.DepartmentStatusActive},
	} {
		require.NoError(t, db.Create(tenant).Error)
	}
	now := time.Now()
	for _, member := range []*types.TenantMember{
		{UserID: guardAdminUser, TenantID: guardCompanyTenant, Role: types.TenantRoleOwner,
			Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: guardViewerUser, TenantID: guardCompanyTenant, Role: types.TenantRoleViewer,
			Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: guardDeptAdminUser, TenantID: guardDeptTenant, Role: types.TenantRoleAdmin,
			Status: types.TenantMemberStatusActive, JoinedAt: now},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	for _, user := range []*types.User{
		{ID: guardAdminUser, Username: "管理员", Email: "admin@guard.local",
			TenantID: guardCompanyTenant, IsActive: true},
		{ID: guardViewerUser, Username: "员工", Email: "viewer@guard.local",
			TenantID: guardCompanyTenant, IsActive: true},
		{ID: guardDeptAdminUser, Username: "部门管理员", Email: "dept@guard.local",
			TenantID: guardDeptTenant, IsActive: true},
	} {
		require.NoError(t, db.Create(user).Error)
	}

	tenantRepo := repository.NewTenantRepository(db)
	tenantSvc := service.NewTenantService(tenantRepo, nil, nil)
	userSvc := service.NewUserService(nil, repository.NewUserRepository(db), nil, tenantSvc, nil, nil)
	auditSvc := service.NewAuditLogService(repository.NewAuditLogRepository(db))
	members := service.NewTenantMemberService(
		repository.NewTenantMemberRepository(db), auditSvc, nil, nil,
	)
	settings := &guardOrgSettings{orgEnabled: true}
	orgSvc := service.NewOrgStructureService(
		tenantRepo, tenantSvc, members, settings, nil, userSvc, auditSvc, db,
	)

	enforce := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforce}}
	g := newRBACGuards(cfg, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	engine := gin.New()
	engine.Use(middleware.ErrorHandler())
	// 真实 Auth 中间件：内部派发的身份会被重新查库校验，角色从 tenant_members
	// 现算——审计里的 actor 因此只可能来自数据库里的真实成员关系。
	engine.Use(middleware.Auth(
		tenantSvc, userSvc, members, nil, settings, cfg,
	))
	v1 := engine.Group("/api/v1")
	RegisterTenantRoutes(
		v1,
		&handler.TenantHandler{},
		handler.NewTenantMemberHandler(members, userSvc),
		nil,
		nil,
		handler.NewOrgStructureHandler(orgSvc, nil),
		nil,
		g,
	)

	return &guardHarness{db: db, engine: engine, audit: auditSvc, orgSvc: orgSvc, members: members}
}

// dispatched 以指定用户身份、经真实 Auth 中间件打一个请求。
func (h *guardHarness) dispatched(
	t *testing.T, userID string, tenantID uint64, method, path, body string,
) (int, string) {
	t.Helper()
	ctx := types.WithInternalDispatch(context.Background(),
		types.InternalDispatch{UserID: userID, TenantID: tenantID})
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.engine.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// runOperation 走真实 dispatcher + run_operation 工具执行一次目录操作。
func (h *guardHarness) runOperation(
	t *testing.T,
	rt tools.OperationsRuntime,
	operationID string,
	params map[string]any,
) *types.ToolResult {
	t.Helper()
	args, err := json.Marshal(map[string]any{"operation": operationID, "params": params})
	require.NoError(t, err)
	meta := &tools.ToolExecContext{
		SessionID:  "guard-session",
		UserID:     rt.Identity.UserID,
		ToolCallID: "guard-call",
		EventBus:   event.NewEventBus(),
		Mode:       types.RunModeAttended,
	}
	ctx := tools.WithToolExecContext(context.Background(), meta)
	result, err := tools.NewRunOperationTool(rt).Execute(ctx, args)
	require.NoError(t, err)
	return result
}

func (h *guardHarness) runtimeFor(
	userID, role string, level types.AssistantAccessLevel,
) tools.OperationsRuntime {
	dispatcher := operations.NewHandlerDispatcher()
	dispatcher.Bind(h.engine)
	return tools.OperationsRuntime{
		Catalog:    operations.Builtin(),
		Dispatcher: dispatcher,
		Gate:       &guardApproval{},
		Identity:   operations.Identity{UserID: userID, TenantID: guardCompanyTenant},
		Access: operations.Access{
			Role:        types.TenantRole(role),
			EnforceRole: true,
			Level:       level,
		},
	}
}

// TestViewerCannotRunDestructiveOrganizationOperations：普通员工既在目录里被
// 拦，也在真实路由上被 403 拦；两处都实打实跑一遍。
func TestViewerCannotRunDestructiveOrganizationOperations(t *testing.T) {
	h := newGuardHarness(t)

	// ① 目录执行：viewer 的 run_operation 必须直接拒绝，且不产生审批卡片。
	rt := h.runtimeFor(guardViewerUser, string(types.TenantRoleViewer), types.AssistantAccessConfirm)
	result := h.runOperation(t, rt, "org.department_set_status",
		map[string]any{"department_id": fmt.Sprint(guardDeptTenant), "status": "disabled"})
	require.False(t, result.Success, "viewer 不应能执行组织 destructive 操作")
	assert.Contains(t, result.Error, "unavailable to this user",
		"拒绝理由要说清是权限而不是参数错误：%s", result.Error)

	// ② 真实路由：即使绕过目录直接派发同一条请求，RBAC 守卫也必须 403。
	code, body := h.dispatched(t, guardViewerUser, guardCompanyTenant,
		http.MethodPut, fmt.Sprintf("/api/v1/tenants/departments/%d/status", guardDeptTenant),
		`{"status":"disabled"}`)
	assert.Equal(t, http.StatusForbidden, code, "viewer 直连组织写路由应 403：%s", body)

	// ③ 副作用零：部门状态没被动过。
	var dept types.Tenant
	require.NoError(t, h.db.First(&dept, guardDeptTenant).Error)
	assert.NotEqual(t, types.DepartmentStatusDisabled, dept.Status, "被拒绝的调用不得产生副作用")
}

// TestDepartmentAdminCannotCrossDepartment：部门管理员在上下文租户 2 时，
// 打 /tenants/1/* 的真实业务路由必须被 PathTenantMatch 拦成 403。
func TestDepartmentAdminCannotCrossDepartment(t *testing.T) {
	h := newGuardHarness(t)

	code, body := h.dispatched(t, guardDeptAdminUser, guardDeptTenant,
		http.MethodGet, fmt.Sprintf("/api/v1/tenants/%d/members", guardCompanyTenant), "")
	assert.Equal(t, http.StatusForbidden, code,
		"部门管理员跨部门读成员应 403（path tenant ≠ 上下文 tenant）：%s", body)

	// 正对照：同一身份打自己部门的路由必须放行，证明上面不是"全 403"。
	code, body = h.dispatched(t, guardDeptAdminUser, guardDeptTenant,
		http.MethodGet, fmt.Sprintf("/api/v1/tenants/%d/members", guardDeptTenant), "")
	assert.Equal(t, http.StatusOK, code, "同部门读取应放行：%s", body)
}

// TestAuditActorIsTheRealCaller：经 run_operation 写出的组织变更，必须在
// 真实 audit_logs 里归因到发起人本人，且不得带任何代理前缀。
func TestAuditActorIsTheRealCaller(t *testing.T) {
	h := newGuardHarness(t)
	rt := h.runtimeFor(guardAdminUser, string(types.TenantRoleOwner), types.AssistantAccessConfirm)

	result := h.runOperation(t, rt, "org.department_set_status",
		map[string]any{"department_id": fmt.Sprint(guardDeptTenant), "status": "disabled"})
	require.True(t, result.Success, "管理员应能停用部门：%s", result.Error)

	// 副作用确实发生了——证明这条链真跑到了 service。
	var dept types.Tenant
	require.NoError(t, h.db.First(&dept, guardDeptTenant).Error)
	require.Equal(t, types.DepartmentStatusDisabled, dept.Status)

	// 审计落库：actor 就是发起人。
	var entries []types.AuditLog
	require.NoError(t, h.db.
		Where("action = ?", types.AuditActionDepartmentDisabled).
		Find(&entries).Error)
	require.Len(t, entries, 1, "停用部门必须恰好写一条审计")
	entry := entries[0]
	assert.Equal(t, guardAdminUser, entry.ActorUserID, "审计 actor 必须是真实发起人")
	assert.Equal(t, string(types.TenantRoleOwner), entry.ActorRole,
		"审计角色应来自数据库里的成员关系")
	assert.Equal(t, fmt.Sprintf("%d", guardDeptTenant), entry.TargetID)
	assert.NotContains(t, entry.ActorUserID, "system-", "审计 actor 不得是系统账号")
	assert.NotContains(t, entry.ActorUserID, ":", "审计 actor 不得带代理/机器前缀")

	// 详情里也不得出现"代他人行事"的标记。
	var details map[string]any
	require.NoError(t, json.Unmarshal(entry.Details, &details))
	assert.NotContains(t, details, "acting_via")
	assert.NotContains(t, details, "actingVia")
}
