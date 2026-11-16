package access

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type tierWriteCheckerStub struct {
	allow bool
	calls int
}

func (s *tierWriteCheckerStub) CheckWritableForKB(context.Context, string, uint64) (bool, error) {
	s.calls++
	return s.allow, nil
}

func normalWriteCtx(t *testing.T, kb *types.KnowledgeBase) context.Context {
	t.Helper()
	caller := types.Caller{TenantID: kb.TenantID, UserID: "u1", Role: types.TenantRoleContributor}
	ctx := types.WithCaller(context.Background(), caller)
	grant, err := ResolveKB(ctx, KBRequest{Caller: caller}, kb, types.OrgRoleEditor, nil, nil)
	require.NoError(t, err)
	return grant.WithGrant(ctx)
}

// A32：写入口必须消费层级写判定；拒绝时 RequireKBWrite 返回 ErrForbidden。
func TestRequireKBWriteAppliesTierChecker(t *testing.T) {
	kb := &types.KnowledgeBase{ID: "kb-1", TenantID: 7}

	deny := &tierWriteCheckerStub{allow: false}
	ctx := WithKBWriteTierChecker(normalWriteCtx(t, kb), deny)
	require.ErrorIs(t, RequireKBWrite(ctx, kb), ErrForbidden)
	assert.Equal(t, 1, deny.calls)

	allow := &tierWriteCheckerStub{allow: true}
	ctx = WithKBWriteTierChecker(normalWriteCtx(t, kb), allow)
	require.NoError(t, RequireKBWrite(ctx, kb))
	assert.Equal(t, 1, allow.calls)
}

// 受信 worker 的 task grant 必须跳过层级写判定，否则数据源同步/文档提取会被误伤。
func TestRequireKBWriteSkipsTaskGrant(t *testing.T) {
	kb := &types.KnowledgeBase{ID: "kb-1", TenantID: 7}
	caller := types.Caller{TenantID: 7, UserID: "system", Role: types.TenantRoleViewer}
	base := types.WithCaller(context.Background(), caller)

	taskCtx, err := WithKBTaskWrite(base, kb, 7)
	require.NoError(t, err)
	deny := &tierWriteCheckerStub{allow: false}
	taskCtx = WithKBWriteTierChecker(taskCtx, deny)

	require.NoError(t, RequireKBWrite(taskCtx, kb))
	assert.Zero(t, deny.calls, "task grants must not consult the human tier checker")
}

// 未注入 checker（旧装配/测试）保持原行为。
func TestRequireKBWriteWithoutCheckerKeepsLegacy(t *testing.T) {
	kb := &types.KnowledgeBase{ID: "kb-1", TenantID: 7}
	require.NoError(t, RequireKBWrite(normalWriteCtx(t, kb), kb))
}
