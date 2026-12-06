package router

// 任务192/A103：企业平台业务路由在「操作目录」测试里的注册入口。
//
// 为什么要单独一个函数：operations_test.go 只注册「目录会指向」的路由面。
// 阶段 8b 把 office / directives / document-workflows / operations /
// analytics / feedback / memories / budget-quotas / external-data-sources /
// external-identities / im-sync / prompt-templates / scenario-cards 等 11 组
// 业务也纳入目录，这里就要把同一批路由按**生产同样的守卫**挂上，才能让
//
//   - TestBuiltinOperationsMatchRegisteredRoutes 发现拼错/被删的路由；
//   - TestBuiltinOperationRolesMatchRouteGuards 逐条比对「守卫实际放行的
//     最低角色」与「目录声明的角色」，防止把 admin-only 端点错标成 viewer。
//
// 只注册 handler 指针非 nil 的组：测试里构造零值 handler 只为取路由表，
// 真实依赖在 handler 方法内部才被解引用。守卫参数与生产注册保持一致
// （见 routes_enterprise.go），否则角色比对会失真。

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

func registerEnterpriseOperationAreas(v1 *gin.RouterGroup, g *rbacGuards) {
	RegisterEnterpriseRoutes(v1, EnterpriseHandlers{
		Stats:                &handler.OperationsStatsHandler{},
		Ops:                  &handler.OpsHandler{},
		Memory:               &handler.MemoryArbitrationHandler{},
		Feedback:             &handler.FeedbackHandler{},
		Identities:           &handler.ExternalIdentityHandler{},
		ExternalDB:           &handler.ExternalDataSourceHandler{},
		DocWorkflows:         &handler.DocumentWorkflowHandler{},
		PromptTemplates:      &handler.PromptTemplateHandler{},
		BudgetQuotas:         &handler.BudgetQuotaHandler{},
		KnowledgeQuality:     &handler.KnowledgeQualityHandler{},
		SupervisorDirectives: &handler.SupervisorDirectiveHandler{},
		Office:               &handler.OfficeCollaborationHandler{},
		OfficeConfig:         &handler.OfficeConfigHandler{},
		OrgStructure:         &handler.OrgStructureHandler{},
		IMDirectorySync:      &handler.IMDirectorySyncHandler{},
	}, g)

	// 办公室配置（brand / ai-seats）与实体别名不在 RegisterEnterpriseRoutes
	// 的显式清单里时由各自注册函数挂载；别名归一词表单独一个路由组。
	RegisterEntityAliasRoutes(v1, &handler.EntityAliasHandler{}, g)

	// 任务192/A103 返工：健康概览/探活直接在 v1 上注册（见 router.go），
	// 不在 RegisterEnterpriseRoutes 里，这里补挂以便目录路由存在性校验。
	health := &handler.HealthOverviewHandler{}
	v1.GET("/system/health-overview", g.Viewer(), health.GetHealthOverview)
	v1.POST("/system/health-overview/probe", g.Viewer(), health.ProbeHealthOverview)

	// 任务210/A116：个人控制台统一待办（me.todos）与可视化工作流（workflow.list）路由校验挂载。
	myTodo := &handler.MyTodoHandler{}
	v1.GET("/me/todos", g.Viewer(), myTodo.List)
	RegisterAgentWorkflowRoutes(v1, &handler.AgentWorkflowHandler{}, g)
}
