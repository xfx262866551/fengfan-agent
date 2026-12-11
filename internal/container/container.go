// Package container implements dependency injection container setup
// Provides centralized configuration for services, repositories, and handlers
// This package is responsible for wiring up all dependencies and ensuring proper lifecycle management
package container

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"

	sqlite_vec "github.com/asg017/sqlite-vec-go-bindings/cgo"
	_ "github.com/duckdb/duckdb-go/v2"
	esv7 "github.com/elastic/go-elasticsearch/v7"
	"github.com/elastic/go-elasticsearch/v8"
	_ "github.com/go-sql-driver/mysql" // 给 Doris (database/sql) 注册 MySQL 协议驱动
	"github.com/milvus-io/milvus/client/v2/milvusclient"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/panjf2000/ants/v2"
	"github.com/qdrant/go-client/qdrant"
	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"
	"google.golang.org/grpc"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/application/repository"
	dorisRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/doris"
	elasticsearchRepoV7 "github.com/Tencent/WeKnora/internal/application/repository/retriever/elasticsearch/v7"
	elasticsearchRepoV8 "github.com/Tencent/WeKnora/internal/application/repository/retriever/elasticsearch/v8"
	milvusRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/milvus"
	openSearchRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/opensearch"
	postgresRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/postgres"
	qdrantRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/qdrant"
	sqliteRetrieverRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/sqlite"
	tencentVectorDBRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/tencentvectordb"
	weaviateRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/weaviate"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/application/service/file"
	"github.com/Tencent/WeKnora/internal/application/service/retriever"
	"github.com/Tencent/WeKnora/internal/application/service/sandboxalloc"
	"github.com/Tencent/WeKnora/internal/common"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/database"
	"github.com/Tencent/WeKnora/internal/datasource"
	confluenceConnector "github.com/Tencent/WeKnora/internal/datasource/connector/confluence"
	dingtalkConnector "github.com/Tencent/WeKnora/internal/datasource/connector/dingtalk"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/drive"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/wiki"
	gitlabConnector "github.com/Tencent/WeKnora/internal/datasource/connector/gitlab"
	imaConnector "github.com/Tencent/WeKnora/internal/datasource/connector/ima"
	nextcloudConnector "github.com/Tencent/WeKnora/internal/datasource/connector/nextcloud"
	notionConnector "github.com/Tencent/WeKnora/internal/datasource/connector/notion"
	rssConnector "github.com/Tencent/WeKnora/internal/datasource/connector/rss"
	seafileConnector "github.com/Tencent/WeKnora/internal/datasource/connector/seafile"
	yuqueConnector "github.com/Tencent/WeKnora/internal/datasource/connector/yuque"
	"github.com/Tencent/WeKnora/internal/handler"
	imPkg "github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/im/dingtalk"
	"github.com/Tencent/WeKnora/internal/im/feishu"
	"github.com/Tencent/WeKnora/internal/im/mattermost"
	"github.com/Tencent/WeKnora/internal/im/qqbot"
	"github.com/Tencent/WeKnora/internal/im/slack"
	"github.com/Tencent/WeKnora/internal/im/telegram"
	"github.com/Tencent/WeKnora/internal/im/wechat"
	"github.com/Tencent/WeKnora/internal/im/wecom"
	"github.com/Tencent/WeKnora/internal/im/yunzhijia"
	"github.com/Tencent/WeKnora/internal/infrastructure/docparser"
	infra_web_search "github.com/Tencent/WeKnora/internal/infrastructure/web_search"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/mcp"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/limiter" // register built-in vendors
	"github.com/Tencent/WeKnora/internal/models/utils/ollama"
	appruntime "github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/storageallowlist"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/tencent/vectordatabase-sdk-go/tcvectordb"
	"github.com/weaviate/weaviate-go-client/v5/weaviate"
	"github.com/weaviate/weaviate-go-client/v5/weaviate/auth"
	wgrpc "github.com/weaviate/weaviate-go-client/v5/weaviate/grpc"
)

// BuildContainer constructs the dependency injection container
// Registers all components, services, repositories and handlers needed by the application
// Creates a fully configured application container with proper dependency resolution
// Parameters:
//   - container: Base dig container to add dependencies to
//
// Returns:
//   - Configured container with all application dependencies registered
func BuildContainer(container *dig.Container) *dig.Container {
	ctx := context.Background()
	role := appruntime.ActiveProcessRole()
	if err := ValidateStartupSecurityFromEnv(); err != nil {
		logger.Fatalf(ctx, "Production security baseline check failed: %v", err)
	}
	// Deployment-level model catalog overlay (config/models.json, optional).
	// Register providers explicitly, then validate and publish one catalog generation.
	if err := modelruntime.Initialize(config.ConfigDir()); err != nil {
		logger.Warnf(context.Background(), "Load models catalog overlay failed: %v", err)
	}
	logger.Infof(ctx, "[Container] Starting container initialization (role=%s)...", role)

	env := &buildEnv{
		ctx:            ctx,
		role:           role,
		redisAvailable: common.ParseRedisClientConfigFromEnv().Enabled(),
	}
	dag := NewLifecycleDAG()
	for _, m := range containerModules(container, env) {
		must(dag.Add(m))
	}
	order, err := dag.Run()
	must(err)
	logger.Infof(ctx, "[Container] Lifecycle modules registered in order: %v", order)

	logger.Infof(ctx, "[Container] Container initialization completed successfully")
	return container
}

// buildEnv carries the values every container module reads.
type buildEnv struct {
	ctx            context.Context
	role           appruntime.ProcessRole
	redisAvailable bool
}

// containerModules returns the ordered lifecycle modules that make up
// BuildContainer. Each module depends on the previous one because later
// modules Invoke providers registered by earlier ones.
func containerModules(container *dig.Container, env *buildEnv) []LifecycleModule {
	infra := func() error { registerInfraModule(container, env); return nil }
	storage := func() error { registerStorageModule(container, env); return nil }
	services := func() error { registerServicesModule(container, env); return nil }
	agent := func() error { registerAgentModule(container, env); return nil }
	governance := func() error { registerGovernanceModule(container, env); return nil }
	transport := func() error { registerTransportModule(container, env); return nil }
	background := func() error { registerBackgroundModule(container, env); return nil }

	return []LifecycleModule{
		{Name: "infra", Phase: PhaseInfra, DependsOn: nil, Register: infra},
		{Name: "storage", Phase: PhaseStorage, DependsOn: []string{"infra"}, Register: storage},
		{Name: "services", Phase: PhaseServices, DependsOn: []string{"storage"}, Register: services},
		{Name: "agent", Phase: PhaseAgent, DependsOn: []string{"services"}, Register: agent},
		{Name: "governance", Phase: PhaseGovernance, DependsOn: []string{"agent"}, Register: governance},
		{Name: "transport", Phase: PhaseTransport, DependsOn: []string{"governance"}, Register: transport},
		{Name: "background", Phase: PhaseBackground, DependsOn: []string{"transport"}, Register: background},
	}
}

// orderProductionCleanups establishes deterministic LIFO shutdown ordering:
// active workers/automations drain first, then background schedulers/services,
// then PoolUsageRecorder flushes buffered usage rows into BudgetQuotaService
// before BudgetQuotaService closes its Redis release workers, and finally
// underlying storage/transport clients (DocReader/Neo4j/Redis/Database) close last.
func orderProductionCleanups(cleaner interfaces.ResourceCleaner) {
	if cleaner == nil {
		return
	}
	cleaner.Promote("AutomationService")
	cleaner.Promote("AsynqServers")
	cleaner.Promote("SyncTaskExecutor")
	// The outbox relay writes to the database; stop it before storage closes.
	cleaner.Promote(outboxRelayCleanupName)
	demoteFinalStageCleanups(cleaner,
		"PoolUsageRecorder",
		"BudgetQuotaService",
		"DocReader",
		"Neo4j",
		"DuckDB",
		"StreamManager",
		"AsynqInspector",
		"AsynqClient",
		"Redis",
		"Database",
	)
}

// registerChatLocalImageResolver wires the chat package's LocalImageResolver
// hook. Stored local:// URLs are relative to the resolved storage base dir and
// do NOT encode the owning tenant's configured PathPrefix, so resolving them to
// disk bytes requires rebuilding the FileService from that tenant's storage
// config. The owning tenant is parsed from the URL's first path segment, which
// correctly handles cross-tenant shared resources (e.g. shared KB images).
func registerChatLocalImageResolver(
	tenantRepo interfaces.TenantRepository,
	storageResolver interfaces.StorageBackendResolver,
	resourceCatalog interfaces.ResourceCatalog,
) {
	api.LocalImageResolver = func(storageURL string) ([]byte, bool) {
		// The object storage clients bound connection setup but leave the
		// transfer to this context, so give it a deadline: a chat turn must
		// not hang on one image whose download stalls.
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		physicalPath, resource, err := resourceCatalog.ResolvePath(ctx, storageURL)
		if err != nil {
			return nil, false
		}
		tenantID := secutils.ParseTenantIDFromStoragePath(physicalPath)
		if resource != nil {
			tenantID = resource.TenantID
		}
		if tenantID == 0 {
			return nil, false
		}
		tenant, err := tenantRepo.GetTenantByID(ctx, tenantID)
		if err != nil || tenant == nil {
			return nil, false
		}
		baseDir := strings.TrimSpace(os.Getenv("LOCAL_STORAGE_BASE_DIR"))
		backendID, inner, scoped := types.ParseStorageBackendPath(physicalPath)
		if resource != nil && resource.StorageBackendID != "" {
			backendID = resource.StorageBackendID
		}
		providerPath := physicalPath
		if scoped {
			providerPath = inner
		}
		provider := types.ParseProviderScheme(providerPath)
		if provider == "" {
			provider = "local"
		}
		fileSvc, _, err := storageResolver.ResolveFileService(ctx, tenant, backendID, provider, baseDir)
		if err != nil {
			return nil, false
		}
		rc, err := fileSvc.GetFile(ctx, physicalPath)
		if err != nil {
			return nil, false
		}
		defer rc.Close()
		const maxLocalChatImageBytes = 64 << 20
		data, err := io.ReadAll(io.LimitReader(rc, maxLocalChatImageBytes+1))
		if err != nil || int64(len(data)) > maxLocalChatImageBytes {
			return nil, false
		}
		return data, true
	}
}

// must is a helper function for error handling
// Panics if the error is not nil, useful for configuration steps that must succeed
// Parameters:
//   - err: Error to check
func must(err error) {
	if err != nil {
		panic(err)
	}
}

// initLangfuse initializes the Langfuse ingestion client.
// Configuration is read from LANGFUSE_* environment variables (see
// website-docs/03-features/16-observability.md). Returns a disabled manager if credentials are absent —
// never an error — so deployments that don't use Langfuse are unaffected.
func initLangfuse() (*langfuse.Manager, error) {
	cfg := langfuse.LoadConfigFromEnv()
	return langfuse.Init(cfg)
}

// defaultModelMaxConcurrency is the per-model cap on concurrent background
// (ingestion/enrichment) chat calls when WEKNORA_MODEL_MAX_CONCURRENCY /
// model.max_concurrency is unset. summary / question / graph enrichment all
// share the same model, so this bounds their combined pressure on one provider
// across every replica. Interactive chat is never gated.
const defaultModelMaxConcurrency = 32

// resolveModelMaxConcurrency reads the per-model background concurrency limit
// from system settings / env, defaulting to defaultModelMaxConcurrency when
// unset. A configured value of 0 (or negative) is honoured and disables the
// governor — that is the supported way to turn throttling off via config/env.
func resolveModelMaxConcurrency(ss interfaces.SystemSettingService) int {
	if ss == nil {
		return defaultModelMaxConcurrency
	}
	return int(ss.GetInt(context.Background(), "model.max_concurrency",
		"WEKNORA_MODEL_MAX_CONCURRENCY", int64(defaultModelMaxConcurrency)))
}

// registerModelConcurrencyLimiter builds the Redis-backed per-model background
// concurrency governor (chat + vlm) and installs it. Only available with Redis
// (the shared semaphore backend); Lite mode uses registerLiteModelConcurrencyLimiter.
func registerModelConcurrencyLimiter(rdb *redis.Client, ss interfaces.SystemSettingService) {
	limit := resolveModelMaxConcurrency(ss)
	limiter.SetGovernor(limiter.NewRedisLimiter(rdb), limit)
	if limit <= 0 {
		logger.Infof(context.Background(),
			"[ModelLimiter] background concurrency governor DISABLED (model.max_concurrency<=0)")
		return
	}
	logger.Infof(context.Background(),
		"[ModelLimiter] background model concurrency governed per-model, limit=%d (distributed via redis)", limit)
}

// registerLiteModelConcurrencyLimiter installs an in-process per-model governor
// for Lite mode (no Redis). Lite runs a single process, so an in-process
// semaphore is sufficient to keep a background ingestion storm from bursting
// the whole worker pool against one provider.
func registerLiteModelConcurrencyLimiter(ss interfaces.SystemSettingService) {
	limit := resolveModelMaxConcurrency(ss)
	limiter.SetGovernor(limiter.NewLocalLimiter(), limit)
	if limit <= 0 {
		logger.Infof(context.Background(),
			"[ModelLimiter] background concurrency governor DISABLED (model.max_concurrency<=0)")
		return
	}
	logger.Infof(context.Background(),
		"[ModelLimiter] background model concurrency governed per-model, limit=%d (in-process, lite mode)", limit)
}

func initRedisClient(cleaner interfaces.ResourceCleaner) (*redis.Client, error) {
	cfg := common.ParseRedisClientConfigFromEnv()
	if !cfg.Enabled() {
		logger.Infof(context.Background(), "[Redis] No REDIS_ADDR or REDIS_SENTINEL_ADDRS configured, Redis disabled (Lite mode)")
		return nil, nil
	}
	client, err := common.NewRedisClientFromEnv(context.Background())
	if err != nil {
		return nil, fmt.Errorf("连接Redis失败: %w", err)
	}
	if cfg.IsSentinel() {
		logger.Infof(context.Background(), "[Redis] Connected via Sentinel HA (master=%s, sentinels=%d)", cfg.MasterName, len(cfg.SentinelAddrs))
	}
	registerFinalStageCleanup(cleaner, "Redis", client.Close)
	return client, nil
}

// ValidateStartupSecurity 校验生产模式（GIN_MODE=release）启动期必填安全密钥与对象存储凭据（任务137/#6）：
//   - JWT_SECRET 不能为空、不能是示例占位弱口令，且长度 >= 16 字节；
//   - SYSTEM_AES_KEY 必须配置且长度严格等于 32 字节（AES-256 要求）；
//   - 当 STORAGE_TYPE=minio 时，禁止空或默认 minioadmin 凭据。
func ValidateStartupSecurity(ginMode, jwtSecret, aesKey string) error {
	return service.ValidateProductionSecrets(ginMode, jwtSecret, aesKey)
}

// ValidateStartupSecurityFromEnv 从当前进程环境变量执行启动安全基线校验。
func ValidateStartupSecurityFromEnv() error {
	return ValidateStartupSecurity(
		os.Getenv("GIN_MODE"),
		os.Getenv("JWT_SECRET"),
		os.Getenv("SYSTEM_AES_KEY"),
	)
}

// resolvePostgresSSLMode 读取 DB_SSLMODE 环境变量，未设置或为空时默认 disable（兼容本地容器），
// 云托管 PostgreSQL（阿里云/腾讯云 RDS）可配置 require / verify-ca / verify-full（任务137/#4）。
func resolvePostgresSSLMode() string {
	if mode := strings.TrimSpace(os.Getenv("DB_SSLMODE")); mode != "" {
		return mode
	}
	return "disable"
}

// quoteLibpqDSNValue quotes a libpq keyword-value token whenever it is empty or
// contains characters significant to libpq key-value parsing (whitespace, `'`, `\`, `=`).
// Simple alphanumeric values remain unquoted for readability and test stability.
func quoteLibpqDSNValue(val string) string {
	needsQuote := val == ""
	if !needsQuote {
		for _, r := range val {
			if r <= ' ' || r == '\'' || r == '\\' || r == '=' {
				needsQuote = true
				break
			}
		}
	}
	if !needsQuote {
		return val
	}
	escaped := strings.ReplaceAll(val, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)
	return "'" + escaped + "'"
}

// buildPostgresGormDSN 构建 GORM PostgreSQL 连接串（key-value 格式，支持含空格/引号/反斜杠的强口令）。
func buildPostgresGormDSN(host, port, user, password, dbName, sslMode string) string {
	sslMode = strings.TrimSpace(sslMode)
	if sslMode == "" {
		sslMode = "disable"
	}
	return fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s TimeZone=UTC",
		quoteLibpqDSNValue(host),
		quoteLibpqDSNValue(port),
		quoteLibpqDSNValue(user),
		quoteLibpqDSNValue(password),
		quoteLibpqDSNValue(dbName),
		quoteLibpqDSNValue(sslMode),
	)
}

// buildPostgresMigrateDSN 构建 golang-migrate PostgreSQL URL 连接串（对用户名、密码、库名与 sslmode 做 URL 安全转义）。
func buildPostgresMigrateDSN(
	host, port, user, password, dbName, sslMode, retrieveDriverRaw string,
) (migrateDSN string, skipEmbedding string) {
	sslMode = strings.TrimSpace(sslMode)
	if sslMode == "" {
		sslMode = "disable"
	}
	userInfo := url.UserPassword(user, password).String()
	encodedDBName := url.PathEscape(dbName)
	encodedSSLMode := url.QueryEscape(sslMode)

	retrieveDriver := strings.Split(retrieveDriverRaw, ",")
	skipEmbedding = "true"
	if slices.Contains(retrieveDriver, "postgres") {
		skipEmbedding = "false"
	}

	migrateDSN = fmt.Sprintf(
		"postgres://%s@%s:%s/%s?sslmode=%s&options=-c%%20app.skip_embedding=%s",
		userInfo,
		host,
		port,
		encodedDBName,
		encodedSSLMode,
		skipEmbedding,
	)
	return migrateDSN, skipEmbedding
}

// resolveAutoRecoverDirty decides whether dirty migration state triggers automatic
// Force(N-1)+retry recovery. In production (GIN_MODE=release), auto-recovery defaults
// to false so operators inspect partial DDL failures instead of blindly re-running;
// non-release dev/lite environments default to true unless explicitly set to "false".
func resolveAutoRecoverDirty(ginMode, rawEnv string) bool {
	trimmed := strings.TrimSpace(rawEnv)
	if trimmed != "" {
		return strings.EqualFold(trimmed, "true")
	}
	return !strings.EqualFold(strings.TrimSpace(ginMode), "release")
}

// isStrictAutoMigrate 判断自动迁移失败时是否应当 fail-fast 终止启动（任务137/#3）：
// 当 GIN_MODE=release 或 AUTO_MIGRATE_STRICT=true 时启用严格模式。
func isStrictAutoMigrate() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("AUTO_MIGRATE_STRICT")), "true") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("GIN_MODE")), "release")
}

// handleAutoMigrateError 根据 strict 标志决定迁移失败时返回致命错误还是仅打印警告。
func handleAutoMigrateError(ctx context.Context, err error, strict bool) error {
	if err == nil {
		return nil
	}
	if strict {
		return fmt.Errorf("database migration failed in strict/release mode: %w", err)
	}
	logger.Warnf(ctx, "Database migration failed: %v", err)
	logger.Warnf(
		ctx,
		"Continuing with application startup. Please run migrations manually if needed.",
	)
	return nil
}

// initDatabase initializes database connection
// Creates and configures database connection based on environment configuration
// Supports multiple database backends (PostgreSQL)
// Parameters:
//   - cfg: Application configuration
//
// Returns:
//   - Configured database connection
//   - Error if connection fails
func initDatabase(cfg *config.Config, cleaner interfaces.ResourceCleaner) (*gorm.DB, error) {
	var dialector gorm.Dialector
	var migrateDSN string
	var sqliteDBPath string
	switch os.Getenv("DB_DRIVER") {
	case "postgres":
		sslMode := resolvePostgresSSLMode()
		gormDSN := buildPostgresGormDSN(
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_USER"),
			os.Getenv("DB_PASSWORD"),
			os.Getenv("DB_NAME"),
			sslMode,
		)
		pgBouncerMode := isPgBouncerTransactionMode()
		if pgBouncerMode {
			dialector = postgres.New(postgres.Config{
				DSN:                  gormDSN,
				PreferSimpleProtocol: true,
			})
		} else {
			dialector = postgres.Open(gormDSN)
		}

		migrateHost, migratePort := resolveDirectMigrateHostPort()
		var skipEmbedding string
		migrateDSN, skipEmbedding = buildPostgresMigrateDSN(
			migrateHost,
			migratePort,
			os.Getenv("DB_USER"),
			os.Getenv("DB_PASSWORD"),
			os.Getenv("DB_NAME"),
			sslMode,
			os.Getenv("RETRIEVE_DRIVER"),
		)
		logger.Infof(context.Background(), "Skip embedding: %s", skipEmbedding)

		// Debug log (don't log password)
		logger.Infof(context.Background(), "DB Config: user=%s host=%s port=%s dbname=%s sslmode=%s pgbouncer=%v",
			os.Getenv("DB_USER"),
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_NAME"),
			sslMode,
			pgBouncerMode,
		)
	case "sqlite":
		dbPath := os.Getenv("DB_PATH")
		if dbPath == "" {
			dbPath = "./data/weknora.db"
		}
		if dir := filepath.Dir(dbPath); dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("failed to create SQLite data directory %s: %w", dir, err)
			}
		}
		sqlite_vec.Auto()
		// #14：将 _busy_timeout 提升至 10s 缓冲并发等待，同时主写池保持 MaxOpenConns(1) 避免事务升级死锁。
		dsn := dbPath + "?_journal_mode=WAL&_busy_timeout=10000&_foreign_keys=on"
		dialector = sqlite.Open(dsn)
		sqliteDBPath = dbPath
		migrateDSN = "sqlite3://" + dbPath
		logger.Infof(context.Background(), "DB Config: driver=sqlite path=%s", dbPath)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", os.Getenv("DB_DRIVER"))
	}
	db, err := gorm.Open(dialector, &gorm.Config{
		NowFunc: func() time.Time {
			return time.Now().UTC()
		},
		Logger: newGormLogger(os.Stdout),
	})
	if err != nil {
		return nil, err
	}

	// Sanity check: dialect-specific code in services (notably the
	// vector_stores delete guard) compares Dialector.Name() to "postgres" /
	// "sqlite" string literals. A future driver swap that produces a
	// different name (e.g., a wrapper dialect for managed PG) would silently
	// fall back to the SQLite path, dropping the row-level X-lock. Catching
	// the mismatch at startup is loud and inexpensive.
	if name := db.Dialector.Name(); name != "postgres" && name != "sqlite" {
		return nil, fmt.Errorf(
			"unsupported gorm dialector %q; expected postgres or sqlite "+
				"(see vectorStoreService.isPostgres for impact)", name)
	}

	if os.Getenv("DB_DRIVER") == "sqlite" {
		sqlDB, err := db.DB()
		if err != nil {
			return nil, fmt.Errorf("failed to get underlying sql.DB: %w", err)
		}
		if err := sqlDB.Ping(); err != nil {
			return nil, fmt.Errorf("failed to ping SQLite database: %w", err)
		}
	}

	// Wire model parameter validation unconditionally (even when SQL schema
	// migrations run in an external Helm pre-install/pre-upgrade migrationJob
	// with AUTO_MIGRATE=false on App pods).
	types.ValidateModelParameters = modelruntime.ValidateRow

	// Run database migrations automatically (optional, can be disabled via env var)
	// To disable auto-migration, set AUTO_MIGRATE=false
	// To enable auto-recovery from dirty state in release mode, set AUTO_RECOVER_DIRTY=true
	if os.Getenv("AUTO_MIGRATE") != "false" {
		logger.Infof(context.Background(), "Running database migrations...")

		autoRecover := resolveAutoRecoverDirty(os.Getenv("GIN_MODE"), os.Getenv("AUTO_RECOVER_DIRTY"))
		migrationOpts := database.MigrationOptions{
			AutoRecoverDirty: autoRecover,
			SQLiteDBPath:     sqliteDBPath,
		}

		// Run base migrations (all versioned migrations including embeddings)
		// The embeddings migration will be conditionally executed based on skip_embedding parameter in DSN
		if err := database.RunMigrationsWithOptions(migrateDSN, migrationOpts); err != nil {
			if fatalErr := handleAutoMigrateError(context.Background(), err, isStrictAutoMigrate()); fatalErr != nil {
				return nil, fatalErr
			}
		}
	} else {
		logger.Infof(context.Background(), "Auto-migration is disabled (AUTO_MIGRATE=false)")
	}

	// Run idempotent post-migration bootstrap hooks even when AUTO_MIGRATE=false
	// (e.g. Kubernetes Helm deployments using migrationJob + external PostgreSQL).
	runPostMigrationBootstrap(context.Background(), db, config.ConfigDir())

	// Get underlying SQL DB object
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}

	// Configure connection pool parameters
	if os.Getenv("DB_DRIVER") == "sqlite" {
		// SQLite only supports one concurrent writer even in WAL mode.
		// Limiting to a single open connection serialises all DB access and
		// prevents "database is locked" errors from concurrent goroutines.
		sqlDB.SetMaxOpenConns(1)
	} else {
		sqlDB.SetMaxIdleConns(10)
		// 兜底最大连接数（#13）与空闲回收（#34）；若配置了 DB_MAX_OPEN_CONNS / DB_MAX_IDLE_CONNS / 生命周期则覆盖。
		sqlDB.SetMaxOpenConns(50)
		sqlDB.SetConnMaxIdleTime(5 * time.Minute)
		sqlDB.SetConnMaxLifetime(10 * time.Minute)
		applyDBPoolConfig(context.Background(), sqlDB)
	}
	if os.Getenv("DB_DRIVER") == "sqlite" {
		sqlDB.SetConnMaxLifetime(time.Duration(10) * time.Minute)
	}
	registerFinalStageCleanup(cleaner, "Database", sqlDB.Close)

	return db, nil
}

// runPostMigrationBootstrap executes idempotent post-migration hooks (pending storage
// backfill, sequence alignment, legacy storage backend registration, and declarative
// builtin_models.yaml loading). Extracted so external migration jobs (AUTO_MIGRATE=false)
// still execute these startup invariants.
func runPostMigrationBootstrap(ctx context.Context, db *gorm.DB, configDir string) {
	types.ValidateModelParameters = modelruntime.ValidateRow
	if db == nil {
		return
	}
	resolveStorageProviderPending(db)
	migrateLegacyStorageBackends(db)
	// T-4: rewrite pre-fix SQLite timestamps to UTC. Without this, rows written
	// before the write-path fix are still compared lexicographically, so expired
	// grants and documents keep reading as valid.
	normaliseLegacySQLiteTimestamps(db)
	if err := types.LoadBuiltinModelsConfig(ctx, db, configDir); err != nil {
		logger.Warnf(ctx, "Load builtin models config failed: %v", err)
	}
}

// resolveStorageProviderPending replaces the "__pending_env__" sentinel in
// knowledge_bases.storage_provider_config with the actual STORAGE_TYPE from the environment.
// This runs once after SQL migrations to bind historical KBs to their real storage provider.
func resolveStorageProviderPending(db *gorm.DB) {
	storageType := strings.TrimSpace(os.Getenv("STORAGE_TYPE"))
	if storageType == "" {
		storageType = "local"
	}
	storageType = strings.ToLower(storageType)

	updateQuery := "UPDATE knowledge_bases SET storage_provider_config = ? WHERE " +
		"storage_provider_config IS NOT NULL AND json_valid(CAST(storage_provider_config AS TEXT)) AND " +
		"json_extract(CAST(storage_provider_config AS TEXT), '$.provider') = '__pending_env__'"
	if db.Dialector.Name() == "postgres" {
		updateQuery = "UPDATE knowledge_bases SET storage_provider_config = ? WHERE " +
			"storage_provider_config IS NOT NULL AND storage_provider_config->>'provider' = '__pending_env__'"
	}
	result := db.Exec(updateQuery, fmt.Sprintf(`{"provider":"%s"}`, storageType))
	if result.Error != nil {
		logger.Warnf(context.Background(), "Failed to resolve __pending_env__ storage providers: %v", result.Error)
	} else if result.RowsAffected > 0 {
		logger.Infof(context.Background(), "Resolved %d knowledge bases with __pending_env__ storage provider → %s", result.RowsAffected, storageType)
	}

	// Sync PostgreSQL sequences with actual MAX values to prevent duplicate key
	// errors. The old code assigned seq_id via SELECT MAX()+1 in application
	// code, which could push values past the DB sequence counter.
	syncSequences(db)

	// Reset any pending tasks left over from previous aborted runs (Lite App mode)
	resetPendingTasks(db)
}

// migrateLegacyStorageBackends backfills the storage_backends table from each
// workspace's legacy StorageEngineConfig (or environment defaults) and binds
// existing knowledge bases to the resulting backend.
//
// The table, columns and indexes are created by the SQL migrations
// (migrations/versioned/000068 for Postgres, migrations/sqlite/000000_init for
// SQLite); this step only handles data that cannot be expressed portably in
// SQL: environment snapshots, JSON→config mapping, AES-encrypted credentials,
// UUID generation and the per-startup refresh of env-backed aliases.
// The migration is idempotent: one legacy_alias row per tenant/provider.
func migrateLegacyStorageBackends(db *gorm.DB) {
	var tenants []*types.Tenant
	if err := db.Find(&tenants).Error; err != nil {
		logger.Warnf(context.Background(), "Failed to load workspaces for storage backend migration: %v", err)
		return
	}
	if len(tenants) == 0 {
		return
	}

	// Load every alias in a single query. Probing each tenant/provider pair with
	// First() makes GORM log "record not found" for every miss, which floods the
	// startup log with workspaces × providers lines on fresh installs.
	var aliases []*types.StorageBackend
	if err := db.Where("legacy_alias = ?", true).Find(&aliases).Error; err != nil {
		logger.Warnf(context.Background(), "Failed to load legacy storage aliases: %v", err)
		return
	}
	existingAliases := make(map[uint64]map[string]*types.StorageBackend, len(aliases))
	for _, alias := range aliases {
		byProvider := existingAliases[alias.TenantID]
		if byProvider == nil {
			byProvider = make(map[string]*types.StorageBackend)
			existingAliases[alias.TenantID] = byProvider
		}
		byProvider[alias.Provider] = alias
	}

	for _, tenant := range tenants {
		legacy := tenant.StorageEngineConfig
		defaultProvider := ""
		if legacy != nil {
			defaultProvider = strings.ToLower(strings.TrimSpace(legacy.DefaultProvider))
		}
		if defaultProvider == "" {
			defaultProvider = strings.ToLower(strings.TrimSpace(os.Getenv("STORAGE_TYPE")))
		}
		if defaultProvider == "" {
			defaultProvider = "local"
		}

		backendIDs := make(map[string]string)
		for _, provider := range storageallowlist.Supported() {
			if existing := existingAliases[tenant.ID][provider]; existing != nil {
				// Environment-backed aliases are snapshots, not user-owned config.
				// Refresh them at every startup so credential rotation does not
				// leave the persisted resolver on stale values. If the workspace
				// later gains an explicit legacy config, promote the alias to user
				// source and stop automatic refreshes.
				if existing.Source == types.StorageBackendSourceEnv {
					desired := types.StorageBackendFromLegacy(tenant.ID, provider, legacy)
					if desired == nil && provider == defaultProvider {
						desired = types.StorageBackendFromEnvironment(tenant.ID)
					}
					if desired != nil && desired.Provider == provider {
						_ = db.Model(&types.StorageBackend{}).
							Where("id = ?", existing.ID).
							Updates(map[string]interface{}{
								"name":       desired.Name,
								"config":     desired.Config,
								"source":     desired.Source,
								"status":     desired.Status,
								"updated_at": time.Now(),
							}).
							Error
					}
				}
				backendIDs[provider] = existing.ID
				continue
			}
			backend := types.StorageBackendFromLegacy(tenant.ID, provider, legacy)
			if backend == nil && provider == defaultProvider {
				backend = types.StorageBackendFromEnvironment(tenant.ID)
			}
			if backend == nil {
				continue
			}
			if err := db.Create(backend).Error; err != nil {
				logger.Warnf(
					context.Background(),
					"Failed to migrate %s storage for workspace %d: %v",
					provider,
					tenant.ID,
					err,
				)
				continue
			}
			backendIDs[provider] = backend.ID
		}
		if tenant.DefaultStorageBackendID == nil {
			if id := backendIDs[defaultProvider]; id != "" {
				if err := db.Model(&types.Tenant{}).Where("id = ?", tenant.ID).Update("default_storage_backend_id", id).Error; err != nil {
					logger.Warnf(
						context.Background(),
						"Failed to set default storage backend for workspace %d: %v",
						tenant.ID,
						err,
					)
				}
			}
		}

		var kbs []*types.KnowledgeBase
		if err := db.Where("tenant_id = ? AND storage_backend_id IS NULL", tenant.ID).Find(&kbs).Error; err != nil {
			continue
		}
		for _, kb := range kbs {
			provider := kb.GetStorageProvider()
			if provider == "" {
				provider = defaultProvider
			}
			if id := backendIDs[provider]; id != "" {
				_ = db.Model(&types.KnowledgeBase{}).
					Where("id = ? AND storage_backend_id IS NULL", kb.ID).
					Update("storage_backend_id", id).
					Error
			}
		}
	}
}

// syncSequences ensures PostgreSQL sequences for auto-increment columns (seq_id)
// are at least as high as the current MAX value in each table. This is needed
// because older code assigned seq_id via application-level MAX()+1, which could
// advance values past the DB sequence counter and cause duplicate key errors.
func syncSequences(db *gorm.DB) {
	if db.Dialector.Name() != "postgres" {
		return
	}
	pairs := [][2]string{
		{"chunks", "chunks_seq_id_seq"},
		{"knowledge_tags", "knowledge_tags_seq_id_seq"},
	}
	for _, p := range pairs {
		table, seq := p[0], p[1]
		sql := fmt.Sprintf(
			`SELECT setval('%s', GREATEST(nextval('%s'), (SELECT COALESCE(MAX(seq_id), 0) FROM %s)))`,
			seq, seq, table,
		)
		if err := db.Exec(sql).Error; err != nil {
			logger.Warnf(context.Background(), "Failed to sync sequence %s: %v", seq, err)
		} else {
			logger.Infof(context.Background(), "Synced sequence %s with table %s", seq, table)
		}
	}
}

// initFileService initializes file storage service
// Creates the appropriate file storage service based on configuration
// Supports multiple storage backends (MinIO, COS, local filesystem)
// Parameters:
//   - cfg: Application configuration
//
// Returns:
//   - Configured file service implementation
//   - Error if initialization fails
func initFileService(cfg *config.Config, catalog interfaces.ResourceCatalog) (interfaces.FileService, error) {
	inner, err := initRawFileService(cfg)
	if err != nil {
		return nil, err
	}
	if _, dummy := inner.(*file.DummyFileService); dummy {
		return file.NewResourceCatalogFileService(inner, catalog), nil
	}
	return file.NewGlobalResourceCatalogFileService(inner, catalog), nil
}

func initRawFileService(_ *config.Config) (interfaces.FileService, error) {
	storageType := strings.TrimSpace(os.Getenv("STORAGE_TYPE"))
	if storageType == "" {
		storageType = "local"
	}
	switch storageType {
	case "minio":
		if os.Getenv("MINIO_ENDPOINT") == "" ||
			os.Getenv("MINIO_ACCESS_KEY_ID") == "" ||
			os.Getenv("MINIO_SECRET_ACCESS_KEY") == "" ||
			os.Getenv("MINIO_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing MinIO configuration")
		}
		return file.NewMinioFileService(
			os.Getenv("MINIO_ENDPOINT"),
			os.Getenv("MINIO_ACCESS_KEY_ID"),
			os.Getenv("MINIO_SECRET_ACCESS_KEY"),
			os.Getenv("MINIO_BUCKET_NAME"),
			strings.EqualFold(os.Getenv("MINIO_USE_SSL"), "true"),
		)
	case "cos":
		if os.Getenv("COS_BUCKET_NAME") == "" ||
			os.Getenv("COS_REGION") == "" ||
			os.Getenv("COS_SECRET_ID") == "" ||
			os.Getenv("COS_SECRET_KEY") == "" ||
			os.Getenv("COS_PATH_PREFIX") == "" {
			return nil, fmt.Errorf("missing COS configuration")
		}
		return file.NewCosFileServiceWithTempBucket(
			os.Getenv("COS_BUCKET_NAME"),
			os.Getenv("COS_REGION"),
			os.Getenv("COS_SECRET_ID"),
			os.Getenv("COS_SECRET_KEY"),
			os.Getenv("COS_PATH_PREFIX"),
			os.Getenv("COS_TEMP_BUCKET_NAME"),
			os.Getenv("COS_TEMP_REGION"),
		)
	case "tos":
		if os.Getenv("TOS_ENDPOINT") == "" ||
			os.Getenv("TOS_REGION") == "" ||
			os.Getenv("TOS_ACCESS_KEY") == "" ||
			os.Getenv("TOS_SECRET_KEY") == "" ||
			os.Getenv("TOS_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing TOS configuration")
		}
		return file.NewTosFileServiceWithTempBucket(
			os.Getenv("TOS_ENDPOINT"),
			os.Getenv("TOS_REGION"),
			os.Getenv("TOS_ACCESS_KEY"),
			os.Getenv("TOS_SECRET_KEY"),
			os.Getenv("TOS_BUCKET_NAME"),
			os.Getenv("TOS_PATH_PREFIX"),
			os.Getenv("TOS_TEMP_BUCKET_NAME"), // 可选：临时桶名称（桶需配置生命周期规则自动过期）
			os.Getenv("TOS_TEMP_REGION"),      // 可选：临时桶 region，默认与主桶相同
		)
	case "s3":
		accessKey, secretKey := os.Getenv("S3_ACCESS_KEY"), os.Getenv("S3_SECRET_KEY")
		if os.Getenv("S3_REGION") == "" ||
			os.Getenv("S3_BUCKET_NAME") == "" ||
			(accessKey == "") != (secretKey == "") {
			return nil, fmt.Errorf("missing S3 configuration")
		}
		pathPrefix := os.Getenv("S3_PATH_PREFIX")
		if pathPrefix == "" {
			pathPrefix = "weknora/"
		}
		return file.NewS3FileService(
			os.Getenv("S3_ENDPOINT"),
			accessKey,
			secretKey,
			os.Getenv("S3_BUCKET_NAME"),
			os.Getenv("S3_REGION"),
			pathPrefix,
		)
	case "obs":
		if os.Getenv("OBS_ENDPOINT") == "" ||
			os.Getenv("OBS_ACCESS_KEY") == "" ||
			os.Getenv("OBS_SECRET_KEY") == "" ||
			os.Getenv("OBS_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing OBS configuration")
		}
		obsRegion := os.Getenv("OBS_REGION")
		obsPathPrefix := os.Getenv("OBS_PATH_PREFIX")
		if obsPathPrefix == "" {
			obsPathPrefix = "weknora/"
		}
		return file.NewObsFileService(
			os.Getenv("OBS_ENDPOINT"),
			obsRegion,
			os.Getenv("OBS_ACCESS_KEY"),
			os.Getenv("OBS_SECRET_KEY"),
			os.Getenv("OBS_BUCKET_NAME"),
			obsPathPrefix,
		)
	case "oss":
		if os.Getenv("OSS_ENDPOINT") == "" ||
			os.Getenv("OSS_REGION") == "" ||
			os.Getenv("OSS_ACCESS_KEY") == "" ||
			os.Getenv("OSS_SECRET_KEY") == "" ||
			os.Getenv("OSS_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing OSS configuration")
		}
		pathPrefix := os.Getenv("OSS_PATH_PREFIX")
		if pathPrefix == "" {
			pathPrefix = "weknora/"
		}
		return file.NewOssFileServiceWithTempBucket(
			os.Getenv("OSS_ENDPOINT"),
			os.Getenv("OSS_REGION"),
			os.Getenv("OSS_ACCESS_KEY"),
			os.Getenv("OSS_SECRET_KEY"),
			os.Getenv("OSS_BUCKET_NAME"),
			pathPrefix,
			os.Getenv("OSS_TEMP_BUCKET_NAME"),
			os.Getenv("OSS_TEMP_REGION"),
		)
	case "local":
		baseDir := os.Getenv("LOCAL_STORAGE_BASE_DIR")
		if baseDir == "" {
			baseDir = "/data/files"
		}
		externalURL := strings.TrimSpace(os.Getenv("APP_EXTERNAL_URL"))
		return file.NewLocalFileService(baseDir, externalURL), nil
	case "dummy":
		return file.NewDummyFileService(), nil
	default:
		return nil, fmt.Errorf("unsupported storage type: %s", storageType)
	}
}

// initRetrieveEngineRegistry initializes the retrieval engine registry
// Sets up and configures various search engine backends based on configuration
// Supports multiple retrieval engines (PostgreSQL, ElasticsearchV7, ElasticsearchV8)
// Parameters:
//   - db: Database connection
//   - cfg: Application configuration
//
// Returns:
//   - Configured retrieval engine registry
//   - Error if initialization fails
//
// newEnvQdrantClient builds the env-configured qdrant client, refusing a host
// whitelist-only mode does not admit before the client exists.
//
// These two clients are the one outbound path the dial-time guard cannot
// cover: gRPC resolves its own target through its dns resolver before calling
// any dialer, so by the time a dialer sees the address the name is gone and
// the query has already happened. Judging the configured name here is what
// keeps a non-whitelisted vector store host from ever being resolved (#3378).
func newEnvQdrantClient(host string, port int, apiKey string, useTLS bool) (*qdrant.Client, error) {
	if err := secutils.CheckSSRFWhitelistOnly(host); err != nil {
		return nil, err
	}
	return qdrant.NewClient(&qdrant.Config{Host: host, Port: port, APIKey: apiKey, UseTLS: useTLS})
}

// newEnvMilvusClient is newEnvQdrantClient's twin for the env-configured
// milvus client; its address carries the port, which the whitelist never
// matches on.
func newEnvMilvusClient(ctx context.Context, cfg *milvusclient.ClientConfig) (*milvusclient.Client, error) {
	host := cfg.Address
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if err := secutils.CheckSSRFWhitelistOnly(host); err != nil {
		return nil, err
	}
	return milvusclient.New(ctx, cfg)
}

type optionalRetrieveCleaner struct {
	dig.In
	Cleaner interfaces.ResourceCleaner `optional:"true"`
}

func initRetrieveEngineRegistry(
	db *gorm.DB, cfg *config.Config, auditSvc interfaces.AuditLogService,
	storeRepo interfaces.VectorStoreRepository, engineFactory interfaces.EngineFactory,
	opt optionalRetrieveCleaner,
) (interfaces.RetrieveEngineRegistry, error) {
	// storeRepo and engineFactory let the registry rebuild a store engine that
	// is absent from this process, which happens when startup skipped it after
	// a construction failure or when another instance registered it.
	registry := retriever.NewRetrieveEngineRegistry(storeRepo, engineFactory)
	retrieveDriver := strings.Split(os.Getenv("RETRIEVE_DRIVER"), ",")
	log := logger.GetLogger(context.Background())
	// Audit sink for OpenSearch driver events (index created / reindex). Driver
	// events fire under a tenant-scoped ctx at indexing time; the env-path
	// registration ctx below has no tenant, so those emits self-skip.
	auditSink := newAuditSinkAdapter(auditSvc)

	if slices.Contains(retrieveDriver, "postgres") {
		postgresRepo := postgresRepo.NewPostgresRetrieveEngineRepository(db)
		if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(postgresRepo, types.PostgresRetrieverEngineType),
		); err != nil {
			log.Errorf("Register postgres retrieve engine failed: %v", err)
		} else {
			log.Infof("Register postgres retrieve engine success")
		}
	}
	if slices.Contains(retrieveDriver, "sqlite") {
		sqliteRepo := sqliteRetrieverRepo.NewSQLiteRetrieveEngineRepository(db)
		if closer, ok := sqliteRepo.(io.Closer); ok && opt.Cleaner != nil {
			opt.Cleaner.RegisterWithName("SQLiteFTS5Optimizer", closer.Close)
		}
		if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(sqliteRepo, types.SQLiteRetrieverEngineType),
		); err != nil {
			log.Errorf("Register sqlite retrieve engine failed: %v", err)
		} else {
			log.Infof("Register sqlite retrieve engine success")
		}
	}
	if slices.Contains(retrieveDriver, "elasticsearch_v8") {
		client, err := elasticsearch.NewTypedClient(elasticsearch.Config{
			Addresses: []string{os.Getenv("ELASTICSEARCH_ADDR")},
			Username:  os.Getenv("ELASTICSEARCH_USERNAME"),
			Password:  os.Getenv("ELASTICSEARCH_PASSWORD"),
		})
		if err != nil {
			log.Errorf("Create elasticsearch_v8 client failed: %v", err)
		} else {
			elasticsearchRepo := elasticsearchRepoV8.NewElasticsearchEngineRepository(client, cfg, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					elasticsearchRepo, types.ElasticsearchRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register elasticsearch_v8 retrieve engine failed: %v", err)
			} else {
				log.Infof("Register elasticsearch_v8 retrieve engine success")
			}
		}
	}

	if slices.Contains(retrieveDriver, "elasticsearch_v7") {
		client, err := esv7.NewClient(esv7.Config{
			Addresses: []string{os.Getenv("ELASTICSEARCH_ADDR")},
			Username:  os.Getenv("ELASTICSEARCH_USERNAME"),
			Password:  os.Getenv("ELASTICSEARCH_PASSWORD"),
		})
		if err != nil {
			log.Errorf("Create elasticsearch_v7 client failed: %v", err)
		} else {
			elasticsearchRepo := elasticsearchRepoV7.NewElasticsearchEngineRepository(client, cfg, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					elasticsearchRepo, types.ElasticsearchRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register elasticsearch_v7 retrieve engine failed: %v", err)
			} else {
				log.Infof("Register elasticsearch_v7 retrieve engine success")
			}
		}
	}

	if slices.Contains(retrieveDriver, "opensearch") {
		cc := &types.ConnectionConfig{
			Addr:               os.Getenv("OPENSEARCH_ADDR"),
			Username:           os.Getenv("OPENSEARCH_USERNAME"),
			Password:           os.Getenv("OPENSEARCH_PASSWORD"),
			InsecureSkipVerify: strings.EqualFold(os.Getenv("OPENSEARCH_INSECURE_SKIP_VERIFY"), "true"),
		}
		client, err := openSearchRepo.NewOpenSearchClient(cc)
		if err != nil {
			log.Errorf("Create opensearch client failed: %v", err)
		} else if repo, err := openSearchRepo.NewRepository(
			context.Background(), client, "", nil, openSearchRepo.WithAuditSink(auditSink),
		); err != nil {
			log.Errorf("Create opensearch repository failed: %v", err)
		} else if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(repo, types.OpenSearchRetrieverEngineType),
		); err != nil {
			log.Errorf("Register opensearch retrieve engine failed: %v", err)
		} else {
			log.Infof("Register opensearch retrieve engine success")
		}
	}

	if slices.Contains(retrieveDriver, "qdrant") {
		store := types.FindEnvVectorStore("qdrant", os.Getenv, "__env_qdrant__")
		cc := store.ConnectionConfig

		log.Infof("Connecting to Qdrant at %s:%d (TLS: %v)", cc.Host, cc.Port, cc.UseTLS)

		client, err := newEnvQdrantClient(cc.Host, cc.Port, cc.APIKey, cc.UseTLS)
		if err != nil {
			log.Errorf("Create qdrant client failed: %v", err)
		} else {
			qdrantRepository := qdrantRepo.NewQdrantRetrieveEngineRepository(client, &store.IndexConfig)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					qdrantRepository, types.QdrantRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register qdrant retrieve engine failed: %v", err)
			} else {
				log.Infof("Register qdrant retrieve engine success")
			}
		}
	}
	if slices.Contains(retrieveDriver, "weaviate") {
		weaviateHost := os.Getenv("WEAVIATE_HOST")
		if weaviateHost == "" {
			// Docker compose default (service name inside network)
			weaviateHost = "weaviate:8080"
		}
		weaviateGrpcAddress := os.Getenv("WEAVIATE_GRPC_ADDRESS")
		if weaviateGrpcAddress == "" {
			weaviateGrpcAddress = "weaviate:50051"
		}
		weaviateScheme := os.Getenv("WEAVIATE_SCHEME")
		if weaviateScheme == "" {
			weaviateScheme = "http"
		}
		var authConfig auth.Config
		if strings.EqualFold(strings.TrimSpace(os.Getenv("WEAVIATE_AUTH_ENABLED")), "true") {
			if apiKey := strings.TrimSpace(os.Getenv("WEAVIATE_API_KEY")); apiKey != "" {
				authConfig = auth.ApiKey{Value: apiKey}
			}
		}
		weaviateClient, err := weaviate.NewClient(weaviate.Config{
			Host: weaviateHost,
			GrpcConfig: &wgrpc.Config{
				Host: weaviateGrpcAddress,
			},
			Scheme:     weaviateScheme,
			AuthConfig: authConfig,
		})
		if err != nil {
			log.Errorf("Create weaviate client failed: %v", err)
		} else {
			weaviateRepository := weaviateRepo.NewWeaviateRetrieveEngineRepository(weaviateClient, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					weaviateRepository, types.WeaviateRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register weaviate retrieve engine failed: %v", err)
			} else {
				log.Infof("Register weaviate retrieve engine success")
			}
		}
	}
	if slices.Contains(retrieveDriver, "milvus") {
		milvusCfg := milvusclient.ClientConfig{
			DialOptions: []grpc.DialOption{grpc.WithTimeout(5 * time.Second)},
		}
		milvusAddress := os.Getenv("MILVUS_ADDRESS")
		if milvusAddress == "" {
			milvusAddress = "localhost:19530"
		}
		milvusCfg.Address = milvusAddress
		milvusUsername := os.Getenv("MILVUS_USERNAME")
		if milvusUsername != "" {
			milvusCfg.Username = milvusUsername
		}
		milvusPassword := os.Getenv("MILVUS_PASSWORD")
		if milvusPassword != "" {
			milvusCfg.Password = milvusPassword
		}
		milvusDBName := os.Getenv("MILVUS_DB_NAME")
		if milvusDBName != "" {
			milvusCfg.DBName = milvusDBName
		}
		milvusCli, err := newEnvMilvusClient(context.Background(), &milvusCfg)
		if err != nil {
			log.Errorf("Create milvus client failed: %v", err)
		} else {
			milvusRepository := milvusRepo.NewMilvusRetrieveEngineRepository(milvusCli, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					milvusRepository, types.MilvusRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register milvus retrieve engine failed: %v", err)
			} else {
				log.Infof("Register milvus retrieve engine success")
			}
		}
	}
	if slices.Contains(retrieveDriver, "doris") {
		dorisAddr := os.Getenv("DORIS_ADDR")
		if dorisAddr == "" {
			// docker-compose 默认服务名 + Doris FE MySQL 端口
			dorisAddr = "doris-fe:9030"
		}
		dorisDatabase := os.Getenv("DORIS_DATABASE")
		if dorisDatabase == "" {
			dorisDatabase = "weknora"
		}
		dorisUsername := os.Getenv("DORIS_USERNAME")
		if dorisUsername == "" {
			dorisUsername = "root"
		}
		dorisPassword := os.Getenv("DORIS_PASSWORD")
		dorisHTTPPort := 8030
		if portStr := os.Getenv("DORIS_HTTP_PORT"); portStr != "" {
			if port, err := strconv.Atoi(portStr); err == nil {
				dorisHTTPPort = port
			}
		}

		dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?charset=utf8mb4&parseTime=true&loc=Local&interpolateParams=true",
			dorisUsername, dorisPassword, dorisAddr, dorisDatabase)
		dorisDB, err := sql.Open("mysql", dsn)
		if err != nil {
			log.Errorf("Create doris client failed: %v", err)
		} else {
			dorisDB.SetMaxOpenConns(20)
			dorisDB.SetMaxIdleConns(5)
			dorisDB.SetConnMaxLifetime(time.Hour)

			httpBase := "http://" + hostFromAddr(dorisAddr) + ":" + strconv.Itoa(dorisHTTPPort)
			dorisRepository := dorisRepo.NewDorisRetrieveEngineRepository(
				dorisDB, httpBase, dorisUsername, dorisPassword, dorisDatabase, nil,
			)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					dorisRepository, types.DorisRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register doris retrieve engine failed: %v", err)
			} else {
				log.Infof("Register doris retrieve engine success: %s db=%s", dorisAddr, dorisDatabase)
			}
		}
	}
	if slices.Contains(retrieveDriver, "tencent_vectordb") {
		addr := os.Getenv("TENCENT_VECTORDB_ADDR")
		username := os.Getenv("TENCENT_VECTORDB_USERNAME")
		apiKey := os.Getenv("TENCENT_VECTORDB_API_KEY")
		if addr == "" || username == "" || apiKey == "" {
			log.Errorf("Missing Tencent VectorDB configuration")
		} else {
			client, err := tcvectordb.NewRpcClient(addr, username, apiKey, &tcvectordb.ClientOption{
				ReadConsistency: tcvectordb.EventualConsistency,
				Timeout:         10 * time.Second,
			})
			if err != nil {
				log.Errorf("Create tencent_vectordb client failed: %v", err)
			} else {
				tencentRepository := tencentVectorDBRepo.NewTencentVectorDBRetrieveEngineRepository(
					client,
					os.Getenv("TENCENT_VECTORDB_DATABASE"),
					nil,
				)
				if err := registry.Register(
					retriever.NewKVHybridRetrieveEngine(
						tencentRepository, types.TencentVectorDBRetrieverEngineType,
					),
				); err != nil {
					log.Errorf("Register tencent_vectordb retrieve engine failed: %v", err)
				} else {
					log.Infof("Register tencent_vectordb retrieve engine success")
				}
			}
		}
	}
	// ─── DB store registration (byStoreID) ───
	if storeReg, ok := registry.(*retriever.RetrieveEngineRegistry); ok {
		loadDBStoresIntoRegistry(storeReg, db, cfg, auditSink)
	}

	return registry, nil
}

// loadDBStoresIntoRegistry loads VectorStore records from DB and registers them
// in the registry's byStoreID map. Failures are logged and skipped (non-fatal).
func loadDBStoresIntoRegistry(
	storeRegistry interfaces.StoreRegistry, db *gorm.DB, cfg *config.Config, auditSink openSearchRepo.AuditSink,
) {
	ctx := context.Background()
	log := logger.GetLogger(ctx)

	var stores []types.VectorStore
	// GORM soft delete automatically adds "deleted_at IS NULL" condition
	if err := db.Find(&stores).Error; err != nil {
		log.Warnf("Failed to load vector stores from DB: %v", err)
		return
	}

	if len(stores) == 0 {
		return
	}

	log.Infof("Loading %d vector store(s) from database", len(stores))
	for _, store := range stores {
		svc, err := createEngineServiceFromStore(ctx, store, db, cfg, auditSink)
		if err != nil {
			log.Errorf("Failed to create engine for store %s (%s): %v", store.ID, store.Name, err)
			continue
		}
		storeRegistry.RegisterWithStoreID(store.ID, svc)
		log.Infof("Registered DB vector store: id=%s, name=%s, engine=%s", store.ID, store.Name, store.EngineType)
	}
}

// initAntsPool initializes the goroutine pool
// Creates a managed goroutine pool for concurrent task execution
// Parameters:
//   - cfg: Application configuration
//
// Returns:
//   - Configured goroutine pool
//   - Error if initialization fails
func initAntsPool(cfg *config.Config) (*ants.Pool, error) {
	// Default to 5 if not specified in config
	poolSize := os.Getenv("CONCURRENCY_POOL_SIZE")
	if poolSize == "" {
		poolSize = "5"
	}
	poolSizeInt, err := strconv.Atoi(poolSize)
	if err != nil {
		return nil, err
	}
	// Set up the pool with pre-allocation for better performance
	return ants.NewPool(poolSizeInt, ants.WithPreAlloc(true))
}

// registerPoolCleanup registers the goroutine pool for cleanup
// Ensures proper cleanup of the goroutine pool when application shuts down
// Parameters:
//   - pool: Goroutine pool
//   - cleaner: Resource cleaner
func registerPoolCleanup(pool *ants.Pool, cleaner interfaces.ResourceCleaner) {
	cleaner.RegisterWithName("AntsPool", func() error {
		pool.Release()
		return nil
	})
}

// registerLangfuseCleanup ensures buffered Langfuse events are flushed on
// shutdown. A 5-second timeout matches other external-service cleanups and
// balances data durability against a slow remote endpoint holding up exit.
func registerLangfuseCleanup(mgr *langfuse.Manager, cleaner interfaces.ResourceCleaner) {
	if mgr == nil {
		return
	}
	cleaner.RegisterWithName("Langfuse", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return mgr.Shutdown(ctx)
	})
}

// registerMCPCleanup closes MCP connections on shutdown, so remote servers see
// their sessions end instead of waiting for them to time out.
func registerMCPCleanup(mgr *mcp.MCPManager, cleaner interfaces.ResourceCleaner) {
	cleaner.RegisterWithName("MCPManager", func() error {
		mgr.Shutdown()
		return nil
	})
}

// initDocReaderClient initializes the DocumentReader client (lightweight API).
func initDocReaderClient(cfg *config.Config, cleaner interfaces.ResourceCleaner) (interfaces.DocumentReader, error) {
	addr := strings.TrimSpace(os.Getenv("DOCREADER_ADDR"))
	transport := strings.TrimSpace(os.Getenv("DOCREADER_TRANSPORT"))
	if transport == "" {
		transport = "grpc"
	}
	if addr == "" {
		logger.Infof(context.Background(), "[DocConverter] No DOCREADER_ADDR configured, starting disconnected")
	}
	transport = strings.ToLower(transport)
	switch transport {
	case "http", "https":
		if addr != "" && !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
			addr = "http://" + addr
		}
		return docparser.NewHTTPDocumentReader(addr)
	default:
		reader, err := docparser.NewGRPCDocumentReader(addr)
		if err != nil {
			return nil, err
		}
		if reader != nil {
			registerFinalStageCleanup(cleaner, "DocReader", reader.Close)
		}
		return reader, nil
	}
}

// initOllamaService initializes the Ollama service client
// Creates a client for interacting with Ollama API for model inference
// Parameters:
//   - None
//
// Returns:
//   - Configured Ollama service client
//   - Error if initialization fails
func initOllamaService() (*ollama.OllamaService, error) {
	// Get Ollama service from existing factory function
	return ollama.GetOllamaService()
}

func initNeo4jClient(cleaner interfaces.ResourceCleaner) (neo4j.Driver, error) {
	ctx := context.Background()
	if strings.ToLower(os.Getenv("NEO4J_ENABLE")) != "true" {
		logger.Debugf(ctx, "NOT SUPPORT RETRIEVE GRAPH")
		return nil, nil
	}
	uri := os.Getenv("NEO4J_URI")
	username := os.Getenv("NEO4J_USERNAME")
	password := os.Getenv("NEO4J_PASSWORD")

	// Retry configuration
	maxRetries := 30                 // Max retry attempts
	retryInterval := 2 * time.Second // Wait between retries

	var driver neo4j.Driver
	var err error

	for attempt := 1; attempt <= maxRetries; attempt++ {
		driver, err = neo4j.NewDriver(uri, neo4j.BasicAuth(username, password, ""))
		if err != nil {
			logger.Warnf(ctx, "Failed to create Neo4j driver (attempt %d/%d): %v", attempt, maxRetries, err)
			time.Sleep(retryInterval)
			continue
		}

		err = driver.VerifyAuthentication(ctx, nil)
		if err == nil {
			if attempt > 1 {
				logger.Infof(ctx, "Successfully connected to Neo4j after %d attempts", attempt)
			}
			registerFinalStageCleanup(cleaner, "Neo4j", func() error {
				closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				return driver.Close(closeCtx)
			})
			return driver, nil
		}

		logger.Warnf(ctx, "Failed to verify Neo4j authentication (attempt %d/%d): %v", attempt, maxRetries, err)
		driver.Close(ctx)
		time.Sleep(retryInterval)
	}

	return nil, fmt.Errorf("failed to connect to Neo4j after %d attempts: %w", maxRetries, err)
}

func NewDuckDB() (*sql.DB, error) {
	sqlDB, err := sql.Open("duckdb", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("failed to open duckdb: %w", err)
	}

	// Try to install and load required extensions unless explicitly disabled.
	//   - spatial: used for st_read_meta() to enumerate layer (sheet) names from .xlsx/.xls
	//   - excel:   used for read_xlsx() which gives proper type inference per sheet
	//
	// INSTALL hits extensions.duckdb.org (public internet). In locked-down
	// runtimes with no egress, set DUCKDB_SKIP_EXTENSION_LOAD=1 to avoid a
	// startup hang; xlsx/xls ingest may fail later without these extensions.
	if strings.EqualFold(os.Getenv("DUCKDB_SKIP_EXTENSION_LOAD"), "true") ||
		os.Getenv("DUCKDB_SKIP_EXTENSION_LOAD") == "1" {
		logger.Infof(context.Background(),
			"[DuckDB] Skipping spatial/excel extension install/load "+
				"(DUCKDB_SKIP_EXTENSION_LOAD is set; xlsx ingest may fail without them)")
	} else {
		for _, ext := range []string{"spatial", "excel"} {
			loadCtx, loadCancel := context.WithTimeout(context.Background(), 10*time.Second)
			_, loadErr := sqlDB.ExecContext(loadCtx, fmt.Sprintf("LOAD %s;", ext))
			loadCancel()
			if loadErr == nil {
				continue
			}
			installCtx, installCancel := context.WithTimeout(context.Background(), 10*time.Second)
			if _, err := sqlDB.ExecContext(installCtx, fmt.Sprintf("INSTALL %s;", ext)); err != nil {
				logger.Warnf(installCtx, "[DuckDB] Failed to install %s extension: %v", ext, err)
			}
			if _, err := sqlDB.ExecContext(installCtx, fmt.Sprintf("LOAD %s;", ext)); err != nil {
				logger.Warnf(installCtx, "[DuckDB] Failed to load %s extension: %v", ext, err)
			}
			installCancel()
		}
	}

	return sqlDB, nil
}

// registerWebSearchProviders registers all web search provider types to the registry.
// Each provider type is registered with its factory function that accepts parameters.
// Provider instances are created on-demand when tenants configure them.
func registerWebSearchProviders(registry *infra_web_search.Registry) {
	for _, spec := range []infra_web_search.Spec{
		{Type: "duckduckgo", Search: infra_web_search.NewDuckDuckGoProvider},
		{Type: "google", Search: infra_web_search.NewGoogleProvider},
		{Type: "bing", Search: infra_web_search.NewBingProvider},
		{Type: "tavily", Search: infra_web_search.NewTavilyProvider},
		{Type: "ollama", Search: infra_web_search.NewOllamaProvider},
		{Type: "baidu", Search: infra_web_search.NewBaiduProvider},
		{Type: "searxng", Search: infra_web_search.NewSearxngProvider},
		{Type: "keenable", Search: infra_web_search.NewKeenableProvider},
		{Type: "zhipu", Search: infra_web_search.NewZhipuProvider},
		{Type: "exa", Search: infra_web_search.NewExaProvider},
		{Type: "metaso", Search: infra_web_search.NewMetasoProvider},
		{Type: "bocha", Search: infra_web_search.NewBochaProvider},
	} {
		registry.Add(spec)
	}
	registry.Add(infra_web_search.Spec{Type: "brave", Filters: true, Search: infra_web_search.NewBraveProvider})
	registry.Add(infra_web_search.Spec{Type: "serply", Filters: true, Search: infra_web_search.NewSerplyProvider})
	registry.Add(infra_web_search.Spec{
		Type: "deepseek", Search: infra_web_search.NewDeepSeekProvider, Fetch: infra_web_search.NewDeepSeekFetch,
	})
	registry.Add(infra_web_search.Spec{Type: "searchapi", Filters: true, Search: infra_web_search.NewSearchAPIProvider})
}

// registerIMService registers adapter factories, loads enabled channels, and
// wires the process-lifetime shutdown hook. Each platform's factory lives in
// its own subpackage to keep this file focused on wiring.
func registerIMService(imService *imPkg.Service, cleaner interfaces.ResourceCleaner) {
	imService.RegisterAdapterFactory("wecom", wecom.NewFactory())
	imService.RegisterAdapterFactory("feishu", feishu.NewFactory(feishu.RegionFeishu))
	// Lark is Feishu's international cloud: same adapter, different host/tenant.
	imService.RegisterAdapterFactory("lark", feishu.NewFactory(feishu.RegionLark))
	imService.RegisterAdapterFactory("slack", slack.NewFactory())
	imService.RegisterAdapterFactory("telegram", telegram.NewFactory())
	imService.RegisterAdapterFactory("dingtalk", dingtalk.NewFactory())
	imService.RegisterAdapterFactory("mattermost", mattermost.NewFactory())
	imService.RegisterAdapterFactory("wechat", wechat.NewFactory())
	imService.RegisterAdapterFactory("qqbot", qqbot.NewFactory())
	imService.RegisterAdapterFactory("yunzhijia", yunzhijia.NewFactory())

	// Load and start all enabled channels from database only on IM-gateway roles (all|scheduler).
	if !appruntime.ActiveProcessRole().RunIMGateway() {
		logger.Infof(context.Background(), "[IM] Adapter factories registered; skipping gateway channel connections (role=%s)", appruntime.ActiveProcessRole())
		return
	}
	if err := imService.LoadAndStartChannels(); err != nil {
		logger.Warnf(context.Background(), "[IM] Failed to load channels from database: %v", err)
	}

	cleaner.RegisterWithName("IMService", func() error {
		imService.Stop()
		return nil
	})
}

// initConnectorRegistry creates and populates the connector registry with all available connectors.
// Aggregates registration errors via errors.Join so a misconfigured or duplicated connector fails
// container initialization loudly instead of silently disabling the feature at runtime.
func initConnectorRegistry() (*datasource.ConnectorRegistry, error) {
	registry := datasource.NewConnectorRegistry()

	var errs error
	if err := registry.Register(wiki.NewConnector(core.RegionFeishu)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register feishu connector: %w", err))
	}
	// Lark is Feishu's international cloud: same connector, different host/tenant.
	if err := registry.Register(wiki.NewConnector(core.RegionLark)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register lark connector: %w", err))
	}
	// Feishu/Lark Drive (云盘) mode: different connector type so the registry
	// dispatches to the Drive connector. Shares core.Client/Region/export logic
	// with the wiki connector. See 飞书云盘数据源设计.md / ADR-0001.
	if err := registry.Register(drive.NewDriveConnector(core.RegionFeishuDrive)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register feishu_drive connector: %w", err))
	}
	if err := registry.Register(drive.NewDriveConnector(core.RegionLarkDrive)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register lark_drive connector: %w", err))
	}
	if err := registry.Register(notionConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register notion connector: %w", err))
	}
	if err := registry.Register(confluenceConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register confluence connector: %w", err))
	}
	if err := registry.Register(yuqueConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register yuque connector: %w", err))
	}
	if err := registry.Register(dingtalkConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register dingtalk connector: %w", err))
	}
	if err := registry.Register(imaConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register ima connector: %w", err))
	}
	if err := registry.Register(rssConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register rss connector: %w", err))
	}
	if err := registry.Register(gitlabConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register gitlab connector: %w", err))
	}
	if err := registry.Register(seafileConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register seafile connector: %w", err))
	}
	if err := registry.Register(nextcloudConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register nextcloud connector: %w", err))
	}

	// Future connectors will be registered here:
	// if err := registry.Register(githubConnector.NewConnector()); err != nil { ... }

	if errs != nil {
		return nil, errs
	}
	return registry, nil
}

// startDataSourceScheduler starts the data source cron scheduler and registers cleanup.
func startDataSourceScheduler(scheduler *datasource.Scheduler, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if err := scheduler.Start(context.Background()); err != nil {
		logger.Warnf(context.Background(), "[Container] data source scheduler start failed: %v", err)
	}

	cleaner.RegisterWithName("DataSourceScheduler", func() error {
		scheduler.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startHousekeepingService starts the knowledge housekeeping cron and registers
// cleanup. This is the safety net that recovers any knowledge stuck in
// "processing" past a configurable threshold (see HousekeepingService for
// rationale). Best-effort: a startup error is logged but does NOT abort the
// container — the rest of the system stays usable.
func startHousekeepingService(svc *service.HousekeepingService, cleaner interfaces.ResourceCleaner) {
	if svc == nil || !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if err := svc.Start(context.Background()); err != nil {
		logger.Warnf(context.Background(), "[Container] housekeeping start failed: %v", err)
	}
	cleaner.RegisterWithName("KnowledgeHousekeeping", func() error {
		svc.StopWithin(cleanupStepTimeout)
		return nil
	})
}

func startAgentWorkflowScheduler(sched *service.AgentWorkflowScheduler, cleaner interfaces.ResourceCleaner) {
	if sched == nil || !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	sched.Start(context.Background())
	cleaner.RegisterWithName("AgentWorkflowScheduler", func() error {
		sched.Stop()
		return nil
	})
}

// startTenantSkillReaper starts the stuck-install / orphan-snapshot cron and
// registers cleanup. Best-effort: a startup error is logged but does NOT abort
// the container — the rest of the system stays usable.
func startTenantSkillReaper(svc *service.TenantSkillService, cleaner interfaces.ResourceCleaner) {
	if svc == nil || !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if err := svc.Start(context.Background()); err != nil {
		logger.Warnf(context.Background(), "[Container] tenant skill reaper start failed: %v", err)
	}
	cleaner.RegisterWithName("TenantSkillReaper", func() error {
		svc.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startForkSnapshotReaper collects snapshots of forks that were never opened.
// Best-effort: a wiring gap is logged but does NOT abort the container.
func startForkSnapshotReaper(reaper *service.ForkSnapshotReaper, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if reaper == nil {
		logger.Warnf(context.Background(), "[Container] fork snapshot reaper unavailable")
		return
	}
	if cleaner == nil {
		logger.Warnf(context.Background(), "[Container] fork snapshot reaper start failed: resource cleaner missing")
		return
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if _, err := reaper.ReapOnce(context.Background()); err != nil {
					logger.Warnf(context.Background(), "[ForkSnapshotReaper] reap failed: %v", err)
				}
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("ForkSnapshotReaper", func() error {
		close(stop)
		return nil
	})
}

// startAgentPromptReaper takes over prompts whose owner stopped renewing its
// lease and suspended prompts past their expiry, so a crash never leaves a
// prompt or its run open forever.
func startAgentPromptReaper(runs *service.SuspendedRunService, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if _, err := runs.Reap(context.Background(), time.Now()); err != nil {
					logger.Warnf(context.Background(), "[AgentPromptReaper] reap failed: %v", err)
				}
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("AgentPromptReaper", func() error {
		close(stop)
		return nil
	})
}

// startUserMachineGC reclaims empty user machines hourly. Every replica runs
// the ticker; the Redis lock inside RunOnce lets one of them scan.
func startUserMachineGC(gc *sandboxalloc.UserMachineGC, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	if gc == nil || cleaner == nil {
		logger.Warnf(context.Background(), "[Container] user machine GC unavailable")
		return
	}
	stop := make(chan struct{})
	go func() {
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-timer.C:
				if _, err := gc.RunOnce(context.Background()); err != nil {
					logger.Warnf(context.Background(), "[UserMachineGC] run failed: %v", err)
				}
				timer.Reset(sandboxalloc.UserMachineGCInterval)
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("UserMachineGC", func() error {
		close(stop)
		return nil
	})
}

// startTemporaryDocumentCleanup removes expired session attachments and their
// extracted images. The durable expiry timestamp is the source of truth; the
// ticker only controls how quickly storage is reclaimed.
func startTemporaryDocumentCleanup(svc interfaces.TemporaryDocumentService, cleaner interfaces.ResourceCleaner) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := svc.CleanupExpired(context.Background()); err != nil {
					logger.Warnf(context.Background(), "[TemporaryDocument] cleanup failed: %v", err)
				}
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("TemporaryDocumentCleanup", func() error {
		close(stop)
		return nil
	})
}

// startAuditLogRetention spins up the daily audit_logs purge sweep
// and registers shutdown cleanup. Mirrors the data-source-scheduler
// pattern: container init kicks the goroutine, ResourceCleaner stops
// it during graceful shutdown so a SIGTERM during a sweep doesn't
// orphan the goroutine.
//
// retention_days <= 0 is the configured way to disable retention;
// the runner short-circuits Start() on that path so we don't need
// to gate the wiring here.
func startAuditLogRetention(
	runner *service.AuditLogRetentionRunner,
	redisClient *redis.Client,
	cleaner interfaces.ResourceCleaner,
) {
	runner.WithRedisClient(redisClient)
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start(context.Background())
	cleaner.RegisterWithName("AuditLogRetentionRunner", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// wireEnterpriseRetentionGrantSettler 把借调/分享授权到期结算接到每日留存清理
// 上（任务165/A56 / 任务174 批 2）。用命名窄接口替代匿名断言，避免签名偏移静默失效。
func wireEnterpriseRetentionGrantSettler(
	runner *service.EnterpriseRetentionRunner,
	settler service.GrantExpirySettler,
) {
	runner.SetGrantExpirySettler(settler)
}

// startEnterpriseRetention spins up the daily retention sweep and registers
// shutdown cleanup.
func startEnterpriseRetention(
	runner *service.EnterpriseRetentionRunner,
	db *gorm.DB,
	rdb *redis.Client,
	cleaner interfaces.ResourceCleaner,
) {
	// #29 + P2-05：挂载已吊销/过期认证令牌每日清理器、月度日志归档分区维护器与 Redis 分布式锁。
	runner.SetAuthTokenCleaner(service.NewAuthTokenCleaner(db))
	runner.SetLogPartitionManager(service.NewLogPartitionManager(db))
	runner.WithRedisClient(rdb)
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start(context.Background())
	cleaner.RegisterWithName("EnterpriseRetentionRunner", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startKBAccessReminder spins up the 30-minute approval reminder sweep
// (A3) and registers shutdown cleanup.
func startKBAccessReminder(
	runner *service.KBAccssReminderRunner, cleaner interfaces.ResourceCleaner,
) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start()
	cleaner.RegisterWithName("KBAccessReminderRunner", func() error {
		runner.Stop()
		return nil
	})
}

// startKnowledgeExpiryScan spins up the daily document-expiry sweep
// (任务156/A82) and registers shutdown cleanup. 扫描只提醒，绝不删文档。
func startKnowledgeExpiryScan(
	runner *service.KnowledgeExpiryRunner, cleaner interfaces.ResourceCleaner,
) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start()
	cleaner.RegisterWithName("KnowledgeExpiryRunner", func() error {
		runner.Stop()
		return nil
	})
}

// startIMDirectorySync 启动三端 IM 通讯录定时对账（任务189/A100）。
//
// 与钉钉 runner 并行运行：钉钉 runner 服务于既有钉钉部署（保持原样），
// 本 runner 只在飞书/企微已配置时实际执行（map 为空则 Start 是 no-op）。
func startIMDirectorySync(
	runner *service.IMDirectorySyncRunner, cleaner interfaces.ResourceCleaner,
) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start(context.Background())
	cleaner.RegisterWithName("IMDirectorySyncRunner", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

func startCloudConnectorScheduler(
	runner service.CloudConnectorSchedulerTarget, cleaner interfaces.ResourceCleaner,
) {
	if !appruntime.ActiveProcessRole().RunSchedulers() {
		return
	}
	runner.Start(context.Background())
	cleaner.RegisterWithName("CloudConnectorScheduler", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// newEvalHandler 装配评测中台 handler（任务93/A72）。
//
// 两个关键注入：
//   - PrepareCases：读黄金集 YAML + 解析 @kb-* 别名（与 CLI 同一套 ResolveCases）；
//   - RunnerFactory：造判定内核，检索走 service.SearchCitations（与 CLI 同一条路径）。
//
// 这样「网页跑」与「命令行跑」在判定和检索上完全同源，只剩触发方式不同。
func newEvalHandler(
	evalSvc *service.EvalService,
	evalS2Svc *service.EvalS2Service,
	settingSvc interfaces.SystemSettingService,
	orgSvc interfaces.OrgStructureService,
	kbSvc interfaces.KnowledgeBaseService,
	kbShareSvc interfaces.KBShareService,
	db *gorm.DB,
) *handler.EvalHandler {
	traceChecker := service.NewDBCitationTraceChecker(db, kbShareSvc)
	scanner := &service.EvalKBScanner{
		KBSvc:      kbSvc,
		MatchCount: 5,
		DocCounter: func(ctx context.Context) map[string]int {
			return countEvalChunks(ctx, db)
		},
		ForbiddenFinder: func(ctx context.Context, tenantID uint64) string {
			return findForbiddenEvalKB(ctx, db, tenantID, callerUserIDFromCtx(ctx))
		},
		// 任务130/A72：总公司视角跑评测时补上「本公司下属部门的 department 库」。
		// 根租户自己名下只有 enterprise/personal，@kb-dept 无处解析 → 5 题
		// 报 kb_mismatch（15/20）。这里只加 department 层级、只加活跃部门、
		// 只加该根租户的下属——与读取门的督导分支同口径。
		DeptKBFinder: func(ctx context.Context, rootTenantID uint64) ([]*types.KnowledgeBase, error) {
			return findCompanyDepartmentKBs(ctx, db, rootTenantID)
		},
	}

	h := handler.NewEvalHandler(evalSvc, settingSvc, orgSvc, db)
	// 任务130/A72②：评测中台展示「最近 Agent 执行轨迹」。
	evalSvc.TrajectoryRepo = repository.NewAgentTrajectoryRepository(db)
	h.GoldenPath = defaultGoldenSetPath()
	h.PrepareCases = func(
		ctx context.Context, tenantID uint64, goldenPath string,
	) ([]service.EvalCase, error) {
		cases, err := service.LoadGoldenSet(goldenPath)
		if err != nil {
			return nil, err
		}
		resolved, _, err := scanner.ResolveCases(ctx, tenantID, cases)
		return resolved, err
	}
	h.RunnerFactory = func(
		ctx context.Context, tenantID uint64,
	) (*service.EvalRunner, error) {
		// 传空用例：只为取该租户可见的库列表与越权对照库。
		_, kbs, err := scanner.ResolveCases(ctx, tenantID, nil)
		if err != nil {
			return nil, err
		}
		return scanner.BuildRunner(kbs, traceChecker), nil
	}
	evalSvc.RunnerFactory = h.RunnerFactory
	// 任务130/A72：把「本批黄金集 @kb-dept 解析到的部门库」交给跑批做督导放行。
	// 只放这几个库——越权负对照的靶子（市场部库）不在其中，负对照仍然有效。
	h.SuperviseKBsFor = func(ctx context.Context, tenantID uint64, cases []service.EvalCase) []string {
		return service.SupervisedDeptKBIDs(ctx, db, tenantID, cases)
	}
	if evalS2Svc != nil {
		evalS2Svc.RecoverInterruptedRuns(context.Background())
		evalS2Svc.RunnerFactory = h.RunnerFactory
		h.SetS2Service(evalS2Svc)
		h.NL2SQLGoldenPath = service.DefaultNL2SQLGoldenPath()
	}
	return h
}

// defaultGoldenSetPath 返回内置黄金集路径（可用 WEKNORA_EVAL_GOLDEN 覆盖）。
func defaultGoldenSetPath() string {
	if p := strings.TrimSpace(os.Getenv("WEKNORA_EVAL_GOLDEN")); p != "" {
		return p
	}
	return "docs/enterprise/eval/golden_stage1.yaml"
}

// callerUserIDFromCtx 取上下文里的调用者用户 ID（越权对照库判定按用户排除授权）。
func callerUserIDFromCtx(ctx context.Context) string {
	if caller := types.CallerFromContext(ctx); caller != (types.Caller{}) {
		return caller.UserID
	}
	return ""
}

// countEvalChunks 统计各库 chunk 数（同层级多库时优先选有内容的）。
// 注意：PostgreSQL 中 chunks.is_enabled 为 boolean，必须参数化传 true 兼容 PG 与 SQLite。
func countEvalChunks(ctx context.Context, db *gorm.DB) map[string]int {
	out := map[string]int{}
	rows, err := db.WithContext(ctx).Raw(
		`SELECT knowledge_base_id, COUNT(*) FROM chunks WHERE is_enabled = ? GROUP BY knowledge_base_id`, true).Rows()
	if err != nil {
		logger.Warnf(ctx, "[eval] count chunks failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var kbID string
		var n int
		if scanErr := rows.Scan(&kbID, &n); scanErr == nil {
			out[kbID] = n
		}
	}
	return out
}

// findForbiddenEvalKB 找「同公司但非本租户」且有内容的库，作为越权负对照目标。
// 按 chunk 数升序优先选非主评测部门库（@kb-dept 选 chunk 最多的部门库），避免与督导库重叠。
func findForbiddenEvalKB(ctx context.Context, db *gorm.DB, tenantID uint64, callerUserID string) string {
	var id string
	row := db.WithContext(ctx).Raw(
		`SELECT kb.id
		   FROM knowledge_bases kb
		   JOIN chunks c ON c.knowledge_base_id = kb.id AND c.is_enabled = ?
		  WHERE kb.deleted_at IS NULL
		    AND kb.tenant_id <> ?
		    AND kb.tenant_id IN (
		      SELECT t.id FROM tenants t WHERE COALESCE(t.parent_id, t.id) IN (
		        SELECT COALESCE(parent_id, id) FROM tenants WHERE id = ?
		      )
		    )
		    -- 任务98：越权对照库必须「真正无权」——检索层认 active 授权与
		    -- approved 借调，持有任一者的库不能当对照。
		    AND kb.id NOT IN (
		      SELECT g.kb_id FROM kb_access_grants g
		       WHERE g.status = 'active'
		         AND (g.grantee_tenant_id = ?
		              OR g.grantee_user_id IN (
		                  SELECT tm.user_id FROM tenant_members tm
		                   WHERE tm.tenant_id = ?))
		    )
		    AND kb.id NOT IN (
		      SELECT r.knowledge_base_id FROM kb_access_requests r
		       WHERE r.status = 'approved'
		         AND r.requester_user_id = ?
		         AND (r.expires_at IS NULL OR r.expires_at > CURRENT_TIMESTAMP)
		    )
		  GROUP BY kb.id
		  ORDER BY COUNT(c.id) ASC, kb.id DESC
		  LIMIT 1`, true, tenantID, tenantID, tenantID, tenantID, callerUserID).Row()
	if row == nil {
		return ""
	}
	if err := row.Scan(&id); err != nil {
		return ""
	}
	return id
}

// findCompanyDepartmentKBs 取「本公司（rootTenantID）下属活跃部门名下的
// department 层级知识库」，供总公司视角跑评测时解析 @kb-dept（任务130/A72）。
//
// 只返回三类条件同时成立的库：所属租户 parent_id 指向该根租户、租户状态
// active、库层级 department。个人库与公司库不在补集内——前者有独立的仅
// 创建者可读规则，后者本来就在总公司可见列表里。
func findCompanyDepartmentKBs(
	ctx context.Context, db *gorm.DB, rootTenantID uint64,
) ([]*types.KnowledgeBase, error) {
	if db == nil || rootTenantID == 0 {
		return nil, nil
	}
	var kbs []*types.KnowledgeBase
	err := db.WithContext(ctx).
		Joins("JOIN tenants ON tenants.id = knowledge_bases.tenant_id").
		Where("knowledge_bases.deleted_at IS NULL").
		Where("knowledge_bases.hierarchy = ?", types.KBHierarchyDepartment).
		Where("tenants.parent_id = ?", rootTenantID).
		Where("tenants.status = ?", types.DepartmentStatusActive).
		Where("tenants.deleted_at IS NULL").
		Order("knowledge_bases.created_at DESC").
		Find(&kbs).Error
	if err != nil {
		return nil, err
	}
	return kbs, nil
}
