package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStageB_TeamPresenceAggregatorCrossReplicaPubSub(t *testing.T) {
	mr := miniredis.RunT(t)
	rdbA := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	rdbB := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = rdbA.Close()
		_ = rdbB.Close()
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	aggA := NewTeamPresenceAggregatorForContainer()
	aggB := NewTeamPresenceAggregatorForContainer()
	aggA.SetRedisClient(rdbA)
	aggB.SetRedisClient(rdbB)
	aggA.StartRedisBridge(ctx)
	aggB.StartRedisBridge(ctx)

	subB := aggB.Subscribe(10, "viewer-1")
	require.NotNil(t, subB)
	defer aggB.Unsubscribe(subB)

	// Drain any initial signal
	select {
	case <-subB.Ch:
	default:
	}

	// Report activity on replica A -> replica B subscriber must wake and observe working status
	aggA.Report(ctx, types.OfficePresenceReport{
		TenantID: 10,
		UserID:   "emp-1",
		Kind:     types.PresenceEventDraftStart,
		Topic:    "年度审计制度复核",
	})

	select {
	case <-subB.Ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for cross-replica presence signal on replica B")
	}

	require.Eventually(t, func() bool {
		snap := aggB.SnapshotFor(10, "emp-1", time.Now())
		return snap != nil && snap.Status == types.OfficeStatusDrafting && snap.TopicLabel == "年度审计制度复核"
	}, 2*time.Second, 20*time.Millisecond)

	// NotifyOrgChanged on replica A -> monotonic OrgVersion propagates to replica B
	vBefore := aggB.OrgVersion()
	aggA.NotifyOrgChanged(1, "member_added")
	require.Eventually(t, func() bool {
		return aggB.OrgVersion() > vBefore
	}, 2*time.Second, 20*time.Millisecond)
}

type blockingWorkflowChat struct {
	started chan struct{}
	once    sync.Once
}

func (b *blockingWorkflowChat) Chat(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
	b.once.Do(func() { close(b.started) })
	<-ctx.Done()
	return nil, ctx.Err()
}

func (b *blockingWorkflowChat) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	return nil, fmt.Errorf("not implemented")
}
func (b *blockingWorkflowChat) GetModelName() string { return "blocking-chat" }
func (b *blockingWorkflowChat) GetModelID() string   { return "model-default" }

func TestStageB_WorkflowHubTerminalRetentionAndCrossReplicaCancel(t *testing.T) {
	// Part 1: Full 64-slot subscriber channel must NEVER drop terminal `run_completed` event
	hub := newWorkflowEventHub()
	ch, unsub := hub.Subscribe("run-full-buffer")
	defer unsub()

	for i := 0; i < 64; i++ {
		hub.Publish(types.WorkflowRunEvent{
			Type:   "node_started",
			RunID:  "run-full-buffer",
			NodeID: fmt.Sprintf("n-%d", i),
		})
	}
	// Channel is now completely full (64/64). Publish terminal event:
	hub.Publish(types.WorkflowRunEvent{
		Type:   "run_completed",
		RunID:  "run-full-buffer",
		Status: types.WorkflowRunCompleted,
	})

	sawCompleted := false
	for i := 0; i < 64; i++ {
		evt := <-ch
		if evt.Type == "run_completed" {
			sawCompleted = true
		}
	}
	assert.True(t, sawCompleted, "terminal run_completed event must never be dropped when 64-slot channel is full")

	// Part 2: Cross-replica SSE event forwarding & cross-replica CancelRun via Redis Pub/Sub
	mr := miniredis.RunT(t)
	rdbA := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	rdbB := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = rdbA.Close()
		_ = rdbB.Close()
	})

	dbPath := filepath.Join(t.TempDir(), "stageb_wf.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	migPath := filepath.Join("..", "..", "..", "migrations", "sqlite", "000087_agent_workflows.up.sql")
	ddl, err := os.ReadFile(migPath)
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(ddl)).Error)
	for _, stmt := range []string{
		"ALTER TABLE workflow_definitions ADD COLUMN published_by VARCHAR(36) NOT NULL DEFAULT ''",
		"ALTER TABLE workflow_runs ADD COLUMN graph_snapshot TEXT NOT NULL DEFAULT '{\"nodes\":[],\"edges\":[]}'",
		"ALTER TABLE workflow_runs ADD COLUMN session_id VARCHAR(64) NOT NULL DEFAULT ''",
		"ALTER TABLE workflow_runs ADD COLUMN request_id VARCHAR(64) NOT NULL DEFAULT ''",
		"CREATE UNIQUE INDEX IF NOT EXISTS uq_workflow_node_exec_run_node ON workflow_node_executions (run_id, node_id)",
	} {
		_ = db.Exec(stmt).Error
	}

	repo := repository.NewAgentWorkflowRepository(db)
	blocker := &blockingWorkflowChat{started: make(chan struct{})}
	modelSvc := &stubWorkflowModelService{chat: blocker}
	kbSvc := &stubWorkflowKBService{allowed: map[string]*types.KnowledgeBase{}}
	agentSvc := &stubWorkflowCustomAgentService{agents: map[uint64]map[string]*types.CustomAgent{}}

	svcA := NewAgentWorkflowService(repo, modelSvc, kbSvc, agentSvc, &stubWorkflowExternalDB{}, nil, nil)
	svcB := NewAgentWorkflowService(repo, modelSvc, kbSvc, agentSvc, &stubWorkflowExternalDB{}, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svcA.SetRedisClient(rdbA)
	svcB.SetRedisClient(rdbB)
	svcA.StartRedisBridge(ctx)
	svcB.StartRedisBridge(ctx)

	actorCtx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(10))
	actorCtx = context.WithValue(actorCtx, types.UserContextKey, &types.User{ID: "u-admin", TenantID: 10, IsActive: true})

	graph := types.WorkflowGraph{
		Nodes: []types.WorkflowNode{
			{ID: "start", Type: types.WorkflowNodeTrigger, Label: "开始"},
			{ID: "llm1", Type: types.WorkflowNodeLLM, Label: "长推理", Config: map[string]any{"prompt": "hello"}},
			{ID: "end", Type: types.WorkflowNodeOutput, Label: "结束"},
		},
		Edges: []types.WorkflowEdge{
			{ID: "e1", Source: "start", Target: "llm1"},
			{ID: "e2", Source: "llm1", Target: "end"},
		},
	}
	def, valRes, err := svcA.Create(actorCtx, 10, "u-admin", WorkflowCreateInput{
		Name:  "跨副本取消测试流",
		Graph: graph,
	})
	require.NoError(t, err)
	require.True(t, valRes.Valid)

	run, err := svcA.StartRun(actorCtx, 10, "u-admin", def.ID, types.WorkflowTriggerManual, map[string]any{}, false)
	require.NoError(t, err)

	// Subscribe to run events on Replica B!
	subB, unsubB := svcB.SubscribeRunEvents(run.ID)
	defer unsubB()

	select {
	case <-blocker.started:
	case <-time.After(3 * time.Second):
		t.Fatal("workflow LLM node did not start on replica A")
	}

	// Issue CancelRun on Replica B -> must cancel active context on Replica A via Redis Pub/Sub!
	require.NoError(t, svcB.CancelRun(actorCtx, 10, run.ID))

	sawCancelledOnB := false
	deadline := time.After(3 * time.Second)
	for !sawCancelledOnB {
		select {
		case evt := <-subB:
			if evt.Type == "run_cancelled" {
				sawCancelledOnB = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for run_cancelled event on replica B")
		}
	}

	// Verify Replica A's activeCancels map drained (proving Replica A's goroutine received cancel and exited)
	require.Eventually(t, func() bool {
		svcA.cancelMu.Lock()
		_, stillRunning := svcA.activeCancels[run.ID]
		svcA.cancelMu.Unlock()
		return !stillRunning
	}, 2*time.Second, 20*time.Millisecond)
}

type countingOfficeMemberReader struct {
	listCalls atomic.Int32
	members   []*types.TenantMember
}

func (r *countingOfficeMemberReader) GetMembership(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	for _, m := range r.members {
		if m.UserID == userID && m.TenantID == tenantID {
			return m, nil
		}
	}
	return nil, nil
}

func (r *countingOfficeMemberReader) ListByTenant(_ context.Context, _ uint64) ([]*types.TenantMember, error) {
	r.listCalls.Add(1)
	time.Sleep(15 * time.Millisecond) // widen singleflight overlap window
	return r.members, nil
}

type countingOfficeUserReader struct {
	batchCalls atomic.Int32
	users      map[string]*types.User
}

func (r *countingOfficeUserReader) GetUsersByIDs(_ context.Context, _ []string) (map[string]*types.User, error) {
	r.batchCalls.Add(1)
	return r.users, nil
}

type stubOfficeTenantReader struct {
	tenants map[uint64]*types.Tenant
}

func (r *stubOfficeTenantReader) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return r.tenants[1], nil
}
func (r *stubOfficeTenantReader) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return r.tenants[id], nil
}
func (r *stubOfficeTenantReader) ListChildTenants(context.Context, uint64) ([]*types.Tenant, error) {
	return []*types.Tenant{r.tenants[11]}, nil
}

func TestStageB_OfficePresenceSingleflightCoalescingAndAvatarIsolation(t *testing.T) {
	agg := NewTeamPresenceAggregatorForContainer()
	agg.Report(context.Background(), types.OfficePresenceReport{
		TenantID: 11,
		UserID:   "emp-1",
		Kind:     types.PresenceEventSearchStart,
		Topic:    "预算方案比对",
	})

	memberReader := &countingOfficeMemberReader{
		members: []*types.TenantMember{
			{TenantID: 11, UserID: "emp-1", Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive, SeatIndex: 1},
			{TenantID: 11, UserID: "emp-2", Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive, SeatIndex: 2},
		},
	}
	userReader := &countingOfficeUserReader{
		users: map[string]*types.User{
			"emp-1": {ID: "emp-1", Username: "张三", IsActive: true, AvatarVariant: "cyber_coder"},
			"emp-2": {ID: "emp-2", Username: "李四", IsActive: true, AvatarVariant: "hanfu_scholar"},
		},
	}
	rootID := uint64(1)
	tenantReader := &stubOfficeTenantReader{
		tenants: map[uint64]*types.Tenant{
			1:  {ID: 1, Name: "风帆集团"},
			11: {ID: 11, Name: "研发一部", ParentID: &rootID},
		},
	}

	svc := &OfficeCollaborationService{
		presence: agg,
		members:  memberReader,
		users:    userReader,
		tenants:  tenantReader,
	}

	const goroutines = 20
	var wg sync.WaitGroup
	snaps := make([]*types.OfficePresenceSnapshot, goroutines)
	errs := make([]error, goroutines)

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			callerID := "emp-1"
			if idx%2 == 1 {
				callerID = "emp-2"
			}
			scope := &OfficeScope{
				Kind:            "department_peer",
				CompanyTenantID: 1,
				DeptTenantID:    11,
				CallerTenantID:  11,
				CallerUserID:    callerID,
				SelfOnly:        true,
				PeerVisible:     true,
			}
			snaps[idx], errs[idx] = svc.Presence(context.Background(), scope)
		}(i)
	}
	wg.Wait()

	for i := 0; i < goroutines; i++ {
		require.NoError(t, errs[i])
		require.NotNil(t, snaps[i])
		require.Len(t, snaps[i].Items, 2)

		expectedCaller := "emp-1"
		expectedAvatar := "cyber_coder"
		otherUser := "emp-2"
		if i%2 == 1 {
			expectedCaller = "emp-2"
			expectedAvatar = "hanfu_scholar"
			otherUser = "emp-1"
		}
		for _, item := range snaps[i].Items {
			if item.UserID == expectedCaller {
				assert.Equal(t, expectedAvatar, item.AvatarVariant, "caller must receive own custom AvatarVariant")
			} else if item.UserID == otherUser {
				assert.Empty(t, item.AvatarVariant, "colleague AvatarVariant must remain masked across coalesced cache")
			}
		}
	}

	assert.Equal(t, int32(1), memberReader.listCalls.Load(), "20 concurrent SSE snapshots in 250ms window must coalesce to 1 DB query")
	assert.Equal(t, int32(1), userReader.batchCalls.Load(), "20 concurrent SSE snapshots must batch-load users once")
}

type countingStageBTokenRepo struct {
	mu       sync.Mutex
	getCalls atomic.Int32
	tokens   map[string]*types.AuthToken
}

func (r *countingStageBTokenRepo) CreateToken(_ context.Context, token *types.AuthToken) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *token
	r.tokens[token.Token] = &cp
	return nil
}

func (r *countingStageBTokenRepo) GetTokenByValue(_ context.Context, tokenValue string) (*types.AuthToken, error) {
	r.getCalls.Add(1)
	r.mu.Lock()
	defer r.mu.Unlock()
	tok, ok := r.tokens[tokenValue]
	if !ok {
		return nil, nil
	}
	cp := *tok
	return &cp, nil
}

func (r *countingStageBTokenRepo) GetTokenByID(context.Context, string) (*types.AuthToken, error) {
	return nil, nil
}
func (r *countingStageBTokenRepo) GetTokensByUserID(context.Context, string) ([]*types.AuthToken, error) {
	return nil, nil
}
func (r *countingStageBTokenRepo) CleanExpiredTokens(context.Context) error { return nil }
func (r *countingStageBTokenRepo) UpdateToken(_ context.Context, token *types.AuthToken) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *token
	r.tokens[token.Token] = &cp
	return nil
}
func (r *countingStageBTokenRepo) DeleteToken(context.Context, string) error { return nil }
func (r *countingStageBTokenRepo) RevokeTokensByUserID(_ context.Context, userID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, tok := range r.tokens {
		if tok.UserID == userID {
			tok.IsRevoked = true
		}
	}
	return nil
}
func (r *countingStageBTokenRepo) DeleteExpiredTokens(context.Context) error { return nil }

type countingStageBUserRepo struct {
	stubUserRepoForAuth
	getCalls atomic.Int32
	mu       sync.Mutex
}

func (r *countingStageBUserRepo) GetUserByID(ctx context.Context, id string) (*types.User, error) {
	r.getCalls.Add(1)
	r.mu.Lock()
	defer r.mu.Unlock()
	u, err := r.stubUserRepoForAuth.GetUserByID(ctx, id)
	if err != nil || u == nil {
		return nil, err
	}
	cp := *u
	return &cp, nil
}

func (r *countingStageBUserRepo) SetUserActive(_ context.Context, userID, _ string, active bool) (*types.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u := r.users[userID]
	u.IsActive = active
	if !active {
		now := time.Now().UTC()
		u.TokensRevokedAfter = &now
	} else {
		u.TokensRevokedAfter = nil
	}
	cp := *u
	return &cp, nil
}

func (r *countingStageBUserRepo) RevokeSystemAdmin(_ context.Context, userID, _ string) (*types.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u := r.users[userID]
	u.IsSystemAdmin = false
	cp := *u
	return &cp, nil
}

func TestStageB_ValidateToken15sCacheAndInstantCrossReplicaRevocation(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	tokenRepo := &countingStageBTokenRepo{tokens: map[string]*types.AuthToken{}}
	userRepo := &countingStageBUserRepo{
		stubUserRepoForAuth: stubUserRepoForAuth{
			users: map[string]*types.User{
				"u-cache-1": {ID: "u-cache-1", Email: "u1@example.com", TenantID: 10, IsActive: true, IsSystemAdmin: true},
			},
		},
	}

	svcA := &userService{userRepo: userRepo, tokenRepo: tokenRepo}
	svcB := &userService{userRepo: userRepo, tokenRepo: tokenRepo}
	svcA.WireTokenRevocationStore(authrevocation.NewStore(rdb))
	svcB.WireTokenRevocationStore(authrevocation.NewStore(rdb))

	ctx := context.Background()
	access := signTestJWT(jwt.MapClaims{
		"user_id":   "u-cache-1",
		"tenant_id": float64(10),
		"type":      "access",
		"iat":       time.Now().Unix(),
		"exp":       time.Now().Add(time.Hour).Unix(),
	})
	require.NoError(t, tokenRepo.CreateToken(ctx, &types.AuthToken{
		ID:        "tok-1",
		UserID:    "u-cache-1",
		Token:     access,
		TokenType: "access_token",
		ExpiresAt: time.Now().Add(time.Hour),
	}))

	// 10 consecutive validations on Replica A -> only 1 DB lookup!
	for i := 0; i < 10; i++ {
		u, tid, err := svcA.ValidateToken(ctx, access)
		require.NoError(t, err)
		require.Equal(t, "u-cache-1", u.ID)
		require.Equal(t, uint64(10), tid)
		// Mutate returned struct to prove cache returns isolated deep copies
		u.Username = "mutated-by-caller"
	}
	assert.Equal(t, int32(1), tokenRepo.getCalls.Load(), "tokenRepo must be queried only once within 15s cache TTL")
	assert.Equal(t, int32(1), userRepo.getCalls.Load(), "userRepo must be queried only once within 15s cache TTL")

	uClean, _, err := svcA.ValidateToken(ctx, access)
	require.NoError(t, err)
	assert.Empty(t, uClean.Username, "cached User struct must be deep-cloned per caller")

	// Warm Replica B cache
	_, _, err = svcB.ValidateToken(ctx, access)
	require.NoError(t, err)
	assert.Equal(t, int32(2), tokenRepo.getCalls.Load())

	// Logout on Replica A -> Replica A rejects in 0ms; Replica B rejects as soon as its 250ms negative revocation cache expires (<0.5s)!
	require.NoError(t, svcA.Logout(ctx, access))
	_, _, errA := svcA.ValidateToken(ctx, access)
	require.Error(t, errA)
	require.Eventually(t, func() bool {
		_, _, errB := svcB.ValidateToken(ctx, access)
		return errB != nil
	}, 600*time.Millisecond, 30*time.Millisecond, "Replica B must reject token within <1s after Logout on Replica A via Redis revocationStore")

	// Re-mint fresh token within the SAME Unix second:
	// 1. Freshly minted `access2` (`iat_ns > revoked_ns`) must be ACCEPTED on both replicas!
	// 2. Pre-logout stolen `access` (`iat <= revoked_ns`) must STAY REJECTED on Replica B (Audit P0-2#1)!
	time.Sleep(2 * time.Millisecond)
	uActive, _ := userRepo.GetUserByID(ctx, "u-cache-1")
	access2, _, err := svcA.GenerateTokens(ctx, uActive)
	require.NoError(t, err)
	_, _, err = svcA.ValidateToken(ctx, access2)
	require.NoError(t, err)
	_, _, err = svcB.ValidateToken(ctx, access2)
	require.NoError(t, err, "fresh token minted after Logout in same second must pass via iat_ns")
	_, _, errStolenOnB := svcB.ValidateToken(ctx, access)
	require.Error(t, errStolenOnB, "stolen pre-logout token must NEVER be resurrected on Replica B after re-login")

	// Audit P0-2#3: RevokeSystemAdmin on Replica A -> Replica B must drop cached IsSystemAdmin=true within <500ms!
	uCachedB, _, err := svcB.ValidateToken(ctx, access2)
	require.NoError(t, err)
	require.True(t, uCachedB.IsSystemAdmin)
	_, err = svcA.RevokeSystemAdmin(ctx, "u-cache-1", "root-admin")
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		uAfter, _, vErr := svcB.ValidateToken(ctx, access2)
		return vErr == nil && !uAfter.IsSystemAdmin
	}, 600*time.Millisecond, 30*time.Millisecond, "Replica B must observe IsSystemAdmin=false after RevokeSystemAdmin on Replica A")

	// Audit P0-2#2 & R2-P1-1: Single-token RevokeToken on Replica A -> Replica B rejects within <500ms (250ms negative cache)
	require.NoError(t, svcA.RevokeToken(ctx, access2))
	require.Eventually(t, func() bool {
		_, _, errRevSingleB := svcB.ValidateToken(ctx, access2)
		return errRevSingleB != nil
	}, 600*time.Millisecond, 30*time.Millisecond, "Replica B must reject token revoked via RevokeToken on Replica A")

	// Audit R2-P1-1 & R3-P1-1: 3-pod deterministic 1ns precision & NTP clock-skew scenario:
	// Pod A (+50ms ahead, non-midpoint 1ns tick) logs out -> Pod B (+0ms) re-logs in -> Pod C (+0ms lagged) logs out!
	svcC := &userService{userRepo: userRepo, tokenRepo: tokenRepo}
	svcC.WireTokenRevocationStore(authrevocation.NewStore(rdb))
	aheadWatermark := time.Now().UTC().Add(50 * time.Millisecond).Truncate(time.Microsecond).Add(100 * time.Nanosecond)
	require.NoError(t, svcA.revocationStore.MarkRevoked(ctx, "u-cache-1", aheadWatermark))
	accessSkew, _, err := svcB.GenerateTokens(ctx, uActive)
	require.NoError(t, err)
	_, _, errSkewA := svcA.ValidateToken(ctx, accessSkew)
	require.NoError(t, errSkewA, "NextIssuedNanoForUser must advance past ahead-pod Redis watermark on re-login")
	_, _, errSkewB := svcB.ValidateToken(ctx, accessSkew)
	require.NoError(t, errSkewB)

	// Now Pod C (whose wall clock is STILL behind aheadWatermark!) executes Logout(accessSkew):
	// `issued_max` in Redis ensures Pod C advances revocation past `accessSkew`'s iat_ns!
	require.NoError(t, svcC.Logout(ctx, accessSkew))
	require.Eventually(t, func() bool {
		_, _, errOnB := svcB.ValidateToken(ctx, accessSkew)
		return errOnB != nil
	}, 600*time.Millisecond, 30*time.Millisecond, "Lagged Pod C Logout must still revoke token minted after skewed Pod A watermark")

	// Mint `access3` and test SetUserActive(false) cross-replica freeze
	time.Sleep(2 * time.Millisecond)
	access3, _, err := svcA.GenerateTokens(ctx, uActive)
	require.NoError(t, err)
	_, _, err = svcA.ValidateToken(ctx, access3)
	require.NoError(t, err)
	_, _, err = svcB.ValidateToken(ctx, access3)
	require.NoError(t, err)

	_, err = svcA.SetUserActive(ctx, "u-cache-1", "admin-1", false)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, _, errFreezeB := svcB.ValidateToken(ctx, access3)
		return errFreezeB != nil
	}, 600*time.Millisecond, 30*time.Millisecond, "Replica B must reject cached token within <1s when account is disabled on Replica A")
}

func TestStageB_DockerfileAirgapArgsAndProdRestoreContract(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")

	dfApp, err := os.ReadFile(filepath.Join(repoRoot, "docker", "Dockerfile.app"))
	require.NoError(t, err)
	appStr := string(dfApp)
	for _, token := range []string{
		"ARG NODE_IMAGE=",
		"ARG GOLANG_IMAGE=",
		"ARG DEBIAN_IMAGE=",
		"ARG RUSTUP_DIST_SERVER=",
		"ARG RUSTUP_UPDATE_ROOT=",
		"ARG GOPROXY_ARG",
		"ARG APK_MIRROR_ARG",
	} {
		assert.Contains(t, appStr, token, "Dockerfile.app must expose offline build arg %s", token)
	}

	dfDoc, err := os.ReadFile(filepath.Join(repoRoot, "docker", "Dockerfile.docreader"))
	require.NoError(t, err)
	docStr := string(dfDoc)
	for _, token := range []string{
		"ARG PYTHON_IMAGE=",
		"ARG APT_MIRROR=",
		"ARG PIP_INDEX_URL=",
		"ARG UV_INDEX_URL=",
		"ARG GRPC_HEALTH_PROBE_URL=",
		"ARG ONNX_PROVIDER=",
		"fonts-noto-cjk",
		"fc-cache",
	} {
		assert.Contains(t, docStr, token, "Dockerfile.docreader must contain Stage B air-gap/CJK/ONNX token %s", token)
	}

	restoreSh, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "prod-restore.sh"))
	require.NoError(t, err)
	restoreStr := string(restoreSh)
	for _, token := range []string{
		"load_env_safely",
		"--check-only",
		"--confirm-restore",
		"PGDMP",
		"schema_migrations",
	} {
		assert.Contains(t, restoreStr, token, "scripts/prod-restore.sh must contain safety/verification token %s", token)
	}
}
