package im

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务16 正例：钉钉用户已映射 → 真实 user_id 替换合成 ID
func TestResolveWithBridgeMappedUser(t *testing.T) {
	bridge := dingTalkIdentityBridgeAdapter{
		resolve: func(ctx context.Context, source, externalUserID string) string {
			if source == "dingtalk" && externalUserID == "dt-boss" {
				return "user-internal-1"
			}
			return ""
		},
	}
	channel := &IMChannel{ID: "ch-1", TenantID: 100, Platform: string(PlatformDingtalk), Locale: "zh-CN"}
	msg := &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-boss"}
	base := context.Background()

	ctx := ResolveWithBridge(ctxOr(base), bridge, channel, msg, base)
	userID, ok := types.UserIDFromContext(ctx)
	require.True(t, ok)
	assert.Equal(t, "user-internal-1", userID)
	assert.False(t, types.IsSyntheticUserID(userID))
}

// 负对照：未映射用户 → 降级为合成 ID（上游行为，不阻塞）
func TestResolveWithBridgeUnmappedFallsBack(t *testing.T) {
	bridge := dingTalkIdentityBridgeAdapter{
		resolve: func(ctx context.Context, source, externalUserID string) string {
			return "" // 未映射
		},
	}
	channel := &IMChannel{ID: "ch-1", TenantID: 100, Platform: string(PlatformDingtalk), Locale: "zh-CN"}
	msg := &IncomingMessage{Platform: PlatformDingtalk, UserID: "unknown-user"}
	base := context.Background()

	ctx := ResolveWithBridge(ctxOr(base), bridge, channel, msg, base)
	userID, ok := types.UserIDFromContext(ctx)
	require.True(t, ok)
	assert.True(t, types.IsSyntheticUserID(userID))
}

// 负对照：bridge 为 nil → 上游行为不变
func TestResolveWithNilBridge(t *testing.T) {
	channel := &IMChannel{ID: "ch-1", TenantID: 100, Platform: string(PlatformDingtalk), Locale: "zh-CN"}
	msg := &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-user"}
	base := context.Background()

	ctx := ResolveWithBridge(ctxOr(base), nil, channel, msg, base)
	userID, ok := types.UserIDFromContext(ctx)
	require.True(t, ok)
	assert.True(t, types.IsSyntheticUserID(userID))
}

func ctxOr(ctx context.Context) context.Context { return ctx }
