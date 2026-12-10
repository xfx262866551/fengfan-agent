package container

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务137/#4：测试 PostgreSQL GORM 与 golang-migrate DSN 支持 DB_SSLMODE（默认 disable 与云 RDS require/verify-full）。
func TestPostgresDSNBuilderSupportsSSLMode(t *testing.T) {
	t.Run("default sslmode is disable when DB_SSLMODE is unset or blank", func(t *testing.T) {
		t.Setenv("DB_SSLMODE", "")
		assert.Equal(t, "disable", resolvePostgresSSLMode())

		gormDSN := buildPostgresGormDSN("127.0.0.1", "5432", "postgres", "pw123", "WeKnora", resolvePostgresSSLMode())
		assert.Contains(t, gormDSN, "sslmode=disable")
		assert.Contains(t, gormDSN, "host=127.0.0.1 port=5432 user=postgres")

		migrateDSN, skipEmb := buildPostgresMigrateDSN(
			"127.0.0.1", "5432", "postgres", "pw!@#", "WeKnora", resolvePostgresSSLMode(), "postgres",
		)
		assert.Equal(t, "false", skipEmb)
		assert.Equal(t, "postgres://postgres:pw%21%40%23@127.0.0.1:5432/WeKnora?sslmode=disable&options=-c%20app.skip_embedding=false", migrateDSN)
	})

	t.Run("custom DB_SSLMODE=require and verify-full for cloud RDS", func(t *testing.T) {
		t.Setenv("DB_SSLMODE", "require")
		assert.Equal(t, "require", resolvePostgresSSLMode())

		gormDSN := buildPostgresGormDSN("rds.aliyuncs.com", "5432", "ff_user", "secret", "fengfan", resolvePostgresSSLMode())
		assert.Contains(t, gormDSN, "sslmode=require")

		migrateDSN, skipEmb := buildPostgresMigrateDSN(
			"rds.aliyuncs.com", "5432", "ff_user", "secret", "fengfan", resolvePostgresSSLMode(), "qdrant",
		)
		assert.Equal(t, "true", skipEmb)
		assert.Contains(t, migrateDSN, "sslmode=require&options=-c%20app.skip_embedding=true")

		t.Setenv("DB_SSLMODE", "verify-full")
		migrateFull, _ := buildPostgresMigrateDSN(
			"rds.tencentcloud.com", "5432", "ff_user", "secret", "fengfan", resolvePostgresSSLMode(), "postgres",
		)
		assert.Contains(t, migrateFull, "sslmode=verify-full")
	})

	t.Run("strong passwords with spaces quotes backslashes and equals are escaped safely", func(t *testing.T) {
		gormDSN := buildPostgresGormDSN("rds.example.com", "5432", "ff user", `p'w \=1`, "ff_db", "require")
		assert.Contains(t, gormDSN, `user='ff user'`)
		assert.Contains(t, gormDSN, `password='p\'w \\=1'`)
		assert.Contains(t, gormDSN, `dbname=ff_db`)

		migrateDSN, _ := buildPostgresMigrateDSN("rds.example.com", "5432", "u@corp", `p'w #?=`, "my db", "require", "postgres")
		assert.Contains(t, migrateDSN, "postgres://u%40corp:p%27w%20%23%3F=@rds.example.com:5432/my%20db?sslmode=require")
		parsedDSN, parseErr := url.Parse(migrateDSN)
		assert.NoError(t, parseErr)
		if parsedDSN != nil && parsedDSN.User != nil {
			pw, _ := parsedDSN.User.Password()
			assert.Equal(t, "u@corp", parsedDSN.User.Username())
			assert.Equal(t, `p'w #?=`, pw)
		}
	})
}

// 任务137/#6：测试 GIN_MODE=release 启动期密钥强校验（JWT_SECRET 与 32 字节 SYSTEM_AES_KEY）。
func TestValidateStartupSecurity(t *testing.T) {
	validJWT := "prod-strong-jwt-secret-key-2026-fengfan"
	validAES := "0123456789abcdef0123456789abcdef" // 32 bytes

	// Release mode now also validates datastore credentials
	// (ValidateProductionDatastoreSecrets). Satisfy them up front so each subtest
	// exercises the secret it is actually about instead of failing early on
	// DB_PASSWORD. Subtests that clear JWT/AES still see their own error first,
	// because those are validated before the datastore check.
	t.Setenv("DB_PASSWORD", "test-strong-db-password-2026")
	t.Setenv("REDIS_PASSWORD", "test-strong-redis-password-2026")
	t.Setenv("NEO4J_PASSWORD", "")
	t.Setenv("NEO4J_AUTH", "")

	t.Run("release mode rejects missing or weak JWT_SECRET", func(t *testing.T) {
		err := ValidateStartupSecurity("release", "", validAES)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "JWT_SECRET is required")

		for _, weak := range []string{
			"your-jwt-secret-key",
			"changeme",
			"secret",
			"weknora-jwt-secret",
			"CHANGE-ME-jwt-secret",
		} {
			err = ValidateStartupSecurity("release", weak, validAES)
			require.Error(t, err, "weak secret %q must be rejected", weak)
			assert.Contains(t, err.Error(), "JWT_SECRET")
		}

		// < 16 bytes
		err = ValidateStartupSecurity("release", "short-12byte", validAES)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "at least 16 bytes")
	})

	t.Run("release mode rejects missing or non-32-byte SYSTEM_AES_KEY", func(t *testing.T) {
		err := ValidateStartupSecurity("release", validJWT, "")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "SYSTEM_AES_KEY is required")

		err = ValidateStartupSecurity("release", validJWT, "too-short-16byte")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exactly 32 bytes")

		err = ValidateStartupSecurity("release", validJWT, validAES+"extra")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exactly 32 bytes")
	})

	t.Run("release mode passes with strong JWT_SECRET and 32-byte SYSTEM_AES_KEY", func(t *testing.T) {
		require.NoError(t, ValidateStartupSecurity("release", validJWT, validAES))
	})

	t.Run("non-release development mode remains compatible when secrets are omitted", func(t *testing.T) {
		require.NoError(t, ValidateStartupSecurity("debug", "", ""))
		require.NoError(t, ValidateStartupSecurity("test", "changeme", "short"))
	})

	t.Run("release mode with STORAGE_TYPE=minio rejects empty or minioadmin credentials", func(t *testing.T) {
		t.Setenv("STORAGE_TYPE", "minio")
		t.Setenv("MINIO_ACCESS_KEY_ID", "minioadmin")
		t.Setenv("MINIO_SECRET_ACCESS_KEY", "prod-minio-secret-key-123")
		err := ValidateStartupSecurity("release", validJWT, validAES)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "MINIO_ACCESS_KEY_ID")

		t.Setenv("MINIO_ACCESS_KEY_ID", "prod-minio-access-key")
		t.Setenv("MINIO_SECRET_ACCESS_KEY", "minioadmin")
		err = ValidateStartupSecurity("release", validJWT, validAES)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "MINIO_SECRET_ACCESS_KEY")

		t.Setenv("MINIO_ACCESS_KEY_ID", "")
		t.Setenv("MINIO_SECRET_ACCESS_KEY", "prod-minio-secret-key-123")
		err = ValidateStartupSecurity("release", validJWT, validAES)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "MINIO_ACCESS_KEY_ID")

		t.Setenv("MINIO_ACCESS_KEY_ID", "prod-minio-access-key")
		t.Setenv("MINIO_SECRET_ACCESS_KEY", "prod-minio-secret-key-123")
		require.NoError(t, ValidateStartupSecurity("release", validJWT, validAES))

		t.Setenv("GIN_MODE", "release")
		t.Setenv("JWT_SECRET", validJWT)
		t.Setenv("SYSTEM_AES_KEY", validAES)
		require.NoError(t, ValidateStartupSecurityFromEnv())
	})

	t.Run("release mode rejects short or placeholder GRPC_AUTH_TOKEN, partial mTLS, and weak EVAL_RAGAS_API_KEY", func(t *testing.T) {
		t.Setenv("STORAGE_TYPE", "local")
		t.Setenv("GRPC_AUTH_TOKEN", "short-token")
		err := ValidateStartupSecurity("release", validJWT, validAES)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GRPC_AUTH_TOKEN")

		t.Setenv("GRPC_AUTH_TOKEN", "your-secret-token-at-least-16-bytes")
		err = ValidateStartupSecurity("release", validJWT, validAES)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GRPC_AUTH_TOKEN")

		t.Setenv("GRPC_AUTH_TOKEN", "prod-grpc-token-0123456789abcdef")
		t.Setenv("GRPC_TLS_ENABLED", "true")
		t.Setenv("GRPC_TLS_CERT", "/etc/docreader/tls/client.crt")
		t.Setenv("GRPC_TLS_KEY", "")
		err = ValidateStartupSecurity("release", validJWT, validAES)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GRPC_TLS_CERT and GRPC_TLS_KEY")

		t.Setenv("GRPC_TLS_KEY", "/etc/docreader/tls/client.key")
		t.Setenv("EVAL_RAGAS_API_KEY", "changeme-ragas-secret-key")
		err = ValidateStartupSecurity("release", validJWT, validAES)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "EVAL_RAGAS_API_KEY")

		t.Setenv("EVAL_RAGAS_API_KEY", "prod-ragas-token-0123456789abcdef")
		require.NoError(t, ValidateStartupSecurity("release", validJWT, validAES))
	})
}

// 任务137/#3：测试 GIN_MODE=release 或 AUTO_MIGRATE_STRICT=true 时数据库迁移失败 fail-fast。
func TestAutoMigrateStrictFailFast(t *testing.T) {
	simErr := errors.New("pq: permission denied to create role")

	t.Setenv("GIN_MODE", "release")
	t.Setenv("AUTO_MIGRATE_STRICT", "")
	assert.True(t, isStrictAutoMigrate())
	err := handleAutoMigrateError(context.Background(), simErr, isStrictAutoMigrate())
	require.Error(t, err)
	assert.ErrorIs(t, err, simErr)

	t.Setenv("GIN_MODE", "debug")
	t.Setenv("AUTO_MIGRATE_STRICT", "true")
	assert.True(t, isStrictAutoMigrate())
	err = handleAutoMigrateError(context.Background(), simErr, isStrictAutoMigrate())
	require.Error(t, err)

	t.Setenv("GIN_MODE", "debug")
	t.Setenv("AUTO_MIGRATE_STRICT", "false")
	assert.False(t, isStrictAutoMigrate())
	assert.NoError(t, handleAutoMigrateError(context.Background(), simErr, isStrictAutoMigrate()))
}

func TestResolveAutoRecoverDirtyDefaultsFalseInRelease(t *testing.T) {
	assert.False(t, resolveAutoRecoverDirty("release", ""))
	assert.True(t, resolveAutoRecoverDirty("release", "true"))
	assert.False(t, resolveAutoRecoverDirty("release", "false"))
	assert.True(t, resolveAutoRecoverDirty("debug", ""))
	assert.False(t, resolveAutoRecoverDirty("debug", "false"))
}

func TestRunPostMigrationBootstrapWiresModelValidator(t *testing.T) {
	prev := types.ValidateModelParameters
	t.Cleanup(func() { types.ValidateModelParameters = prev })
	types.ValidateModelParameters = nil

	runPostMigrationBootstrap(context.Background(), nil, "")
	assert.NotNil(t, types.ValidateModelParameters)
}
