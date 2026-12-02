package service

import (
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// 任务191/A102 定点返工（P1-A）：`kind='all'` 是"本人普通会话 + 助手会话"
// 的统一列表口径。
//
// 背景（复核者实锤的根因）：`AssistantPanel.startConversation` 用
// `kind:'assistant'` 建会话，而历史列表不带 kind（后端等价于 `kind=''`），
// 于是新建的会话在自己的历史里**凭空消失**；个人控制台同样看不到。
//
// 这个测试锁三件事，缺一条都会让"统一历史"变成假接线：
//  1. 同时返回本人的 '' 与 'assistant' 会话；
//  2. 置顶优先排序（is_pinned DESC, pinned_at DESC, updated_at DESC）；
//  3. 严格隔离他人——他人的 '' 与 'assistant' 都不得出现，且 assistant
//     行**不享受**普通会话的 legacy 逃生舱（user_id NULL/''）。

func newSessionKindAllHarness(t *testing.T) (*sessionService, map[string]*types.Session) {
	t.Helper()
	svc, db := newTestSessionService(t)
	// QueryPaged LEFT JOINs im_channel_sessions to surface IM origin; the
	// listing query needs the table to exist even when no IM row is involved.
	require.NoError(t, db.AutoMigrate(&testListSessionsIMChannelSession{}))

	now := time.Now()
	mk := func(id, owner, kind, title string, pinned bool, ageMinutes int) *types.Session {
		s := &types.Session{
			ID:        id,
			TenantID:  1,
			UserID:    owner,
			Kind:      kind,
			Title:     title,
			UpdatedAt: now.Add(-time.Duration(ageMinutes) * time.Minute),
		}
		if pinned {
			s.IsPinned = true
			pinnedAt := now.Add(-time.Duration(ageMinutes) * time.Minute)
			s.PinnedAt = &pinnedAt
		}
		require.NoError(t, db.Create(s).Error)
		return s
	}

	rows := map[string]*types.Session{
		// 本人：普通 + 助手，覆盖"混合时间线"。
		"aliceOrdinaryRecent": mk("a-ord-recent", "alice", "", "alice 普通·较新", false, 5),
		"aliceOrdinaryOld":    mk("a-ord-old", "alice", "", "alice 普通·较旧", false, 60),
		"aliceAssistantNew":   mk("a-asst-new", "alice", types.SessionKindAssistant, "alice 助手·最新", false, 1),
		"aliceAssistantOld":   mk("a-asst-old", "alice", types.SessionKindAssistant, "alice 助手·较旧", false, 120),
		// 本人置顶的一条（时间更旧，靠 is_pinned 顶到最前）。
		"alicePinned": mk("a-pinned", "alice", "", "alice 置顶", true, 300),
		// 他人的两种 kind：都必须被挡掉。
		"bobOrdinary":  mk("b-ord", "bob", "", "bob 普通", false, 2),
		"bobAssistant": mk("b-asst", "bob", types.SessionKindAssistant, "bob 助手", false, 2),
		// 其他租户：一律不可见。
		"otherTenant": func() *types.Session {
			s := &types.Session{ID: "t2-ord", TenantID: 2, UserID: "alice", Title: "他租户"}
			require.NoError(t, db.Create(s).Error)
			return s
		}(),
	}
	return svc, rows
}

// TestListSessionsKindAllReturnsOwnOrdinaryAndAssistant 覆盖第 1、3 条。
func TestListSessionsKindAllReturnsOwnOrdinaryAndAssistant(t *testing.T) {
	svc, rows := newSessionKindAllHarness(t)
	ctx := testSessionScopeContext(1, "alice")

	result, err := svc.ListSessions(ctx, &types.SessionListQuery{
		Kind: types.SessionKindAll, Page: 1, PageSize: 50,
	})
	require.NoError(t, err)
	items, ok := result.Data.([]*types.SessionListItem)
	require.True(t, ok)

	byID := make(map[string]*types.SessionListItem, len(items))
	kinds := make(map[string]string, len(items))
	for _, item := range items {
		byID[item.ID] = item
		kinds[item.ID] = item.Kind
	}

	// —— 本人在册（正面清单）。
	for _, key := range []string{
		"aliceOrdinaryRecent", "aliceOrdinaryOld", "aliceAssistantNew",
		"aliceAssistantOld", "alicePinned",
	} {
		require.Contains(t, byID, rows[key].ID, "kind=all 必须返回本人的 %s", key)
	}
	// —— kind 原样回传，前端据此渲染不同入口。
	require.Equal(t, "", kinds[rows["aliceOrdinaryRecent"].ID])
	require.Equal(t, types.SessionKindAssistant, kinds[rows["aliceAssistantNew"].ID])

	// —— 他人与跨租户（负面清单）。这是本测试的"有牙齿"部分：
	// 若实现里把 assistant 行放宽成 tenant-wide，这里立刻红。
	for _, key := range []string{"bobOrdinary", "bobAssistant", "otherTenant"} {
		require.NotContains(t, byID, rows[key].ID, "kind=all 绝不能返回 %s", key)
	}

	require.EqualValues(t, 5, result.Total, "总数必须与可见集合一致")
}

// TestListSessionsKindAllPinnedFirstOrdering 覆盖第 2 条。
func TestListSessionsKindAllPinnedFirstOrdering(t *testing.T) {
	svc, rows := newSessionKindAllHarness(t)
	ctx := testSessionScopeContext(1, "alice")

	result, err := svc.ListSessions(ctx, &types.SessionListQuery{
		Kind: types.SessionKindAll, Page: 1, PageSize: 50,
	})
	require.NoError(t, err)
	items, ok := result.Data.([]*types.SessionListItem)
	require.True(t, ok)
	require.NotEmpty(t, items)

	// 置顶优先：第一条必须是本人置顶那条（它 updated_at 最旧，只有
	// is_pinned DESC 才能把它顶到最前——这正好排除"只是按时间倒序"）。
	require.Equal(t, rows["alicePinned"].ID, items[0].ID,
		"置顶会话必须排在最前（否则排序退化成纯时间倒序）")

	// 其余按 updated_at DESC：助手最新 → 普通较新 → 普通较旧 → 助手较旧。
	gotOrder := make([]string, 0, len(items))
	for _, item := range items {
		gotOrder = append(gotOrder, item.ID)
	}
	require.Equal(t, []string{
		rows["alicePinned"].ID,
		rows["aliceAssistantNew"].ID,
		rows["aliceOrdinaryRecent"].ID,
		rows["aliceOrdinaryOld"].ID,
		rows["aliceAssistantOld"].ID,
	}, gotOrder)
}

// TestListSessionsKindAllKeywordStillOwnerScoped：关键词检索不得绕过 owner 门
// （历史搜索是最容易被拿来横向探测的入口）。
func TestListSessionsKindAllKeywordStillOwnerScoped(t *testing.T) {
	svc, rows := newSessionKindAllHarness(t)
	ctx := testSessionScopeContext(1, "alice")

	result, err := svc.ListSessions(ctx, &types.SessionListQuery{
		Kind: types.SessionKindAll, Keyword: "bob", Page: 1, PageSize: 50,
	})
	require.NoError(t, err)
	items, ok := result.Data.([]*types.SessionListItem)
	require.True(t, ok)
	require.Empty(t, items, "搜他人标题必须搜不到（owner 门先于关键词生效）")

	// 正对照：搜自己的助手会话确实能命中，证明上面不是"关键词根本没用"。
	result, err = svc.ListSessions(ctx, &types.SessionListQuery{
		Kind: types.SessionKindAll, Keyword: "助手", Page: 1, PageSize: 50,
	})
	require.NoError(t, err)
	items, ok = result.Data.([]*types.SessionListItem)
	require.True(t, ok)
	ids := make(map[string]bool, len(items))
	for _, item := range items {
		ids[item.ID] = true
	}
	require.True(t, ids[rows["aliceAssistantNew"].ID], "本人的助手会话应可被关键词命中")
	require.False(t, ids[rows["bobAssistant"].ID], "他人的助手会话绝不能被关键词命中")
}

// TestListSessionsKindAllWithoutCallerHidesEverything：「我的统一历史」在
// 没有主体身份时没有"我的"——返回空集，而不是退化成租户级列表
// （那会把同事的普通会话发给一个匿名调用者）。
func TestListSessionsKindAllWithoutCallerHidesEverything(t *testing.T) {
	svc, _ := newSessionKindAllHarness(t)
	// 空 userID 的上下文 = 无主体。
	ctx := testSessionScopeContext(1, "")

	result, err := svc.ListSessions(ctx, &types.SessionListQuery{
		Kind: types.SessionKindAll, Page: 1, PageSize: 50,
	})
	require.NoError(t, err)
	items, ok := result.Data.([]*types.SessionListItem)
	require.True(t, ok)
	require.Empty(t, items, "无主体身份时 kind=all 必须返回空集")
	require.Zero(t, result.Total)
}

// TestSessionKindAllIsNotAStorableKind：`all` 只能做筛选，绝不能落库。
func TestSessionKindAllIsNotAStorableKind(t *testing.T) {
	require.False(t, types.IsValidSessionKind(types.SessionKindAll),
		"创建接口必须拒绝 kind=all（否则会出现一种无法解释的会话类型）")
	require.True(t, types.IsValidSessionKindFilter(types.SessionKindAll),
		"列表接口必须接受 kind=all")
	require.False(t, types.IsValidSessionKindFilter("bogus"))
}
