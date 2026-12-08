package service

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 文档工作流的状态机与「未审不得下发」门禁。
// 这是阶段2 验收项「文档工作流人审节点拦截测试」的核心断言。
func TestDocumentWorkflowReviewGate(t *testing.T) {
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "docwf.db")+"?_busy_timeout=5000"),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)},
	)
	require.NoError(t, err)
	raw, _ := db.DB()
	t.Cleanup(func() { _ = raw.Close() })
	require.NoError(t, db.AutoMigrate(&types.DocumentWorkflow{}, &types.DocumentWorkflowVersion{}))

	svc := NewDocumentWorkflowService(repository.NewDocumentWorkflowRepository(db), nil, nil, nil)
	ctxFor := func(user string, role types.TenantRole) context.Context {
		ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
		return types.WithCaller(ctx, types.Caller{TenantID: 7, UserID: user, Role: role})
	}
	author := ctxFor("author", types.TenantRoleOwner)
	reviewer := ctxFor("reviewer", types.TenantRoleAdmin)
	viewer := ctxFor("viewer", types.TenantRoleContributor)

	detail, err := svc.Create(author, types.DocumentWorkflowDraftInput{
		Title: "采购合同草稿", DocType: "contract", Requirements: "采购 10 台服务器，分两期付款",
		Content: "第一条 标的：服务器 10 台。",
	})
	require.NoError(t, err)
	require.Equal(t, types.DocWorkflowDraft, detail.Workflow.Status)
	require.Equal(t, 1, detail.Workflow.CurrentVersion)
	id := detail.Workflow.ID

	_, err = svc.Submit(author, id)
	require.NoError(t, err)

	// 审核中锁定正文：作者不能换稿。
	_, err = svc.SaveDraft(author, id, types.DocumentWorkflowDraftInput{Content: "偷换正文"})
	require.ErrorIs(t, err, ErrDocInvalid)

	// 作者不能自批（即使 owner）。
	_, err = svc.Review(author, id, true, "自己批")
	require.ErrorIs(t, err, ErrDocForbidden)

	// 非管理员不能审批。
	_, err = svc.Review(viewer, id, true, "越权")
	require.ErrorIs(t, err, ErrDocForbidden)

	// 下发前（审核中）导出必须被拒。
	_, err = svc.Export(author, id)
	require.ErrorIs(t, err, ErrDocNotApproved)

	// 另一个管理员审批通过。
	detail, err = svc.Review(reviewer, id, true, "条款完整，同意")
	require.NoError(t, err)
	require.Equal(t, types.DocWorkflowApproved, detail.Workflow.Status)
	approved, err := svc.Export(author, id)
	require.NoError(t, err)
	require.Contains(t, approved.Content, "服务器")

	detail, err = svc.Publish(author, id)
	require.NoError(t, err)
	require.Equal(t, types.DocWorkflowPublished, detail.Workflow.Status)

	// 发布后再改稿 → 新草稿让旧审批立即失效（不能拿旧审批下发新正文）。
	detail, err = svc.SaveDraft(author, id, types.DocumentWorkflowDraftInput{
		Content: "第一条 标的：服务器 12 台。",
	})
	require.NoError(t, err)
	require.Equal(t, types.DocWorkflowDraft, detail.Workflow.Status)
	require.Equal(t, 2, detail.Workflow.CurrentVersion)
	_, err = svc.Export(author, id)
	require.ErrorIs(t, err, ErrDocNotApproved)

	// 驳回 → 可编辑 → 重新提交 → 再审批。
	_, err = svc.Submit(author, id)
	require.NoError(t, err)
	detail, err = svc.Review(reviewer, id, false, "数量与需求不符")
	require.NoError(t, err)
	require.Equal(t, types.DocWorkflowRejected, detail.Workflow.Status)
	require.Equal(t, types.DocVersionRejected, detail.Versions[0].Status)
	_, err = svc.Export(author, id)
	require.ErrorIs(t, err, ErrDocNotApproved)
	detail, err = svc.SaveDraft(author, id, types.DocumentWorkflowDraftInput{
		Content: "第一条 标的：服务器 10 台（按需求）。",
	})
	require.NoError(t, err)
	require.Equal(t, 3, detail.Workflow.CurrentVersion)
	// 驳回后新草稿可以再次提交。
	_, err = svc.Submit(author, id)
	require.NoError(t, err)

	// 跨用户可见性：非作者非管理员看不到（返回 not found，防枚举）。
	_, err = svc.Get(viewer, id)
	require.ErrorIs(t, err, ErrDocNotFound)
}

// ---- 任务116/A67①②：文档工作流进对话 + 公司管理员跨部门审批 ----

// fakeDocTenants 提供根租户/部门租户表（GetCompanyRootTenant + ListTenants）。
type fakeDocTenants struct {
	interfaces.TenantService
	root       *types.Tenant
	tenantRows []*types.Tenant
}

func (f *fakeDocTenants) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return f.root, nil
}

func (f *fakeDocTenants) ListTenants(context.Context) ([]*types.Tenant, error) {
	return f.tenantRows, nil
}

func (f *fakeDocTenants) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	for _, row := range f.tenantRows {
		if row != nil && row.ID == id {
			return row, nil
		}
	}
	if f.root != nil && f.root.ID == id {
		return f.root, nil
	}
	return nil, nil
}

func docCtx(tenant uint64, user string, role types.TenantRole) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenant)
	return types.WithCaller(ctx, types.Caller{TenantID: tenant, UserID: user, Role: role})
}

func argsJSON(raw string) json.RawMessage { return json.RawMessage(raw) }

// 工具链路：Create + SubmitForReview 一步到位 → status=in_review；
// submit_for_review=false → 留草稿；缺 content → 拒绝。
func TestSubmitDocumentWorkflowToolCreatesAndSubmits(t *testing.T) {
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "docwf-tool.db")),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)},
	)
	require.NoError(t, err)
	rawDB, _ := db.DB()
	t.Cleanup(func() { _ = rawDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.DocumentWorkflow{}, &types.DocumentWorkflowVersion{}))
	svc := NewDocumentWorkflowService(repository.NewDocumentWorkflowRepository(db), nil, nil, nil)
	tool := tools.NewDocumentWorkflowTool(svc)
	ctx := docCtx(7, "agent-author", types.TenantRoleContributor)

	res, err := tool.Execute(ctx, argsJSON(
		`{"title":"周报第48周","doc_type":"weekly","content":"本周完成服务端联调。","submit_for_review":true}`))
	require.NoError(t, err)
	require.True(t, res.Success, res.Error)
	require.NotNil(t, res.Data)
	assert.Equal(t, types.DocWorkflowInReview, res.Data["status"])
	assert.Equal(t, "本周完成服务端联调。", res.Data["content"])
	clientData := tools.SanitizeToolDataForClient(tools.ToolSubmitDocumentWorkflow, res.Data)
	assert.Equal(t, "本周完成服务端联调。", clientData["content"])

	// 不提交 → 留草稿
	res2, err := tool.Execute(ctx, argsJSON(`{"title":"仅存稿","content":"草稿正文"}`))
	require.NoError(t, err)
	require.True(t, res2.Success)
	assert.Equal(t, types.DocWorkflowDraft, res2.Data["status"])

	// 缺 content → 拒绝
	res3, err := tool.Execute(ctx, argsJSON(`{"title":"无正文"}`))
	require.NoError(t, err)
	assert.False(t, res3.Success)
}

// 公司根租户 admin 跨部门审批：研发部（11）作者提交的稿，公司管理员（根租户
// 100 的 admin）批准成功；职责分离铁律保持——作者（哪怕公司管理员自己）
// 不能批自己的稿；其他部门 admin 看不到（跨租户枚举仍然不可能）。
func TestDocumentWorkflowCompanyAdminReviewsAcrossDepartments(t *testing.T) {
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "docwf-cross.db")),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)},
	)
	require.NoError(t, err)
	rawCross, _ := db.DB()
	t.Cleanup(func() { _ = rawCross.Close() })
	require.NoError(t, db.AutoMigrate(&types.DocumentWorkflow{}, &types.DocumentWorkflowVersion{}))
	root := uint64(100)
	tenants := &fakeDocTenants{
		root: &types.Tenant{ID: 100},
		tenantRows: []*types.Tenant{
			{ID: 100, Name: "root"},
			{ID: 11, Name: "研发部", ParentID: &root},
			{ID: 12, Name: "市场部", ParentID: &root},
		},
	}
	svc := NewDocumentWorkflowService(repository.NewDocumentWorkflowRepository(db), nil, nil, tenants)

	// 研发部作者起草并提交
	deptAuthor := docCtx(11, "zhangsan", types.TenantRoleOwner)
	detail, err := svc.Create(deptAuthor, types.DocumentWorkflowDraftInput{
		Title: "研发部周报", DocType: "weekly", Content: "本周完成联调。",
	})
	require.NoError(t, err)
	id := detail.Workflow.ID
	_, err = svc.Submit(deptAuthor, id)
	require.NoError(t, err)

	// 公司管理员（根租户 100 的 admin）跨部门批准 → 成功
	companyAdmin := docCtx(100, "admin", types.TenantRoleAdmin)
	got, err := svc.Review(companyAdmin, id, true, "通过")
	require.NoError(t, err, "公司管理员必须能跨部门审批")
	assert.Equal(t, types.DocWorkflowApproved, got.Workflow.Status)

	// 职责分离仍生效：公司管理员自己提交的稿，自己不能批
	d2, err := svc.Create(companyAdmin, types.DocumentWorkflowDraftInput{
		Title: "公司周报", DocType: "weekly", Content: "公司侧内容。",
	})
	require.NoError(t, err)
	_, err = svc.Submit(companyAdmin, d2.Workflow.ID)
	require.NoError(t, err)
	_, err = svc.Review(companyAdmin, d2.Workflow.ID, true, "自己批")
	require.ErrorIs(t, err, ErrDocForbidden)

	// 负对照：市场部 admin 看不到研发部的稿（非本公司树外/部门隔离不变）
	marketAdmin := docCtx(12, "wangwu", types.TenantRoleAdmin)
	_, err = svc.Review(marketAdmin, id, true, "越权审批")
	require.ErrorIs(t, err, ErrDocNotFound)
}

// ---- 任务127 返工 P0-1：总公司管理员跨部门「列表 → 审批 → 发布 → 导出」全链路 ----

// 返工单要求 4 条用例：
//
//	① 总公司管理员切研发部视角列出研发部公文（reviewScopes 内）；
//	② 跨部门批准后 Publish / Export 成功，且写 doc.exported 审计；
//	③ 未审批导出仍 409（ErrDocNotApproved）；
//	④ 负对照：研发部管理员请求市场部租户 12 返回 ErrDocForbidden。
func TestDocumentWorkflowCompanyAdminCrossDeptScope(t *testing.T) {
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "docwf-scope.db")),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)},
	)
	require.NoError(t, err)
	rawDB, _ := db.DB()
	t.Cleanup(func() { _ = rawDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.DocumentWorkflow{}, &types.DocumentWorkflowVersion{}))

	root := uint64(100)
	tenants := &fakeDocTenants{
		root: &types.Tenant{ID: 100},
		tenantRows: []*types.Tenant{
			{ID: 100, Name: "root"},
			{ID: 11, Name: "研发部", ParentID: &root},
			{ID: 12, Name: "市场部", ParentID: &root},
		},
	}
	sink := &fakeAuditSink{}
	svc := NewDocumentWorkflowService(
		repository.NewDocumentWorkflowRepository(db), nil, sink, tenants)

	companyAdmin := docCtx(100, "admin", types.TenantRoleAdmin)
	deptAuthor := docCtx(11, "zhangsan", types.TenantRoleOwner)

	// 研发部作者起草并提交。
	detail, err := svc.Create(deptAuthor, types.DocumentWorkflowDraftInput{
		Title: "研发部关于季度知识库盘点的通知", DocType: "gongwen",
		Content: "各部门：按公司统一部署开展季度知识库盘点。",
	})
	require.NoError(t, err)
	deptDocID := detail.Workflow.ID
	_, err = svc.Submit(deptAuthor, deptDocID)
	require.NoError(t, err)

	// ① 总公司管理员切「研发部视角」列出研发部公文。
	deptRows, err := svc.ListForScope(companyAdmin, 11, false, 100)
	require.NoError(t, err, "总公司管理员切研发部视角必须可读")
	require.Len(t, deptRows, 1)
	assert.Equal(t, deptDocID, deptRows[0].ID)
	assert.Equal(t, uint64(11), deptRows[0].TenantID)

	// ①' 聚合视图（全公司）也把下属部门的公文带出来。
	allRows, err := svc.ListForScope(companyAdmin, 0, true, 100)
	require.NoError(t, err)
	require.Len(t, allRows, 1)
	assert.Equal(t, deptDocID, allRows[0].ID)

	// ③ 未审批导出必须仍然被拒（审批门禁没有被跨部门口径削弱）。
	_, err = svc.Export(companyAdmin, deptDocID)
	require.ErrorIs(t, err, ErrDocNotApproved)

	// ② 跨部门批准 → 发布 → 导出 全链路。
	got, err := svc.Review(companyAdmin, deptDocID, true, "同意")
	require.NoError(t, err)
	require.Equal(t, types.DocWorkflowApproved, got.Workflow.Status)
	require.NotEmpty(t, got.Versions, "跨部门审批返回的版本历史不能为空")

	published, err := svc.Publish(companyAdmin, deptDocID)
	require.NoError(t, err, "跨部门批准后总公司管理员必须能下发")
	assert.Equal(t, types.DocWorkflowPublished, published.Workflow.Status)
	assert.Equal(t, uint64(11), published.Workflow.TenantID)

	exported, err := svc.Export(companyAdmin, deptDocID)
	require.NoError(t, err, "跨部门批准后总公司管理员必须能导出")
	assert.Contains(t, exported.Content, "知识库盘点")

	// ②' 导出必须留下 doc.exported 审计（含版本号与导出人）。
	var exportEntries []*types.AuditLog
	for _, e := range sink.entries {
		if e.Action == types.AuditActionDocExported {
			exportEntries = append(exportEntries, e)
		}
	}
	require.Len(t, exportEntries, 1, "每次成功导出写一条 doc.exported")
	assert.Equal(t, uint64(11), exportEntries[0].TenantID, "审计记录归到文档所属租户")
	assert.Equal(t, deptDocID, exportEntries[0].ScopeID)
	var details map[string]any
	require.NoError(t, json.Unmarshal(exportEntries[0].Details, &details))
	assert.Equal(t, "admin", details["exporter"])
	assert.EqualValues(t, 1, details["version"])

	// ④ 负对照：研发部管理员请求市场部（12）→ 403，不能偷看别的部门。
	devAdmin := docCtx(11, "zhangsan", types.TenantRoleAdmin)
	_, err = svc.ListForScope(devAdmin, 12, false, 100)
	require.ErrorIs(t, err, ErrDocForbidden, "部门管理员不得越权读其它部门公文列表")
	// 部门管理员也没有「全公司聚合」视角：只能看到自己的一个 scope。
	ownRows, err := svc.ListForScope(devAdmin, 0, true, 100)
	require.NoError(t, err)
	for _, row := range ownRows {
		assert.Equal(t, uint64(11), row.TenantID, "非总公司管理员聚合视图只能含自身租户")
	}
}

// 返工单 ③ 的负对照单独钉住：审核中的版本任何人导出都是 409。
func TestDocumentWorkflowExportBlockedWhileInReview(t *testing.T) {
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "docwf-blocked.db")),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)},
	)
	require.NoError(t, err)
	rawDB, _ := db.DB()
	t.Cleanup(func() { _ = rawDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.DocumentWorkflow{}, &types.DocumentWorkflowVersion{}))
	svc := NewDocumentWorkflowService(repository.NewDocumentWorkflowRepository(db), nil, nil, nil)

	author := docCtx(7, "author", types.TenantRoleOwner)
	admin := docCtx(7, "admin", types.TenantRoleAdmin)
	detail, err := svc.Create(author, types.DocumentWorkflowDraftInput{
		Title: "合同", DocType: "contract", Content: "第一条 标的。",
	})
	require.NoError(t, err)
	_, err = svc.Submit(author, detail.Workflow.ID)
	require.NoError(t, err)
	_, err = svc.Export(admin, detail.Workflow.ID)
	require.ErrorIs(t, err, ErrDocNotApproved)
}

type spyDocWorkflowRepo struct {
	repository.DocumentWorkflowRepository
	updateCalls  int
	beforeUpdate func()
}

func (s *spyDocWorkflowRepo) Update(ctx context.Context, w *types.DocumentWorkflow) error {
	s.updateCalls++
	if s.beforeUpdate != nil {
		s.beforeUpdate()
	}
	return s.DocumentWorkflowRepository.Update(ctx, w)
}

// P0-02 (GO-BIZ-3): Submit/Review must rely strictly on transactional SubmitVersion/ReviewVersion
// without firing a second non-transactional repo.Update, and Publish CAS conflict maps to ErrDocNotApproved.
func TestDocumentWorkflowSubmitReviewNoRedundantUpdateAndPublishCAS(t *testing.T) {
	db, err := gorm.Open(
		sqlite.Open(filepath.Join(t.TempDir(), "docwf-p002.db")+"?_busy_timeout=5000"),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)},
	)
	require.NoError(t, err)
	rawDB, _ := db.DB()
	t.Cleanup(func() { _ = rawDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.DocumentWorkflow{}, &types.DocumentWorkflowVersion{}))

	spy := &spyDocWorkflowRepo{DocumentWorkflowRepository: repository.NewDocumentWorkflowRepository(db)}
	svc := NewDocumentWorkflowService(spy, nil, nil, nil)
	author := docCtx(7, "author", types.TenantRoleOwner)
	reviewer := docCtx(7, "reviewer", types.TenantRoleAdmin)

	detail, err := svc.Create(author, types.DocumentWorkflowDraftInput{
		Title: "安全规范", DocType: "gongwen", Content: "v1 正文",
	})
	require.NoError(t, err)
	id := detail.Workflow.ID

	subDetail, err := svc.Submit(author, id)
	require.NoError(t, err)
	require.Equal(t, types.DocWorkflowInReview, subDetail.Workflow.Status)
	require.Equal(t, 0, spy.updateCalls, "Submit must not call redundant non-transactional repo.Update")

	revDetail, err := svc.Review(reviewer, id, true, "同意")
	require.NoError(t, err)
	require.Equal(t, types.DocWorkflowApproved, revDetail.Workflow.Status)
	require.Equal(t, 0, spy.updateCalls, "Review must not call redundant non-transactional repo.Update")

	// Verify DB persisted status without repo.Update.
	persisted, err := spy.Get(author, 7, id)
	require.NoError(t, err)
	require.Equal(t, types.DocWorkflowApproved, persisted.Status)

	// Simulate a concurrent SaveDraft invalidating approval right before Publish updates DB.
	spy.beforeUpdate = func() {
		_ = db.Model(&types.DocumentWorkflow{}).
			Where("id = ? AND tenant_id = ?", id, 7).
			Update("status", types.DocWorkflowDraft).Error
	}
	_, err = svc.Publish(author, id)
	require.ErrorIs(t, err, ErrDocNotApproved, "Publish CAS conflict must return ErrDocNotApproved (409)")
	require.Equal(t, 1, spy.updateCalls)
}
