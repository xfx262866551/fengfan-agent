package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/im/approvalcard"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type approvalTestSender struct {
	mu            sync.Mutex
	failCard      bool
	cardCalls     int
	fallbackCalls int
	lastChannels  []string
}

func (s *approvalTestSender) SendInteractiveCard(_ context.Context, ch string, _ types.IMApprovalCardSpec, _ map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cardCalls++
	s.lastChannels = append(s.lastChannels, ch)
	if s.failCard {
		return errors.New("simulated im webhook failure")
	}
	return nil
}

func (s *approvalTestSender) SendPlainTextFallback(_ context.Context, _ string, _ types.IMApprovalCardSpec, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fallbackCalls++
	return nil
}

type imApprovalAuditStub struct {
	interfaces.AuditLogService
	mu   sync.Mutex
	logs []*types.AuditLog
}

func (s *imApprovalAuditStub) Log(_ context.Context, entry *types.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = append(s.logs, entry)
	return nil
}

type approvalTestHarness struct {
	db             *gorm.DB
	svc            *IMApprovalCardService
	orgSvc         interfaces.OrgStructureService
	borrowSvc      interfaces.KBBorrowService
	docWorkflowSvc DocumentWorkflowService
	cardRepo       repository.IMApprovalCardRepository
	auditStub      *imApprovalAuditStub
	sender         *approvalTestSender
	secret         string
}

func newApprovalTestHarness(t *testing.T) *approvalTestHarness {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1) // shared-cache SQLite deterministic concurrent writes

	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.TenantMember{},
		&types.User{},
		&types.ExternalIdentity{},
		&types.DepartmentJoinRequest{},
		&types.KnowledgeBase{},
		&types.KBBorrowRequest{},
		&types.KBBorrowGrant{},
		&types.DocumentWorkflow{},
		&types.DocumentWorkflowVersion{},
		&types.Notification{},
		&types.AuditLog{},
		&types.IMApprovalCard{},
	))

	rootID := uint64(1)
	for _, ten := range []*types.Tenant{
		{ID: 1, Name: "风帆总公司", Status: types.DepartmentStatusActive},
		{ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive},
		{ID: 12, Name: "市场部", ParentID: &rootID, Status: types.DepartmentStatusActive},
	} {
		require.NoError(t, db.Create(ten).Error)
	}

	now := time.Now().UTC()
	for _, u := range []*types.User{
		{ID: "admin-1", Username: "公司管理员", Email: "admin@ff.local", PasswordHash: "x", TenantID: 1, IsActive: true},
		{ID: "dept11-mgr", Username: "部门11主管", Email: "mgr11@ff.local", PasswordHash: "x", TenantID: 11, IsActive: true},
		{ID: "emp-1", Username: "员工张三", Email: "zs@ff.local", PasswordHash: "x", TenantID: 11, IsActive: true},
		{ID: "emp-2", Username: "员工李四", Email: "ls@ff.local", PasswordHash: "x", TenantID: 12, IsActive: true},
		{ID: "newbie-1", Username: "待入部新人", Email: "newbie@ff.local", PasswordHash: "x", TenantID: 1, IsActive: true},
		{ID: "revoked-mgr", Username: "降权主管", Email: "revoked@ff.local", PasswordHash: "x", TenantID: 1, IsActive: true},
		{ID: "offboard-mgr", Username: "离职主管", Email: "off@ff.local", PasswordHash: "x", TenantID: 1, IsActive: false},
	} {
		require.NoError(t, db.Create(u).Error)
	}
	// Ensure offboard-mgr IsActive is false despite GORM default:true
	require.NoError(t, db.Model(&types.User{}).Where("id = ?", "offboard-mgr").Update("is_active", false).Error)

	for _, m := range []*types.TenantMember{
		{UserID: "admin-1", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "dept11-mgr", TenantID: 11, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "emp-1", TenantID: 11, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "emp-2", TenantID: 12, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive, JoinedAt: now},
		// revoked-mgr only has contributor role on company root now
		{UserID: "revoked-mgr", TenantID: 1, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "offboard-mgr", TenantID: 1, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive, JoinedAt: now},
	} {
		require.NoError(t, db.Create(m).Error)
	}

	for _, ext := range []*types.ExternalIdentity{
		{ID: "ext-admin", UserID: "admin-1", Source: "dingtalk", ExternalUserID: "dt-admin"},
		{ID: "ext-mgr11", UserID: "dept11-mgr", Source: "dingtalk", ExternalUserID: "dt-mgr11"},
		{ID: "ext-emp1", UserID: "emp-1", Source: "dingtalk", ExternalUserID: "dt-emp1"},
		{ID: "ext-revoked", UserID: "revoked-mgr", Source: "dingtalk", ExternalUserID: "dt-revoked"},
		{ID: "ext-offboard", UserID: "offboard-mgr", Source: "dingtalk", ExternalUserID: "dt-offboard"},
	} {
		require.NoError(t, db.Create(ext).Error)
	}

	tenantRepo := repository.NewTenantRepository(db)
	memberRepo := repository.NewTenantMemberRepository(db)
	memberSvc := NewTenantMemberService(memberRepo, nil, nil, nil)
	userRepo := repository.NewUserRepository(db)
	identityRepo := repository.NewExternalIdentityRepository(db)
	tenantSvc := NewTenantService(tenantRepo, nil, nil)
	sysSettingsSvc := &orgFlagStub{enabled: true}
	auditStub := &imApprovalAuditStub{}

	orgSvc := NewOrgStructureService(tenantRepo, tenantSvc, memberSvc, sysSettingsSvc, nil, NewUserService(nil, userRepo, nil, tenantSvc, memberSvc, nil), auditStub, db)
	borrowSvc := NewKBBorrowService(db, sysSettingsSvc, memberSvc, tenantRepo, auditStub, nil)
	docRepo := repository.NewDocumentWorkflowRepository(db)
	docSvc := NewDocumentWorkflowService(docRepo, nil, auditStub, tenantSvc)
	cardRepo := repository.NewIMApprovalCardRepository(db)

	secret := "t159-dingtalk-secret-key"
	sender := &approvalTestSender{}
	svc := NewIMApprovalCardService(db, cardRepo, identityRepo, userRepo, tenantRepo, memberSvc, orgSvc, borrowSvc, docSvc, auditStub).
		WithSecretResolver(func(_ context.Context, ch string) (approvalcard.ApprovalChannelSecrets, error) {
			if ch == types.IMApprovalChannelDingTalk {
				return approvalcard.ApprovalChannelSecrets{DingTalkSecret: secret}, nil
			}
			return approvalcard.ApprovalChannelSecrets{}, nil
		}).
		WithCardSender(sender)

	orgSvc.(interface {
		SetApprovalCardDispatcher(IMApprovalCardDispatcher)
	}).SetApprovalCardDispatcher(svc)
	borrowSvc.(interface {
		SetApprovalCardDispatcher(IMApprovalCardDispatcher)
	}).SetApprovalCardDispatcher(svc)
	docSvc.(interface {
		SetApprovalCardDispatcher(IMApprovalCardDispatcher)
	}).SetApprovalCardDispatcher(svc)

	return &approvalTestHarness{
		db:             db,
		svc:            svc,
		orgSvc:         orgSvc,
		borrowSvc:      borrowSvc,
		docWorkflowSvc: docSvc,
		cardRepo:       cardRepo,
		auditStub:      auditStub,
		sender:         sender,
		secret:         secret,
	}
}

func makeSignedDingTalkReq(secret, extUserID, nonce, decision string, now time.Time) *approvalcard.ApprovalCallbackRawRequest {
	tsStr := strconv.FormatInt(now.UnixMilli(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(tsStr + "\n" + secret))
	sig := base64.StdEncoding.EncodeToString(m.Sum(nil))
	hdr := http.Header{}
	hdr.Set("timestamp", tsStr)
	hdr.Set("sign", sig)
	body, _ := json.Marshal(map[string]string{
		"external_user_id": extUserID,
		"action_nonce":     nonce,
		"decision":         decision,
	})
	return &approvalcard.ApprovalCallbackRawRequest{
		Channel: types.IMApprovalChannelDingTalk,
		Headers: hdr,
		Body:    body,
		Now:     now,
	}
}

func TestIMApprovalThreeBusinessFlowsZeroTrustAndFallback(t *testing.T) {
	h := newApprovalTestHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// Configure env channel so DispatchApprovalCard sends to dingtalk
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", h.secret)

	// 1. Join Request flow + non-blocking plain-text fallback when webhook fails
	h.sender.failCard = true
	joinReq, err := h.orgSvc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie-1", TenantID: 1}, 11, "加入研发部")
	require.NoError(t, err, "primary CreateJoinRequest must succeed even when card webhook fails")
	require.GreaterOrEqual(t, h.sender.fallbackCalls, 1, "plain-text fallback must run on card push failure")
	h.sender.failCard = false

	var joinCard types.IMApprovalCard
	require.NoError(t, h.db.Where("approval_type = ? AND business_id = ?", types.IMApprovalTypeJoinRequest, joinReq.ID).First(&joinCard).Error)

	// Unmapped external user -> 403, nonce NOT consumed
	_, err = h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, makeSignedDingTalkReq(h.secret, "dt-stranger", joinCard.ActionNonce, "approve", now))
	require.ErrorIs(t, err, ErrApprovalForbidden)

	// Offboarded / inactive user -> 403, nonce NOT consumed
	_, err = h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, makeSignedDingTalkReq(h.secret, "dt-offboard", joinCard.ActionNonce, "approve", now))
	require.ErrorIs(t, err, ErrApprovalForbidden)

	// Revoked admin -> 403, nonce MUST REMAIN pending so real admin can approve afterwards
	_, err = h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, makeSignedDingTalkReq(h.secret, "dt-revoked", joinCard.ActionNonce, "approve", now))
	require.ErrorIs(t, err, ErrApprovalForbidden)
	stillPending, err := h.cardRepo.GetByNonce(ctx, joinCard.ActionNonce)
	require.NoError(t, err)
	require.Equal(t, types.IMApprovalStatusPending, stillPending.Status)

	// Real company admin approves via IM card
	res, err := h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, makeSignedDingTalkReq(h.secret, "dt-admin", joinCard.ActionNonce, "approve", now))
	require.NoError(t, err)
	require.Equal(t, "admin-1", res.ActorUserID)
	var updatedJoin types.DepartmentJoinRequest
	require.NoError(t, h.db.Where("id = ?", joinReq.ID).First(&updatedJoin).Error)
	require.Equal(t, types.DepartmentJoinStatusApproved, updatedJoin.Status)

	// Replay after consumption -> ErrApprovalAlreadyConsumed
	_, err = h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, makeSignedDingTalkReq(h.secret, "dt-admin", joinCard.ActionNonce, "reject", now))
	require.ErrorIs(t, err, ErrApprovalAlreadyConsumed)

	// 2. Borrow Request flow (dept 11 manager approves emp-2 borrowing dept 11 KB)
	require.NoError(t, h.db.Create(&types.KnowledgeBase{
		ID:        "kb-dept11",
		Name:      "研发规范库",
		TenantID:  11,
		Hierarchy: types.KBHierarchyDepartment,
	}).Error)
	days := 7
	borrowReqs, err := h.borrowSvc.CreateBorrowRequest(ctx, types.Caller{UserID: "emp-2", TenantID: 12, Role: types.TenantRoleContributor}, []string{"kb-dept11"}, &days, "项目协作")
	require.NoError(t, err)
	require.Len(t, borrowReqs, 1)

	var borrowCard types.IMApprovalCard
	require.NoError(t, h.db.Where("approval_type = ? AND business_id = ?", types.IMApprovalTypeBorrowRequest, borrowReqs[0].ID).First(&borrowCard).Error)

	// Same-department contributor (emp-1) cannot approve borrow request -> 403, nonce stays pending
	_, err = h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, makeSignedDingTalkReq(h.secret, "dt-emp1", borrowCard.ActionNonce, "approve", now))
	require.ErrorIs(t, err, ErrApprovalForbidden)

	// Dept 11 manager approves borrow request
	resBorrow, err := h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, makeSignedDingTalkReq(h.secret, "dt-mgr11", borrowCard.ActionNonce, "approve", now))
	require.NoError(t, err)
	require.Equal(t, "dept11-mgr", resBorrow.ActorUserID)
	var updatedBorrow types.KBBorrowRequest
	require.NoError(t, h.db.Where("id = ?", borrowReqs[0].ID).First(&updatedBorrow).Error)
	require.Equal(t, types.KBBorrowStatusApproved, updatedBorrow.Status)
	require.NotNil(t, updatedBorrow.GrantID)

	// 3. Document Workflow flow (four-eyes separation + reject via IM card)
	empCtx := context.WithValue(ctx, types.UserIDContextKey, "emp-1")
	empCtx = context.WithValue(empCtx, types.TenantIDContextKey, uint64(11))
	empCtx = context.WithValue(empCtx, types.TenantRoleContextKey, types.TenantRoleContributor)
	docDetail, err := h.docWorkflowSvc.Create(empCtx, types.DocumentWorkflowDraftInput{Title: "制度修订", Content: "正文内容"})
	require.NoError(t, err)
	_, err = h.docWorkflowSvc.Submit(empCtx, docDetail.Workflow.ID)
	require.NoError(t, err)

	var docCard types.IMApprovalCard
	require.NoError(t, h.db.Where("approval_type = ? AND business_id = ?", types.IMApprovalTypeDocumentWorkflow, docDetail.Workflow.ID).First(&docCard).Error)

	// Dept 11 manager rejects via IM card -> rejected
	resDoc, err := h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, makeSignedDingTalkReq(h.secret, "dt-mgr11", docCard.ActionNonce, "reject", now))
	require.NoError(t, err)
	require.Equal(t, types.IMApprovalDecisionReject, resDoc.Decision)
	var updatedDoc types.DocumentWorkflow
	require.NoError(t, h.db.Where("id = ?", docDetail.Workflow.ID).First(&updatedDoc).Error)
	require.Equal(t, types.DocWorkflowRejected, updatedDoc.Status)

	// Verify real internal actor_user_id + via=im_card in audit_logs
	h.auditStub.mu.Lock()
	logs := append([]*types.AuditLog(nil), h.auditStub.logs...)
	h.auditStub.mu.Unlock()
	imCardAuditActors := map[string]int{}
	for _, entry := range logs {
		if entry != nil && entry.Action == types.AuditActionIMApprovalCardActed {
			require.Contains(t, string(entry.Details), `"via":"im_card"`)
			imCardAuditActors[entry.ActorUserID]++
		}
	}
	require.Equal(t, 1, imCardAuditActors["admin-1"])
	require.Equal(t, 2, imCardAuditActors["dept11-mgr"])
}

func TestIMApprovalConcurrentReplaySingleExecutionRace(t *testing.T) {
	h := newApprovalTestHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", h.secret)

	joinReq, err := h.orgSvc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie-1", TenantID: 1}, 11, "并发重放测试")
	require.NoError(t, err)

	var card types.IMApprovalCard
	require.NoError(t, h.db.Where("business_id = ?", joinReq.ID).First(&card).Error)

	const workers = 10
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	successCount := 0
	conflictCount := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, cbErr := h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
				makeSignedDingTalkReq(h.secret, "dt-admin", card.ActionNonce, "approve", now))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case cbErr == nil:
				successCount++
			case errors.Is(cbErr, ErrApprovalAlreadyConsumed):
				conflictCount++
			default:
				t.Errorf("unexpected error in concurrent replay: %v", cbErr)
			}
		}()
	}
	close(start)
	wg.Wait()

	require.Equal(t, 1, successCount, "exactly one goroutine may consume action_nonce")
	require.Equal(t, workers-1, conflictCount, "all concurrent replays must be rejected idempotently")
}
