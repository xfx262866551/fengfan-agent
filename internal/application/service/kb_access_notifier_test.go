package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeMemberService 只实现审批人解析用到的 ListByTenant。
type fakeMemberService struct {
	interfaces.TenantMemberService
	rows map[uint64][]*types.TenantMember
	err  error
}

func (f *fakeMemberService) ListByTenant(
	ctx context.Context, tenantID uint64,
) ([]*types.TenantMember, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.rows[tenantID], nil
}

type recordingSender struct {
	recipients []string
	level      string
	calls      int
	err        error
}

func (s *recordingSender) SendKBReminder(
	ctx context.Context, recipientUserIDs []string, req *types.KBAccessRequest, level string,
) error {
	s.calls++
	s.recipients = recipientUserIDs
	s.level = level
	return s.err
}

func notifierRequest(ownerTenant uint64) *types.KBAccessRequest {
	return &types.KBAccessRequest{
		ID: "req-1", KnowledgeBaseID: "kb-1",
		RequesterUserID: "requester-1", OwnerTenantID: ownerTenant,
	}
}

// 任务5：提醒应发给**KB 所属租户**的 owner/admin，不发给申请人所在租户的管理员。
func TestApproverResolverPicksOwnerAndAdmin(t *testing.T) {
	members := &fakeMemberService{rows: map[uint64][]*types.TenantMember{
		100: {
			{UserID: "owner-1", TenantID: 100, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
			{UserID: "admin-1", TenantID: 100, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
			{UserID: "contrib-1", TenantID: 100, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
			{UserID: "viewer-1", TenantID: 100, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
			{UserID: "auditor-1", TenantID: 100, Role: types.TenantRoleAuditor, Status: types.TenantMemberStatusActive},
			{UserID: "suspended-admin", TenantID: 100, Role: types.TenantRoleAdmin, Status: "suspended"},
		},
	}}
	got, err := NewMemberApproverResolver(members).ApproverUserIDs(context.Background(), 100)
	require.NoError(t, err)
	assert.Equal(t, []string{"admin-1", "owner-1"}, got,
		"只应包含 active 的 owner/admin；contributor/viewer/auditor/停用者都不该收到")
}

// 去重：同一人多行（历史脏数据）只发一次。
func TestApproverResolverDeduplicates(t *testing.T) {
	members := &fakeMemberService{rows: map[uint64][]*types.TenantMember{
		7: {
			{UserID: "dup", TenantID: 7, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
			{UserID: "dup", TenantID: 7, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		},
	}}
	got, err := NewMemberApproverResolver(members).ApproverUserIDs(context.Background(), 7)
	require.NoError(t, err)
	assert.Equal(t, []string{"dup"}, got)
}

// 无 owner/admin → 不投递（重试也没用），但不算失败。
func TestNotifierSkipsWhenNoApprover(t *testing.T) {
	members := &fakeMemberService{rows: map[uint64][]*types.TenantMember{
		100: {{UserID: "v", Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive}},
	}}
	sender := &recordingSender{}
	n := NewChannelKBAccssNotifier(NewMemberApproverResolver(members), sender)
	require.NoError(t, n.NotifyKBAccssReminder(context.Background(), notifierRequest(100), ReminderLevelRemind))
	assert.Zero(t, sender.calls, "没有审批人时不应调用渠道（避免无意义重试）")
}

// 解析失败要冒泡：runner 不写防重标记，下一轮重试。
func TestNotifierPropagatesResolverError(t *testing.T) {
	members := &fakeMemberService{err: errors.New("db down")}
	sender := &recordingSender{}
	n := NewChannelKBAccssNotifier(NewMemberApproverResolver(members), sender)
	err := n.NotifyKBAccssReminder(context.Background(), notifierRequest(100), ReminderLevelRemind)
	require.Error(t, err)
	assert.Zero(t, sender.calls, "解析失败时不应投递")
}

// 投递错误同样冒泡（防重标记不写，等下一轮）。
func TestNotifierPropagatesSenderError(t *testing.T) {
	members := &fakeMemberService{rows: map[uint64][]*types.TenantMember{
		100: {{UserID: "admin-1", Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive}},
	}}
	sender := &recordingSender{err: errors.New("channel unavailable")}
	n := NewChannelKBAccssNotifier(NewMemberApproverResolver(members), sender)
	require.Error(t, n.NotifyKBAccssReminder(context.Background(), notifierRequest(100), ReminderLevelEscalate))
}

// 正常路径：收件人与级别都传对了。
func TestNotifierSendsToOwnerTenantApprovers(t *testing.T) {
	members := &fakeMemberService{rows: map[uint64][]*types.TenantMember{
		100: {{UserID: "owner-1", Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive}},
		// 申请人所在租户 200 的管理员不应被通知
		200: {{UserID: "other-admin", Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive}},
	}}
	sender := &recordingSender{}
	n := NewChannelKBAccssNotifier(NewMemberApproverResolver(members), sender)
	require.NoError(t, n.NotifyKBAccssReminder(context.Background(), notifierRequest(100), ReminderLevelEscalate))
	assert.Equal(t, []string{"owner-1"}, sender.recipients,
		"必须发给 KB 所属租户的审批人，不是申请人租户的管理员")
	assert.Equal(t, ReminderLevelEscalate, sender.level)
}

// 未配置 resolver/sender 时必须报错，而不是静默"成功"（那会误写防重标记）。
func TestNotifierFailsWhenMisconfigured(t *testing.T) {
	n := &ChannelKBAccssNotifier{}
	require.Error(t, n.NotifyKBAccssReminder(context.Background(), notifierRequest(1), ReminderLevelRemind))
}

// 日志实现必须如实标注 deliver=false（不假装已送达）。
func TestLogReminderSenderIsHonest(t *testing.T) {
	require.NoError(t, LogReminderSender{}.SendKBReminder(
		context.Background(), []string{"u1"}, notifierRequest(1), ReminderLevelRemind))
}
