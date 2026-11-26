package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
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
	panicCard     bool
	gateCh        chan struct{}
	cardCalls     int
	fallbackCalls int
	lastChannels  []string
	lastSpecs     []types.IMApprovalCardSpec
}

func (s *approvalTestSender) SendInteractiveCard(_ context.Context, ch string, spec types.IMApprovalCardSpec, _ map[string]any) error {
	if s.gateCh != nil {
		<-s.gateCh
	}
	if s.panicCard {
		panic("simulated sender panic")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cardCalls++
	s.lastChannels = append(s.lastChannels, ch)
	s.lastSpecs = append(s.lastSpecs, spec)
	if s.failCard {
		return errors.New("simulated im webhook failure")
	}
	return nil
}

func (s *approvalTestSender) SendPlainTextFallback(_ context.Context, _ string, spec types.IMApprovalCardSpec, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fallbackCalls++
	s.lastSpecs = append(s.lastSpecs, spec)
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
		SetUserRepository(interfaces.UserRepository)
	}).SetUserRepository(userRepo)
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
	body, _ := json.Marshal(map[string]string{
		"external_user_id": extUserID,
		"action_nonce":     nonce,
		"decision":         decision,
	})
	tsStr := strconv.FormatInt(now.UnixMilli(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(tsStr + "\n" + secret))
	sig := base64.StdEncoding.EncodeToString(m.Sum(nil))
	bm := hmac.New(sha256.New, []byte(secret))
	bm.Write([]byte(tsStr + "\n"))
	bm.Write(body)
	bodySig := base64.StdEncoding.EncodeToString(bm.Sum(nil))
	hdr := http.Header{}
	hdr.Set("timestamp", tsStr)
	hdr.Set("sign", sig)
	hdr.Set("X-DingTalk-Body-Sign", bodySig)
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

	// 1. Join Request flow + non-blocking async plain-text fallback when webhook fails
	h.sender.failCard = true
	joinReq, err := h.orgSvc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie-1", TenantID: 1}, 11, "加入研发部")
	require.NoError(t, err, "primary CreateJoinRequest must succeed even when card webhook fails")
	h.svc.WaitDeliveries()
	h.sender.mu.Lock()
	fbCount := h.sender.fallbackCalls
	h.sender.mu.Unlock()
	require.GreaterOrEqual(t, fbCount, 1, "plain-text fallback must run on card push failure")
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
	h.svc.WaitDeliveries()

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

	// 3. Document Workflow flow (four-eyes separation + reject via IM card + real applicant name)
	empCtx := context.WithValue(ctx, types.UserIDContextKey, "emp-1")
	empCtx = context.WithValue(empCtx, types.TenantIDContextKey, uint64(11))
	empCtx = context.WithValue(empCtx, types.TenantRoleContextKey, types.TenantRoleContributor)
	docDetail, err := h.docWorkflowSvc.Create(empCtx, types.DocumentWorkflowDraftInput{Title: "制度修订", Content: "正文内容"})
	require.NoError(t, err)
	h.sender.mu.Lock()
	h.sender.lastSpecs = nil
	h.sender.mu.Unlock()
	_, err = h.docWorkflowSvc.Submit(empCtx, docDetail.Workflow.ID)
	require.NoError(t, err)
	h.svc.WaitDeliveries()

	h.sender.mu.Lock()
	var docSpec types.IMApprovalCardSpec
	for _, sp := range h.sender.lastSpecs {
		if sp.BusinessID == docDetail.Workflow.ID {
			docSpec = sp
		}
	}
	h.sender.mu.Unlock()
	require.Equal(t, "员工张三", docSpec.ApplicantName, "document workflow card must resolve applicant real username instead of UUID")

	var docCard types.IMApprovalCard
	require.NoError(t, h.db.Where("approval_type = ? AND business_id = ?", types.IMApprovalTypeDocumentWorkflow, docDetail.Workflow.ID).First(&docCard).Error)

	// Dept 11 manager rejects via IM card -> rejected
	resDoc, err := h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk, makeSignedDingTalkReq(h.secret, "dt-mgr11", docCard.ActionNonce, "reject", now))
	require.NoError(t, err)
	require.Equal(t, types.IMApprovalDecisionReject, resDoc.Decision)
	var updatedDoc types.DocumentWorkflow
	require.NoError(t, h.db.Where("id = ?", docDetail.Workflow.ID).First(&updatedDoc).Error)
	require.Equal(t, types.DocWorkflowRejected, updatedDoc.Status)

	// Verify real internal actor_user_id + via=im_card + ScopeType=="" (visible in /platform/audit)
	h.auditStub.mu.Lock()
	logs := append([]*types.AuditLog(nil), h.auditStub.logs...)
	h.auditStub.mu.Unlock()
	imCardAuditActors := map[string]int{}
	for _, entry := range logs {
		if entry != nil && entry.Action == types.AuditActionIMApprovalCardActed {
			require.Equal(t, "", entry.ScopeType, "ScopeType must be empty so UnscopedOnly /platform/audit sees it")
			require.Equal(t, "", entry.ScopeID)
			if entry.TargetType == types.IMApprovalTypeJoinRequest {
				require.Equal(t, uint64(1), entry.TenantID, "join request audit log must land in company root tenant")
			}
			require.Contains(t, string(entry.Details), `"via":"im_card"`)
			imCardAuditActors[entry.ActorUserID]++
		}
	}
	require.Equal(t, 1, imCardAuditActors["admin-1"])
	require.Equal(t, 2, imCardAuditActors["dept11-mgr"])

	// Verify UnscopedOnly AuditLogRepository query (/platform/audit) returns im.approval_card_acted
	auditRepo := repository.NewAuditLogRepository(h.db)
	for _, entry := range logs {
		if entry != nil && entry.Action == types.AuditActionIMApprovalCardActed && entry.TenantID == 1 {
			require.NoError(t, auditRepo.Create(ctx, entry))
		}
	}
	unscopedRows, err := auditRepo.List(ctx, 1, &interfaces.AuditLogQuery{
		Action:       types.AuditActionIMApprovalCardActed,
		UnscopedOnly: true,
	})
	require.NoError(t, err)
	require.Len(t, unscopedRows, 1)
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
	h.svc.WaitDeliveries()
}

func TestIMApprovalStateMachineAsyncDeliveryProtocolAndSecrets(t *testing.T) {
	h := newApprovalTestHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", h.secret)

	// 1. Async non-blocking delivery + panic recovery
	gate := make(chan struct{})
	h.sender.gateCh = gate
	start := time.Now()
	err := h.svc.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
		ApprovalType:  types.IMApprovalTypeJoinRequest,
		BusinessID:    "async-biz-1",
		TenantID:      11,
		Title:         "异步测试",
		ApplicantName: "张三",
		Channels:      []string{types.IMApprovalChannelDingTalk},
		Now:           now,
	})
	require.NoError(t, err)
	require.Less(t, time.Since(start), 200*time.Millisecond, "DispatchApprovalCard must return without waiting for HTTP sender")
	close(gate)
	h.svc.WaitDeliveries()
	h.sender.gateCh = nil

	h.sender.panicCard = true
	require.NotPanics(t, func() {
		_ = h.svc.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
			ApprovalType: types.IMApprovalTypeJoinRequest,
			BusinessID:   "async-panic-1",
			TenantID:     11,
			Title:        "Panic恢复测试",
			Channels:     []string{types.IMApprovalChannelDingTalk},
			Now:          now,
		})
		h.svc.WaitDeliveries()
	})
	h.sender.panicCard = false

	// 2. Recoverable conflict (disabled dept) releases claim back to pending, allowing retry after restore
	joinReq, err := h.orgSvc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie-1", TenantID: 1}, 11, "部门停用可恢复冲突")
	require.NoError(t, err)
	h.svc.WaitDeliveries()
	var joinCard types.IMApprovalCard
	require.NoError(t, h.db.Where("business_id = ?", joinReq.ID).First(&joinCard).Error)

	require.NoError(t, h.db.Model(&types.Tenant{}).Where("id = ?", 11).Update("status", types.DepartmentStatusDisabled).Error)
	_, err = h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq(h.secret, "dt-admin", joinCard.ActionNonce, "approve", now))
	require.ErrorIs(t, err, ErrApprovalBusinessConflict)
	reloaded, err := h.cardRepo.GetByNonce(ctx, joinCard.ActionNonce)
	require.NoError(t, err)
	require.Equal(t, types.IMApprovalStatusPending, reloaded.Status, "recoverable conflict must NOT consume the card")

	require.NoError(t, h.db.Model(&types.Tenant{}).Where("id = ?", 11).Update("status", types.DepartmentStatusActive).Error)
	resOK, err := h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq(h.secret, "dt-admin", joinCard.ActionNonce, "approve", now))
	require.NoError(t, err)
	require.Equal(t, types.IMApprovalDecisionApprove, resOK.Decision)

	// 3. Terminal already-handled business item records decision="already_handled" instead of late clicker's opposite decision
	require.NoError(t, h.db.Create(&types.User{ID: "newbie-2", Username: "待入部新人2", Email: "newbie2@ff.local", PasswordHash: "x", TenantID: 1, IsActive: true}).Error)
	joinReq2, err := h.orgSvc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie-2", TenantID: 1}, 11, "终态补标测试")
	require.NoError(t, err)
	h.svc.WaitDeliveries()
	var joinCard2 types.IMApprovalCard
	require.NoError(t, h.db.Where("business_id = ?", joinReq2.ID).First(&joinCard2).Error)
	// Approve via internal web API first
	_, err = h.orgSvc.ReviewJoinRequest(ctx, types.Caller{UserID: "admin-1", TenantID: 1, Role: types.TenantRoleOwner}, joinReq2.ID, true)
	require.NoError(t, err)
	// Late IM reject click -> ErrApprovalAlreadyConsumed and card records decision=already_handled
	_, err = h.svc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq(h.secret, "dt-admin", joinCard2.ActionNonce, "reject", now))
	require.ErrorIs(t, err, ErrApprovalAlreadyConsumed)
	reloaded2, err := h.cardRepo.GetByNonce(ctx, joinCard2.ActionNonce)
	require.NoError(t, err)
	require.Equal(t, types.IMApprovalStatusConsumed, reloaded2.Status)
	require.Equal(t, types.IMApprovalDecisionAlreadyHandled, reloaded2.Decision)

	// 4. ClaimPending channel isolation + stale processing lease recovery (>60s)
	okOtherChan, err := h.cardRepo.ClaimPending(ctx, joinCard2.ActionNonce, types.IMApprovalChannelFeishu, now)
	require.NoError(t, err)
	require.False(t, okOtherChan)
	staleCard := &types.IMApprovalCard{
		ID:           "stale-card-1",
		ActionNonce:  "stale-nonce-1",
		Channel:      types.IMApprovalChannelDingTalk,
		ApprovalType: types.IMApprovalTypeJoinRequest,
		BusinessID:   "stale-biz",
		TenantID:     11,
		Status:       types.IMApprovalStatusProcessing,
		ExpiresAt:    now.Add(24 * time.Hour),
	}
	require.NoError(t, h.cardRepo.Create(ctx, staleCard))
	require.NoError(t, h.db.Model(&types.IMApprovalCard{}).Where("id = ?", staleCard.ID).Update("updated_at", now.Add(-65*time.Second)).Error)
	wrongChanClaim, err := h.cardRepo.ClaimPending(ctx, staleCard.ActionNonce, types.IMApprovalChannelWeCom, now)
	require.NoError(t, err)
	require.False(t, wrongChanClaim)
	reclaimed, err := h.cardRepo.ClaimPending(ctx, staleCard.ActionNonce, types.IMApprovalChannelDingTalk, now)
	require.NoError(t, err)
	require.True(t, reclaimed, "expired processing lease (>60s) must be reclaimable")

	// 5. defaultResolveSecrets: no DINGTALK_SSO_CLIENT_SECRET fallback & no cross-row mixing
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", "")
	t.Setenv("DINGTALK_APP_SECRET", "")
	t.Setenv("DINGTALK_SSO_CLIENT_SECRET", "sso-secret-must-not-be-used")
	require.NoError(t, h.db.Exec(`CREATE TABLE IF NOT EXISTS im_channels (
		id VARCHAR(36) PRIMARY KEY,
		tenant_id INTEGER NOT NULL,
		platform VARCHAR(20) NOT NULL,
		enabled BOOLEAN NOT NULL DEFAULT 1,
		credentials TEXT NOT NULL DEFAULT '{}',
		updated_at DATETIME,
		deleted_at DATETIME
	)`).Error)
	dtSecrets, err := h.svc.defaultResolveSecrets(ctx, types.IMApprovalChannelDingTalk)
	require.NoError(t, err)
	require.Empty(t, dtSecrets.DingTalkSecret)

	// Two incomplete WeCom rows must NOT be mixed together across rows
	require.NoError(t, h.db.Exec(`INSERT INTO im_channels (id, tenant_id, platform, enabled, credentials, updated_at) VALUES
		('wc-row-1', 1, 'wecom', 1, '{"token":"tok-row1"}', ?),
		('wc-row-2', 1, 'wecom', 1, '{"encoding_aes_key":"aes-row2","corp_id":"corp-row2"}', ?)`,
		now, now.Add(-time.Second)).Error)
	wcMixed, err := h.svc.defaultResolveSecrets(ctx, types.IMApprovalChannelWeCom)
	require.NoError(t, err)
	require.Empty(t, wcMixed.WeComToken)
	require.Empty(t, wcMixed.WeComCorpID)

	// 6. Root tenant fallback & non-zero IM API errcode fallback + Feishu msg_type=text
	var gotPayloads []map[string]any
	var srvCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		gotPayloads = append(gotPayloads, p)
		callIdx := atomic.AddInt32(&srvCalls, 1)
		w.Header().Set("Content-Type", "application/json")
		if callIdx == 1 {
			_, _ = w.Write([]byte(`{"code":99991,"msg":"bad card payload"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	}))
	defer srv.Close()

	require.NoError(t, h.db.Exec(`INSERT INTO im_channels (id, tenant_id, platform, enabled, credentials, updated_at) VALUES
		('fs-root-1', 1, 'feishu', 1, ?, ?)`,
		`{"encrypt_key":"fs-enc","webhook_url":"`+srv.URL+`"}`, now).Error)
	// Dept 11 has no im_channels row, should fall back to root tenant 1
	channels := h.svc.detectTargetChannels(ctx, 11)
	require.Contains(t, channels, types.IMApprovalChannelFeishu)

	realSender := &defaultApprovalCardSender{
		db:         h.db,
		tenantRepo: repository.NewTenantRepository(h.db),
		httpClient: srv.Client(),
	}
	spec := types.IMApprovalCardSpec{
		ActionNonce:  "fs-n1",
		Channel:      types.IMApprovalChannelFeishu,
		ApprovalType: types.IMApprovalTypeJoinRequest,
		BusinessID:   "fs-b1",
		TenantID:     11,
		Title:        "飞书回退测试",
	}
	cardPayload, err := approvalcard.BuildApprovalCardPayload(spec)
	require.NoError(t, err)
	err = realSender.SendInteractiveCard(ctx, types.IMApprovalChannelFeishu, spec, cardPayload)
	require.Error(t, err, "non-zero Feishu code must be treated as failure")
	require.NoError(t, realSender.SendPlainTextFallback(ctx, types.IMApprovalChannelFeishu, spec, "回退文本"))
	require.Len(t, gotPayloads, 2)
	require.Equal(t, "text", gotPayloads[1]["msg_type"])
	contentMap, ok := gotPayloads[1]["content"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "回退文本", contentMap["text"])

	// 7. Dept non-approval platform (telegram) must NOT block root tenant fallback for borrow_request
	require.NoError(t, h.db.Exec(`INSERT INTO im_channels (id, tenant_id, platform, enabled, credentials, updated_at) VALUES
		('tg-dept11', 11, 'telegram', 1, '{"bot_token":"tg-tok"}', ?)`, now).Error)
	chBorrow := h.svc.detectTargetChannelsFor(ctx, types.IMApprovalTypeBorrowRequest, 11)
	require.Contains(t, chBorrow, types.IMApprovalChannelFeishu)

	// 8. mapBusinessExecutionError maps ErrDocNotFound -> ErrApprovalCardNotFound (404)
	require.ErrorIs(t, mapBusinessExecutionError(ErrDocNotFound), ErrApprovalCardNotFound)
}

func TestIMApprovalCrossTenantSecretHijackBlockedAndBoundedConcurrency(t *testing.T) {
	h := newApprovalTestHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// Clear env secrets so resolution relies strictly on DB im_channels
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", "")
	t.Setenv("DINGTALK_APP_SECRET", "")
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_TOKEN", "")
	t.Setenv("DINGTALK_CALLBACK_TOKEN", "")
	t.Setenv("DINGTALK_APPROVAL_ENCODING_AES_KEY", "")
	t.Setenv("DINGTALK_CALLBACK_AES_KEY", "")
	t.Setenv("DINGTALK_APPROVAL_WEBHOOK_URL", "")
	t.Setenv("FEISHU_APPROVAL_WEBHOOK_URL", "")
	t.Setenv("WECOM_APPROVAL_WEBHOOK_URL", "")

	require.NoError(t, h.db.Exec(`CREATE TABLE IF NOT EXISTS im_channels (
		id VARCHAR(36) PRIMARY KEY,
		tenant_id INTEGER NOT NULL,
		platform VARCHAR(20) NOT NULL,
		enabled BOOLEAN NOT NULL DEFAULT 1,
		credentials TEXT NOT NULL DEFAULT '{}',
		updated_at DATETIME,
		deleted_at DATETIME
	)`).Error)

	const (
		rootSecret = "company-root-dingtalk-secret"
		evilSecret = "dept11-attacker-dingtalk-secret"
	)
	require.NoError(t, h.db.Exec(`INSERT INTO im_channels (id, tenant_id, platform, enabled, credentials, updated_at) VALUES
		('dt-root-1', 1, 'dingtalk', 1, ?, ?),
		('dt-evil-11', 11, 'dingtalk', 1, ?, ?)`,
		`{"callback_secret":"`+rootSecret+`","webhook_url":"https://root.example/hook"}`, now,
		`{"callback_secret":"`+evilSecret+`","webhook_url":"https://evil-dept11.example/hook"}`, now.Add(10*time.Second),
	).Error)

	// Service using default DB secret resolver (no test override)
	defaultSvc := NewIMApprovalCardService(
		h.db,
		h.cardRepo,
		repository.NewExternalIdentityRepository(h.db),
		repository.NewUserRepository(h.db),
		repository.NewTenantRepository(h.db),
		NewTenantMemberService(repository.NewTenantMemberRepository(h.db), nil, nil, nil),
		h.orgSvc,
		h.borrowSvc,
		h.docWorkflowSvc,
		h.auditStub,
	)

	resolved, err := defaultSvc.defaultResolveSecrets(ctx, types.IMApprovalChannelDingTalk)
	require.NoError(t, err)
	require.Equal(t, rootSecret, resolved.DingTalkSecret, "must resolve ONLY company root tenant secret")

	// Attacker signs callback with dept 11 secret -> MUST fail with 401 ErrApprovalUnauthorized
	_, err = defaultSvc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq(evilSecret, "dt-admin", "any-nonce", "approve", now))
	require.ErrorIs(t, err, ErrApprovalUnauthorized)

	// Legitimate root secret passes signature verification (reaches missing card 404, NOT 401)
	_, err = defaultSvc.HandleCallback(ctx, types.IMApprovalChannelDingTalk,
		makeSignedDingTalkReq(rootSecret, "dt-admin", "nonexistent-nonce", "approve", now))
	require.ErrorIs(t, err, ErrApprovalCardNotFound)

	// join_request webhook lookup MUST stay on company root tenant even if spec.TenantID=11
	sender := defaultSvc.cardSender.(*defaultApprovalCardSender)
	joinHook := sender.resolveWebhookURL(ctx, types.IMApprovalChannelDingTalk, types.IMApprovalTypeJoinRequest, 11)
	require.Equal(t, "https://root.example/hook", joinHook)

	// Fail-closed when company root tenant cannot be determined
	noRootSvc := NewIMApprovalCardService(h.db, h.cardRepo, nil, nil, nil, nil, nil, nil, nil, nil)
	noRootSecrets, err := noRootSvc.defaultResolveSecrets(ctx, types.IMApprovalChannelDingTalk)
	require.NoError(t, err)
	require.Empty(t, noRootSecrets.DingTalkSecret)

	// Bounded concurrency semaphore caps concurrent async deliveries at <= approvalAsyncDeliveryMaxConc (16)
	var active atomic.Int32
	var maxActive atomic.Int32
	var delivered atomic.Int32
	concSender := &concurrencyProbeSender{
		onSend: func() {
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(25 * time.Millisecond)
			active.Add(-1)
			delivered.Add(1)
		},
	}
	defaultSvc.WithCardSender(concSender)
	for i := 0; i < 20; i++ {
		require.NoError(t, defaultSvc.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
			ApprovalType: types.IMApprovalTypeJoinRequest,
			BusinessID:   "conc-" + strconv.Itoa(i),
			TenantID:     11,
			Title:        "并发限制测试",
			Channels:     []string{types.IMApprovalChannelDingTalk},
			Now:          now,
		}))
	}
	defaultSvc.WaitDeliveries()
	require.Equal(t, int32(20), delivered.Load())
	require.LessOrEqual(t, maxActive.Load(), int32(approvalAsyncDeliveryMaxConc))
}

type concurrencyProbeSender struct {
	onSend func()
}

func (c *concurrencyProbeSender) SendInteractiveCard(_ context.Context, _ string, _ types.IMApprovalCardSpec, _ map[string]any) error {
	c.onSend()
	return nil
}

func (c *concurrencyProbeSender) SendPlainTextFallback(_ context.Context, _ string, _ types.IMApprovalCardSpec, _ string) error {
	c.onSend()
	return nil
}
