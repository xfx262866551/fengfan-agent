package container

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDeployScriptGeneratedEnvPassesStartupValidation 验证 scripts/deploy.sh 生成的
// .env 能通过 release 模式下的全部启动期校验。
//
// 这是对部署脚本的端到端契约测试：脚本负责生成「长度正确、非公开字面量」的密钥，
// 校验器负责拒绝不合规的值。两者脱节时（例如脚本生成 base64 导致 SYSTEM_AES_KEY
// 不是恰好 32 字节），用户会看到一条看不懂的 FATAL，而不是部署成功。
//
// 密钥从环境变量传入而不是写死在测试里，避免在源码中留下可用凭据字面量。
func TestDeployScriptGeneratedEnvPassesStartupValidation(t *testing.T) {
	jwtSecret := os.Getenv("T_JWT_SECRET")
	aesKey := os.Getenv("T_SYSTEM_AES_KEY")
	dbPassword := os.Getenv("T_DB_PASSWORD")
	redisPassword := os.Getenv("T_REDIS_PASSWORD")
	grpcToken := os.Getenv("T_GRPC_AUTH_TOKEN")

	if jwtSecret == "" || aesKey == "" || dbPassword == "" || redisPassword == "" || grpcToken == "" {
		t.Skip("deploy.sh contract test: set T_JWT_SECRET/T_SYSTEM_AES_KEY/T_DB_PASSWORD/T_REDIS_PASSWORD/T_GRPC_AUTH_TOKEN to run")
	}

	t.Setenv("GIN_MODE", "release")
	t.Setenv("STORAGE_TYPE", "local")
	t.Setenv("JWT_SECRET", jwtSecret)
	t.Setenv("SYSTEM_AES_KEY", aesKey)
	t.Setenv("DB_PASSWORD", dbPassword)
	t.Setenv("REDIS_PASSWORD", redisPassword)
	t.Setenv("GRPC_AUTH_TOKEN", grpcToken)
	t.Setenv("NEO4J_PASSWORD", "")
	t.Setenv("NEO4J_AUTH", "")

	require.NoError(t, ValidateStartupSecurityFromEnv(),
		"deploy.sh generated a .env that the release-mode startup validator rejects")
}
