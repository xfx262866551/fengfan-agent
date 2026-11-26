package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type failingExtConnector struct {
	err error
}

func (f *failingExtConnector) Open(_ context.Context, _ *types.ExternalDataSource, _ string) (*sql.DB, error) {
	return nil, f.err
}

type stubHealthDocReader struct {
	interfaces.DocumentReader
	connected bool
	engines   []types.ParserEngineInfo
	err       error
}

func (s *stubHealthDocReader) IsConnected() bool {
	return s.connected
}

func (s *stubHealthDocReader) ListEngines(_ context.Context, _ map[string]string) ([]types.ParserEngineInfo, error) {
	return s.engines, s.err
}

type stubHealthVectorSvc struct {
	interfaces.VectorStoreService
	errs map[types.RetrieverEngineType]error
}

func (s *stubHealthVectorSvc) TestConnection(_ context.Context, engine types.RetrieverEngineType, _ types.ConnectionConfig) (string, error) {
	if s.errs != nil {
		if err, ok := s.errs[engine]; ok {
			return "", err
		}
	}
	return "1.0.0", nil
}

type stubHealthVectorRepo struct {
	interfaces.VectorStoreRepository
	listErr error
}

func (s *stubHealthVectorRepo) List(_ context.Context, _ uint64) ([]*types.VectorStore, error) {
	return nil, s.listErr
}

func TestSanitizeHealthErrorRedactsSecrets(t *testing.T) {
	cases := []struct {
		raw       string
		forbidden []string
	}{
		{
			raw:       "dial tcp 10.0.0.5:5432 failed: postgres://oa_ro:SuperSecretPass123@10.0.0.5:5432/oa?sslmode=disable",
			forbidden: []string{"SuperSecretPass123"},
		},
		{
			raw:       "redis dial failed: redis://:mysecret99@127.0.0.1:6379/0",
			forbidden: []string{"mysecret99"},
		},
		{
			raw:       "pg connect failed: postgres://user:p@ss/word@10.0.0.1:5432/db?sslmode=disable",
			forbidden: []string{"p@ss/word"},
		},
		{
			raw:       "mysql dial failed: oa_ro:MySQLSecret88@tcp(10.0.0.1:3306)/oa",
			forbidden: []string{"MySQLSecret88"},
		},
		{
			raw:       "libpq error: host=10.0.0.1 password='my_secret' user=oa_ro",
			forbidden: []string{"my_secret"},
		},
		{
			raw:       `libpq error: host=10.0.0.1 password="my_dq_secret" user=oa_ro`,
			forbidden: []string{"my_dq_secret"},
		},
		{
			raw:       `payload={"api_key":"jsonSec1","password":"jsonSec2","app_secret":"jsonSec3"}`,
			forbidden: []string{"jsonSec1", "jsonSec2", "jsonSec3"},
		},
		{
			raw:       "headers: client_secret=cs999 access_token=at888 SecretKey=sk777 AppSecret=as666 x-api-key: xak555",
			forbidden: []string{"cs999", "at888", "sk777", "as666", "xak555"},
		},
		{
			raw:       "upstream failed api_key=sk-live-secret99999 token=tok_xyz_12345",
			forbidden: []string{"sk-live-secret99999", "tok_xyz_12345"},
		},
		{
			raw:       "Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.secret",
			forbidden: []string{"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9"},
		},
		{
			raw:       `{"api_key":"truncated_secret_999`,
			forbidden: []string{"truncated_secret_999"},
		},
		{
			raw:       `host=10.0.0.1 password='truncated_123`,
			forbidden: []string{"truncated_123"},
		},
		{
			raw:       `upstream returned {\"api_key\":\"escSec1\",\"password\":\"escSec2\",\"host\":\"10.0.0.1\"}`,
			forbidden: []string{"escSec1", "escSec2"},
		},
		{
			raw:       `{\"api_key\":\"escTrunc999`,
			forbidden: []string{"escTrunc999"},
		},
	}
	for _, tc := range cases {
		sanitized := SanitizeHealthError(tc.raw)
		for _, f := range tc.forbidden {
			require.NotContains(t, sanitized, f, "raw=%q", tc.raw)
		}
	}

	preserved := SanitizeHealthError("skipping unhealthy skill_runner on primary_key")
	require.Equal(t, "skipping unhealthy skill_runner on primary_key", preserved)

	known := "s3cr3t!@#pass"
	scrubbed := SanitizeHealthErrorWithSecrets("failed with "+known+" and escaped "+url.QueryEscape(known), known)
	require.NotContains(t, scrubbed, known)
	require.NotContains(t, scrubbed, url.QueryEscape(known))
}

func TestHealthOverviewServiceSevenComponentsFaultAndZeroSecretLeakage(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "test-aes-key-32-bytes-exact-160!")
	t.Setenv("RETRIEVE_DRIVER", "postgres")
	t.Setenv("DINGTALK_APPROVAL_CALLBACK_SECRET", "dt-secret-should-not-leak-999")

	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.Model{},
		&types.ModelPool{},
		&types.ModelPoolMember{},
		&types.ExternalDataSource{},
	))
	require.NoError(t, db.Exec(`CREATE TABLE IF NOT EXISTS im_channels (
		id VARCHAR(36) PRIMARY KEY,
		tenant_id INTEGER NOT NULL,
		platform VARCHAR(20) NOT NULL,
		enabled BOOLEAN NOT NULL DEFAULT 1,
		credentials TEXT NOT NULL DEFAULT '{}',
		deleted_at DATETIME
	)`).Error)

	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "风帆总公司", Status: types.DepartmentStatusActive}).Error)

	// Model pool with 2 members where m.ID != m.ModelID; cooling is keyed by m.ModelID -> degraded
	require.NoError(t, db.Create(&types.Model{ID: "model-real-1", TenantID: 1, Name: "chat-1", Type: types.ModelTypeKnowledgeQA}).Error)
	require.NoError(t, db.Create(&types.Model{ID: "model-real-2", TenantID: 1, Name: "chat-2", Type: types.ModelTypeKnowledgeQA}).Error)
	require.NoError(t, db.Create(&types.ModelPool{ID: "pool-1", TenantID: 1, Name: "对话高可用池", ModelType: types.ModelTypeKnowledgeQA, Enabled: true, IsDefault: true}).Error)
	require.NoError(t, db.Create(&types.ModelPoolMember{ID: "mem-1", PoolID: "pool-1", ModelID: "model-real-1", Priority: 1, Weight: 10, Enabled: true}).Error)
	require.NoError(t, db.Create(&types.ModelPoolMember{ID: "mem-2", PoolID: "pool-1", ModelID: "model-real-2", Priority: 2, Weight: 10, Enabled: true}).Error)

	healthStore := pool.NewMemoryHealth()
	healthStore.RecordFailure(context.Background(), "model-real-1", pool.OutcomeUnavailable, "upstream 429", 1, 60*time.Second)

	// External datasource whose Open returns a secret-laden error (including URL-escaped password)
	rawExtPass := "SuperSecretOAPass!@#"
	cipher, err := utils.EncryptStoredSecret(rawExtPass)
	require.NoError(t, err)
	extRepo := repository.NewExternalDataSourceRepository(db)
	require.NoError(t, extRepo.Create(context.Background(), &types.ExternalDataSource{
		ID:             "ds-oa-1",
		TenantID:       1,
		Name:           "生产OA只读库",
		Driver:         types.ExternalDBPostgres,
		Host:           "10.8.8.8",
		Port:           5432,
		Database:       "oa_prod",
		Username:       "oa_ro",
		PasswordCipher: cipher,
		Enabled:        true,
	}))

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	svc := NewHealthOverviewService(
		db,
		rdb,
		nil,
		nil,
		nil,
		nil,
		repository.NewModelPoolRepository(db),
		healthStore,
		extRepo,
		NewTenantService(repository.NewTenantRepository(db), nil, nil),
	).WithExternalDBConnector(&failingExtConnector{
		err: errors.New("connect failed postgres://oa_ro:" + url.QueryEscape(rawExtPass) + "@10.8.8.8:5432/oa_prod password=LeakCheck999"),
	})

	ov, err := svc.Probe(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, ov.Components, 7)
	require.Equal(t, types.HealthStatusDown, ov.OverallStatus)

	byKey := map[string]types.HealthComponent{}
	for _, c := range ov.Components {
		byKey[c.Key] = c
	}
	require.Equal(t, types.HealthStatusHealthy, byKey["database"].Status)
	require.Equal(t, types.HealthStatusHealthy, byKey["redis"].Status)
	require.Equal(t, types.HealthStatusHealthy, byKey["vector_store"].Status)
	require.Equal(t, types.HealthStatusDegraded, byKey["model_pool"].Status)
	require.Equal(t, 1, byKey["model_pool"].Details["healthy_members"])
	require.Equal(t, 1, byKey["model_pool"].Details["cooling_members"])
	require.Equal(t, types.HealthStatusHealthy, byKey["im_channels"].Status)
	require.GreaterOrEqual(t, byKey["im_channels"].LatencyMs, int64(0))
	require.Equal(t, types.HealthStatusDown, byKey["external_datasources"].Status)
	require.GreaterOrEqual(t, byKey["external_datasources"].LatencyMs, int64(0))

	// Strictly assert ZERO secret leakage in serialized output
	rawJSON, err := json.Marshal(ov)
	require.NoError(t, err)
	body := string(rawJSON)
	require.NotContains(t, body, "SuperSecretOAPass")
	require.NotContains(t, body, url.QueryEscape(rawExtPass))
	require.NotContains(t, body, "LeakCheck999")
	require.NotContains(t, body, "dt-secret-should-not-leak-999")
	require.NotContains(t, body, "oa_ro")

	// Simulate Redis down + all pool members cooling -> model_pool becomes down, redis becomes down
	mr.Close()
	healthStore.RecordFailure(context.Background(), "model-real-2", pool.OutcomeUnavailable, "upstream 503", 1, 60*time.Second)
	ov2, err := svc.Probe(context.Background(), 1)
	require.NoError(t, err)
	byKey2 := map[string]types.HealthComponent{}
	for _, c := range ov2.Components {
		byKey2[c.Key] = c
	}
	require.Equal(t, types.HealthStatusDown, byKey2["redis"].Status)
	require.Equal(t, types.HealthStatusDown, byKey2["model_pool"].Status)
}

func TestHealthOverviewDocParserVectorStoreAndIMChannelProbes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}))
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "风帆总公司", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Exec(`CREATE TABLE IF NOT EXISTS im_channels (
		id VARCHAR(36) PRIMARY KEY,
		tenant_id INTEGER NOT NULL,
		platform VARCHAR(20) NOT NULL,
		enabled BOOLEAN NOT NULL DEFAULT 1,
		credentials TEXT NOT NULL DEFAULT '{}',
		deleted_at DATETIME
	)`).Error)

	// 1. DocParser unconfigured even when docReader client exists without address
	docStub := &stubHealthDocReader{connected: false, err: errors.New("connection refused")}
	svc := NewHealthOverviewService(db, nil, nil, docStub, nil, nil, nil, nil, nil, NewTenantService(repository.NewTenantRepository(db), nil, nil))
	t.Setenv("DOCREADER_ADDR", "")
	t.Setenv("MINERU_ENDPOINT", "")
	compUnconf := svc.probeDocParser(context.Background(), 1)
	require.Equal(t, types.HealthStatusUnconfigured, compUnconf.Status)

	// 2. DocParser configured -> executes real ListEngines probe and reports down when failing
	t.Setenv("DOCREADER_ADDR", "127.0.0.1:50051")
	compDown := svc.probeDocParser(context.Background(), 1)
	require.Equal(t, types.HealthStatusDown, compDown.Status)
	docStub.err = nil
	docStub.engines = []types.ParserEngineInfo{{Name: "builtin", Available: true}}
	compOK := svc.probeDocParser(context.Background(), 1)
	require.Equal(t, types.HealthStatusHealthy, compOK.Status)

	// 3. DocParser TCP probe when docReader client is nil
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	t.Setenv("DOCREADER_ADDR", ln.Addr().String())
	svcNoClient := NewHealthOverviewService(db, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	require.Equal(t, types.HealthStatusHealthy, svcNoClient.probeDocParser(context.Background(), 1).Status)

	// 4. VectorStore multi-driver RETRIEVE_DRIVER=postgres,qdrant + Repo List error
	t.Setenv("RETRIEVE_DRIVER", "postgres,qdrant")
	vecSvc := &stubHealthVectorSvc{errs: map[types.RetrieverEngineType]error{
		types.QdrantRetrieverEngineType: errors.New("qdrant dial failed api_key=qdrant-secret-1"),
	}}
	svcVec := NewHealthOverviewService(db, nil, nil, nil, vecSvc, nil, nil, nil, nil, nil)
	vecComp := svcVec.probeVectorStore(context.Background(), 1)
	require.Equal(t, types.HealthStatusDegraded, vecComp.Status)
	require.NotContains(t, vecComp.Message, "qdrant-secret-1")

	svcVecErr := NewHealthOverviewService(db, nil, nil, nil, vecSvc, &stubHealthVectorRepo{listErr: errors.New("db error")}, nil, nil, nil, nil)
	require.Equal(t, types.HealthStatusDown, svcVecErr.probeVectorStore(context.Background(), 1).Status)

	// 5. IM channels with empty {} credentials must NOT be reported healthy
	require.NoError(t, db.Exec(`INSERT INTO im_channels (id, tenant_id, platform, enabled, credentials) VALUES ('im-empty', 1, 'dingtalk', 1, '{}')`).Error)
	imComp := svc.probeIMChannels(context.Background())
	require.Equal(t, types.HealthStatusDegraded, imComp.Status)
}
