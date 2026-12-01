package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务181/A92 返工 P1-5②：IM 批示卡的**端到端**回调链路。
//
// 与 directive_im_notifier_test.go 的分工：
//   - 那边测 ApplyIMCallback 的业务语义（冒充 403、状态机、卡片不带正文）；
//   - 这里把 IMApprovalCardService 接上，走**真实的**「已验签回执 → 业务推进」
//     链路：executeBusinessApproval 的 supervisor_directive 分支。
//
// 四步验签本身与 action_nonce 一次性消费已有既有用例覆盖
//（im_approval_card_service_test.go）。这里专门守一件此前不成立的事：
// **批示卡的回执分支确实存在**（返工前 default 分支直接 ErrApprovalBadRequest，
// 员工点了卡片也不会推进状态）。

// directiveCardHarness 建一条「IMApprovalCardService + 指令服务」的最小链路。
func directiveCardHarness(t *testing.T) (
	*IMApprovalCardService, *SupervisorDirectiveService, *approvalTestSender,
) {
	t.Helper()

	// 指令侧：独立的 sqlite（只迁移指令两张表，避免与外层共享连接）。
	dirDB, err := gorm.Open(sqlite.Open("file:"+t.Name()+"-dir?mode=memory&cache=shared"),
		&gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := dirDB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, dirDB.AutoMigrate(&types.SupervisorDirective{}, &types.DirectiveEvent{}))

	members := &directiveMemberStub{
		byTenant: map[uint64][]*types.TenantMember{
			11: {
				{UserID: "u-dept-admin", TenantID: 11, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
				{UserID: "emp-1", TenantID: 11, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
			},
		},
		byKey: map[string]*types.TenantMember{},
	}
	for _, rows := range members.byTenant {
		for _, m := range rows {
			members.byKey[omKey(m.UserID, m.TenantID)] = m
		}
	}
	users := &directiveUserStub{users: map[string]*types.User{
		"u-root-owner": {ID: "u-root-owner", Username: "公司管理员", TenantID: 1, IsActive: true},
		"u-dept-admin": {ID: "u-dept-admin", Username: "张三", TenantID: 11, IsActive: true},
		"emp-1":        {ID: "emp-1", Username: "员工张三", TenantID: 11, IsActive: true},
	}}
	notifier := &directiveNotifierStub{}
	directives := &SupervisorDirectiveService{
		repo:    repository.NewSupervisorDirectiveRepository(dirDB),
		gate:    members,
		users:   users,
		tenants: &directiveTenantStub{root: &types.Tenant{ID: 1, Name: "风帆科技", Status: "active"}},
		limiter: &directiveLimiterStub{},
		notify:  notifier,
		audit:   &directiveAuditRecorder{},
		now:     time.Now,
	}

	// IM 侧：复用既有审批卡测试夹具（它已带身份映射与签名密钥）。
	h := newApprovalTestHarness(t)
	// 让渠道探测看到一个「已配置」的钉钉渠道，卡片才会落 im_approval_cards 行。
	// 这是测试夹具的既有写法（见 im_approval_card_service_test.go）。
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", h.secret)
	cardSvc := h.svc.WithDirectiveService(directives)
	return cardSvc, directives, h.sender
}

// 员工在 IM 卡片上点「知悉」→ 指令从 delivered 推进到 read。
func TestSupervisorDirectiveCardCallbackAdvancesState(t *testing.T) {
	cardSvc, directives, _ := directiveCardHarness(t)
	ctx := context.Background()

	// 张三（部门管理员）给李四发令。
	rows, err := directives.CreateDirective(
		directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin),
		types.DirectiveCreateInput{
			TargetUserID: "emp-1", DirectiveType: types.DirectiveTypeInstruct,
			Title: "季度整改", Content: "正文不应出现在卡片里",
		})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	id := rows[0].ID

	// 投递一张批示卡（这一步只落 im_approval_cards 行 + 异步推送）。
	require.NoError(t, cardSvc.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
		ApprovalType: types.IMApprovalTypeSupervisorDirective,
		BusinessID:   id,
		TenantID:     11,
		Title:        "上级批示",
		Summary:      "上级批示：季度整改",
	}))
	cardSvc.WaitDeliveries()

	var card types.IMApprovalCard
	require.NoError(t, cardSvc.db.
		Where("approval_type = ? AND business_id = ?", types.IMApprovalTypeSupervisorDirective, id).
		First(&card).Error)

	// 李四点「知悉」——走真实四步验签 + nonce 消费 + 业务分支。
	res, err := cardSvc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq("t159-dingtalk-secret-key", "dt-emp1", card.ActionNonce, "approve", time.Now().UTC()))
	require.NoError(t, err, "a verified directive card callback must reach the business branch")
	require.Equal(t, "emp-1", res.ActorUserID)

	got, err := directives.repo.GetDirective(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusRead, got.Status,
		"the employee's IM receipt must advance the directive state machine")

	// 事件流水里能看到这次 IM 回执（channel 是 dingtalk，不是 web_sse）。
	evts, err := directives.repo.ListEvents(ctx, id)
	require.NoError(t, err)
	found := false
	for _, e := range evts {
		if e.EventType == string(types.DirectiveStatusRead) && e.Channel == types.DirectiveChannelDingTalk {
			found = true
		}
	}
	assert.True(t, found, "the event trail must record the IM read receipt with its channel")

	// 重放同一个 nonce → 已被消费，明确拒绝。
	_, err = cardSvc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq("t159-dingtalk-secret-key", "dt-emp1", card.ActionNonce, "approve", time.Now().UTC()))
	require.ErrorIs(t, err, ErrApprovalAlreadyConsumed,
		"replaying the same action_nonce must be rejected")
}

// 验签失败（签名/时间戳不对）→ 不进入业务分支，指令状态不变。
func TestSupervisorDirectiveCardCallbackRejectsForgedSignature(t *testing.T) {
	cardSvc, directives, _ := directiveCardHarness(t)
	ctx := context.Background()

	rows, err := directives.CreateDirective(
		directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin),
		types.DirectiveCreateInput{
			TargetUserID: "emp-1", DirectiveType: types.DirectiveTypeInstruct,
			Title: "验签失败用例", Content: "正文",
		})
	require.NoError(t, err)
	id := rows[0].ID

	require.NoError(t, cardSvc.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
		ApprovalType: types.IMApprovalTypeSupervisorDirective,
		BusinessID:   id, TenantID: 11, Title: "上级批示", Summary: "上级批示：验签失败用例",
	}))
	cardSvc.WaitDeliveries()

	var card types.IMApprovalCard
	require.NoError(t, cardSvc.db.
		Where("approval_type = ? AND business_id = ?", types.IMApprovalTypeSupervisorDirective, id).
		First(&card).Error)

	// 用错误密钥签名。
	_, err = cardSvc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq("wrong-secret-key", "dt-emp1", card.ActionNonce, "approve", time.Now().UTC()))
	require.Error(t, err, "a forged signature must be rejected before the business branch")

	got, err := directives.repo.GetDirective(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusDelivered, got.Status,
		"a rejected callback must not move the directive")

	// nonce 未被消费：真正的签名仍然可用。
	_, err = cardSvc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq("t159-dingtalk-secret-key", "dt-emp1", card.ActionNonce, "approve", time.Now().UTC()))
	require.NoError(t, err, "a rejected forgery must not burn the nonce")
}

// 冒充他人：合法的外部身份，但不是收件人 → 403，指令不推进。
func TestSupervisorDirectiveCardCallbackRejectsImpersonation(t *testing.T) {
	cardSvc, directives, _ := directiveCardHarness(t)
	ctx := context.Background()

	rows, err := directives.CreateDirective(
		directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin),
		types.DirectiveCreateInput{
			TargetUserID: "emp-1", DirectiveType: types.DirectiveTypeInstruct,
			Title: "冒充用例", Content: "正文",
		})
	require.NoError(t, err)
	id := rows[0].ID

	require.NoError(t, cardSvc.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
		ApprovalType: types.IMApprovalTypeSupervisorDirective,
		BusinessID:   id, TenantID: 11, Title: "上级批示", Summary: "上级批示：冒充用例",
	}))
	cardSvc.WaitDeliveries()

	var card types.IMApprovalCard
	require.NoError(t, cardSvc.db.
		Where("approval_type = ? AND business_id = ?", types.IMApprovalTypeSupervisorDirective, id).
		First(&card).Error)

	// dt-mgr11 是部门 11 的管理员（有活跃成员行、验签通过），但不是收件人。
	_, err = cardSvc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq("t159-dingtalk-secret-key", "dt-mgr11", card.ActionNonce, "approve", time.Now().UTC()))
	require.Error(t, err, "only the recipient may confirm the directive card")

	got, err := directives.repo.GetDirective(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusDelivered, got.Status,
		"an impersonated receipt must not move the directive")
}

// 「拒绝」不是批示卡的合法动作（指令只有知悉/回复，没有否决语义）。
func TestSupervisorDirectiveCardCallbackRejectsRejectDecision(t *testing.T) {
	cardSvc, directives, _ := directiveCardHarness(t)
	ctx := context.Background()

	rows, err := directives.CreateDirective(
		directiveCaller(11, "u-dept-admin", types.TenantRoleAdmin),
		types.DirectiveCreateInput{
			TargetUserID: "emp-1", DirectiveType: types.DirectiveTypeInstruct,
			Title: "否决语义", Content: "正文",
		})
	require.NoError(t, err)
	id := rows[0].ID

	require.NoError(t, cardSvc.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
		ApprovalType: types.IMApprovalTypeSupervisorDirective,
		BusinessID:   id, TenantID: 11, Title: "上级批示", Summary: "上级批示：否决语义",
	}))
	cardSvc.WaitDeliveries()

	var card types.IMApprovalCard
	require.NoError(t, cardSvc.db.
		Where("approval_type = ? AND business_id = ?", types.IMApprovalTypeSupervisorDirective, id).
		First(&card).Error)

	_, err = cardSvc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq("t159-dingtalk-secret-key", "dt-emp1", card.ActionNonce, "reject", time.Now().UTC()))
	require.Error(t, err, "a directive card has no reject semantics")

	got, err := directives.repo.GetDirective(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, types.DirectiveStatusDelivered, got.Status)
}
