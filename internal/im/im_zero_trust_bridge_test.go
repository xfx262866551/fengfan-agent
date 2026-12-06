package im

import (
	"context"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type memIMExternalIdentityRepo struct {
	interfaces.ExternalIdentityRepository
	mu   sync.RWMutex
	rows map[string]*types.ExternalIdentity
}

func (r *memIMExternalIdentityRepo) FindByExternalUserID(_ context.Context, source, externalUserID string) (*types.ExternalIdentity, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.rows[source+":"+externalUserID], nil
}

type memIMUserRepo struct {
	interfaces.UserRepository
	mu    sync.RWMutex
	users map[string]*types.User
}

func (r *memIMUserRepo) GetUserByID(_ context.Context, id string) (*types.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if u, ok := r.users[id]; ok {
		cp := *u
		return &cp, nil
	}
	return nil, nil
}

type memIMMemberRepo struct {
	interfaces.TenantMemberRepository
	mu      sync.RWMutex
	members map[string][]*types.TenantMember
}

func (r *memIMMemberRepo) ListByUser(_ context.Context, userID string) ([]*types.TenantMember, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	src := r.members[userID]
	out := make([]*types.TenantMember, 0, len(src))
	for _, m := range src {
		cp := *m
		out = append(out, &cp)
	}
	return out, nil
}

type memIMTenantRepo struct {
	interfaces.TenantRepository
	mu      sync.RWMutex
	tenants map[uint64]*types.Tenant
	rootID  uint64
}

func (r *memIMTenantRepo) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if t, ok := r.tenants[id]; ok {
		cp := *t
		return &cp, nil
	}
	return nil, nil
}

func (r *memIMTenantRepo) GetTenantsByIDs(_ context.Context, ids []uint64) (map[uint64]*types.Tenant, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[uint64]*types.Tenant, len(ids))
	for _, id := range ids {
		if t, ok := r.tenants[id]; ok {
			cp := *t
			out[id] = &cp
		}
	}
	return out, nil
}

func (r *memIMTenantRepo) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if t, ok := r.tenants[r.rootID]; ok {
		cp := *t
		return &cp, nil
	}
	return nil, nil
}

type memIMSettingService struct {
	interfaces.SystemSettingService
	mu        sync.RWMutex
	zeroTrust bool
}

func (s *memIMSettingService) GetBool(_ context.Context, key, _ string, def bool) bool {
	if key == types.IMZeroTrustSettingKey {
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.zeroTrust
	}
	return def
}

func TestIMZeroTrustBridgeRealTimeDepartmentAndRoleMatrix(t *testing.T) {
	rootID := uint64(1)
	identities := &memIMExternalIdentityRepo{
		rows: map[string]*types.ExternalIdentity{
			"dingtalk:dt-admin":      {Source: "dingtalk", ExternalUserID: "dt-admin", UserID: "u-admin"},
			"dingtalk:dt-rd-emp":     {Source: "dingtalk", ExternalUserID: "dt-rd-emp", UserID: "u-rd-emp"},
			"feishu:fs-fin-emp":      {Source: "feishu", ExternalUserID: "fs-fin-emp", UserID: "u-fin-emp"},
			"wecom:wc-unassigned":    {Source: "wecom", ExternalUserID: "wc-unassigned", UserID: "u-unassigned"},
			"dingtalk:dt-frozen-emp": {Source: "dingtalk", ExternalUserID: "dt-frozen-emp", UserID: "u-frozen"},
		},
	}
	users := &memIMUserRepo{
		users: map[string]*types.User{
			"u-admin":      {ID: "u-admin", IsActive: true, IsSystemAdmin: true},
			"u-rd-emp":     {ID: "u-rd-emp", IsActive: true},
			"u-fin-emp":    {ID: "u-fin-emp", IsActive: true},
			"u-unassigned": {ID: "u-unassigned", IsActive: true},
			"u-frozen":     {ID: "u-frozen", IsActive: true},
		},
	}
	members := &memIMMemberRepo{
		members: map[string][]*types.TenantMember{
			"u-admin":   {{UserID: "u-admin", TenantID: 1, Role: types.TenantRoleOwner}},
			"u-rd-emp":  {{UserID: "u-rd-emp", TenantID: 11, Role: types.TenantRoleViewer}},
			"u-fin-emp": {{UserID: "u-fin-emp", TenantID: 12, Role: types.TenantRoleContributor}},
			"u-frozen":  {{UserID: "u-frozen", TenantID: 13, Role: types.TenantRoleViewer}},
		},
	}
	tenants := &memIMTenantRepo{
		rootID: rootID,
		tenants: map[uint64]*types.Tenant{
			1:  {ID: 1, Name: "风帆总公司", Status: types.DepartmentStatusActive},
			11: {ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive},
			12: {ID: 12, Name: "财务部", ParentID: &rootID, Status: types.DepartmentStatusActive},
			13: {ID: 13, Name: "已停用旧事业部", ParentID: &rootID, Status: types.DepartmentStatusDisabled},
		},
	}
	settings := &memIMSettingService{zeroTrust: true}

	bridge := NewEnterpriseIdentityBridge(identities, users, members, tenants, settings)
	ctx := context.Background()

	rootCh := &IMChannel{ID: "ch-root", TenantID: 1, Platform: "dingtalk"}
	rdCh := &IMChannel{ID: "ch-rd", TenantID: 11, Platform: "dingtalk"}
	finCh := &IMChannel{ID: "ch-fin", TenantID: 12, Platform: "feishu"}
	frozenCh := &IMChannel{ID: "ch-frozen", TenantID: 13, Platform: "dingtalk"}

	// 1. 未绑定外部成员 → 拒绝 unmapped_identity
	res := bridge.ResolveCaller(ctx, rootCh, &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-outsider"})
	assert.False(t, res.Allowed)
	assert.Equal(t, IMDenyUnmappedIdentity, res.DenyReason)

	// 2. 无部门用户 → 拒绝 no_active_department（同时验证 wxwork -> wecom 平台名归一）
	res = bridge.ResolveCaller(ctx, rootCh, &IncomingMessage{Platform: "wxwork", UserID: "wc-unassigned"})
	assert.False(t, res.Allowed)
	assert.Equal(t, IMDenyNoActiveDepartment, res.DenyReason)

	// 3. 所属部门已停用冻结 → 拒绝 department_frozen
	res = bridge.ResolveCaller(ctx, rootCh, &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-frozen-emp"})
	assert.False(t, res.Allowed)
	assert.Equal(t, IMDenyDepartmentFrozen, res.DenyReason)

	// 4. 研发部普通员工（Viewer）在研发机器人 & 总公司机器人均实时拿到真实部门(11)与真实角色(viewer)
	res = bridge.ResolveCaller(ctx, rdCh, &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-rd-emp"})
	require.True(t, res.Allowed)
	assert.Equal(t, uint64(11), res.TenantID)
	assert.Equal(t, types.TenantRoleViewer, res.Role)

	res = bridge.ResolveCaller(ctx, rootCh, &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-rd-emp"})
	require.True(t, res.Allowed)
	assert.Equal(t, uint64(11), res.TenantID)
	assert.Equal(t, types.TenantRoleViewer, res.Role)

	// 5. 研发部员工越权调用财务部专属机器人 → 拒绝 cross_department_channel
	res = bridge.ResolveCaller(ctx, finCh, &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-rd-emp"})
	assert.False(t, res.Allowed)
	assert.Equal(t, IMDenyCrossDepartmentChannel, res.DenyReason)

	// 6. 财务部员工通过 lark 别名调用财务部机器人 → 实时拿到真实 Contributor 角色
	res = bridge.ResolveCaller(ctx, finCh, &IncomingMessage{Platform: "lark", UserID: "fs-fin-emp"})
	require.True(t, res.Allowed)
	assert.Equal(t, uint64(12), res.TenantID)
	assert.Equal(t, types.TenantRoleContributor, res.Role)

	// 7. 实时角色晋升 + 调岗 + 离职秒级生效（零缓存滞后）
	members.mu.Lock()
	members.members["u-rd-emp"] = []*types.TenantMember{
		{UserID: "u-rd-emp", TenantID: 12, Role: types.TenantRoleAdmin},
	}
	members.mu.Unlock()

	res = bridge.ResolveCaller(ctx, rootCh, &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-rd-emp"})
	require.True(t, res.Allowed)
	assert.Equal(t, uint64(12), res.TenantID, "department transfer must reflect immediately on next IM message")
	assert.Equal(t, types.TenantRoleAdmin, res.Role, "role promotion must reflect immediately on next IM message")

	// 调离研发部后再次调用原研发部专属机器人立即被拒
	res = bridge.ResolveCaller(ctx, rdCh, &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-rd-emp"})
	assert.False(t, res.Allowed)
	assert.Equal(t, IMDenyCrossDepartmentChannel, res.DenyReason)

	// 员工离职停用（IsActive = false）→ 即使管理员关闭 zeroTrust 开关也绝不放行离职账号
	users.mu.Lock()
	users.users["u-rd-emp"].IsActive = false
	users.mu.Unlock()
	settings.mu.Lock()
	settings.zeroTrust = false
	settings.mu.Unlock()

	res = bridge.ResolveCaller(ctx, rootCh, &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-rd-emp"})
	assert.False(t, res.Allowed)
	assert.Equal(t, IMDenyAccountInactive, res.DenyReason)

	// 8. 公司根管理员巡检停用部门渠道 → 以根租户身份(1, owner)放行，不赋予子部门同租户捷径
	settings.mu.Lock()
	settings.zeroTrust = true
	settings.mu.Unlock()
	res = bridge.ResolveCaller(ctx, frozenCh, &IncomingMessage{Platform: PlatformDingtalk, UserID: "dt-admin"})
	require.True(t, res.Allowed)
	assert.Equal(t, uint64(1), res.TenantID)
	assert.Equal(t, types.TenantRoleOwner, res.Role)
}
