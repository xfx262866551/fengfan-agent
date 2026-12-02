package service

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务180/A91：团队实时态势的隐私铁律、范围裁剪与 SSE 并发。
//
// 本组测试守三条：
//  1. **隐私零泄露**：向聚合器注入特征串（原始提问 / 个人库名），
//     /presence 与 /timeline 的 JSON 载荷必须 0 处出现它们；
//  2. **范围裁剪**：公司管理员看全公司、部门管理员仅本部门、员工仅本人，
//     跨部门一律 403 且写 rbac.access_denied；
//  3. **SSE 并发与断线清理**：单用户 ≤3 路、注销后计数归零、`-race` 无竞态。

// officeMemberStub 提供成员面。
type officeMemberStub struct {
	// byTenant 是各租户的成员行。
	byTenant map[uint64][]*types.TenantMember
	// byUserTenant 供 GetMembership 精确查询。
	byUserTenant map[string]*types.TenantMember
}

func omKey(userID string, tenantID uint64) string {
	return strconvUint(tenantID) + ":" + userID
}

func (s *officeMemberStub) GetMembership(
	_ context.Context, userID string, tenantID uint64,
) (*types.TenantMember, error) {
	return s.byUserTenant[omKey(userID, tenantID)], nil
}

func (s *officeMemberStub) ListByTenant(
	_ context.Context, tenantID uint64,
) ([]*types.TenantMember, error) {
	return s.byTenant[tenantID], nil
}

// officeUserStub 提供用户面。
type officeUserStub struct {
	users map[string]*types.User
}

func (s *officeUserStub) GetUsersByIDs(
	_ context.Context, ids []string,
) (map[string]*types.User, error) {
	out := make(map[string]*types.User, len(ids))
	for _, id := range ids {
		if u, ok := s.users[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

// officeTenantStub 提供租户面。
type officeTenantStub struct {
	root     *types.Tenant
	byID     map[uint64]*types.Tenant
	children map[uint64][]*types.Tenant
}

func (s *officeTenantStub) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func (s *officeTenantStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if t, ok := s.byID[id]; ok {
		return t, nil
	}
	return nil, nil
}

func (s *officeTenantStub) ListChildTenants(
	_ context.Context, parentID uint64,
) ([]*types.Tenant, error) {
	// 从 byID 派生：如果只返回 children 里的静态副本，测试改了 byID 的
	// status 后子租户仍是旧的 "active"，会让「停用部门过滤」的断言假通过/假失败。
	out := make([]*types.Tenant, 0, len(s.children[parentID]))
	for _, static := range s.children[parentID] {
		if live, ok := s.byID[static.ID]; ok {
			out = append(out, live)
			continue
		}
		out = append(out, static)
	}
	return out, nil
}

// officeAuditStub 记录审计条目。
type officeAuditStub struct {
	mu      sync.Mutex
	entries []*types.AuditLog
}

func (a *officeAuditStub) Log(_ context.Context, entry *types.AuditLog) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, entry)
	return nil
}

func (a *officeAuditStub) actions() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, 0, len(a.entries))
	for _, e := range a.entries {
		out = append(out, string(e.Action))
	}
	return out
}

// snapshot 返回审计条目的副本（断言 target_type/outcome 等明细用）。
func (a *officeAuditStub) snapshot() []*types.AuditLog {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]*types.AuditLog, len(a.entries))
	copy(out, a.entries)
	return out
}

// officeHarness 是「公司 1 / 研发 11 / 市场 12」+ 三名员工的组织。
func officeHarness(t *testing.T) (
	*OfficeCollaborationService, *TeamPresenceAggregator, *officeMemberStub,
	*officeTenantStub, *officeAuditStub,
) {
	t.Helper()
	rootID := uint64(1)
	members := &officeMemberStub{
		byTenant: map[uint64][]*types.TenantMember{
			1: {{UserID: "u-root-owner", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive}},
			11: {
				{UserID: "u-dept-admin", TenantID: 11, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
				{UserID: "u-lisi", TenantID: 11, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
				{UserID: "u-left", TenantID: 11, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusSuspended},
			},
			12: {{UserID: "u-market", TenantID: 12, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive}},
		},
		byUserTenant: map[string]*types.TenantMember{},
	}
	for _, rows := range members.byTenant {
		for _, m := range rows {
			members.byUserTenant[omKey(m.UserID, m.TenantID)] = m
		}
	}
	users := &officeUserStub{users: map[string]*types.User{
		"u-root-owner": {ID: "u-root-owner", Username: "公司管理员", Email: "root@fengfan.local", TenantID: 1, IsActive: true},
		"u-dept-admin": {ID: "u-dept-admin", Username: "张三", Email: "zhangsan@fengfan.local", TenantID: 11, IsActive: true},
		"u-lisi":       {ID: "u-lisi", Username: "李四", Email: "lisi@fengfan.local", TenantID: 11, IsActive: true},
		"u-market":     {ID: "u-market", Username: "王五", Email: "market@fengfan.local", TenantID: 12, IsActive: true},
		"u-left":       {ID: "u-left", Username: "离职员工", Email: "left@fengfan.local", TenantID: 11, IsActive: true},
	}}
	tenants := &officeTenantStub{
		root: &types.Tenant{ID: 1, Name: "风帆科技", Status: "active"},
		byID: map[uint64]*types.Tenant{
			1:  {ID: 1, Name: "风帆科技", Status: "active"},
			11: {ID: 11, Name: "研发部", Status: "active", ParentID: &rootID},
			12: {ID: 12, Name: "市场部", Status: "active", ParentID: &rootID},
		},
		children: map[uint64][]*types.Tenant{
			1: {
				{ID: 11, Name: "研发部", Status: "active", ParentID: &rootID},
				{ID: 12, Name: "市场部", Status: "active", ParentID: &rootID},
			},
		},
	}
	audit := &officeAuditStub{}
	presence := NewTeamPresenceAggregatorForContainer()
	svc := &OfficeCollaborationService{
		presence: presence,
		members:  members,
		users:    users,
		tenants:  tenants,
		audit:    audit,
	}
	return svc, presence, members, tenants, audit
}

// officeCaller 构造带身份的 ctx。
func officeCaller(tenantID uint64, userID string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: role,
	})
}

// A91③：公司管理员看全公司，可下钻部门。
func TestOfficeScopeCompanyAdminSeesAll(t *testing.T) {
	svc, presence, _, _, _ := officeHarness(t)
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventSearchStart, Topic: "年假制度",
	})
	ctx := officeCaller(1, "u-root-owner", types.TenantRoleOwner)

	scope, err := svc.ResolveScope(ctx, 1, 0)
	require.NoError(t, err)
	assert.Equal(t, "company", scope.Kind)

	snapshot, err := svc.Presence(ctx, scope)
	require.NoError(t, err)
	// 公司视图含根租户 + 两个部门的活跃成员（离职者排除）。
	assert.Equal(t, 4, snapshot.TotalMembers, "active members across the company")
	assert.Equal(t, 1, snapshot.WorkingMembers)
	assert.Len(t, snapshot.Departments, 2, "company view lists departments for drill-down")
	// 每个员工都必须有姓名与部门名（白名单字段之一）。
	for _, item := range snapshot.Items {
		assert.NotEmpty(t, item.UserName)
		assert.NotEmpty(t, item.DeptName)
	}
}

// A91③：部门管理员跨查他部门 → 403 + rbac.access_denied。
func TestOfficeScopeCrossDepartmentForbidden(t *testing.T) {
	svc, _, _, _, audit := officeHarness(t)
	ctx := officeCaller(11, "u-dept-admin", types.TenantRoleAdmin)

	_, err := svc.ResolveScope(ctx, 11, 12)
	require.Error(t, err, "a department admin must not drill into another department")
	assert.ErrorIs(t, err, ErrOfficeForbidden)
	assert.Contains(t, audit.actions(), "rbac.access_denied", "the denial must be audited")

	// 正对照：本部门视图正常。
	scope, err := svc.ResolveScope(ctx, 11, 0)
	require.NoError(t, err)
	assert.Equal(t, "department", scope.Kind)
	assert.Equal(t, uint64(11), scope.DeptTenantID)
}

// A91③ + 任务190/A101（决策 1 方案 A）：普通员工的可见范围升级为
// 「本部门同僚 + 本部门共享 AI 工位」的白名单态势，但**权限边界不变**：
// 查他人时间轴、对真人发令仍是 403。
func TestOfficeScopeEmployeeSeesDepartmentPeers(t *testing.T) {
	svc, presence, _, _, audit := officeHarness(t)
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventSearchStart, Topic: "考勤",
	})
	ctx := officeCaller(11, "u-lisi", types.TenantRoleViewer)

	scope, err := svc.ResolveScope(ctx, 11, 0)
	require.NoError(t, err)
	// 新的 scope 种类与可见范围标记。
	assert.Equal(t, "department_peer", scope.Kind)
	assert.True(t, scope.PeerVisible, "员工可见本部门同僚")
	// 关键：权限边界仍然 self-only（不能查他人时间轴、不能对真人发令）。
	assert.True(t, scope.SelfOnly, "查他人时间轴/对真人发令仍须拒绝")
	assert.Equal(t, uint64(11), scope.DeptTenantID, "可见范围锁定在自己部门")

	snapshot, err := svc.Presence(ctx, scope)
	require.NoError(t, err)
	// harness 里租户 11 有多个 active 成员：员工现在能看到同僚，不再只有自己。
	assert.Greater(t, len(snapshot.Items), 0, "员工应能看到本部门成员")
	seenSelf := false
	for _, item := range snapshot.Items {
		if item.UserID == "u-lisi" {
			seenSelf = true
		}
	}
	assert.True(t, seenSelf, "本人必须出现在自己的视图里")

	// 权限负对照：查同事时间轴 → 403 + 审计（可见 ≠ 可查）。
	_, err = svc.Timeline(ctx, scope, "u-dept-admin")
	require.Error(t, err, "an employee must not read a colleague's timeline")
	assert.ErrorIs(t, err, ErrOfficeForbidden)
	assert.Contains(t, audit.actions(), "rbac.access_denied")
}

// 任务190/A101（决策 2 方案 A）：无部门 / 部门停用 → `scope: "unassigned"`，
// 返回空组织数据的隔离态，不泄露任何部门或同事。
func TestOfficeScopeUnassignedIsolation(t *testing.T) {
	t.Run("部门已停用", func(t *testing.T) {
		svc, _, _, tenants, _ := officeHarness(t)
		// 把研发部停用：其成员等同"无部门"。
		rootID := uint64(1)
		tenants.byID[11] = &types.Tenant{ID: 11, Name: "研发部", Status: "inactive", ParentID: &rootID}

		ctx := officeCaller(11, "u-lisi", types.TenantRoleViewer)
		scope, err := svc.ResolveScope(ctx, 11, 0)
		require.NoError(t, err)
		assert.Equal(t, "unassigned", scope.Kind, "停用部门用户必须是隔离态")
		assert.True(t, scope.Unassigned)

		snapshot, err := svc.Presence(ctx, scope)
		require.NoError(t, err)
		assert.Empty(t, snapshot.Items, "隔离态绝不返回任何部门同事")
		// 零泄露：AI 工位以 items 里的 ai_agent 席位表达，隔离态必须是 0 条。
		for _, item := range snapshot.Items {
			assert.NotEqual(t, types.OfficeSeatKindAIAgent, item.SeatKind,
				"隔离态不得返回任何共享 AI 工位")
		}
	})

	t.Run("租户不存在（已删除）", func(t *testing.T) {
		svc, _, _, tenants, _ := officeHarness(t)
		delete(tenants.byID, 11)

		ctx := officeCaller(11, "u-lisi", types.TenantRoleViewer)
		scope, err := svc.ResolveScope(ctx, 11, 0)
		require.NoError(t, err)
		assert.Equal(t, "unassigned", scope.Kind)

		snapshot, err := svc.Presence(ctx, scope)
		require.NoError(t, err)
		assert.Empty(t, snapshot.Items)
	})

	t.Run("负对照：正常部门不是隔离态", func(t *testing.T) {
		svc, _, _, _, _ := officeHarness(t)
		ctx := officeCaller(11, "u-lisi", types.TenantRoleViewer)
		scope, err := svc.ResolveScope(ctx, 11, 0)
		require.NoError(t, err)
		assert.NotEqual(t, "unassigned", scope.Kind, "正常部门用户不得被误判为隔离态")
	})
}

// A91③：路径租户与调用者不匹配 → 403。
func TestOfficeScopeTenantMismatchForbidden(t *testing.T) {
	svc, _, _, _, audit := officeHarness(t)
	// 租户 11 的部门管理员请求 /tenants/12/office/presence。
	ctx := officeCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	_, err := svc.ResolveScope(ctx, 12, 0)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrOfficeForbidden)
	assert.Contains(t, audit.actions(), "rbac.access_denied")
}

// A91④：隐私铁律——注入特征串，JSON 载荷 0 处出现。
//
// 这是本任务最重要的一条：即使业务侧把原始提问/个人库名塞进 Topic，
// 出网载荷也不能带出来。
func TestOfficePresenceNeverLeaksRawText(t *testing.T) {
	svc, presence, _, _, _ := officeHarness(t)

	const (
		secretPrompt = "SECRET_PROMPT_XYZ"
		privateVault = "MyPrivateVault"
		secretQuoted = `请总结「SECRET_PROMPT_XYZ 的完整原文」`
	)
	// 三种注入形态：裸串、个人库名、带引号的整句原文。
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventSearchStart,
		Topic: secretPrompt + " 的年假政策",
	})
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-dept-admin", TenantID: 11, Kind: types.PresenceEventDraftStart,
		Topic: privateVault,
	})
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-market", TenantID: 12, Kind: types.PresenceEventQueryStart,
		Topic: secretQuoted,
	})

	ctx := officeCaller(1, "u-root-owner", types.TenantRoleOwner)
	scope, err := svc.ResolveScope(ctx, 1, 0)
	require.NoError(t, err)

	snapshot, err := svc.Presence(ctx, scope)
	require.NoError(t, err)
	presenceJSON, err := json.Marshal(snapshot)
	require.NoError(t, err)
	presenceText := string(presenceJSON)
	for _, needle := range []string{secretPrompt, privateVault, "完整原文"} {
		assert.NotContains(t, presenceText, needle,
			"/presence must never contain %q", needle)
	}
	// 白名单字段也不该出现「原文类」键名。
	for _, forbiddenKey := range []string{`"prompt"`, `"answer"`, `"content"`, `"personal_kb_name"`} {
		assert.NotContains(t, presenceText, forbiddenKey,
			"/presence must not expose key %s", forbiddenKey)
	}

	// 时间轴同样零泄露。
	timeline, err := svc.Timeline(ctx, scope, "u-lisi")
	require.NoError(t, err)
	timelineJSON, err := json.Marshal(timeline)
	require.NoError(t, err)
	timelineText := string(timelineJSON)
	for _, needle := range []string{secretPrompt, privateVault, "完整原文"} {
		assert.NotContains(t, timelineText, needle,
			"/timeline must never contain %q", needle)
	}
	for _, forbiddenKey := range []string{`"prompt"`, `"answer"`, `"content"`, `"personal_kb_name"`} {
		assert.NotContains(t, timelineText, forbiddenKey)
	}
	// 证明「不是全空导致的假阴性」：另起一条**自然语言**主题，
	// 它必须原样出现在看板上（脱敏不该把正常主题也吃掉）。
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventSearchStart, Topic: "年假政策查询",
	})
	cleanSnapshot, err := svc.Presence(ctx, scope)
	require.NoError(t, err)
	cleanJSON, err := json.Marshal(cleanSnapshot)
	require.NoError(t, err)
	assert.Contains(t, string(cleanJSON), "年假政策查询",
		"a plain natural-language topic must survive sanitisation")
}

// 任务182/A93 实测缺陷回归：一个人跨两个部门时，公司视图只能给一个工位。
//
// 原实现按 (tenant_id, user_id) 去重，`admin@t1` 同时是 tenant 1 与 12 的成员，
// 于是 3D 办公室里同一个人出现了两个工位、两块铭牌、两台显示器。
// 办公室是「一人一工位」，去重键必须是 user_id。
func TestOfficePresenceDeduplicatesMemberAcrossDepartments(t *testing.T) {
	svc, presence, members, _, _ := officeHarness(t)
	// 让 u-lisi 同时成为根租户与市场部成员（兼任场景）。
	members.byTenant[1] = append(members.byTenant[1], &types.TenantMember{
		UserID: "u-lisi", TenantID: 1, Role: types.TenantRoleViewer,
		Status: types.TenantMemberStatusActive,
	})
	members.byTenant[12] = append(members.byTenant[12], &types.TenantMember{
		UserID: "u-lisi", TenantID: 12, Role: types.TenantRoleViewer,
		Status: types.TenantMemberStatusActive,
	})
	presence.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-lisi", TenantID: 11, Kind: types.PresenceEventDraftStart, Topic: "季度报告",
	})

	ctx := officeCaller(1, "u-root-owner", types.TenantRoleOwner)
	scope, err := svc.ResolveScope(ctx, 1, 0)
	require.NoError(t, err)
	snapshot, err := svc.Presence(ctx, scope)
	require.NoError(t, err)

	seen := map[string]int{}
	for _, item := range snapshot.Items {
		seen[item.UserID] += 1
	}
	for userID, count := range seen {
		assert.Equal(t, 1, count, "%s must occupy exactly one workstation, got %d", userID, count)
	}
	assert.Equal(t, len(seen), snapshot.TotalMembers,
		"total_members must equal distinct people, not member rows")
}

// 脱敏函数的单元级守卫：引号整句被剥离、敏感词整体打码、超长按 rune 截断。
func TestSanitizePresenceTopic(t *testing.T) {
	// 引号整句剥离。
	got := sanitizePresenceTopic(`帮我总结「这里是一段很长的原文引用内容」的要点`)
	assert.NotContains(t, got, "这里是一段很长的原文引用内容")
	assert.Contains(t, got, "帮我总结")

	// 敏感词整体打码（不保留片段）。
	got = sanitizePresenceTopic("查询 数据库密码 配置")
	assert.Equal(t, "涉密内容（已脱敏）", got)

	// 超长按 rune 截断且带省略号（不切碎多字节字符）。
	long := strings.Repeat("制度", 40) // 80 rune
	got = sanitizePresenceTopic(long)
	assert.LessOrEqual(t, len([]rune(got)), types.OfficePresenceTopicMaxRunes+1)
	assert.True(t, strings.HasSuffix(got, "…"))

	// 控制字符被清除。
	assert.NotContains(t, sanitizePresenceTopic("a\nb\tc"), "\n")
}

// 7 种状态映射与看板短标题。
func TestOfficeStatusMapping(t *testing.T) {
	cases := map[types.OfficePresenceEventKind]types.OfficePresenceStatus{
		types.PresenceEventSearchStart:   types.OfficeStatusSearchingKB,
		types.PresenceEventDraftStart:    types.OfficeStatusDrafting,
		types.PresenceEventQueryStart:    types.OfficeStatusQueryingData,
		types.PresenceEventImageStart:    types.OfficeStatusGeneratingImage,
		types.PresenceEventApprovalStart: types.OfficeStatusWaitingApproval,
		types.PresenceEventError:         types.OfficeStatusError,
		types.PresenceEventSearchEnd:     types.OfficeStatusIdle,
	}
	for kind, want := range cases {
		assert.Equal(t, want, types.OfficeStatusFromKind(kind), "kind=%s", kind)
	}
	// 每个状态都有非空短标题。
	for _, status := range []types.OfficePresenceStatus{
		types.OfficeStatusIdle, types.OfficeStatusSearchingKB, types.OfficeStatusDrafting,
		types.OfficeStatusQueryingData, types.OfficeStatusGeneratingImage,
		types.OfficeStatusWaitingApproval, types.OfficeStatusError,
	} {
		badge := types.OfficeBadgeFor(status)
		assert.NotEmpty(t, badge)
		assert.LessOrEqual(t, len([]rune(badge)), types.OfficeScreenBadgeMaxRunes)
	}
}

// 状态 TTL：超过时限读时自动回落 idle。
func TestOfficePresenceTTLFallsBackToIdle(t *testing.T) {
	agg := NewTeamPresenceAggregatorForContainer()
	base := time.Now()
	agg.now = func() time.Time { return base }
	agg.Report(context.Background(), types.OfficePresenceReport{
		UserID: "u-1", TenantID: 11, Kind: types.PresenceEventSearchStart, Topic: "制度",
	})
	// TTL 内仍是检索中。
	item := agg.SnapshotFor(11, "u-1", base.Add(time.Minute))
	assert.Equal(t, types.OfficeStatusSearchingKB, item.Status)

	// 超时后回落 idle，且不再展示上一个任务的脱敏主题。
	item = agg.SnapshotFor(11, "u-1", base.Add(10*time.Minute))
	assert.Equal(t, types.OfficeStatusIdle, item.Status)
	assert.Empty(t, item.TopicLabel, "an idle employee must not show a stale topic")
}

// SSE：单用户 ≤3 路，注销后计数归零（断线清理）。
func TestOfficePresenceStreamLimitAndCleanup(t *testing.T) {
	agg := NewTeamPresenceAggregatorForContainer()
	subs := make([]*PresenceSubscriber, 0, 4)
	for i := 0; i < 3; i++ {
		sub := agg.Subscribe(11, "u-1")
		require.NotNil(t, sub, "connection %d must be accepted", i+1)
		subs = append(subs, sub)
	}
	// 第 4 路必须被拒（返回 nil → handler 回 429）。
	assert.Nil(t, agg.Subscribe(11, "u-1"), "a 4th concurrent stream must be rejected")
	assert.Equal(t, 3, agg.SubscriberCount(11, "u-1"))

	// 注销一路后可以再连。
	agg.Unsubscribe(subs[0])
	assert.Equal(t, 2, agg.SubscriberCount(11, "u-1"))
	fresh := agg.Subscribe(11, "u-1")
	require.NotNil(t, fresh)
	agg.Unsubscribe(fresh)

	// 全部注销后计数清零（不泄漏）。
	agg.Unsubscribe(subs[1])
	agg.Unsubscribe(subs[2])
	assert.Equal(t, 0, agg.SubscriberCount(11, "u-1"))
}

// SSE：并发订阅/推送/注销在 -race 下无竞态。
func TestOfficePresenceStreamConcurrentRace(t *testing.T) {
	agg := NewTeamPresenceAggregatorForContainer()
	var wg sync.WaitGroup
	stop := make(chan struct{})

	// 生产者：持续上报。
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				agg.Report(context.Background(), types.OfficePresenceReport{
					UserID: "u-race", TenantID: 11,
					Kind: types.PresenceEventSearchStart, Topic: "并发测试",
				})
			}
		}
	}()

	// 消费者：反复订阅、读信号、注销。
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				sub := agg.Subscribe(11, "u-race")
				if sub == nil {
					continue
				}
				select {
				case <-sub.Ch:
				case <-time.After(5 * time.Millisecond):
				}
				agg.SnapshotFor(11, "u-race", time.Now())
				agg.Unsubscribe(sub)
			}
		}()
	}

	// 让并发跑一小会儿再收尾。
	time.Sleep(60 * time.Millisecond)
	close(stop)
	wg.Wait()
	// 收尾后计数必须为 0（没有订阅者泄漏）。
	assert.Equal(t, 0, agg.SubscriberCount(11, "u-race"))
}

// 时间轴计数：今日与近 7 日分别累计，产出分类正确。
func TestOfficeTimelineCounters(t *testing.T) {
	agg := NewTeamPresenceAggregatorForContainer()
	// 基准固定为「当天中午」而不是 time.Now()：-1h / -2h 的事件必须落在同一天，
	// 否则在 00:00–02:00 之间跑测试会跨过午夜，「今日计数」随机变成 0。
	nowLocal := time.Now()
	base := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 12, 0, 0, 0, nowLocal.Location())
	agg.now = func() time.Time { return base }

	reports := []types.OfficePresenceReport{
		{UserID: "u-1", TenantID: 11, Kind: types.PresenceEventSearchStart, Topic: "A", At: base.Add(-time.Hour)},
		{UserID: "u-1", TenantID: 11, Kind: types.PresenceEventDraftStart, Topic: "B", At: base.Add(-2 * time.Hour)},
		{UserID: "u-1", TenantID: 11, Kind: types.PresenceEventQueryStart, Topic: "C", At: base.Add(-3 * 24 * time.Hour)},
		{UserID: "u-1", TenantID: 11, Kind: types.PresenceEventImageStart, Topic: "D", At: base.Add(-6 * 24 * time.Hour)},
	}
	for _, r := range reports {
		agg.Report(context.Background(), r)
	}
	events, counters := agg.TimelineFor(11, "u-1", base)
	assert.Len(t, events, 4)
	assert.Equal(t, 2, counters.TodayEvents, "only the last-hour events are today")
	assert.Equal(t, 4, counters.WeekEvents, "all four are within 7 days")
	assert.Equal(t, 1, counters.TodaySearches)
	assert.Equal(t, 1, counters.WeekQueries)
	assert.Equal(t, 1, counters.WeekImages)
	// 倒序：最新事件在最前。
	require.NotEmpty(t, events)
	assert.Equal(t, "search", events[0].Kind)
}
