package service

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务190/A101 复核返工（190-P1）：待办里的「待我审批的公文」必须按
// **真实** DocumentWorkflowService 的审批口径裁剪。
//
// 上一版直接 `ListForScope(tenant, false, limit)` 收工，导致三个错误：
//  1. 普通员工能提交公文但**没有审批权**，"我自己送审的稿"被当成"待我审批"；
//  2. 传 `scopeAll=false` 让总公司管理员看不到下属部门的待审稿；
//  3. 没有过滤 `owner_user_id`，管理员看到自己写的稿（点进去 Review 必 403）。
//
// 本测试走真实 Gin 无关的服务层与真实 GORM 仓储（不是桩），因此能真正
// 验证"角色 → 可见待审稿"的矩阵。

// todoDocTenantStub 只覆写待办聚合用到的两个方法。
//
// 沿用本包既有测试的写法（`companyScopeTenantSvc`）：嵌入
// `interfaces.TenantService` 接口，只实现真正会被调用的方法——未覆写的方法
// 一旦被意外调用会在 interface 的零值上 panic，这是**有意的**：能立刻暴露
// "聚合路径意外依赖了别的租户方法"。
//
// 为什么需要它：`reviewScopes` 通过 `ListTenants` 展开"本公司下属部门"，
// 单租户测试传 nil 拿不到跨部门能力，矩阵里的第三条断言就无从验证。
type todoDocTenantStub struct {
	interfaces.TenantService
	tenants []*types.Tenant
	root    *types.Tenant
}

func (s *todoDocTenantStub) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func (s *todoDocTenantStub) ListTenants(context.Context) ([]*types.Tenant, error) {
	return s.tenants, nil
}

// newTodoDocHarness 建真实仓储 + 真实工作流服务，返回聚合器。
func newTodoDocHarness(t *testing.T, tenants *todoDocTenantStub) (*MyTodoAggregator, DocumentWorkflowService) {
	t.Helper()
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "todo_doc.db")+"?_busy_timeout=5000"),
		&gorm.Config{Logger: gormlogger.Discard},
	)
	require.NoError(t, err)
	raw, _ := db.DB()
	t.Cleanup(func() { _ = raw.Close() })
	require.NoError(t, db.AutoMigrate(&types.DocumentWorkflow{}, &types.DocumentWorkflowVersion{}))

	repo := repository.NewDocumentWorkflowRepository(db)
	var tenantSvc interfaces.TenantService
	if tenants != nil {
		tenantSvc = tenants
	}
	svc := NewDocumentWorkflowService(repo, nil, nil, tenantSvc)
	agg := NewMyTodoAggregator(nil, svc, nil, nil, nil)
	return agg, svc
}

func TestMyTodoDocumentReviewRoleMatrix(t *testing.T) {
	// 单租户（7）场景：验证「员工不出现 / 管理员自审稿不出现」。
	t.Run("员工不产生待审待办且管理员自审稿被过滤", func(t *testing.T) {
		agg, svc := newTodoDocHarness(t, nil)

		authorCtx := func(user string, role types.TenantRole) context.Context {
			ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
			return types.WithCaller(ctx, types.Caller{TenantID: 7, UserID: user, Role: role})
		}

		// 员工（contributor：可起草、无审批权）起草**并提交**一份稿子。
		// 必须真的 Submit 进 in_review——否则这条断言是空转：
		// 草稿本来就不会出现在"待我审批"里，测不出角色门是否生效。
		empDetail, err := svc.Create(authorCtx("emp", types.TenantRoleContributor),
			types.DocumentWorkflowDraftInput{
				Title: "员工周报", DocType: "report", Requirements: "本周工作", Content: "内容",
			})
		require.NoError(t, err)
		_, err = svc.Submit(authorCtx("emp", types.TenantRoleContributor), empDetail.Workflow.ID)
		require.NoError(t, err)
		// 管理员也提交一份（自审稿）：先 Create 再 Submit 走真实状态机。
		mgrDetail, err := svc.Create(authorCtx("manager", types.TenantRoleAdmin),
			types.DocumentWorkflowDraftInput{
				Title: "管理员起草的制度", DocType: "gongwen", Requirements: "制度要求", Content: "制度正文",
			})
		require.NoError(t, err)
		_, err = svc.Submit(authorCtx("manager", types.TenantRoleAdmin), mgrDetail.Workflow.ID)
		require.NoError(t, err)

		// 员工：无审批权 → 待办里一条公文都没有（即便他有送审稿）。
		empList, listErr := agg.List(authorCtx("emp", types.TenantRoleContributor))
		require.NoError(t, listErr)
		for _, item := range empList.Items {
			assert.NotEqual(t, MyTodoKindDocumentReview, item.Kind,
				"普通员工不得把自审稿当成「待我审批」")
			assert.NotEqual(t, empDetail.Workflow.ID, item.ID,
				"员工自己送审的那份稿子尤其不得出现（他根本没有审批权）")
		}

		// **反空转前置校验**：证明这份稿子确实处于 in_review，且服务层对
		// 同租户管理员是可见的——否则上一条断言可能只是因为稿子根本没进待审
		// 状态（例如 Submit 失败），那样"角色门是否生效"就无从判断。
		mgrProbe, probeErr := svc.ListForScope(authorCtx("probe-admin", types.TenantRoleAdmin),
			0, false, 100)
		require.NoError(t, probeErr)
		empDocInReview := false
		for _, row := range mgrProbe {
			if row != nil && row.ID == empDetail.Workflow.ID && row.Status == types.DocWorkflowInReview {
				empDocInReview = true
			}
		}
		assert.True(t, empDocInReview,
			"前提校验：员工那份稿子确实在 in_review，因此「员工看不到」只能由角色门解释")

		// 管理员：自己的稿子在待审，但必须被过滤掉。
		mgrList, listErr := agg.List(authorCtx("manager", types.TenantRoleAdmin))
		require.NoError(t, listErr)
		for _, item := range mgrList.Items {
			if item.Kind != MyTodoKindDocumentReview {
				continue
			}
			assert.NotEqual(t, mgrDetail.Workflow.ID, item.ID,
				"管理员自己的稿子不得出现在「待我审批」里（Review 会 403）")
		}

		// 另一名管理员：应当看到 manager 那份待审稿。
		otherList, listErr := agg.List(authorCtx("other-admin", types.TenantRoleAdmin))
		require.NoError(t, listErr)
		found := false
		for _, item := range otherList.Items {
			if item.Kind == MyTodoKindDocumentReview && item.ID == mgrDetail.Workflow.ID {
				found = true
			}
		}
		assert.True(t, found, "同租户的其他管理员应看到这份待审稿")
	})

	// 跨部门场景：公司根租户管理员要看得到下属部门的待审稿。
	t.Run("公司管理员可见下属部门待审稿", func(t *testing.T) {
		rootID := uint64(1)
		deptID := uint64(11)
		tenants := &todoDocTenantStub{
			tenants: []*types.Tenant{
				{ID: rootID, Name: "风帆科技", Status: "active"},
				{ID: deptID, Name: "研发部", Status: "active", ParentID: &rootID},
			},
			root: &types.Tenant{ID: rootID, Name: "风帆科技", Status: "active"},
		}
		agg, svc := newTodoDocHarness(t, tenants)

		deptCtx := context.WithValue(context.Background(), types.TenantIDContextKey, deptID)
		deptCaller := types.WithCaller(deptCtx, types.Caller{
			TenantID: deptID, UserID: "dept-author", Role: types.TenantRoleAdmin,
		})
		detail, err := svc.Create(deptCaller, types.DocumentWorkflowDraftInput{
			Title: "部门采购申请", DocType: "contract", Requirements: "采购", Content: "正文",
		})
		require.NoError(t, err)
		// 走真实提交进入 in_review。
		_, err = svc.Submit(deptCaller, detail.Workflow.ID)
		require.NoError(t, err)

		rootCtx := context.WithValue(context.Background(), types.TenantIDContextKey, rootID)
		rootAdmin := types.WithCaller(rootCtx, types.Caller{
			TenantID: rootID, UserID: "root-owner", Role: types.TenantRoleOwner,
		})
		list, err := agg.List(rootAdmin)
		require.NoError(t, err)
		found := false
		for _, item := range list.Items {
			if item.Kind == MyTodoKindDocumentReview && item.ID == detail.Workflow.ID {
				found = true
			}
		}
		assert.True(t, found, "公司根租户管理员必须能看到下属部门的待审稿（scopeAll=true）")
	})
}
