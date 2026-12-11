package service

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/logger"
	appruntime "github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

var (
	jwtSecretOnce sync.Once
	jwtSecret     string

	// ErrUserEmailExists is returned by Register when the target entity's
	// email already exists.
	ErrUserEmailExists = errors.New("user with this email already exists")

	// ErrUserUsernameExists is returned by Register when the target entity's
	// username already exists.
	ErrUserUsernameExists = errors.New("user with this username already exists")

	// ErrUserIdentityConflict is returned by AdminCreateUser when only part
	// of the requested identity (email or username) collides with an existing
	// user, so a blind idempotent retry would return the wrong account.
	ErrUserIdentityConflict = errors.New("email and username refer to conflicting existing identities")

	// ErrPasswordPolicy is returned when a newly chosen password does not
	// meet the product's public 8-32 character, letter-and-number contract.
	// It is exported so HTTP handlers can translate the failure to a 400
	// without exposing bcrypt or persistence errors.
	ErrPasswordPolicy = errors.New(
		"password must be 8-32 characters and contain at least one letter and one number")
	// ErrComplexPasswordPolicy is returned when the runtime complex-password
	// switch is on and the new password is missing a required character class.
	ErrComplexPasswordPolicy = errors.New(
		"password must be 8-32 characters and must contain uppercase and lowercase " +
			"letters, numbers, and special characters")

	// ErrInvalidOldPassword is returned by ChangePassword when the supplied
	// current password does not match the stored hash. Handlers map this to
	// a 400 so callers can prompt the user without treating it as a 500.
	ErrInvalidOldPassword = errors.New("invalid old password")

	// ErrSamePassword is returned when the new password equals the current
	// one so callers can reject no-op rotations that would still revoke
	// every session.
	ErrSamePassword = errors.New("new password must differ from current password")
)

// Machine-readable change-password failure reasons for HTTP details fields.
const (
	DetailInvalidOldPassword = "invalid_old_password"
	DetailPasswordPolicy     = "password_policy"
	DetailSamePassword       = "same_password"
)

// MinJWTSecretLength 是生产模式（GIN_MODE=release）下 JWT_SECRET 的最小字节长度。
const MinJWTSecretLength = 16

// weakJWTSecrets 是禁止在生产模式使用的示例占位弱口令集合（统一转小写匹配）。
var weakJWTSecrets = map[string]struct{}{
	"your-jwt-secret-key":  {},
	"your_jwt_secret":      {},
	"your_jwt_secret_key":  {},
	"changeme":             {},
	"change-me":            {},
	"change-me-jwt-secret": {},
	"weknora-jwt-secret":   {},
	"fengfan-jwt-secret":   {},
	"secret":               {},
	"jwt-secret":           {},
	"jwt_secret":           {},
	"default-jwt-secret":   {},
	"1234567890123456":     {},
}

func isWeakJWTSecret(secret string) bool {
	_, weak := weakJWTSecrets[strings.ToLower(strings.TrimSpace(secret))]
	return weak
}

// ValidateJWTSecret 校验 JWT_SECRET（任务137/#6）：
//   - 在 GIN_MODE=release 下，JWT_SECRET 不能为空、不能是示例占位弱口令，且字节长度 >= 16；
//   - 在非 release 开发/测试模式下保持向后兼容（若显式配置了弱口令仍不推荐，但允许回退随机密钥）。
func ValidateJWTSecret(ginMode, rawSecret string) error {
	if !strings.EqualFold(strings.TrimSpace(ginMode), "release") {
		return nil
	}
	secret := strings.TrimSpace(rawSecret)
	if secret == "" {
		return errors.New("JWT_SECRET is required in production (GIN_MODE=release)")
	}
	if isWeakJWTSecret(secret) {
		return errors.New("JWT_SECRET must not be a weak or placeholder value in production (GIN_MODE=release)")
	}
	if len(secret) < MinJWTSecretLength {
		return fmt.Errorf(
			"JWT_SECRET must be at least %d bytes in production (GIN_MODE=release), got %d bytes",
			MinJWTSecretLength, len(secret),
		)
	}
	return nil
}

// ValidateProductionSecrets 在 GIN_MODE=release 启动期执行密钥与存储凭据强校验（fail-fast）：
//   - 校验 JWT_SECRET 非空、非弱口令且长度 >= 16 字节；
//   - 校验 SYSTEM_AES_KEY 非空且长度严格等于 32 字节（AES-256 要求）；
//   - 当 STORAGE_TYPE=minio 时，禁止使用空值或默认 minioadmin 凭据。
func ValidateProductionSecrets(ginMode, rawJWTSecret, rawAESKey string) error {
	if !strings.EqualFold(strings.TrimSpace(ginMode), "release") {
		return nil
	}
	if err := ValidateJWTSecret(ginMode, rawJWTSecret); err != nil {
		return err
	}
	if strings.TrimSpace(rawAESKey) == "" {
		return errors.New("SYSTEM_AES_KEY is required in production (GIN_MODE=release)")
	}
	if len(rawAESKey) != 32 {
		return fmt.Errorf(
			"SYSTEM_AES_KEY must be exactly 32 bytes for AES-256 in production (GIN_MODE=release), got %d bytes",
			len(rawAESKey),
		)
	}
	if err := ValidateProductionStorageSecrets(
		ginMode,
		os.Getenv("STORAGE_TYPE"),
		os.Getenv("MINIO_ACCESS_KEY_ID"),
		os.Getenv("MINIO_SECRET_ACCESS_KEY"),
	); err != nil {
		return err
	}
	// DB / Redis / Neo4j sit on the network, so a published example password is a
	// live credential, not just a hygiene problem. .env.example ships
	// `postgres123!@#` and `redis123!@#`, and start_all.sh copies that file
	// verbatim — a first-run production deploy would authenticate with a password
	// printed in a public repo. Nothing downstream caught it: neither password was
	// validated anywhere, and prod-preflight.sh is not wired into any deploy path.
	if err := ValidateProductionDatastoreSecrets(
		ginMode,
		os.Getenv("DB_PASSWORD"),
		os.Getenv("REDIS_PASSWORD"),
		os.Getenv("NEO4J_PASSWORD"),
		os.Getenv("NEO4J_AUTH"),
	); err != nil {
		return err
	}
	activeRole := appruntime.ActiveProcessRole()
	effectiveRole := string(activeRole)
	if activeRole == "" || activeRole == appruntime.RoleAll {
		if envRole := strings.TrimSpace(os.Getenv("WEKNORA_ROLE")); envRole != "" {
			effectiveRole = envRole
		}
	}
	if err := ValidateProductionMultiReplicaStorage(
		ginMode,
		os.Getenv("STORAGE_TYPE"),
		effectiveRole,
		os.Getenv("WEKNORA_MULTI_REPLICA"),
		os.Getenv("WEKNORA_ALLOW_LOCAL_STORAGE_MULTI_REPLICA"),
	); err != nil {
		return err
	}
	return ValidateProductionInternalServiceAuth(
		ginMode,
		os.Getenv("GRPC_AUTH_TOKEN"),
		os.Getenv("GRPC_TLS_ENABLED"),
		os.Getenv("GRPC_TLS_CERT"),
		os.Getenv("GRPC_TLS_KEY"),
		os.Getenv("EVAL_RAGAS_API_KEY"),
	)
}

// ValidateProductionInternalServiceAuth 校验生产模式（GIN_MODE=release）下内部服务鉴权与 TLS 配置：
//   - 若配置了 GRPC_AUTH_TOKEN，则长度必须 >= 16 字节且不能是占位弱口令（与 DocReader 端对齐）；
//   - 若启用了 GRPC_TLS_ENABLED=true，GRPC_TLS_CERT 与 GRPC_TLS_KEY 不能只配其一（半套 mTLS 配置直接 fail-fast）；
//   - 若配置了 EVAL_RAGAS_API_KEY，则长度必须 >= 16 字节且不能是占位弱口令。
func ValidateProductionInternalServiceAuth(
	ginMode, grpcAuthToken, grpcTLSEnabled, grpcTLSCert, grpcTLSKey, evalRagasKey string,
) error {
	if !strings.EqualFold(strings.TrimSpace(ginMode), "release") {
		return nil
	}
	if tok := strings.TrimSpace(grpcAuthToken); tok != "" {
		if len(tok) < MinJWTSecretLength || isWeakInternalToken(tok) {
			return fmt.Errorf(
				"GRPC_AUTH_TOKEN must be a strong non-placeholder token of at least %d bytes "+
					"in production (GIN_MODE=release)",
				MinJWTSecretLength,
			)
		}
	}
	if strings.EqualFold(strings.TrimSpace(grpcTLSEnabled), "true") {
		hasCert := strings.TrimSpace(grpcTLSCert) != ""
		hasKey := strings.TrimSpace(grpcTLSKey) != ""
		if hasCert != hasKey {
			return errors.New(
				"GRPC_TLS_CERT and GRPC_TLS_KEY must be configured together when " +
					"GRPC_TLS_ENABLED=true in production (GIN_MODE=release)",
			)
		}
	}
	if key := strings.TrimSpace(evalRagasKey); key != "" {
		if len(key) < MinJWTSecretLength || isWeakInternalToken(key) {
			return fmt.Errorf(
				"EVAL_RAGAS_API_KEY must be a strong non-placeholder token of at least %d bytes "+
					"in production (GIN_MODE=release)",
				MinJWTSecretLength,
			)
		}
	}
	return nil
}

func isWeakInternalToken(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.Contains(lower, "changeme") ||
		strings.Contains(lower, "change-me") ||
		strings.Contains(lower, "your-secret") ||
		strings.Contains(lower, "your-token") ||
		strings.Contains(lower, "replace-me")
}

// ValidateProductionDatastoreSecrets 校验生产模式（GIN_MODE=release）下数据库与缓存的凭据强度。
//
// 为什么需要它：.env.example 里 DB_PASSWORD=postgres123!@#、REDIS_PASSWORD=redis123!@#，
// 而 scripts/start_all.sh 会把 .env.example 原样复制成 .env。也就是说，一次「照文档
// 首次部署」就会用公开仓库里印着的口令连库。此前没有任何一层拦住它——ValidateProductionSecrets
// 只查 JWT/AES/MinIO，prod-preflight.sh 也没接进任何部署路径。
//
// 判定口径：空值、或在公开模板/常见占位里出现过的值，一律拒绝。
func ValidateProductionDatastoreSecrets(ginMode, dbPassword, redisPassword, neo4jPassword, neo4jAuth string) error {
	if !strings.EqualFold(strings.TrimSpace(ginMode), "release") {
		return nil
	}
	if isPublishedOrWeakPassword(dbPassword) {
		return errors.New("DB_PASSWORD must be set to a non-default value in production " +
			"(GIN_MODE=release); the value shipped in .env.example is public")
	}
	if isPublishedOrWeakPassword(redisPassword) {
		return errors.New("REDIS_PASSWORD must be set to a non-default value in production " +
			"(GIN_MODE=release); the value shipped in .env.example is public")
	}
	// Neo4j is optional; only validate when it is configured. NEO4J_AUTH carries
	// the "neo4j/<password>" form used by the compose file.
	neo4jPW := strings.TrimSpace(neo4jPassword)
	if neo4jPW == "" && strings.Contains(neo4jAuth, "/") {
		_, neo4jPW, _ = strings.Cut(neo4jAuth, "/")
	}
	if strings.TrimSpace(neo4jAuth) != "" || neo4jPW != "" {
		if isPublishedOrWeakPassword(neo4jPW) {
			return errors.New("NEO4J_PASSWORD must be set to a non-default value in production (GIN_MODE=release)")
		}
	}
	return nil
}

// isPublishedOrWeakPassword reports values that must never authenticate a
// production datastore: empty, the literals published in .env.example and
// docker-compose.yml, and the usual throwaway placeholders.
func isPublishedOrWeakPassword(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	switch strings.ToLower(trimmed) {
	case "postgres123!@#", "redis123!@#", // shipped in .env.example
		"postgres", "redis", "password", "changeme", "change-me", // compose defaults
		"minioadmin", "root", "admin", "123456", "000000":
		return true
	}
	return false
}

// ValidateProductionStorageSecrets 校验生产模式对象存储凭据：
// 当 GIN_MODE=release 且 STORAGE_TYPE=minio 时，拒绝空凭据或默认 minioadmin 口令。
func ValidateProductionStorageSecrets(ginMode, storageType, minioAccessKey, minioSecretKey string) error {
	if !strings.EqualFold(strings.TrimSpace(ginMode), "release") {
		return nil
	}
	if !strings.EqualFold(strings.TrimSpace(storageType), "minio") {
		return nil
	}
	if isWeakOrDefaultMinIOCredential(minioAccessKey) {
		return errors.New("MINIO_ACCESS_KEY_ID must be configured and must not use default minioadmin in production (GIN_MODE=release, STORAGE_TYPE=minio)")
	}
	if isWeakOrDefaultMinIOCredential(minioSecretKey) {
		return errors.New("MINIO_SECRET_ACCESS_KEY must be configured and must not use default minioadmin in production (GIN_MODE=release, STORAGE_TYPE=minio)")
	}
	return nil
}

func isWeakOrDefaultMinIOCredential(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	lower := strings.ToLower(trimmed)
	return lower == "minioadmin" || strings.Contains(lower, "changeme") || strings.Contains(lower, "your-minio")
}

// ValidateProductionMultiReplicaStorage blocks STORAGE_TYPE=local (or unset) when running in
// production release mode under multi-replica or split-role topologies (WEKNORA_MULTI_REPLICA=true
// or WEKNORA_ROLE in api/worker/scheduler), unless explicitly overridden via
// WEKNORA_ALLOW_LOCAL_STORAGE_MULTI_REPLICA=true (e.g., ReadWriteMany NFS/CephFS PVC).
func ValidateProductionMultiReplicaStorage(
	ginMode, storageType, role, multiReplica, allowLocalOverride string,
) error {
	if !strings.EqualFold(strings.TrimSpace(ginMode), "release") {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(allowLocalOverride), "true") {
		return nil
	}
	normRole := strings.ToLower(strings.TrimSpace(role))
	isSplitRole := normRole == "api" || normRole == "worker" || normRole == "scheduler"
	isMultiReplica := strings.EqualFold(strings.TrimSpace(multiReplica), "true") || isSplitRole
	if !isMultiReplica {
		return nil
	}
	normStorage := strings.ToLower(strings.TrimSpace(storageType))
	if normStorage == "" || normStorage == "local" {
		return fmt.Errorf(
			"STORAGE_TYPE=local is forbidden in multi-replica/split-role production mode "+
				"(WEKNORA_ROLE=%q, WEKNORA_MULTI_REPLICA=%q): configure shared object storage "+
				"(s3/minio/cos/oss/tos) or set WEKNORA_ALLOW_LOCAL_STORAGE_MULTI_REPLICA=true for RWX volumes",
			role, multiReplica,
		)
	}
	return nil
}

// resolveJwtSecretFromEnv 解析当前 JWT 签名密钥：
//   - 当 GIN_MODE=release 时，必须通过 ValidateJWTSecret 强校验，无效时直接返回错误拒绝；
//   - 当非 release 时，若配置了有效环境变量则使用之，否则回退至进程内一次性生成的安全随机密钥。
func resolveJwtSecretFromEnv() (string, error) {
	ginMode := strings.TrimSpace(os.Getenv("GIN_MODE"))
	envSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if strings.EqualFold(ginMode, "release") {
		if err := ValidateJWTSecret(ginMode, envSecret); err != nil {
			return "", err
		}
		return envSecret, nil
	}
	if envSecret != "" && !isWeakJWTSecret(envSecret) {
		return envSecret, nil
	}
	jwtSecretOnce.Do(func() {
		randomBytes := make([]byte, 32)
		if _, err := rand.Read(randomBytes); err != nil {
			panic(fmt.Sprintf("failed to generate JWT secret: %v", err))
		}
		jwtSecret = base64.StdEncoding.EncodeToString(randomBytes)
	})
	return jwtSecret, nil
}

// getJwtSecret retrieves the JWT secret from the environment, falling back to a securely generated random secret in non-release mode.
func getJwtSecret() string {
	secret, err := resolveJwtSecretFromEnv()
	if err != nil {
		return ""
	}
	return secret
}

// userService implements the UserService interface
type userService struct {
	userRepo         interfaces.UserRepository
	tokenRepo        interfaces.AuthTokenRepository
	tenantService    interfaces.TenantService
	memberService    interfaces.TenantMemberService
	config           *config.Config
	systemSettingSvc interfaces.SystemSettingService
	sandboxReleaser  SandboxOwnerReleaser
	// loginGuard 登录失败锁定（账号系统 P0）。nil = 不启用（旧行为）。
	// 通过 WireLoginGuard 注入，避免再扩 NewUserService 的参数列表。
	loginGuard LoginGuard
	// audit 登录审计（账号系统 P2）。nil = 不记录。
	audit interfaces.AuditLogService
	// personalKB 新用户个人空间的默认个人库（任务31/A30）。nil = 不启用。
	// 与 loginGuard/audit 一样用 setter 注入，避免再扩 NewUserService 参数。
	personalKB PersonalKBProvisioner
	// revocationStore 用户令牌吊销水位检查（任务157/A83）。nil = 仅依赖 DB。
	revocationStore *authrevocation.Store
	// tokenCache 有界 15s 短 TTL 访问令牌验证缓存（任务215/A121，仅在 revocationStore 已装配时启用以保障瞬时吊销）。
	tokenCache validatedTokenCache
}

const (
	defaultValidatedTokenCacheTTL = 15 * time.Second
	maxValidatedTokenCacheEntries = 4096
)

type validatedTokenCacheEntry struct {
	userID         string
	user           types.User
	activeTenantID uint64
	userEpoch      int64
	expiresAt      time.Time
}

type validatedTokenCache struct {
	mu      sync.RWMutex
	entries map[[32]byte]validatedTokenCacheEntry
}

func hashTokenForCache(tokenString string) [32]byte {
	return sha256.Sum256([]byte(tokenString))
}

func cloneUserForTokenCache(u *types.User) types.User {
	cp := *u
	cp.Tenant = nil
	if u.TokensRevokedAfter != nil {
		t := *u.TokensRevokedAfter
		cp.TokensRevokedAfter = &t
	}
	if u.Preferences.BrowserSearchInstructions != nil {
		v := *u.Preferences.BrowserSearchInstructions
		cp.Preferences.BrowserSearchInstructions = &v
	}
	if u.Preferences.LastActiveTenantID != nil {
		v := *u.Preferences.LastActiveTenantID
		cp.Preferences.LastActiveTenantID = &v
	}
	if u.Preferences.OidcOnlyLogin != nil {
		v := *u.Preferences.OidcOnlyLogin
		cp.Preferences.OidcOnlyLogin = &v
	}
	if u.Preferences.Gallery != nil {
		g := &types.GalleryUserPrefs{Mode: u.Preferences.Gallery.Mode}
		if u.Preferences.Gallery.Status != nil {
			g.Status = make(map[string]string, len(u.Preferences.Gallery.Status))
			for k, v := range u.Preferences.Gallery.Status {
				g.Status[k] = v
			}
		}
		cp.Preferences.Gallery = g
	}
	return cp
}

func (c *validatedTokenCache) get(tokenString string, expectedEpoch int64, now time.Time) (*types.User, uint64, bool) {
	key := hashTokenForCache(tokenString)
	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || !now.Before(entry.expiresAt) || entry.userEpoch != expectedEpoch {
		return nil, 0, false
	}
	cloned := cloneUserForTokenCache(&entry.user)
	return &cloned, entry.activeTenantID, true
}

func (c *validatedTokenCache) put(tokenString string, user *types.User, activeTenantID uint64, userEpoch int64, expiresAt time.Time, now time.Time) {
	if user == nil || !now.Before(expiresAt) {
		return
	}
	key := hashTokenForCache(tokenString)
	cloned := cloneUserForTokenCache(user)
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[[32]byte]validatedTokenCacheEntry, 64)
	}
	if len(c.entries) >= maxValidatedTokenCacheEntries {
		for k, v := range c.entries {
			if !now.Before(v.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= maxValidatedTokenCacheEntries {
			for k := range c.entries {
				delete(c.entries, k)
				break
			}
		}
	}
	c.entries[key] = validatedTokenCacheEntry{
		userID:         user.ID,
		user:           cloned,
		activeTenantID: activeTenantID,
		userEpoch:      userEpoch,
		expiresAt:      expiresAt,
	}
	c.mu.Unlock()
}

func (c *validatedTokenCache) invalidateToken(tokenString string) {
	if strings.TrimSpace(tokenString) == "" {
		return
	}
	key := hashTokenForCache(tokenString)
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

func (c *validatedTokenCache) invalidateUser(userID string) {
	if strings.TrimSpace(userID) == "" {
		return
	}
	c.mu.Lock()
	for k, v := range c.entries {
		if v.userID == userID {
			delete(c.entries, k)
		}
	}
	c.mu.Unlock()
}

// WireLoginGuard 注入登录失败保护。
func (s *userService) WireLoginGuard(guard LoginGuard) { s.loginGuard = guard }

// WireLoginAudit 注入登录审计。
func (s *userService) WireLoginAudit(audit interfaces.AuditLogService) { s.audit = audit }

// WirePersonalKBProvisioner 注入个人库自动创建（任务31/A30）。
func (s *userService) WirePersonalKBProvisioner(p PersonalKBProvisioner) { s.personalKB = p }

// WireTokenRevocationStore 注入令牌吊销水位存储（任务157/A83）。
func (s *userService) WireTokenRevocationStore(store *authrevocation.Store) {
	s.revocationStore = store
}

// WireUserTokenRevocationStore 是容器装配入口。
func WireUserTokenRevocationStore(svc interfaces.UserService, store *authrevocation.Store) {
	type wirable interface {
		WireTokenRevocationStore(*authrevocation.Store)
	}
	if w, ok := svc.(wirable); ok {
		w.WireTokenRevocationStore(store)
	}
}

// WireUserLoginGuard 是容器装配入口（参数用接口以适配 interfaces.UserService）。
func WireUserLoginGuard(svc interfaces.UserService, guard LoginGuard) {
	type wirable interface{ WireLoginGuard(LoginGuard) }
	if w, ok := svc.(wirable); ok {
		w.WireLoginGuard(guard)
	}
}

// WireUserLoginAudit 是容器装配入口。
func WireUserLoginAudit(svc interfaces.UserService, audit interfaces.AuditLogService) {
	type wirable interface {
		WireLoginAudit(interfaces.AuditLogService)
	}
	if w, ok := svc.(wirable); ok {
		w.WireLoginAudit(audit)
	}
}

// WireUserPersonalKBProvisioner 是容器装配入口（任务31/A30）。
func WireUserPersonalKBProvisioner(svc interfaces.UserService, p PersonalKBProvisioner) {
	type wirable interface {
		WirePersonalKBProvisioner(PersonalKBProvisioner)
	}
	if w, ok := svc.(wirable); ok {
		w.WirePersonalKBProvisioner(p)
	}
}

// recordLoginSuccess 记录一次成功登录（账号系统 P2）。
// 只记用户标识与租户归属，不记 token 与任何口令相关字段。
func (s *userService) recordLoginSuccess(ctx context.Context, user *types.User) {
	if s.audit == nil || user == nil {
		return
	}
	details, _ := json.Marshal(map[string]interface{}{
		"home_tenant_id": user.TenantID,
		"system_admin":   user.IsSystemAdmin,
	})
	entry := &types.AuditLog{
		TenantID:    user.TenantID,
		ActorUserID: user.ID,
		Action:      types.AuditActionLoginSucceeded,
		ScopeType:   "auth",
		Outcome:     types.AuditOutcomeSuccess,
		Details:     types.JSON(details),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "login success audit failed: %v", err)
	}
}

// recordLoginFailure 记一次失败并写审计。
// reason 只进日志与审计，不回给客户端（回给客户端的永远是同一句
// "Invalid email or password"，避免泄露账号是否存在）。
func (s *userService) recordLoginFailure(ctx context.Context, email, reason string) {
	locked := false
	if s.loginGuard != nil {
		locked = s.loginGuard.RecordFailure(ctx, email)
		if locked {
			logger.Warnf(ctx, "Login locked for repeated failures (window=%s)", loginLockWindow)
		}
	}
	if s.audit == nil {
		return
	}
	details, _ := json.Marshal(map[string]interface{}{
		"reason": reason,
		"locked": locked,
	})
	entry := &types.AuditLog{
		// 登录失败时还没有租户上下文，TenantID 记 0；
		// 该条审计属于"系统身份"层面，不归属某个工作区。
		Action:    types.AuditActionLoginFailed,
		ScopeType: "auth",
		Outcome:   types.AuditOutcomeDenied,
		Details:   types.JSON(details),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "login failure audit failed: %v", err)
	}
}

// NewUserService creates a new user service instance
func NewUserService(
	configInfo *config.Config,
	userRepo interfaces.UserRepository,
	tokenRepo interfaces.AuthTokenRepository,
	tenantService interfaces.TenantService,
	memberService interfaces.TenantMemberService,
	systemSettingSvc interfaces.SystemSettingService,
) interfaces.UserService {
	return newUserService(configInfo, userRepo, tokenRepo, tenantService, memberService, systemSettingSvc)
}

func newUserService(
	configInfo *config.Config,
	userRepo interfaces.UserRepository,
	tokenRepo interfaces.AuthTokenRepository,
	tenantService interfaces.TenantService,
	memberService interfaces.TenantMemberService,
	systemSettingSvc interfaces.SystemSettingService,
) *userService {
	return &userService{
		userRepo:         userRepo,
		tokenRepo:        tokenRepo,
		tenantService:    tenantService,
		memberService:    memberService,
		config:           configInfo,
		systemSettingSvc: systemSettingSvc,
	}
}

func (s *userService) complexPasswordEnabled(ctx context.Context) bool {
	return ResolveComplexPasswordEnabled(ctx, s.config, s.systemSettingSvc)
}

// Register creates a new user account
func (s *userService) Register(ctx context.Context, req *types.RegisterRequest) (*types.User, error) {
	logger.Info(ctx, "Start user registration")

	// Validate input
	if req.Username == "" || req.Email == "" || req.Password == "" {
		return nil, errors.New("username, email and password are required")
	}

	// Check if user already exists
	existingUser, _ := s.userRepo.GetUserByEmail(ctx, req.Email)
	if existingUser != nil {
		return nil, ErrUserEmailExists
	}

	existingUser, _ = s.userRepo.GetUserByUsername(ctx, req.Username)
	if existingUser != nil {
		return nil, ErrUserUsernameExists
	}

	// Hash password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		logger.Errorf(ctx, "Failed to hash password: %v", err)
		return nil, errors.New("failed to process password")
	}

	provisioning := req.TenantProvisioning
	if provisioning == "" {
		provisioning = types.TenantProvisioningCreatePersonal
	}
	if !provisioning.IsValid() {
		return nil, fmt.Errorf("invalid tenant provisioning mode %q", provisioning)
	}

	// 阶段 1d（任务58/A52，design D7）：组织架构开启时，公开注册不再建独立
	// 租户、不再自动建个人库——新用户为「无部门」状态，登录后只能走加入申请。
	//
	// 与 D7 原文的偏差说明：D7 写的是 users.tenant_id 置为公司根租户占位。
	// 实测那条路在认证层走不通：resolveTenantRole 的孤儿空间自愈会在「根租户
	// 恰好无成员」时把首个登录者自动升为 Owner，fail-open（EnableRBAC=false）
	// 更是直接把无成员用户授成 Admin——两者都违反 A52①（无部门不能有任何
	// 业务权限）。因此这里复用既有的 tenantless 约定（TenantID=0，与
	// auth.default_tenant_mode=tenantless 相同）：resolveTargetTenant 对 0 有
	// 专用分支，业务 API 收到 TENANT_REQUIRED，身份级路由与申请页路由放行。
	if provisioning == types.TenantProvisioningCreatePersonal && OrgStructureEnabled(ctx, s.systemSettingSvc) {
		provisioning = types.TenantProvisioningTenantless
	}

	var createdTenant *types.Tenant
	if provisioning == types.TenantProvisioningCreatePersonal {
		// Note: RetrieverEngines is left empty - system will use defaults
		// from RETRIEVE_DRIVER env.
		tenant := &types.Tenant{
			Name:        fmt.Sprintf("%s's Workspace", secutils.SanitizeForLog(req.Username)),
			Description: "Default workspace",
			Status:      "active",
		}

		createdTenant, err = s.tenantService.CreateTenant(ctx, tenant)
		if err != nil {
			logger.Errorf(ctx, "Failed to create workspace")
			return nil, errors.New("failed to create workspace")
		}
	}

	// Create user
	user := &types.User{
		ID:           uuid.New().String(),
		Username:     req.Username,
		Email:        req.Email,
		PasswordHash: string(hashedPassword),
		TenantID:     0,
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if createdTenant != nil {
		user.TenantID = createdTenant.ID
	}

	err = s.userRepo.CreateUser(ctx, user)
	if err != nil {
		logger.Errorf(ctx, "Failed to create user: %v", err)
		if createdTenant != nil {
			if rollbackErr := s.tenantService.DeleteTenant(ctx, createdTenant.ID); rollbackErr != nil {
				logger.Errorf(ctx, "Failed to roll back tenant %d after user creation failure: %v", createdTenant.ID, rollbackErr)
			}
		}
		return nil, errors.New("failed to create user")
	}

	// Bootstrap an Owner membership so the registrant has full control over
	// the tenant their account just created. Failure here only logs — the
	// user record exists and the auth middleware's orphan-tenant recovery
	// path will recreate the membership on next login.
	if createdTenant != nil && s.memberService != nil {
		if _, err := s.memberService.EnsureOwner(ctx, user.ID, createdTenant.ID); err != nil {
			logger.Errorf(ctx, "Failed to create owner membership for user %s tenant %d: %v",
				user.ID, createdTenant.ID, err)
			_ = s.userRepo.DeleteUser(ctx, user.ID)
			_ = s.tenantService.DeleteTenant(ctx, createdTenant.ID)
			return nil, errors.New("failed to finalise workspace ownership")
		}
	}

	// A30（任务31）：个人空间的默认个人库。只有本次注册新建了个人租户才建——
	// 邀请加入既有空间没有个人空间，不能把 personal 库塞进部门租户（S14：同
	// 租户 Admin 捷径会让全部门可写）。
	//
	// 失败只记错误不阻断注册：账号已落库、令牌可签发，个人库缺失不应让新用户
	// 连登录都做不到；错误日志是这里的可观测面。
	if createdTenant != nil && s.personalKB != nil {
		if err := s.personalKB.EnsureDefaultPersonalKB(ctx, user.ID, createdTenant); err != nil {
			logger.Errorf(ctx,
				"Failed to provision default personal knowledge base for user %s tenant %d: %v",
				user.ID, createdTenant.ID, err)
		}
	}

	logger.Info(ctx, "User registered successfully")
	return user, nil
}

// Login authenticates a user and returns tokens
func (s *userService) Login(ctx context.Context, req *types.LoginRequest) (*types.LoginResponse, error) {
	logger.Info(ctx, "Start user login")
	// 账号系统 P0：先看是否已被连续失败锁定。
	// 对任何邮箱一视同仁（含不存在的），使"是否被锁"无法用于账号枚举。
	if s.loginGuard != nil && s.loginGuard.Locked(ctx, req.Email) {
		logger.Warn(ctx, "Login blocked: temporarily locked after repeated failures")
		return &types.LoginResponse{
			Success: false,
			Message: ErrLoginLocked.Error(),
		}, nil
	}

	// Get user by email
	user, err := s.userRepo.GetUserByEmail(ctx, req.Email)
	if err != nil {
		logger.Errorf(ctx, "Failed to get user by email: %v", err)
		s.recordLoginFailure(ctx, req.Email, "lookup_error")
		return &types.LoginResponse{
			Success: false,
			Message: "Invalid email or password",
		}, nil
	}
	if user == nil {
		logger.Warn(ctx, "User not found for email")
		s.recordLoginFailure(ctx, req.Email, "no_such_user")
		return &types.LoginResponse{
			Success: false,
			Message: "Invalid email or password",
		}, nil
	}

	// Check if user is active
	if !user.IsActive {
		logger.Warn(ctx, "User account is disabled")
		return &types.LoginResponse{
			Success: false,
			Message: "Account is disabled",
		}, nil
	}

	// Verify password
	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password))
	if err != nil {
		logger.Warn(ctx, "Password verification failed")
		s.recordLoginFailure(ctx, req.Email, "bad_password")
		return &types.LoginResponse{
			Success: false,
			Message: "Invalid email or password",
		}, nil
	}
	logger.Info(ctx, "Password verification successful")
	// 成功即清空失败计数：避免正常用户偶发输错后累积到锁定。
	if s.loginGuard != nil {
		s.loginGuard.Reset(ctx, req.Email)
	}
	s.recordLoginSuccess(ctx, user)

	// Generate tokens. Resolve the target tenant once so the JWT claim
	// and the tenant we return below agree — otherwise an honoured
	// "last active tenant" preference would mint a token for tenant N
	// but tell the client they're in their home tenant.
	logger.Info(ctx, "Generating tokens")
	resolvedTenantID := s.resolveLoginTenantID(ctx, user)
	accessToken, refreshToken, err := s.generateTokensForTenant(ctx, user, resolvedTenantID)
	if err != nil {
		logger.Errorf(ctx, "Failed to generate tokens: %v", err)
		return &types.LoginResponse{
			Success: false,
			Message: "Login failed",
		}, nil
	}
	logger.Info(ctx, "Tokens generated successfully")

	// Get tenant information. A zero resolved ID is a valid tenantless
	// identity, not a failed tenant lookup.
	var tenant *types.Tenant
	if resolvedTenantID > 0 {
		tenant, err = s.tenantService.GetTenantByID(ctx, resolvedTenantID)
		if err != nil {
			logger.Warn(ctx, "Failed to get tenant info")
		} else {
			logger.Info(ctx, "Tenant information retrieved successfully")
		}
	}

	memberships := s.buildMembershipsForUser(ctx, user, tenant)

	logger.Info(ctx, "User logged in successfully")
	return &types.LoginResponse{
		Success:      true,
		Message:      "Login successful",
		User:         user,
		ActiveTenant: tenant,
		Memberships:  memberships,
		Token:        accessToken,
		RefreshToken: refreshToken,
	}, nil
}

// buildMembershipsForUser returns the user's tenant memberships projected
// into the login-response shape. activeTenant (if non-nil and matching one
// of the rows) is used to reuse its already-fetched name without a second
// DB lookup; other tenants are looked up individually. Errors are logged
// but never propagated — a missing memberships array degrades gracefully
// to length 0 rather than failing the whole login.
//
// When the membership service is unavailable (e.g. in tests that wire only
// part of the dependency graph), this falls back to a single synthesized
// row built from User.TenantID + the active tenant so callers always get
// at least one entry.
func (s *userService) BuildLoginMemberships(
	ctx context.Context,
	user *types.User,
	activeTenant *types.Tenant,
) []types.Membership {
	return s.buildMembershipsForUser(ctx, user, activeTenant)
}

func (s *userService) buildMembershipsForUser(
	ctx context.Context,
	user *types.User,
	activeTenant *types.Tenant,
) []types.Membership {
	if user == nil {
		return []types.Membership{}
	}
	// Only synthesise a membership from User.TenantID when the membership
	// service is entirely unavailable (partial DI graphs / legacy tests).
	// Once ListByUser is reachable, an empty or fully-filtered result is
	// authoritative: inventing a row from a stale users.tenant_id is what
	// kept removed workspaces visible in the space switcher (#2586).
	if s.memberService == nil {
		return synthFallbackMembership(user, activeTenant)
	}
	rows, err := s.memberService.ListByUser(ctx, user.ID)
	if err != nil {
		logger.Warnf(ctx, "Failed to list memberships for user %s: %v", user.ID, err)
		return []types.Membership{}
	}
	if len(rows) == 0 {
		return []types.Membership{}
	}
	// 收集需要批量查询名称的 tenant id（跳过 activeTenant 因为它已经在手）。
	needsLookup := make([]uint64, 0, len(rows))
	for _, m := range rows {
		if m == nil || m.Status != types.TenantMemberStatusActive {
			continue
		}
		if activeTenant != nil && m.TenantID == activeTenant.ID {
			continue
		}
		needsLookup = append(needsLookup, m.TenantID)
	}
	tenantByID := map[uint64]*types.Tenant{}
	if len(needsLookup) > 0 {
		if found, terr := s.tenantService.GetTenantsByIDs(ctx, needsLookup); terr == nil {
			tenantByID = found
		} else {
			logger.Warnf(ctx, "Failed to batch-load tenants for memberships (user=%s): %v",
				user.ID, terr)
		}
	}

	out := make([]types.Membership, 0, len(rows))
	for _, m := range rows {
		if m == nil || m.Status != types.TenantMemberStatusActive {
			continue
		}
		name := ""
		isCompanyRoot := false
		if activeTenant != nil && m.TenantID == activeTenant.ID {
			name = activeTenant.Name
			isCompanyRoot = activeTenant.ParentID == nil
		} else if t, ok := tenantByID[m.TenantID]; ok && t != nil {
			name = t.Name
			isCompanyRoot = t.ParentID == nil
		}
		// Drop memberships whose tenant row is gone (deleted tenant or
		// stale tenant_members left over from before cascade delete).
		if strings.TrimSpace(name) == "" {
			continue
		}
		out = append(out, types.Membership{
			TenantID:      m.TenantID,
			TenantName:    name,
			Role:          m.Role,
			IsCompanyRoot: isCompanyRoot,
		})
	}
	return out
}

// synthFallbackMembership returns a single-row membership list inferred
// from User.TenantID. Used only when the membership service itself is
// unavailable (partial DI graphs in tests, or a rollout window where the
// service has not been wired yet) so the response shape stays consistent.
//
// Callers that successfully queried tenant_members must NOT use this
// helper: an empty membership list is authoritative and synthesising
// from users.tenant_id would re-surface workspaces the user was removed
// from (#2586).
//
// The fallback role is intentionally TenantRoleViewer (least privilege):
// the login response only feeds UI rendering, and the backend re-derives
// the real role from tenant_members on every request. If membership data
// is temporarily unavailable, showing a Viewer UI is preferable to
// granting a misleading Owner UI that would surface admin controls the
// backend will then 403. Once the membership row appears (via the auth
// middleware's home-tenant auto-promotion or an admin invitation) the
// next /auth/me-style refresh will upgrade the UI to the real role.
func synthFallbackMembership(user *types.User, activeTenant *types.Tenant) []types.Membership {
	if user == nil || user.TenantID == 0 {
		// Always return a non-nil slice so the login response carries an
		// empty array rather than `null`, preserving the documented
		// "always populated" contract on LoginResponse.Memberships.
		return []types.Membership{}
	}
	name := ""
	if activeTenant != nil && activeTenant.ID == user.TenantID {
		name = activeTenant.Name
	}
	return []types.Membership{{
		TenantID:      user.TenantID,
		TenantName:    name,
		Role:          types.TenantRoleViewer,
		IsCompanyRoot: activeTenant != nil && activeTenant.ID == user.TenantID && activeTenant.ParentID == nil,
	}}
}

// GetOIDCAuthorizationURL builds the OIDC authorization URL.
func (s *userService) GetOIDCAuthorizationURL(ctx context.Context, redirectURI string) (*types.OIDCAuthURLResponse, error) {
	cfg, err := s.getOIDCConfig(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(redirectURI) == "" {
		return nil, errors.New("redirect_uri is required")
	}

	nonce, err := generateRandomString(24)
	if err != nil {
		return nil, fmt.Errorf("failed to generate state: %w", err)
	}
	var codeVerifier string
	if cfg.PKCEEnabled {
		codeVerifier, err = generateRandomString(32)
		if err != nil {
			return nil, fmt.Errorf("failed to generate PKCE verifier: %w", err)
		}
	}

	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{
		Nonce:       nonce,
		RedirectURI: strings.TrimSpace(redirectURI),
		PKCEEnabled: cfg.PKCEEnabled,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to encode OIDC state: %w", err)
	}

	query := url.Values{}
	query.Set("response_type", "code")
	query.Set("client_id", cfg.ClientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("scope", strings.Join(cfg.Scopes, " "))
	query.Set("state", state)
	if cfg.PKCEEnabled {
		challenge := sha256.Sum256([]byte(codeVerifier))
		query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
		query.Set("code_challenge_method", "S256")
	}

	authURL := cfg.AuthorizationEndpoint
	if strings.Contains(authURL, "?") {
		authURL += "&" + query.Encode()
	} else {
		authURL += "?" + query.Encode()
	}

	return &types.OIDCAuthURLResponse{
		Success:             true,
		ProviderDisplayName: cfg.ProviderDisplayName,
		AuthorizationURL:    authURL,
		State:               state,
		Nonce:               nonce,
		PKCEVerifier:        codeVerifier,
	}, nil
}

// LoginWithOIDC exchanges code for tokens, loads user info, provisions user if
// needed, and returns local login tokens. provisioning is the default tenant
// mode applied only when a brand-new local user is auto-created; it is resolved
// by the caller from the shared auth.default_tenant_mode policy.
func (s *userService) LoginWithOIDC(
	ctx context.Context,
	code, redirectURI string,
	provisioning types.TenantProvisioningMode,
	codeVerifier string,
) (*types.OIDCCallbackResponse, error) {
	if strings.TrimSpace(code) == "" {
		return nil, errors.New("code is required")
	}
	if strings.TrimSpace(redirectURI) == "" {
		return nil, errors.New("redirect_uri is required")
	}

	cfg, err := s.getOIDCConfig(ctx)
	if err != nil {
		return nil, err
	}

	tokenResp, err := s.exchangeOIDCCode(ctx, cfg, code, redirectURI, codeVerifier)
	if err != nil {
		return nil, err
	}

	userInfo, err := s.resolveOIDCUserInfo(ctx, cfg, tokenResp)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(userInfo.Email) == "" {
		return nil, errors.New("OIDC provider did not return email")
	}

	user, err := s.userRepo.GetUserByEmail(ctx, userInfo.Email)
	if err != nil && !isUserLookupNotFound(err) {
		return nil, fmt.Errorf("failed to query user by email: %w", err)
	}
	isNewUser := false
	if isUserLookupNotFound(err) || user == nil {
		user, err = s.provisionOIDCUser(ctx, userInfo, provisioning)
		if err != nil {
			return nil, err
		}
		isNewUser = true
	}

	if !user.IsActive {
		return &types.OIDCCallbackResponse{Success: false, Message: "Account is disabled"}, nil
	}

	// Resolve target tenant once so the JWT claim and the tenant we
	// return below stay in sync; see Login for the rationale.
	resolvedTenantID := s.resolveLoginTenantID(ctx, user)
	accessToken, refreshToken, err := s.generateTokensForTenant(ctx, user, resolvedTenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to generate local tokens: %w", err)
	}

	// 拉取 tenant + memberships，让 OIDC 登录的返回结构与本地登录一致，
	// 前端无须为 OIDC 单独走一次 /auth/me 才能拿到角色。
	var tenant *types.Tenant
	if resolvedTenantID > 0 {
		if t, terr := s.tenantService.GetTenantByID(ctx, resolvedTenantID); terr == nil {
			tenant = t
		} else {
			logger.Warnf(ctx, "OIDC login: failed to load tenant %d for user %s: %v",
				resolvedTenantID, user.ID, terr)
		}
	}
	memberships := s.buildMembershipsForUser(ctx, user, tenant)

	return &types.OIDCCallbackResponse{
		Success:      true,
		Message:      "登录成功",
		User:         user,
		Tenant:       tenant,
		Memberships:  memberships,
		Token:        accessToken,
		RefreshToken: refreshToken,
		IsNewUser:    isNewUser,
	}, nil
}

// GetUserByID gets a user by ID
func (s *userService) GetUserByID(ctx context.Context, id string) (*types.User, error) {
	return s.userRepo.GetUserByID(ctx, id)
}

// GetUsersByIDs proxies to the repository batch fetch. Returns an empty
// map for an empty input; missing ids are absent from the result.
func (s *userService) GetUsersByIDs(ctx context.Context, ids []string) (map[string]*types.User, error) {
	return s.userRepo.GetUsersByIDs(ctx, ids)
}

// GetUserByEmail gets a user by email
func (s *userService) GetUserByEmail(ctx context.Context, email string) (*types.User, error) {
	return s.userRepo.GetUserByEmail(ctx, email)
}

// GetUserByUsername gets a user by username
func (s *userService) GetUserByUsername(ctx context.Context, username string) (*types.User, error) {
	return s.userRepo.GetUserByUsername(ctx, username)
}

// GetUserByTenantID gets the first user (owner) of a tenant
func (s *userService) GetUserByTenantID(ctx context.Context, tenantID uint64) (*types.User, error) {
	return s.userRepo.GetUserByTenantID(ctx, tenantID)
}

// UpdateUser updates user information
func (s *userService) UpdateUser(ctx context.Context, user *types.User) error {
	user.UpdatedAt = time.Now()
	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		return err
	}
	s.tokenCache.invalidateUser(user.ID)
	if s.revocationStore != nil {
		s.revocationStore.BumpUserCacheEpoch(ctx, user.ID)
	}
	return nil
}

// Account-status errors share repository identity for errors.Is at the HTTP boundary.
var (
	ErrCannotDisableSelf      = apprepo.ErrCannotDisableSelf
	ErrCannotDisableLastAdmin = apprepo.ErrCannotDisableLastAdmin
	ErrUserNotFound           = apprepo.ErrUserNotFound
)

// SetUserActive changes status and revokes sessions atomically with the
// repository's self-disable and last-active-admin guards.
func (s *userService) SetUserActive(ctx context.Context, userID, actorID string, active bool) (*types.User, error) {
	u, err := s.userRepo.SetUserActive(ctx, userID, actorID, active)
	if err != nil {
		return nil, err
	}
	s.tokenCache.invalidateUser(userID)
	if s.revocationStore != nil {
		if active {
			_ = s.revocationStore.Clear(ctx, userID)
		} else {
			_ = s.revocationStore.MarkRevoked(ctx, userID, s.revocationStore.NextRevocationTimeForUser(ctx, userID))
		}
	}
	return u, nil
}

// ListAllUsers lists every platform user newest-first for the system-admin
// user-management UI. It fetches limit+1 rows to derive has_more without a
// separate COUNT. Role gating is the handler's responsibility.
func (s *userService) ListAllUsers(
	ctx context.Context, offset, limit int,
) ([]*types.User, bool, error) {
	rows, err := s.userRepo.ListUsers(ctx, offset, limit+1)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	return rows, hasMore, nil
}

// ListSystemAdmins lists users with IsSystemAdmin=true. Thin pass-through
// to the repository; the handler enforces SystemAdmin gating, so the
// service does not duplicate the role check here.
func (s *userService) ListSystemAdmins(
	ctx context.Context, offset, limit int,
) ([]*types.User, int64, error) {
	return s.userRepo.ListSystemAdmins(ctx, offset, limit)
}

// RevokeSystemAdmin removes system-admin privileges through the
// repository's transactional guard so concurrent revokes cannot remove
// the final administrator.
func (s *userService) RevokeSystemAdmin(ctx context.Context, userID, actorID string) (*types.User, error) {
	u, err := s.userRepo.RevokeSystemAdmin(ctx, userID, actorID)
	if err == nil {
		s.tokenCache.invalidateUser(userID)
		if s.revocationStore != nil {
			s.revocationStore.BumpUserCacheEpoch(ctx, userID)
		}
	}
	return u, err
}

// UpdateUserPreferences applies a partial update over the user's
// preferences blob. PATCH semantics: only keys present in `patch`
// (non-nil pointer fields) replace the existing value; everything else
// is preserved. This lets the front-end PUT only the preference that
// changed without having to read-modify-write the whole struct, and
// also makes the endpoint forward-compatible — older clients that
// don't know about newer keys won't accidentally erase them.
func (s *userService) UpdateUserPreferences(
	ctx context.Context,
	userID string,
	patch types.UserPreferences,
) (types.UserPreferences, error) {
	user, err := s.userRepo.GetUserByID(ctx, userID)
	if err != nil {
		return types.UserPreferences{}, err
	}

	merged := user.Preferences
	if patch.BrowserSearchInstructions != nil {
		value := strings.TrimSpace(*patch.BrowserSearchInstructions)
		if utf8.RuneCountInString(value) > types.MaxBrowserSearchInstructionsLength {
			return types.UserPreferences{}, fmt.Errorf(
				"browser search instructions must not exceed %d characters",
				types.MaxBrowserSearchInstructionsLength,
			)
		}
		merged.BrowserSearchInstructions = nil
		if value != "" && value != types.DefaultBrowserSearchInstructions {
			merged.BrowserSearchInstructions = &value
		}
	}
	if patch.LastActiveTenantID != nil {
		// *0 = "forget my preference, fall back to home on next login";
		// any positive value = set/replace. We do not validate membership
		// here — invalid values get culled on the next login via
		// resolveLoginTenantID, keeping this endpoint cheap.
		if *patch.LastActiveTenantID == 0 {
			merged.LastActiveTenantID = nil
		} else {
			v := *patch.LastActiveTenantID
			merged.LastActiveTenantID = &v
		}
	}
	if patch.Gallery != nil {
		// Whole-object replace per key: the gallery sends its complete
		// current state (mode + full status map) on every change, so there
		// is no meaningful partial-merge within the block. Values are
		// clamped so a stray client cannot bloat the column or poison the
		// mode.
		g := merged.Gallery
		if g == nil {
			g = &types.GalleryUserPrefs{}
		}
		if patch.Gallery.Mode == types.GalleryModeAll || patch.Gallery.Mode == types.GalleryModeCustom {
			g.Mode = patch.Gallery.Mode
		}
		if patch.Gallery.Status != nil {
			status := make(map[string]string, len(patch.Gallery.Status))
			for id, v := range patch.Gallery.Status {
				if (v == types.GalleryStatusOn || v == types.GalleryStatusOff) &&
					len(id) <= 128 && len(status) < 200 {
					status[id] = v
				}
			}
			g.Status = status
		}
		merged.Gallery = g
	}

	user.Preferences = merged
	user.UpdatedAt = time.Now()
	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		return types.UserPreferences{}, err
	}
	s.tokenCache.invalidateUser(userID)
	return merged, nil
}

// SandboxOwnerReleaser frees a deleted account's user machines.
type SandboxOwnerReleaser interface {
	ReleaseOwnerAssignments(ctx context.Context, ownerID string) error
	ReclaimOwner(ctx context.Context, ownerID string)
}

// WithSandboxReleaser wires user-machine release into DeleteUser.
func (s *userService) WithSandboxReleaser(r SandboxOwnerReleaser) { s.sandboxReleaser = r }

// DeleteUser deletes a user. When a releaser is wired onto the allocation
// repository, one transaction locks the user, retires every session, and
// soft-deletes the row. A repository without that method (in-memory doubles)
// still releases assignments, then deletes, then reclaims. Reclaim after the
// row is gone is best-effort.
func (s *userService) DeleteUser(ctx context.Context, id string) error {
	if s.sandboxReleaser != nil {
		if retiring, ok := s.userRepo.(interface {
			DeleteUserRetiringSessions(context.Context, string, time.Time) error
		}); ok {
			if err := retiring.DeleteUserRetiringSessions(ctx, id, time.Now()); err != nil {
				return fmt.Errorf("release user sandboxes: %w", err)
			}
			s.tokenCache.invalidateUser(id)
			if s.revocationStore != nil {
				_ = s.revocationStore.MarkRevoked(ctx, id, time.Now().UTC())
			}
			bg := context.WithoutCancel(ctx)
			go s.sandboxReleaser.ReclaimOwner(bg, id)
			return nil
		}
		if err := s.sandboxReleaser.ReleaseOwnerAssignments(ctx, id); err != nil {
			return fmt.Errorf("release user sandboxes: %w", err)
		}
	}
	if err := s.userRepo.DeleteUser(ctx, id); err != nil {
		return err
	}
	s.tokenCache.invalidateUser(id)
	if s.revocationStore != nil {
		_ = s.revocationStore.MarkRevoked(ctx, id, s.revocationStore.NextRevocationTimeForUser(ctx, id))
	}
	if s.sandboxReleaser != nil {
		bg := context.WithoutCancel(ctx)
		go s.sandboxReleaser.ReclaimOwner(bg, id)
	}
	return nil
}

// ChangePassword changes user password after verifying the current
// credential. The new password must satisfy ValidatePasswordPolicy so
// self-service rotation cannot introduce weaker passwords than
// registration / admin reset allow. On success every outstanding session
// is revoked so a stolen token cannot survive the rotation.
func (s *userService) ChangePassword(ctx context.Context, userID, oldPassword, newPassword string) error {
	user, err := s.userRepo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}

	// Verify old password before policy checks so callers with a wrong
	// current credential get a clear failure instead of a policy error.
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(oldPassword)); err != nil {
		return ErrInvalidOldPassword
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(newPassword)); err == nil {
		return ErrSamePassword
	}

	if err := ValidatePasswordPolicy(newPassword, s.complexPasswordEnabled(ctx)); err != nil {
		return err
	}

	// Hash new password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	user.PasswordHash = string(hashedPassword)
	user.UpdatedAt = time.Now()
	if user.Preferences.OidcOnlyLogin != nil && *user.Preferences.OidcOnlyLogin {
		cleared := false
		user.Preferences.OidcOnlyLogin = &cleared
	}

	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		return err
	}

	// Invalidate every outstanding session so a stolen token cannot
	// survive a password rotation.
	if err := s.tokenRepo.RevokeTokensByUserID(ctx, userID); err != nil {
		return err
	}
	s.tokenCache.invalidateUser(userID)
	if s.revocationStore != nil {
		_ = s.revocationStore.MarkRevoked(ctx, userID, s.revocationStore.NextRevocationTimeForUser(ctx, userID))
	}
	return nil
}

// AdminResetPassword replaces a user's password without checking the previous
// credential. Authorization and the cannot-reset-self rule live at the system
// admin HTTP boundary; this service owns the security-critical persistence and
// session invalidation so no caller can accidentally update only one of them.
func (s *userService) AdminResetPassword(ctx context.Context, userID, newPassword string) error {
	if err := ValidatePasswordPolicy(newPassword, s.complexPasswordEnabled(ctx)); err != nil {
		return err
	}

	user, err := s.userRepo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	user.PasswordHash = string(hashedPassword)
	user.UpdatedAt = time.Now()
	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		return err
	}

	if err := s.tokenRepo.RevokeTokensByUserID(ctx, userID); err != nil {
		return err
	}
	s.tokenCache.invalidateUser(userID)
	if s.revocationStore != nil {
		_ = s.revocationStore.MarkRevoked(ctx, userID, s.revocationStore.NextRevocationTimeForUser(ctx, userID))
	}
	return nil
}

// AdminCreateUser provisions a new local user on behalf of a SystemAdmin.
//
// An absent password generates a random one, returned exactly once.
// Any provided password, must satisfy ValidatePasswordPolicy.
//
// Delegates to Register, so duplicate checks, tenant provisioning and Owner
// membership bootstrapping match public registration.
func (s *userService) AdminCreateUser(
	ctx context.Context,
	req *types.AdminCreateUserRequest,
	provisioning types.TenantProvisioningMode,
) (*types.User, string, error) {
	if req == nil || strings.TrimSpace(req.Username) == "" || strings.TrimSpace(req.Email) == "" {
		return nil, "", errors.New("username and email are required")
	}

	password := ""
	generated := false
	complexPasswordEnabled := s.complexPasswordEnabled(ctx)

	if req.Password == nil {
		randomPassword, err := generatePolicyCompliantPassword(complexPasswordEnabled)
		if err != nil {
			return nil, "", fmt.Errorf("failed to generate password: %w", err)
		}
		password = randomPassword
		generated = true
	} else {
		password = *req.Password
	}
	// Generation triggers only on an absent password. Any provided
	// value, empty or whitespace-only, is hashed byte-for-byte and must
	// satisfy the password policy.
	if err := ValidatePasswordPolicy(password, complexPasswordEnabled); err != nil {
		return nil, "", err
	}

	user, err := s.Register(ctx, &types.RegisterRequest{
		Username:           strings.TrimSpace(req.Username),
		Email:              strings.TrimSpace(req.Email),
		Password:           password,
		TenantProvisioning: provisioning,
	})
	// WARN: idempotency is sequential only. Two concurrent creates of the
	// same identity can race past Register's check; the loser gets a 500,
	// and a retry resolves idempotently.
	if err != nil {
		// Register owns duplicate detection; on a duplicate we surface
		// the existing row so the caller can respond idempotently. The
		// sentinel names the colliding identity, so the lookup is
		// targeted at exactly that key.
		switch {
		case errors.Is(err, ErrUserEmailExists):
			return s.adminCreateUserOnDuplicate(
				ctx, req, err,
				func(ctx context.Context) (*types.User, error) {
					return s.userRepo.GetUserByEmail(ctx, strings.TrimSpace(req.Email))
				},
			)
		case errors.Is(err, ErrUserUsernameExists):
			return s.adminCreateUserOnDuplicate(
				ctx, req, err,
				func(ctx context.Context) (*types.User, error) {
					return s.userRepo.GetUserByUsername(ctx, strings.TrimSpace(req.Username))
				},
			)
		}
		return nil, "", err
	}
	if generated {
		return user, password, nil
	}
	return user, "", nil
}

func (s *userService) adminCreateUserOnDuplicate(
	ctx context.Context,
	req *types.AdminCreateUserRequest,
	dupErr error,
	lookup func(context.Context) (*types.User, error),
) (*types.User, string, error) {
	existing, lookupErr := lookup(ctx)
	if lookupErr != nil || existing == nil {
		return nil, "", dupErr
	}
	if adminCreateIdentityMatches(existing, req.Username, req.Email) {
		return existing, "", dupErr
	}
	return nil, "", ErrUserIdentityConflict
}

// adminCreateIdentityMatches reports whether an existing row is the exact
// identity an admin create is idempotently retrying (both email and username).
func adminCreateIdentityMatches(existing *types.User, username, email string) bool {
	if existing == nil {
		return false
	}
	return existing.Username == strings.TrimSpace(username) &&
		existing.Email == strings.TrimSpace(email)
}

// ValidatePassword validates user password
func (s *userService) ValidatePassword(ctx context.Context, userID string, password string) error {
	user, err := s.userRepo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}

	return bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
}

// GenerateTokens generates access and refresh tokens for user. The
// access token's tenant_id claim defaults to user.TenantID (home), but
// if the user has persisted a still-valid "last active tenant"
// preference we honour it instead — so login (and the refresh-token
// rotation path that also calls into here) lands the user back where
// they left off across devices. SwitchTenant remains the explicit tool
// for switching to an arbitrary membership.
func (s *userService) GenerateTokens(
	ctx context.Context,
	user *types.User,
) (accessToken, refreshToken string, err error) {
	return s.generateTokensForTenant(ctx, user, s.resolveLoginTenantID(ctx, user))
}

// resolveLoginTenantID picks the tenant whose ID should be encoded in a
// freshly minted access token. The contract:
//
//  1. If the user has no LastActiveTenantID preference set (or it points
//     at home), return home — the historical behaviour. A tenantless user
//     with an active membership adopts their earliest membership instead;
//     this repairs partial invitation/admin-assignment flows.
//  2. Otherwise validate the preference: the tenant must still exist and
//     the user must still have an active membership (or be a cross-tenant
//     superuser). Validation failure logs a warning, best-effort clears
//     the stale preference (so we don't waste a DB round-trip on every
//     subsequent login), and falls back to home.
//
// This is intentionally a private method on userService so it can reach
// memberService / tenantService / userRepo. Errors from the validation
// path never fail login; the worst case is the user lands in home.
func (s *userService) resolveLoginTenantID(ctx context.Context, user *types.User) uint64 {
	if user == nil {
		return 0
	}
	pref := user.Preferences.LastActiveTenantID
	if pref == nil || *pref == 0 || *pref == user.TenantID {
		return s.homeOrFirstMembershipTenant(ctx, user)
	}
	preferred := *pref

	// Tenant must still exist.
	if s.tenantService != nil {
		if _, err := s.tenantService.GetTenantByID(ctx, preferred); err != nil {
			logger.Warnf(ctx,
				"resolveLoginTenantID: preferred tenant %d not loadable for user %s, "+
					"clearing preference and falling back to home: %v",
				preferred, user.ID, err)
			s.clearLastActiveTenantPreference(ctx, user)
			return s.homeOrFirstMembershipTenant(ctx, user)
		}
	}

	// Membership (or cross-tenant superuser) must still be valid. Mirrors
	// the gate in SwitchTenant so the two entry points stay consistent.
	if !user.CanAccessAllTenants {
		if s.memberService == nil {
			logger.Warnf(ctx,
				"resolveLoginTenantID: member service unavailable; falling back to home for user %s",
				user.ID)
			return user.TenantID
		}
		member, err := s.memberService.GetMembership(ctx, user.ID, preferred)
		if err != nil || member == nil || member.Status != types.TenantMemberStatusActive {
			logger.Warnf(ctx,
				"resolveLoginTenantID: user %s no longer has active membership in tenant %d, "+
					"clearing preference and falling back to home (err=%v)",
				user.ID, preferred, err)
			s.clearLastActiveTenantPreference(ctx, user)
			return s.homeOrFirstMembershipTenant(ctx, user)
		}
	}

	return preferred
}

// homeOrFirstMembershipTenant returns the user's home tenant, or — for a
// tenantless identity (TenantID == 0) — the earliest active membership.
// Shared by the happy path and the stale-preference fallbacks so a
// tenantless session with a valid membership never gets a zero-tenant
// token when a usable tenant is available (repairs partial
// invitation/admin-assignment flows). resolveFirstMembershipTenant
// best-effort persists the resolved tenant as the new home.
//
// When users.tenant_id is non-zero we still verify an active membership
// still exists (mirroring resolveLoginTenantID's check on
// LastActiveTenantID). A dangling home pointer is common after
// RemoveMember: the membership row is soft-deleted but users.tenant_id
// was historically left untouched, which made the removed workspace
// reappear via synthFallbackMembership (#2586). Superusers that can
// access every tenant skip the membership gate.
func (s *userService) homeOrFirstMembershipTenant(ctx context.Context, user *types.User) uint64 {
	if user == nil {
		return 0
	}
	if user.TenantID == 0 {
		return s.resolveFirstMembershipTenant(ctx, user)
	}
	if user.CanAccessAllTenants || s.memberService == nil {
		return user.TenantID
	}
	member, err := s.memberService.GetMembership(ctx, user.ID, user.TenantID)
	if err == nil && member != nil && member.Status == types.TenantMemberStatusActive {
		return user.TenantID
	}
	logger.Warnf(ctx,
		"homeOrFirstMembershipTenant: user %s home tenant %d has no active membership, "+
			"clearing stale home and re-resolving (err=%v)",
		user.ID, user.TenantID, err)
	s.clearStaleHomeTenant(ctx, user)
	return s.resolveFirstMembershipTenant(ctx, user)
}

// clearStaleHomeTenant best-effort zeroes users.tenant_id (and a
// LastActiveTenantID that pointed at the same workspace) after the home
// membership is observed to be gone. Failures are logged but never
// fail login: the in-memory user is already corrected for this request.
func (s *userService) clearStaleHomeTenant(ctx context.Context, user *types.User) {
	if user == nil {
		return
	}
	staleHome := user.TenantID
	user.TenantID = 0
	if user.Preferences.LastActiveTenantID != nil && *user.Preferences.LastActiveTenantID == staleHome {
		user.Preferences.LastActiveTenantID = nil
	}
	if s.userRepo == nil {
		return
	}
	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		logger.Warnf(ctx,
			"clearStaleHomeTenant: failed to persist cleared home for user %s (was tenant %d): %v",
			user.ID, staleHome, err)
	}
}

// resolveFirstMembershipTenant makes a tenantless identity usable when an
// active membership already exists (for example, an invitation was accepted
// but persisting the default tenant failed). ListByUser is stably ordered by
// join time, so the earliest valid membership is deterministic. Persisting it
// as home is best-effort: even if the repair write fails, the freshly issued
// token can still be scoped to the membership and the next login retries.
func (s *userService) resolveFirstMembershipTenant(ctx context.Context, user *types.User) uint64 {
	if user == nil || s.memberService == nil {
		return 0
	}
	members, err := s.memberService.ListByUser(ctx, user.ID)
	if err != nil {
		logger.Warnf(ctx, "resolveLoginTenantID: failed to list memberships for tenantless user %s: %v", user.ID, err)
		return 0
	}
	for _, member := range members {
		if member == nil || member.TenantID == 0 || member.Status != types.TenantMemberStatusActive {
			continue
		}
		if s.tenantService != nil {
			if _, err := s.tenantService.GetTenantByID(ctx, member.TenantID); err != nil {
				logger.Warnf(ctx, "resolveLoginTenantID: tenant %d for tenantless user %s is unavailable: %v",
					member.TenantID, user.ID, err)
				continue
			}
		}

		user.TenantID = member.TenantID
		if s.userRepo != nil {
			if err := s.userRepo.UpdateUser(ctx, user); err != nil {
				logger.Warnf(ctx, "resolveLoginTenantID: failed to persist tenant %d for tenantless user %s: %v",
					member.TenantID, user.ID, err)
				user.TenantID = 0
			}
		}
		return member.TenantID
	}
	return 0
}

// clearLastActiveTenantPreference is the best-effort cleanup half of
// resolveLoginTenantID. Failures here are logged but never propagated:
// the in-memory user already has the preference cleared for this login,
// and the next login will re-attempt the cleanup.
func (s *userService) clearLastActiveTenantPreference(ctx context.Context, user *types.User) {
	if user == nil {
		return
	}
	user.Preferences.LastActiveTenantID = nil
	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		logger.Warnf(ctx,
			"clearLastActiveTenantPreference: failed to persist cleared preference for user %s: %v",
			user.ID, err)
	}
}

// generateTokensForTenant is the shared implementation behind
// GenerateTokens and SwitchTenant. It encodes activeTenantID into the
// access token's tenant_id claim so the auth middleware scopes future
// requests there.
func (s *userService) generateTokensForTenant(
	ctx context.Context,
	user *types.User,
	activeTenantID uint64,
) (accessToken, refreshToken string, err error) {
	secret, err := resolveJwtSecretFromEnv()
	if err != nil {
		return "", "", err
	}

	// Generate access token (expires in 24 hours). Include nanosecond `iat_ns` so tokens minted
	// after Logout/ChangePassword in the same Unix second strictly exceed the revocation watermark
	// without ever erasing the watermark that blocks pre-logout/stolen tokens!
	var issuedNano int64
	if s.revocationStore != nil {
		issuedNano = s.revocationStore.NextIssuedNanoForUser(ctx, user.ID)
	} else {
		issuedNano = authrevocation.NextMonotonicNano()
	}
	issuedAt := time.Unix(0, issuedNano).UTC()
	accessClaims := jwt.MapClaims{
		"user_id":   user.ID,
		"email":     user.Email,
		"tenant_id": activeTenantID,
		"exp":       issuedAt.Add(24 * time.Hour).Unix(),
		"iat":       issuedAt.Unix(),
		"iat_ns":    strconv.FormatInt(issuedNano, 10),
		"type":      "access",
	}

	accessTokenObj := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims)
	accessToken, err = accessTokenObj.SignedString([]byte(secret))
	if err != nil {
		return "", "", err
	}

	// Generate refresh token (expires in 7 days)
	refreshClaims := jwt.MapClaims{
		"user_id": user.ID,
		"exp":     issuedAt.Add(7 * 24 * time.Hour).Unix(),
		"iat":     issuedAt.Unix(),
		"iat_ns":  strconv.FormatInt(issuedNano, 10),
		"type":    "refresh",
	}

	refreshTokenObj := jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims)
	refreshToken, err = refreshTokenObj.SignedString([]byte(secret))
	if err != nil {
		return "", "", err
	}

	// Store tokens in database
	accessTokenRecord := &types.AuthToken{
		ID:        uuid.New().String(),
		UserID:    user.ID,
		Token:     accessToken,
		TokenType: "access_token",
		ExpiresAt: time.Now().Add(24 * time.Hour),
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	refreshTokenRecord := &types.AuthToken{
		ID:        uuid.New().String(),
		UserID:    user.ID,
		Token:     refreshToken,
		TokenType: "refresh_token",
		ExpiresAt: time.Now().Add(7 * 24 * time.Hour),
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	// Persist before returning the pair: a signed token the database has no row
	// for is rejected by ValidateToken / RefreshToken on the very next request,
	// so swallowing a write error turns a transient database failure into a
	// login that looks successful and then loses the session immediately.
	if err := s.tokenRepo.CreateToken(ctx, accessTokenRecord); err != nil {
		return "", "", fmt.Errorf("persist access token: %w", err)
	}
	if err := s.tokenRepo.CreateToken(ctx, refreshTokenRecord); err != nil {
		return "", "", fmt.Errorf("persist refresh token: %w", err)
	}

	return accessToken, refreshToken, nil
}

// SwitchTenant verifies that user has an active membership in
// targetTenantID and issues a new token pair scoped to that tenant.
// The previous refresh token (if provided) is revoked so the old session
// can no longer roll forward into the source tenant.
//
// On success the target is also recorded as the user's last-active-
// tenant preference. Refresh tokens do not carry tenant_id, so
// RefreshToken / the next login re-resolve from this preference;
// a successful switch therefore has to persist it before minting
// tokens. A write failure aborts the switch so we never return a
// token pair whose later refresh would bounce to a different workspace.
//
// Returns ErrMembershipNotFound when the user is not a member of the
// target tenant. Cross-tenant superuser access (CanAccessAllTenants)
// is allowed without a membership row, mirroring the auth middleware's
// resolveTenantRole behaviour.
func (s *userService) SwitchTenant(
	ctx context.Context,
	user *types.User,
	targetTenantID uint64,
	currentRefreshToken string,
) (*types.LoginResponse, error) {
	if user == nil {
		return nil, errors.New("user is required")
	}
	if targetTenantID == 0 {
		return nil, errors.New("target workspace ID is required")
	}

	// Verify membership unless the caller is a cross-tenant superuser
	// switching outside their home tenant.
	if !user.CanAccessAllTenants || targetTenantID == user.TenantID {
		if s.memberService == nil {
			return nil, errors.New("workspace membership service unavailable")
		}
		member, err := s.memberService.GetMembership(ctx, user.ID, targetTenantID)
		if err != nil {
			return nil, fmt.Errorf("lookup membership: %w", err)
		}
		if member == nil || member.Status != types.TenantMemberStatusActive {
			return nil, ErrMembershipNotFound
		}
	}

	tenant, err := s.tenantService.GetTenantByID(ctx, targetTenantID)
	if err != nil {
		return nil, fmt.Errorf("load target workspace: %w", err)
	}

	// Persist before minting tokens so a 200 response is also a
	// durable landing-preference update. RefreshToken re-reads this
	// field; writing after issue would leave a window where access
	// is scoped to targetTenantID but refresh falls back to home.
	if err := s.recordLastActiveTenant(ctx, user, targetTenantID); err != nil {
		return nil, fmt.Errorf("record last-active-tenant preference: %w", err)
	}

	accessToken, refreshToken, err := s.generateTokensForTenant(ctx, user, targetTenantID)
	if err != nil {
		return nil, fmt.Errorf("generate tokens: %w", err)
	}
	s.tokenCache.invalidateUser(user.ID)

	// Best-effort revoke of the previous refresh token. Failure is
	// logged but not fatal — the new tokens are already issued and the
	// old refresh token will expire naturally.
	if strings.TrimSpace(currentRefreshToken) != "" {
		if err := s.RevokeToken(ctx, currentRefreshToken); err != nil {
			logger.Warnf(ctx, "Failed to revoke previous refresh token during tenant switch: %v", err)
		}
	}

	memberships := s.buildMembershipsForUser(ctx, user, tenant)

	return &types.LoginResponse{
		Success:      true,
		Message:      "Workspace switched",
		User:         user,
		ActiveTenant: tenant,
		Memberships:  memberships,
		Token:        accessToken,
		RefreshToken: refreshToken,
	}, nil
}

// recordLastActiveTenant records tenantID as the user's last-active-
// tenant preference so fresh logins and refresh-token rotations land
// in the last activated workspace. Switching home writes the home ID
// rather than clearing; resolveLoginTenantID treats *home the same as
// nil today. (The SPA still sends 0 when switching home — landing is
// equivalent unless home tenant_id is later rewritten while the old
// home membership remains.) Errors are returned to the caller.
func (s *userService) recordLastActiveTenant(ctx context.Context, user *types.User, tenantID uint64) error {
	if user == nil || tenantID == 0 {
		return nil
	}
	patch := types.UserPreferences{LastActiveTenantID: &tenantID}
	merged, err := s.UpdateUserPreferences(ctx, user.ID, patch)
	if err != nil {
		return err
	}
	// Reflect the persisted preferences in the switch response.
	user.Preferences = merged
	return nil
}

// ValidateToken validates an access token. The second return value is
// the JWT's `tenant_id` claim — i.e. the tenant the token was minted
// for, which may differ from user.TenantID after a /auth/switch-tenant
// call. Tokens minted before tenant-level RBAC don't carry the claim;
// in that case we fall back to user.TenantID for backward compatibility.
func (s *userService) ValidateToken(ctx context.Context, tokenString string) (*types.User, uint64, error) {
	secret, err := resolveJwtSecretFromEnv()
	if err != nil {
		return nil, 0, err
	}
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(secret), nil
	})

	if err != nil || !token.Valid {
		return nil, 0, errors.New("invalid token")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, 0, errors.New("invalid token claims")
	}

	userID, ok := claims["user_id"].(string)
	if !ok {
		return nil, 0, errors.New("invalid user ID in token")
	}

	if isRefreshTokenClaims(claims) {
		return nil, 0, errors.New("refresh token cannot be used as access token")
	}
	if isSandboxTerminalTicketClaims(claims) {
		return nil, 0, errors.New("terminal ticket cannot be used as access token")
	}
	iatVal := jwtIssuedAtFromClaims(claims)
	if s.revocationStore != nil {
		if s.revocationStore.IsRevoked(ctx, userID, iatVal) || s.revocationStore.IsTokenRevoked(ctx, tokenString) {
			s.tokenCache.invalidateToken(tokenString)
			return nil, 0, errors.New("token is revoked")
		}
	}

	now := time.Now()
	var currentEpoch int64
	if s.revocationStore != nil {
		currentEpoch = s.revocationStore.UserCacheEpoch(ctx, userID)
		if cachedUser, cachedTenantID, ok := s.tokenCache.get(tokenString, currentEpoch, now); ok {
			return cachedUser, cachedTenantID, nil
		}
	}

	// Check if token is revoked. A failed lookup is an infrastructure error and
	// is reported as such: collapsing it into "token is revoked" claims a
	// revocation that never happened and sends operators down the wrong path.
	tokenRecord, err := s.tokenRepo.GetTokenByValue(ctx, tokenString)
	if err != nil {
		return nil, 0, fmt.Errorf("look up token: %w", err)
	}
	if tokenRecord == nil || tokenRecord.IsRevoked {
		s.tokenCache.invalidateToken(tokenString)
		return nil, 0, errors.New("token is revoked")
	}
	if tokenRecord.TokenType == "refresh_token" {
		return nil, 0, errors.New("refresh token cannot be used as access token")
	}

	user, err := s.userRepo.GetUserByID(ctx, userID)
	if err != nil {
		return nil, 0, err
	}

	// Defence in depth: a token minted before the account was disabled must
	// stop working even if revocation missed it. Login also rejects disabled
	// accounts, but long-lived access tokens are checked here per request.
	if !user.IsActive {
		s.tokenCache.invalidateUser(user.ID)
		return nil, 0, errors.New("account is disabled")
	}
	if user.TokensRevokedAfter != nil && authrevocation.IsIssuedBeforeRevocation(iatVal, *user.TokensRevokedAfter) {
		if s.revocationStore != nil {
			s.revocationStore.MarkLocal(user.ID, *user.TokensRevokedAfter)
		}
		s.tokenCache.invalidateUser(user.ID)
		return nil, 0, errors.New("token is revoked")
	}

	// Extract active tenant from the JWT. Anything missing or unparseable
	// falls back to the user's home tenant so old tokens (and tokens issued
	// by code paths that don't yet set the claim) keep working.
	activeTenantID := tenantIDFromClaims(claims, user.TenantID)

	if s.revocationStore != nil {
		cacheExp := now.Add(defaultValidatedTokenCacheTTL)
		if !tokenRecord.ExpiresAt.IsZero() && tokenRecord.ExpiresAt.Before(cacheExp) {
			cacheExp = tokenRecord.ExpiresAt
		}
		if expTime, expErr := claims.GetExpirationTime(); expErr == nil && expTime != nil && expTime.Time.Before(cacheExp) {
			cacheExp = expTime.Time
		}
		s.tokenCache.put(tokenString, user, activeTenantID, currentEpoch, cacheExp, now)
	}

	return user, activeTenantID, nil
}

func redactAuthToken(token *types.AuthToken) *types.AuthToken {
	if token == nil {
		return nil
	}
	cp := *token
	cp.Token = ""
	return &cp
}

// GetAccessTokenByValue looks up the stored token row for a JWT string.
// The JWT itself is stripped so callers cannot log or re-play it.
func (s *userService) GetAccessTokenByValue(ctx context.Context, tokenString string) (*types.AuthToken, error) {
	tokenString = strings.TrimSpace(tokenString)
	if tokenString == "" {
		return nil, apprepo.ErrTokenNotFound
	}
	token, err := s.tokenRepo.GetTokenByValue(ctx, tokenString)
	if err != nil {
		return nil, err
	}
	return redactAuthToken(token), nil
}

// GetAccessTokenByID looks up a stored token row by primary key.
func (s *userService) GetAccessTokenByID(ctx context.Context, id string) (*types.AuthToken, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, apprepo.ErrTokenNotFound
	}
	token, err := s.tokenRepo.GetTokenByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return redactAuthToken(token), nil
}

func isRefreshTokenClaims(claims jwt.MapClaims) bool {
	tokenType, ok := claims["type"].(string)
	return ok && tokenType == "refresh"
}

func isSandboxTerminalTicketClaims(claims jwt.MapClaims) bool {
	tokenType, ok := claims["type"].(string)
	return ok && tokenType == sandboxTerminalTicketType
}

func userIDFromSignedToken(tokenString string) (string, error) {
	secret, err := resolveJwtSecretFromEnv()
	if err != nil {
		return "", err
	}
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(secret), nil
	}, jwt.WithoutClaimsValidation())
	if err != nil || token == nil || !token.Valid {
		return "", errors.New("invalid token")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return "", errors.New("invalid token claims")
	}

	userID, ok := claims["user_id"].(string)
	if !ok || strings.TrimSpace(userID) == "" {
		return "", errors.New("invalid user ID in token")
	}
	return userID, nil
}

// tenantIDFromClaims pulls the active tenant ID out of a parsed JWT
// claim map. Returns fallback when the claim is missing or has an
// unrecognised type. Extracted as a free function so it can be unit
// tested without standing up the full userService dependency graph.
//
// JSON numbers come back as float64 from jwt.MapClaims; the int64 /
// uint64 branches cover legacy code paths and tests that build claims
// directly. Negative values are treated as missing.
func tenantIDFromClaims(claims jwt.MapClaims, fallback uint64) uint64 {
	raw, ok := claims["tenant_id"]
	if !ok {
		return fallback
	}
	switch v := raw.(type) {
	case float64:
		if v > 0 {
			return uint64(v)
		}
	case int64:
		if v > 0 {
			return uint64(v)
		}
	case uint64:
		if v > 0 {
			return v
		}
	}
	return fallback
}

func jwtIssuedAtFromClaims(claims jwt.MapClaims) int64 {
	if rawNs, ok := claims["iat_ns"]; ok {
		switch v := rawNs.(type) {
		case string:
			if parsed, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && parsed > 0 {
				return parsed
			}
		case float64:
			if v > 0 {
				return int64(v)
			}
		case int64:
			if v > 0 {
				return v
			}
		case uint64:
			if v > 0 {
				return int64(v)
			}
		}
	}
	return jwtIATFromClaims(claims)
}

func jwtIATFromClaims(claims jwt.MapClaims) int64 {
	raw, ok := claims["iat"]
	if !ok {
		return 0
	}
	switch v := raw.(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case uint64:
		return int64(v)
	default:
		return 0
	}
}

// RefreshToken refreshes access token using refresh token
func (s *userService) RefreshToken(
	ctx context.Context,
	refreshTokenString string,
) (accessToken, newRefreshToken string, err error) {
	secret, err := resolveJwtSecretFromEnv()
	if err != nil {
		return "", "", err
	}
	token, err := jwt.Parse(refreshTokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(secret), nil
	})

	if err != nil || !token.Valid {
		return "", "", errors.New("invalid refresh token")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return "", "", errors.New("invalid token claims")
	}

	tokenType, ok := claims["type"].(string)
	if !ok || tokenType != "refresh" {
		return "", "", errors.New("not a refresh token")
	}

	userID, ok := claims["user_id"].(string)
	if !ok {
		return "", "", errors.New("invalid user ID in token")
	}
	iatVal := jwtIssuedAtFromClaims(claims)
	if s.revocationStore != nil && (s.revocationStore.IsRevoked(ctx, userID, iatVal) || s.revocationStore.IsTokenRevoked(ctx, refreshTokenString)) {
		return "", "", errors.New("refresh token is revoked")
	}

	// Check if token is revoked. See ValidateToken: a lookup failure must not be
	// reported as a revocation.
	tokenRecord, err := s.tokenRepo.GetTokenByValue(ctx, refreshTokenString)
	if err != nil {
		return "", "", fmt.Errorf("look up refresh token: %w", err)
	}
	if tokenRecord == nil || tokenRecord.IsRevoked {
		return "", "", errors.New("refresh token is revoked")
	}
	if tokenRecord.TokenType != "refresh_token" {
		return "", "", errors.New("not a refresh token")
	}

	// Get user
	user, err := s.userRepo.GetUserByID(ctx, userID)
	if err != nil {
		return "", "", err
	}
	if !user.IsActive {
		return "", "", errors.New("account is disabled")
	}
	if user.TokensRevokedAfter != nil && authrevocation.IsIssuedBeforeRevocation(iatVal, *user.TokensRevokedAfter) {
		if s.revocationStore != nil {
			s.revocationStore.MarkLocal(user.ID, *user.TokensRevokedAfter)
		}
		return "", "", errors.New("refresh token is revoked")
	}

	// Atomic CAS revocation prevents concurrent replay of the same refresh token from minting two pairs.
	if casRepo, ok := s.tokenRepo.(atomicRefreshTokenRevoker); ok {
		won, err := casRepo.RevokeUnrevokedRefreshToken(ctx, refreshTokenString)
		if err != nil {
			return "", "", fmt.Errorf("revoke refresh token: %w", err)
		}
		if !won {
			return "", "", errors.New("refresh token is revoked")
		}
	} else {
		tokenRecord.IsRevoked = true
		if err := s.tokenRepo.UpdateToken(ctx, tokenRecord); err != nil {
			return "", "", fmt.Errorf("revoke refresh token: %w", err)
		}
	}

	s.tokenCache.invalidateToken(refreshTokenString)
	if s.revocationStore != nil {
		s.revocationStore.MarkTokenRevoked(ctx, refreshTokenString, 60*time.Second)
	}
	// Generate new tokens
	return s.GenerateTokens(ctx, user)
}

// atomicRefreshTokenRevoker is the narrow optional interface implemented by *authTokenRepository
// for single-statement CAS refresh-token rotation without breaking lightweight test stubs.
type atomicRefreshTokenRevoker interface {
	RevokeUnrevokedRefreshToken(ctx context.Context, tokenValue string) (bool, error)
}

// Logout invalidates every outstanding session for the user identified by
// the presented JWT. Access and refresh tokens are both accepted so clients
// can end the session without refreshing first; expired tokens are allowed
// so logout still works after the access token TTL.
func (s *userService) Logout(ctx context.Context, tokenString string) error {
	userID, err := userIDFromSignedToken(tokenString)
	if err != nil {
		return err
	}
	if err := s.tokenRepo.RevokeTokensByUserID(ctx, userID); err != nil {
		return err
	}
	s.tokenCache.invalidateUser(userID)
	if s.revocationStore != nil {
		_ = s.revocationStore.MarkRevoked(ctx, userID, s.revocationStore.NextRevocationTimeForUser(ctx, userID))
	}
	return nil
}

// RevokeToken revokes a token
func (s *userService) RevokeToken(ctx context.Context, tokenString string) error {
	s.tokenCache.invalidateToken(tokenString)
	tokenRecord, err := s.tokenRepo.GetTokenByValue(ctx, tokenString)
	if err != nil {
		return err
	}

	tokenRecord.IsRevoked = true
	tokenRecord.UpdatedAt = time.Now()

	if err := s.tokenRepo.UpdateToken(ctx, tokenRecord); err != nil {
		return err
	}
	if s.revocationStore != nil {
		s.revocationStore.MarkTokenRevoked(ctx, tokenString, 60*time.Second)
	}
	return nil
}

// GetCurrentUser gets current user from context
func (s *userService) GetCurrentUser(ctx context.Context) (*types.User, error) {
	user, ok := ctx.Value(types.UserContextKey).(*types.User)
	if !ok {
		return nil, errors.New("user not found in context")
	}

	return user, nil
}

// SearchUsers searches users by username or email
func (s *userService) SearchUsers(ctx context.Context, query string, limit int) ([]*types.User, error) {
	if query == "" {
		return []*types.User{}, nil
	}
	return s.userRepo.SearchUsers(ctx, query, limit)
}

type oidcDiscoveryDocument struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserInfoEndpoint      string `json:"userinfo_endpoint"`
	JwksURI               string `json:"jwks_uri"`
	Issuer                string `json:"issuer"`
}

type oidcTokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	TokenType   string `json:"token_type"`
}

func newOIDCHTTPClient() *http.Client {
	cfg := secutils.DefaultSSRFSafeHTTPClientConfig()
	cfg.Timeout = 30 * time.Second
	return secutils.NewSSRFSafeHTTPClient(cfg)
}

func validateOIDCEndpoint(label, endpoint string, required bool) error {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		if required {
			return fmt.Errorf("OIDC %s endpoint is required", label)
		}
		return nil
	}
	if err := secutils.ValidateURLForSSRF(endpoint); err != nil {
		return fmt.Errorf("OIDC %s endpoint failed SSRF validation: %w", label, err)
	}
	return nil
}

func validateOIDCEndpoints(cfg *config.OIDCAuthConfig) error {
	if err := validateOIDCEndpoint("authorization", cfg.AuthorizationEndpoint, true); err != nil {
		return err
	}
	if err := validateOIDCEndpoint("token", cfg.TokenEndpoint, true); err != nil {
		return err
	}
	if err := validateOIDCEndpoint("userinfo", cfg.UserInfoEndpoint, false); err != nil {
		return err
	}
	if err := validateOIDCEndpoint("jwks", cfg.JwksURI, false); err != nil {
		return err
	}
	return nil
}

func (s *userService) getOIDCConfig(ctx context.Context) (*config.OIDCAuthConfig, error) {
	if s.config == nil || s.config.OIDCAuth == nil || !s.config.OIDCAuth.Enable {
		return nil, errors.New("OIDC login is disabled")
	}
	cfg := *s.config.OIDCAuth
	if cfg.UserInfoMapping == nil {
		cfg.UserInfoMapping = &config.OIDCUserInfoMapping{Username: "name", Email: "email"}
	}
	if err := s.populateOIDCEndpoints(ctx, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func oidcNeedsDiscovery(cfg *config.OIDCAuthConfig) bool {
	return strings.TrimSpace(cfg.AuthorizationEndpoint) == "" ||
		strings.TrimSpace(cfg.TokenEndpoint) == "" ||
		strings.TrimSpace(cfg.JwksURI) == "" ||
		strings.TrimSpace(cfg.IssuerURL) == ""
}

func (s *userService) populateOIDCEndpoints(ctx context.Context, cfg *config.OIDCAuthConfig) error {
	if oidcNeedsDiscovery(cfg) {
		if strings.TrimSpace(cfg.DiscoveryURL) == "" {
			if strings.TrimSpace(cfg.AuthorizationEndpoint) == "" || strings.TrimSpace(cfg.TokenEndpoint) == "" {
				return errors.New("OIDC discovery_url or explicit endpoints are required")
			}
		} else if err := s.applyOIDCDiscoveryDocument(ctx, cfg); err != nil {
			return err
		}
	}
	if strings.TrimSpace(cfg.AuthorizationEndpoint) == "" || strings.TrimSpace(cfg.TokenEndpoint) == "" {
		return errors.New("OIDC discovery document missing required endpoints")
	}
	return validateOIDCEndpoints(cfg)
}

func (s *userService) applyOIDCDiscoveryDocument(ctx context.Context, cfg *config.OIDCAuthConfig) error {
	if err := validateOIDCEndpoint("discovery", cfg.DiscoveryURL, true); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.DiscoveryURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create OIDC discovery request: %w", err)
	}

	resp, err := newOIDCHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("failed to load OIDC discovery document: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("OIDC discovery request failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var doc oidcDiscoveryDocument
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return fmt.Errorf("failed to decode OIDC discovery document: %w", err)
	}
	if strings.TrimSpace(cfg.AuthorizationEndpoint) == "" {
		cfg.AuthorizationEndpoint = doc.AuthorizationEndpoint
	}
	if strings.TrimSpace(cfg.TokenEndpoint) == "" {
		cfg.TokenEndpoint = doc.TokenEndpoint
	}
	if strings.TrimSpace(cfg.UserInfoEndpoint) == "" {
		cfg.UserInfoEndpoint = doc.UserInfoEndpoint
	}
	if strings.TrimSpace(cfg.JwksURI) == "" {
		cfg.JwksURI = doc.JwksURI
	}
	if strings.TrimSpace(cfg.IssuerURL) == "" {
		cfg.IssuerURL = doc.Issuer
	}
	return nil
}

func (s *userService) exchangeOIDCCode(
	ctx context.Context, cfg *config.OIDCAuthConfig, code, redirectURI, codeVerifier string,
) (*oidcTokenResponse, error) {
	if err := validateOIDCEndpoint("token", cfg.TokenEndpoint, true); err != nil {
		return nil, err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)
	if cfg.PKCEEnabled {
		if codeVerifier == "" {
			return nil, errors.New("OIDC PKCE verifier is required")
		}
		form.Set("code_verifier", codeVerifier)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("failed to create OIDC token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := newOIDCHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to exchange OIDC code: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("OIDC token exchange failed: status=%d", resp.StatusCode)
	}

	var tokenResp oidcTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return nil, fmt.Errorf("failed to decode OIDC token response: %w", err)
	}
	if strings.TrimSpace(tokenResp.AccessToken) == "" && strings.TrimSpace(tokenResp.IDToken) == "" {
		return nil, errors.New("OIDC token response missing access_token and id_token")
	}
	return &tokenResp, nil
}

func (s *userService) resolveOIDCUserInfo(ctx context.Context, cfg *config.OIDCAuthConfig, tokenResp *oidcTokenResponse) (*types.OIDCUserInfo, error) {
	claims := map[string]interface{}{}
	verifiedFromIDToken := false

	if idToken := strings.TrimSpace(tokenResp.IDToken); idToken != "" {
		if strings.TrimSpace(cfg.JwksURI) == "" {
			if strings.TrimSpace(cfg.UserInfoEndpoint) == "" || strings.TrimSpace(tokenResp.AccessToken) == "" {
				return nil, errors.New("cannot verify OIDC id_token: no jwks_uri configured")
			}
			logger.Warnf(ctx, "OIDC id_token ignored: no jwks_uri configured; relying on userinfo endpoint")
		} else {
			idTokenClaims, err := s.verifyOIDCIDToken(ctx, cfg, idToken)
			if err != nil {
				return nil, fmt.Errorf("OIDC id_token verification failed: %w", err)
			}
			for k, v := range idTokenClaims {
				claims[k] = v
			}
			verifiedFromIDToken = true
		}
	}

	if strings.TrimSpace(cfg.UserInfoEndpoint) != "" && strings.TrimSpace(tokenResp.AccessToken) != "" {
		userInfoClaims, err := s.fetchOIDCUserInfo(ctx, cfg.UserInfoEndpoint, tokenResp.AccessToken)
		if err != nil {
			if !verifiedFromIDToken {
				return nil, fmt.Errorf("failed to fetch OIDC userinfo: %w", err)
			}
			logger.Warnf(ctx, "Failed to fetch OIDC userinfo, using verified id_token claims: %v", err)
		} else {
			for k, v := range userInfoClaims {
				claims[k] = v
			}
		}
	}

	if len(claims) == 0 {
		return nil, errors.New("OIDC provider returned no user claims")
	}

	info := &types.OIDCUserInfo{Claims: claims}
	if sub, _ := claims["sub"].(string); sub != "" {
		info.Subject = sub
	}
	info.Username = extractClaimAsString(claims, cfg.UserInfoMapping.Username)
	info.Email = extractClaimAsString(claims, cfg.UserInfoMapping.Email)
	if info.Username == "" {
		info.Username = extractClaimAsString(claims, "preferred_username")
	}
	if info.Username == "" {
		info.Username = extractClaimAsString(claims, "name")
	}
	if info.Username == "" && info.Email != "" {
		info.Username = strings.Split(info.Email, "@")[0]
	}
	return info, nil
}

func (s *userService) fetchOIDCUserInfo(ctx context.Context, endpoint, accessToken string) (map[string]interface{}, error) {
	if err := validateOIDCEndpoint("userinfo", endpoint, true); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := newOIDCHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("userinfo request failed: status=%d", resp.StatusCode)
	}

	var claims map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&claims); err != nil {
		return nil, err
	}
	return claims, nil
}

// provisionOIDCUser auto-creates a local account for a first-time OIDC
// login. The provisioning mode is decided by the caller (the OIDC callback
// handler resolves it from the same auth.default_tenant_mode system-setting
// that governs public password registration) so both entry points share a
// single deployment policy. An empty mode falls back to create_personal via
// Register's own defaulting.
func (s *userService) provisionOIDCUser(
	ctx context.Context,
	info *types.OIDCUserInfo,
	provisioning types.TenantProvisioningMode,
) (*types.User, error) {
	username := s.generateOIDCUsername(ctx, info)
	randomPassword, err := generateRandomString(32)
	if err != nil {
		return nil, fmt.Errorf("failed to generate password for OIDC user: %w", err)
	}

	user, err := s.Register(ctx, &types.RegisterRequest{
		Username:           username,
		Email:              info.Email,
		Password:           randomPassword,
		TenantProvisioning: provisioning,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to auto-provision OIDC user: %w", err)
	}

	oidcOnly := true
	user.Preferences.OidcOnlyLogin = &oidcOnly
	user.UpdatedAt = time.Now()
	if err := s.userRepo.UpdateUser(ctx, user); err != nil {
		return nil, fmt.Errorf("failed to mark OIDC-only login preference: %w", err)
	}
	return user, nil
}

func (s *userService) generateOIDCUsername(ctx context.Context, info *types.OIDCUserInfo) string {
	base := sanitizeUsernameCandidate(info.Username)
	if base == "" {
		base = sanitizeUsernameCandidate(strings.Split(info.Email, "@")[0])
	}
	if base == "" {
		base = "oidc-user"
	}

	candidate := base
	for i := 0; i < 20; i++ {
		existing, err := s.userRepo.GetUserByUsername(ctx, candidate)
		if isUserLookupNotFound(err) || (err == nil && existing == nil) {
			return candidate
		}
		if err != nil && !isUserLookupNotFound(err) {
			logger.Warnf(ctx, "Failed to check existing OIDC username %q: %v", candidate, err)
		}
		candidate = fmt.Sprintf("%s-%d", base, i+1)
	}
	return fmt.Sprintf("%s-%d", base, time.Now().Unix())
}

func generateRandomString(length int) (string, error) {
	buffer := make([]byte, length)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}

func getRandomChar(charset string) (byte, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
	if err != nil {
		return 0, err
	}
	return charset[n.Int64()], nil
}

func generateComplexPassword(length int) (string, error) {
	if length < 4 {
		return "", fmt.Errorf("password length must be at least 4")
	}

	password := make([]byte, 0, length)

	c, err := getRandomChar(upperChars)
	if err != nil {
		return "", err
	}
	password = append(password, c)

	c, err = getRandomChar(lowerChars)
	if err != nil {
		return "", err
	}
	password = append(password, c)

	c, err = getRandomChar(digitChars)
	if err != nil {
		return "", err
	}
	password = append(password, c)

	c, err = getRandomChar(passwordSpecialChars)
	if err != nil {
		return "", err
	}
	password = append(password, c)

	for len(password) < length {
		c, err = getRandomChar(allChars)
		if err != nil {
			return "", err
		}
		password = append(password, c)
	}

	// Fisher-Yates shuffle
	for i := len(password) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", err
		}

		j := int(n.Int64())
		password[i], password[j] = password[j], password[i]
	}

	return string(password), nil
}

// generatePolicyCompliantPassword returns a cryptographically random
// password that satisfies ValidatePasswordPolicy.
//
// Simple policies may require regeneration (a single 32-char base64url
// draw misses digits ~0.4% of the time). Complex policies are satisfied
// in a single pass.
func generatePolicyCompliantPassword(complexPasswordEnabled bool) (string, error) {
	var password string
	var err error
	for {
		if complexPasswordEnabled {
			password, err = generateComplexPassword(16)
		} else {
			password, err = generateRandomString(24)
		}

		if err != nil {
			return "", err
		}

		if ValidatePasswordPolicy(password, complexPasswordEnabled) == nil {
			return password, nil
		}
	}
}

// oidcJWK / oidcJWKS model the subset of a JWKS document we need to rebuild an
// RSA signing key. Only RSA keys are supported (the overwhelmingly common OIDC
// id_token signing type); other key types are skipped during lookup.
type oidcJWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type oidcJWKS struct {
	Keys []oidcJWK `json:"keys"`
}

// rsaPublicKey rebuilds an *rsa.PublicKey from the base64url modulus/exponent of
// a JWK (RFC 7518 §6.3.1).
func decodeJWKBase64(value string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(value); err == nil && len(b) > 0 {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(value)
}

func (k oidcJWK) rsaPublicKey() (*rsa.PublicKey, error) {
	if !strings.EqualFold(k.Kty, "RSA") {
		return nil, fmt.Errorf("unsupported JWK key type: %s", k.Kty)
	}
	nBytes, err := decodeJWKBase64(k.N)
	if err != nil {
		return nil, fmt.Errorf("invalid JWK modulus: %w", err)
	}
	eBytes, err := decodeJWKBase64(k.E)
	if err != nil {
		return nil, fmt.Errorf("invalid JWK exponent: %w", err)
	}
	if len(nBytes) == 0 || len(eBytes) == 0 {
		return nil, errors.New("empty JWK modulus or exponent")
	}
	eInt := new(big.Int).SetBytes(eBytes)
	if !eInt.IsInt64() {
		return nil, errors.New("invalid JWK exponent value")
	}
	e := int(eInt.Int64())
	if e <= 0 {
		return nil, errors.New("invalid JWK exponent value")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: e}, nil
}

func (jwks *oidcJWKS) rsaKeyForKid(kid string) (*rsa.PublicKey, error) {
	var usable []oidcJWK
	for _, k := range jwks.Keys {
		if k.Use != "" && !strings.EqualFold(k.Use, "sig") {
			continue
		}
		if k.Kty != "" && !strings.EqualFold(k.Kty, "RSA") {
			continue
		}
		if kid != "" && k.Kid != kid {
			continue
		}
		if _, err := k.rsaPublicKey(); err != nil {
			continue
		}
		usable = append(usable, k)
	}
	if kid != "" {
		if len(usable) == 0 {
			return nil, fmt.Errorf("no matching JWKS RSA key for kid %q", kid)
		}
		return usable[0].rsaPublicKey()
	}
	if len(usable) == 0 {
		return nil, errors.New("no matching JWKS key for id_token")
	}
	if len(usable) > 1 {
		return nil, errors.New("id_token missing kid and JWKS contains multiple RSA signing keys")
	}
	return usable[0].rsaPublicKey()
}

// fetchOIDCJWKS loads the provider's JWKS document over the SSRF-safe client.
func (s *userService) fetchOIDCJWKS(ctx context.Context, jwksURI string) (*oidcJWKS, error) {
	if err := validateOIDCEndpoint("jwks", jwksURI, true); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := newOIDCHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("JWKS request failed: status=%d", resp.StatusCode)
	}

	var jwks oidcJWKS
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&jwks); err != nil {
		return nil, fmt.Errorf("failed to decode JWKS document: %w", err)
	}
	if len(jwks.Keys) == 0 {
		return nil, errors.New("JWKS document contains no keys")
	}
	return &jwks, nil
}

const oidcIDTokenLeeway = 2 * time.Minute

// verifyOIDCIDToken cryptographically verifies an OIDC id_token: it checks the
// RSA signature against the provider's JWKS (matched by kid) and validates the
// issuer, audience (client_id), expiry and subject. It returns the verified claims.
func (s *userService) verifyOIDCIDToken(
	ctx context.Context, cfg *config.OIDCAuthConfig, idToken string,
) (map[string]interface{}, error) {
	if strings.TrimSpace(cfg.JwksURI) == "" {
		return nil, errors.New("cannot verify OIDC id_token: no jwks_uri configured")
	}
	if strings.TrimSpace(cfg.IssuerURL) == "" {
		return nil, errors.New("cannot verify OIDC id_token: issuer is not configured")
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil, errors.New("cannot verify OIDC id_token: client_id is not configured")
	}

	jwks, err := s.fetchOIDCJWKS(ctx, cfg.JwksURI)
	if err != nil {
		return nil, err
	}

	keyFunc := func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected id_token signing method: %v", token.Header["alg"])
		}
		kid, _ := token.Header["kid"].(string)
		return jwks.rsaKeyForKid(kid)
	}

	claims := jwt.MapClaims{}
	if _, err := jwt.NewParser(
		jwt.WithValidMethods([]string{"RS256", "RS384", "RS512"}),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(oidcIDTokenLeeway),
		jwt.WithIssuer(strings.TrimSpace(cfg.IssuerURL)),
		jwt.WithAudience(strings.TrimSpace(cfg.ClientID)),
	).ParseWithClaims(idToken, claims, keyFunc); err != nil {
		return nil, fmt.Errorf("id_token verification failed: %w", err)
	}
	verified := map[string]interface{}(claims)
	if strings.TrimSpace(extractClaimAsString(verified, "sub")) == "" {
		return nil, errors.New("id_token missing sub claim")
	}
	return verified, nil
}

func extractClaimAsString(claims map[string]interface{}, key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	value, ok := claims[key]
	if !ok || value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func sanitizeUsernameCandidate(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		return ""
	}
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.' {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	result := strings.Trim(b.String(), "-._")
	if len(result) > 50 {
		result = strings.Trim(result[:50], "-._")
	}
	return result
}

func isUserLookupNotFound(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, apprepo.ErrUserNotFound) || strings.Contains(strings.ToLower(err.Error()), "user not found")
}
