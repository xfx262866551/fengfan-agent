package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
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

func TestSanitizeHealthErrorRedactsSecrets(t *testing.T) {
	cases := []string{
		"dial tcp 10.0.0.5:5432 failed: postgres://oa_ro:SuperSecretPass123@10.0.0.5:5432/oa?sslmode=disable",
		"auth failed password=TopSecret99 user=admin",
		"upstream failed api_key=sk-live-secret99999 token=tok_xyz_12345",
		"Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.secret",
	}
	for _, raw := range cases {
		sanitized := SanitizeHealthError(raw)
		require.NotContains(t, sanitized, "SuperSecretPass123")
		require.NotContains(t, sanitized, "TopSecret99")
		require.NotContains(t, sanitized, "sk-live-secret99999")
		require.NotContains(t, sanitized, "tok_xyz_12345")
		require.NotContains(t, sanitized, "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9")
	}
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

	// Model pool with 2 members, 1 cooling -> degraded
	require.NoError(t, db.Create(&types.Model{ID: "m1", TenantID: 1, Name: "chat-1", Type: types.ModelTypeKnowledgeQA}).Error)
	require.NoError(t, db.Create(&types.Model{ID: "m2", TenantID: 1, Name: "chat-2", Type: types.ModelTypeKnowledgeQA}).Error)
	require.NoError(t, db.Create(&types.ModelPool{ID: "pool-1", TenantID: 1, Name: "对话高可用池", ModelType: types.ModelTypeKnowledgeQA, Enabled: true, IsDefault: true}).Error)
	require.NoError(t, db.Create(&types.ModelPoolMember{ID: "mem-1", PoolID: "pool-1", ModelID: "m1", Priority: 1, Weight: 10, Enabled: true}).Error)
	require.NoError(t, db.Create(&types.ModelPoolMember{ID: "mem-2", PoolID: "pool-1", ModelID: "m2", Priority: 2, Weight: 10, Enabled: true}).Error)

	healthStore := pool.NewMemoryHealth()
	healthStore.RecordFailure(context.Background(), "mem-1", pool.OutcomeUnavailable, "upstream 429", 1, 60*time.Second)

	// External datasource whose Open returns a secret-laden error
	cipher, err := utils.EncryptStoredSecret("SuperSecretOAPass!@#")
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
		err: errors.New("connect failed postgres://oa_ro:SuperSecretOAPass!@#@10.8.8.8:5432/oa_prod password=LeakCheck999"),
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
	require.Equal(t, types.HealthStatusDown, byKey["external_datasources"].Status)

	// Strictly assert ZERO secret leakage in serialized output
	rawJSON, err := json.Marshal(ov)
	require.NoError(t, err)
	body := string(rawJSON)
	require.NotContains(t, body, "SuperSecretOAPass")
	require.NotContains(t, body, "LeakCheck999")
	require.NotContains(t, body, "dt-secret-should-not-leak-999")
	require.NotContains(t, body, "oa_ro")

	// Simulate Redis down + all pool members cooling -> model_pool becomes down, redis becomes down
	mr.Close()
	healthStore.RecordFailure(context.Background(), "mem-2", pool.OutcomeUnavailable, "upstream 503", 1, 60*time.Second)
	ov2, err := svc.Probe(context.Background(), 1)
	require.NoError(t, err)
	byKey2 := map[string]types.HealthComponent{}
	for _, c := range ov2.Components {
		byKey2[c.Key] = c
	}
	require.Equal(t, types.HealthStatusDown, byKey2["redis"].Status)
	require.Equal(t, types.HealthStatusDown, byKey2["model_pool"].Status)
}
