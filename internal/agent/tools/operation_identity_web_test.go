package tools

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务191/A102 定点返工（P1-B）：`run_operation` 的主体门。
//
// 独立主聊天页（/platform/chat/:chatid）是**普通 Web 用户**在用，它必须
// 和右侧统一助手一样能拿到 run_operation；而 API Key、Embed、IM、
// MCP endpoint 这些非 Web 主体必须 100% 拿不到——它们没有"登录用户"可代
// 其行事，放行等于把写权限交给机器身份。
//
// 这个文件正面锁住两件事：
//  1. PrincipalWebUser + 一致 Caller + 非 synthetic + 非 API-key = 允许；
//  2. 其余全部拒绝（逐类负对照，防"只拒了 embed 忘了 IM"）。

func webUserCtx(tenantID uint64, userID string) context.Context {
	return types.WithCaller(
		types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: userID}),
		types.Caller{TenantID: tenantID, UserID: userID, Role: types.TenantRoleAdmin},
	)
}

// TestOperationIdentityAllowsStandaloneMainChatWebUser：独立主聊天页。
func TestOperationIdentityAllowsStandaloneMainChatWebUser(t *testing.T) {
	// 主聊天页没有 IM/embed 标记，只有普通 Web 会话。
	id, ok := OperationIdentityFromContext(webUserCtx(7, "u-main-chat"))
	require.True(t, ok, "独立主聊天页的登录用户必须可执行 run_operation")
	assert.Equal(t, "u-main-chat", id.UserID)
	assert.Equal(t, uint64(7), id.TenantID)
}

// TestOperationIdentityRejectsEveryNonWebPrincipal：逐类非 Web 主体。
func TestOperationIdentityRejectsEveryNonWebPrincipal(t *testing.T) {
	cases := []struct {
		name      string
		principal types.Principal
	}{
		{"api_external_user", types.Principal{Type: types.PrincipalAPIExternalUser, ID: "ext-1"}},
		{"api_tenant", types.Principal{Type: types.PrincipalAPITenant, ID: "1"}},
		{"embed_session", types.Principal{Type: types.PrincipalEmbedSession, ID: "1:ch:s"}},
		{"embed_visitor", types.Principal{Type: types.PrincipalEmbedVisitor, ID: "1:ch:v"}},
		{"im_user", types.Principal{Type: types.PrincipalIMUser, ID: "im-1"}},
		{"mcp_endpoint", types.Principal{Type: types.PrincipalMCPEndpoint, ID: "1:ep"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := types.WithCaller(
				types.WithPrincipal(context.Background(), tc.principal),
				types.Caller{TenantID: 7, UserID: "u1", Role: types.TenantRoleOwner},
			)
			_, ok := OperationIdentityFromContext(ctx)
			assert.False(t, ok, "%s 主体绝不可执行 run_operation", tc.name)
		})
	}
}

// TestOperationIdentityRejectsAPIKeyScopeOnWebPrincipal：Web 主体但带
// API Key scope（例如 API 路由复用 Web 身份）也必须拒绝。
func TestOperationIdentityRejectsAPIKeyScopeOnWebPrincipal(t *testing.T) {
	ctx := types.WithTenantAPIKeyScope(webUserCtx(7, "u1"), types.TenantAPIKeyScope{KeyID: 3})
	_, ok := OperationIdentityFromContext(ctx)
	assert.False(t, ok, "带 API Key scope 的运行不得以用户身份执行")
}

// TestOperationIdentityRejectsMismatchedCaller：Caller 与 Principal 不一致
// 时拒绝（防止中间件装配错误导致越权）。
func TestOperationIdentityRejectsMismatchedCaller(t *testing.T) {
	ctx := types.WithCaller(
		types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: "u1"}),
		types.Caller{TenantID: 7, UserID: "u2", Role: types.TenantRoleAdmin},
	)
	_, ok := OperationIdentityFromContext(ctx)
	assert.False(t, ok, "Caller.UserID 与 Principal.ID 不一致时必须拒绝")

	noTenant := types.WithCaller(
		types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: "u1"}),
		types.Caller{TenantID: 0, UserID: "u1", Role: types.TenantRoleAdmin},
	)
	_, ok = OperationIdentityFromContext(noTenant)
	assert.False(t, ok, "无租户的 Web 主体不得执行操作")
}
