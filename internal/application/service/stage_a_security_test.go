package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStageADingTalkCallbackQuerySignatureReplayAndEncryptedAck(t *testing.T) {
	cfg := testCallbackConfig()
	now := time.Unix(1733500000, 0)
	tsStr := strconv.FormatInt(now.UnixMilli(), 10)
	nonce := "nonce-query-1"

	// 1. Real DingTalk Open Platform check_url handshake: signature/timestamp/nonce in URL query, body only {"encrypt":"..."}
	encCheck, err := encryptDingTalkPayload(t, cfg.AESKey, `{"EventType":"check_url"}`, cfg.CorpID)
	require.NoError(t, err)
	sigCheck := signCallback(cfg.Token, tsStr, nonce, encCheck)
	bodyOnlyEncrypt, _ := json.Marshal(map[string]string{"encrypt": encCheck})

	events, isCheckURL, err := cfg.VerifyAndDecryptRequest(sigCheck, tsStr, nonce, bodyOnlyEncrypt, now)
	require.NoError(t, err)
	assert.True(t, isCheckURL)
	require.Len(t, events, 1)
	assert.Equal(t, "check_url", events[0].EventType)

	// 2. Replay outside ±5m window must be rejected
	_, _, err = cfg.VerifyAndDecryptRequest(sigCheck, tsStr, nonce, bodyOnlyEncrypt, now.Add(6*time.Minute))
	assert.ErrorIs(t, err, ErrInvalidDingTalkCallback)

	// 3. Encrypted "success" response round-trips cleanly
	ack, err := cfg.BuildEncryptedAck("success", now)
	require.NoError(t, err)
	plain, ackCorp, err := cfg.decrypt(ack["encrypt"])
	require.NoError(t, err)
	assert.Equal(t, "success", string(plain))
	assert.Equal(t, cfg.CorpID, ackCorp)
	assert.Equal(t, signCallback(cfg.Token, ack["timeStamp"], ack["nonce"], ack["encrypt"]), ack["msg_signature"])
}

func TestStageASQLCheckerDollarQuotingAndPostgresFileFuncs(t *testing.T) {
	checker := NewSQLChecker()
	allow := map[string]struct{}{"orders": {}}

	// Safe dollar-quoted literal containing keywords/semicolons must be treated as string, not multi-statement/DDL
	res, err := checker.Check(`SELECT id FROM orders WHERE note = $$hello; DROP TABLE orders$$`, allow, nil, 50)
	require.NoError(t, err)
	assert.Equal(t, []string{"orders"}, res.Tables)

	// Dangerous Postgres functions outside string literal must be blocked
	for _, badSQL := range []string{
		`SELECT set_config('log_statement', 'none', false) FROM orders`,
		`SELECT pg_ls_dir('/etc') FROM orders`,
		`SELECT lo_import('/etc/passwd') FROM orders`,
		`SELECT pg_read_binary_file('pg_hba.conf') FROM orders`,
	} {
		_, err := checker.Check(badSQL, allow, nil, 50)
		assert.ErrorIs(t, err, ErrSQLRejected, "expected rejection for: %s", badSQL)
	}
}

func TestStageAReadOnlyVerifierScansBeyond50TablesAndFailsClosedOnMySQL(t *testing.T) {
	ctx := context.Background()
	verifier := NewExternalDBReadOnlyVerifier()

	t.Run("postgres 60th table writable is caught (no LIMIT 50 blind spot)", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		mock.ExpectQuery("SELECT rolsuper,").
			WillReturnRows(sqlmock.NewRows([]string{"rolsuper", "db_create", "schema_create"}).AddRow(false, false, false))
		mock.ExpectQuery("SELECT pg_is_in_recovery").
			WillReturnRows(sqlmock.NewRows([]string{"pg_is_in_recovery"}).AddRow(false))
		mock.ExpectQuery("FROM pg_settings WHERE name = 'default_transaction_read_only'").
			WillReturnRows(sqlmock.NewRows([]string{"ro"}).AddRow(false))

		rows := sqlmock.NewRows([]string{"full_name", "can_insert", "can_update", "can_delete", "can_truncate"})
		for i := 1; i <= 60; i++ {
			writable := i == 60
			rows.AddRow(fmt.Sprintf(`"public"."tbl_%02d"`, i), writable, false, false, false)
		}
		mock.ExpectQuery("FROM pg_class c").WillReturnRows(rows)

		res, err := verifier.Verify(ctx, db, &types.ExternalDataSource{Driver: types.ExternalDBPostgres})
		require.NoError(t, err)
		assert.False(t, res.ReadOnly)
		assert.Contains(t, res.Reason, `"public"."tbl_60"`)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("mysql SHOW GRANTS failure fails closed when read_only=0 and blocks EXECUTE", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		mock.ExpectQuery("SHOW GRANTS FOR CURRENT_USER").
			WillReturnError(errors.New("command denied"))
		mock.ExpectQuery("SELECT COALESCE\\(@@global.read_only").
			WillReturnRows(sqlmock.NewRows([]string{"gro", "sro", "txro"}).AddRow(0, 0, 0))

		res, err := verifier.Verify(ctx, db, &types.ExternalDataSource{Driver: types.ExternalDBMySQL})
		require.NoError(t, err)
		assert.False(t, res.ReadOnly)
		assert.Contains(t, res.Reason, "fail-closed")

		db2, mock2, err := sqlmock.New()
		require.NoError(t, err)
		defer db2.Close()
		mock2.ExpectQuery("SHOW GRANTS FOR CURRENT_USER").
			WillReturnRows(sqlmock.NewRows([]string{"grants"}).AddRow("GRANT SELECT, EXECUTE ON `erp`.* TO 'u'@'%'"))
		res2, err := verifier.Verify(ctx, db2, &types.ExternalDataSource{Driver: types.ExternalDBMySQL})
		require.NoError(t, err)
		assert.False(t, res2.ReadOnly)
		assert.Contains(t, res2.Reason, "EXECUTE")
	})
}

func TestStageAExternalDBTLSModes(t *testing.T) {
	name, err := registerMySQLTLSForHost("mysql.internal.example.com")
	require.NoError(t, err)
	assert.Contains(t, name, "fengfan_tls_")

	dbMSSQL, err := openSQLServer(&types.ExternalDataSource{
		Driver:   types.ExternalDBSQLServer,
		Host:     "sql.example.com",
		Port:     1433,
		Database: "ERP",
		Username: "ro",
		TLSMode:  "require",
	}, "secret")
	require.NoError(t, err)
	_ = dbMSSQL.Close()
}

type stageAStubChatModel struct{}

func (stageAStubChatModel) Chat(_ context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
	return &types.ChatResponse{Content: "workflow ok"}, nil
}
func (stageAStubChatModel) ChatStream(_ context.Context, _ []chat.Message, _ *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	return nil, nil
}
func (stageAStubChatModel) GetModelName() string { return "stub" }
func (stageAStubChatModel) GetModelID() string   { return "m-stub" }

type stageAStubModelService struct {
	interfaces.ModelService
}

func (stageAStubModelService) GetChatModel(_ context.Context, _ string) (chat.Chat, error) {
	return stageAStubChatModel{}, nil
}

func TestStageAWorkflowExecLLMNodeReleasesBudgetInflightReservation(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	budgetSvc, _, _, _, _ := newTestBudgetQuotaSvc()
	budgetSvc.SetRedisClient(rdb)

	_, err := budgetSvc.Create(context.Background(), types.Caller{TenantID: 1, UserID: "admin"}, BudgetQuotaCreateInput{
		ScopeType:         "company",
		ScopeID:           "1",
		MonthlyTokenLimit: 5000, // Only allows 1 x 4000-token pre-deduction at a time!
		OverLimitAction:   "block",
	})
	require.NoError(t, err)

	wfSvc := &AgentWorkflowService{
		modelService:  stageAStubModelService{},
		budgetService: budgetSvc,
	}

	// Execute 3 sequential workflow LLM nodes without HTTP RequestID in ctx.
	// Before Stage A fix, run #2 failed with "budget blocked" because run #1 leaked 4000 inflight tokens!
	ctx := types.WithCaller(context.Background(), types.Caller{
		UserID:   "zhangsan",
		TenantID: 11,
		Role:     types.TenantRoleAdmin,
	})
	ec := &workflowExecContext{
		TenantID: 11,
		ActorID:  "zhangsan",
		RunID:    "run-1",
		State:    newWorkflowRuntimeState(map[string]any{}, map[string]any{}),
	}
	for i := range 3 {
		_, out, err := wfSvc.execLLMNode(ctx, ec, map[string]any{
			"model_id": "m-stub",
			"prompt":   fmt.Sprintf("step %d", i),
		})
		require.NoError(t, err, "sequential workflow LLM node %d should not leak inflight reservation", i)
		assert.Equal(t, "workflow ok", out["text"])
	}
}

func TestStageAMemberReactivationAndDirectorySyncRevival(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.TenantMember{}))

	memberRepo := apprepo.NewTenantMemberRepository(db)
	memberSvc := NewTenantMemberService(memberRepo, nil, nil, nil)
	ctx := context.Background()

	// Seed a suspended membership row
	require.NoError(t, memberRepo.Create(ctx, &types.TenantMember{
		UserID: "u-revive", TenantID: 21, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusSuspended,
	}))
	gotActive, err := memberSvc.GetMembership(ctx, "u-revive", 21)
	require.NoError(t, err)
	assert.Nil(t, gotActive)

	// AddMember revives the suspended row cleanly instead of failing on unique constraint
	revived, err := memberSvc.AddMember(ctx, "u-revive", 21, types.TenantRoleAdmin, nil)
	require.NoError(t, err)
	require.NotNil(t, revived)
	assert.Equal(t, types.TenantMemberStatusActive, revived.Status)
	assert.Equal(t, types.TenantRoleAdmin, revived.Role)

	// SoftDelete and ensure directory sync ensureTenantMembership revives soft-deleted row
	require.NoError(t, memberRepo.SoftDelete(ctx, "u-revive", 21))
	syncSvc := &dingTalkDirectorySync{}
	added, changed, err := syncSvc.ensureTenantMembership(db, 21, "u-revive", false)
	require.NoError(t, err)
	assert.True(t, added)
	assert.False(t, changed)

	afterSync, err := memberSvc.GetMembership(ctx, "u-revive", 21)
	require.NoError(t, err)
	require.NotNil(t, afterSync)
	assert.Equal(t, types.TenantMemberStatusActive, afterSync.Status)
	assert.Equal(t, types.TenantRoleContributor, afterSync.Role)
}

func TestStageALogoutMarksRevocationStoreAndSameSecondReloginClearsIt(t *testing.T) {
	t.Setenv("JWT_SECRET", "stage-a-test-jwt-secret-at-least-32-bytes!!")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.AuthToken{}))

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	revStore := authrevocation.NewStore(rdb)

	userRepo := apprepo.NewUserRepository(db)
	tokenRepo := apprepo.NewAuthTokenRepository(db)
	u := &types.User{ID: "u-logout-1", Username: "logoutuser", Email: "lo@example.com", TenantID: 1, IsActive: true}
	require.NoError(t, userRepo.CreateUser(context.Background(), u))

	svc := &userService{
		userRepo:        userRepo,
		tokenRepo:       tokenRepo,
		revocationStore: revStore,
	}

	ctx := context.Background()
	acc1, _, err := svc.GenerateTokens(ctx, u)
	require.NoError(t, err)
	assert.False(t, revStore.IsRevoked(ctx, u.ID, time.Now().Unix()))

	// Logout immediately records watermark in revocationStore
	require.NoError(t, svc.Logout(ctx, acc1))
	assert.True(t, revStore.IsRevoked(ctx, u.ID, time.Now().Unix()))

	// Immediate re-login within the same Unix second mints a monotonic post-logout iat_ns token:
	// pre-logout acc1 stays permanently revoked while fresh acc2 validates immediately!
	acc2, _, err := svc.GenerateTokens(ctx, u)
	require.NoError(t, err)
	_, _, errOld := svc.ValidateToken(ctx, acc1)
	require.Error(t, errOld, "pre-logout token acc1 must stay revoked after re-login")
	validatedUser, _, err := svc.ValidateToken(ctx, acc2)
	require.NoError(t, err)
	assert.Equal(t, u.ID, validatedUser.ID)
}
