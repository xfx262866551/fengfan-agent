package service

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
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

	svc := NewDocumentWorkflowService(repository.NewDocumentWorkflowRepository(db), nil, nil)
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
