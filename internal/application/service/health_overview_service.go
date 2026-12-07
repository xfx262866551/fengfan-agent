package service

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const defaultHealthProbeTimeout = 6000 * time.Millisecond

const healthSecretKeyPattern = `[a-z0-9_-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|encrypt[_-]?key|aes[_-]?key|authorization|credential|dsn)[a-z0-9_-]*`

var (
	healthEscapedJSONSecretRe = regexp.MustCompile(`(?i)(\\"` + healthSecretKeyPattern + `\\"\s*:\s*)\\"(?:[^"\\]|\\[^"])*(?:\\"|\\?$)`)
	healthJSONSecretRe        = regexp.MustCompile(`(?i)("` + healthSecretKeyPattern + `"\s*:\s*)"(?:[^"\\]|\\.)*(?:"|\\?$)`)
	healthSingleQuoteRe       = regexp.MustCompile(`(?i)\b(` + healthSecretKeyPattern + `\s*[=:]\s*)'(?:[^'\\]|\\.)*(?:'|\\?$)`)
	healthDoubleQuoteRe       = regexp.MustCompile(`(?i)\b(` + healthSecretKeyPattern + `\s*[=:]\s*)"(?:[^"\\]|\\.)*(?:"|\\?$)`)
	healthURLCredRe           = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s'"` + "`" + `]*):([^\s'"` + "`" + `]+)@([A-Za-z0-9._-]+(?::\d+)?|\[[0-9a-fA-F:]+\](?::\d+)?)`)
	healthURLUserOnlyRe       = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s@]+)@`)
	healthMySQLDSNRe          = regexp.MustCompile(`(?i)(^|[\s'"` + "`" + `,;(])([^\s'"` + "`" + `,;():]*):([^\s'"` + "`" + `]+)@([a-zA-Z][a-zA-Z0-9_-]*\([^)]*\))`)
	healthAuthHeaderRe        = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]+`)
	healthKeyValueSecRe       = regexp.MustCompile(`(?i)\b(` + healthSecretKeyPattern + `\s*[=:]\s*)([^\s,;'"` + "`" + `}\]]+)`)
	healthPrefixedTokRe       = regexp.MustCompile(`\b(?:(?:sk|pk|rk)[-_]|ghp_|xox[bp]-|eyJ)[A-Za-z0-9._-]{6,}\b`)
)

// SanitizeHealthError strips URL credentials (including empty usernames and passwords with @ or /),
// MySQL Go DSNs, quoted/truncated libpq passwords, escaped/truncated JSON secret fields,
// key=value/header secrets, and API key prefixes so diagnostics can be safely shown in /platform/health (任务160/A86).
func SanitizeHealthError(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = healthEscapedJSONSecretRe.ReplaceAllString(s, `${1}\"***\"`)
	s = healthJSONSecretRe.ReplaceAllString(s, `${1}"***"`)
	s = healthSingleQuoteRe.ReplaceAllString(s, `${1}'***'`)
	s = healthDoubleQuoteRe.ReplaceAllString(s, `${1}"***"`)
	s = healthURLCredRe.ReplaceAllString(s, "${1}***:***@${4}")
	s = healthURLUserOnlyRe.ReplaceAllString(s, "${1}***@")
	s = healthMySQLDSNRe.ReplaceAllString(s, "${1}***:***@${4}")
	s = healthAuthHeaderRe.ReplaceAllString(s, "${1} ***")
	s = healthKeyValueSecRe.ReplaceAllString(s, "${1}***")
	s = healthPrefixedTokRe.ReplaceAllString(s, "***")
	runes := []rune(s)
	if len(runes) > 200 {
		s = string(runes[:200]) + "..."
	}
	return s
}

// SanitizeHealthErrorWithSecrets explicitly scrubs known plaintext secrets (raw and URL-escaped)
// before running pattern-based SanitizeHealthError redaction.
func SanitizeHealthErrorWithSecrets(raw string, secrets ...string) string {
	s := raw
	for _, sec := range secrets {
		if sec == "" {
			continue
		}
		s = strings.ReplaceAll(s, sec, "***")
		if q := url.QueryEscape(sec); q != "" && q != sec {
			s = strings.ReplaceAll(s, q, "***")
		}
		if p := url.PathEscape(sec); p != "" && p != sec {
			s = strings.ReplaceAll(s, p, "***")
		}
	}
	return SanitizeHealthError(s)
}

// HealthOverviewService runs concurrent, bounded-timeout diagnostics across the 7
// enterprise infrastructure subsystems while keeping credentials strictly redacted.
type HealthOverviewService struct {
	db                  *gorm.DB
	redisClient         *redis.Client
	cfg                 *config.Config
	docReader           interfaces.DocumentReader
	vectorStoreSvc      interfaces.VectorStoreService
	vectorStoreRepo     interfaces.VectorStoreRepository
	poolRepo            repository.ModelPoolRepository
	poolHealth          pool.HealthStore
	externalDSRepo      repository.ExternalDataSourceRepository
	externalDSConnector ExternalDBConnector
	tenantSvc           interfaces.TenantService
	probeTimeout        time.Duration
	httpClient          *http.Client
}

// NewHealthOverviewService constructs HealthOverviewService.
func NewHealthOverviewService(
	db *gorm.DB,
	redisClient *redis.Client,
	cfg *config.Config,
	docReader interfaces.DocumentReader,
	vectorStoreSvc interfaces.VectorStoreService,
	vectorStoreRepo interfaces.VectorStoreRepository,
	poolRepo repository.ModelPoolRepository,
	poolHealth pool.HealthStore,
	externalDSRepo repository.ExternalDataSourceRepository,
	tenantSvc interfaces.TenantService,
) *HealthOverviewService {
	httpCfg := utils.DefaultSSRFSafeHTTPClientConfig()
	httpCfg.Timeout = defaultHealthProbeTimeout
	return &HealthOverviewService{
		db:                  db,
		redisClient:         redisClient,
		cfg:                 cfg,
		docReader:           docReader,
		vectorStoreSvc:      vectorStoreSvc,
		vectorStoreRepo:     vectorStoreRepo,
		poolRepo:            poolRepo,
		poolHealth:          poolHealth,
		externalDSRepo:      externalDSRepo,
		externalDSConnector: NewExternalDBConnector(),
		tenantSvc:           tenantSvc,
		probeTimeout:        defaultHealthProbeTimeout,
		httpClient:          utils.NewSSRFSafeHTTPClient(httpCfg),
	}
}

// WithExternalDBConnector overrides ExternalDBConnector (for unit tests).
func (s *HealthOverviewService) WithExternalDBConnector(c ExternalDBConnector) *HealthOverviewService {
	if c != nil {
		s.externalDSConnector = c
	}
	return s
}

// WithProbeTimeout overrides per-probe timeout (for unit tests).
func (s *HealthOverviewService) WithProbeTimeout(d time.Duration) *HealthOverviewService {
	if d > 0 {
		s.probeTimeout = d
		httpCfg := utils.DefaultSSRFSafeHTTPClientConfig()
		httpCfg.Timeout = d
		s.httpClient = utils.NewSSRFSafeHTTPClient(httpCfg)
	}
	return s
}

func (s *HealthOverviewService) sharedHTTPClient() *http.Client {
	if s != nil && s.httpClient != nil {
		return s.httpClient
	}
	httpCfg := utils.DefaultSSRFSafeHTTPClientConfig()
	if s != nil && s.probeTimeout > 0 {
		httpCfg.Timeout = s.probeTimeout
	} else {
		httpCfg.Timeout = defaultHealthProbeTimeout
	}
	return utils.NewSSRFSafeHTTPClient(httpCfg)
}

func (s *HealthOverviewService) companyRootTenantID(ctx context.Context, fallback uint64) uint64 {
	if s.tenantSvc != nil {
		if root, err := s.tenantSvc.GetCompanyRootTenant(ctx); err == nil && root != nil && root.ID > 0 {
			return root.ID
		}
	}
	return fallback
}

// Probe concurrently executes all 7 subsystem health checks and returns an aggregated overview.
func (s *HealthOverviewService) Probe(ctx context.Context, callerTenantID uint64) (*types.HealthOverview, error) {
	now := time.Now().UTC()
	scopeTenantID := s.companyRootTenantID(ctx, callerTenantID)

	components := make([]types.HealthComponent, 7)
	var wg sync.WaitGroup
	run := func(idx int, fn func(context.Context) types.HealthComponent) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			timeout := s.probeTimeout
			if timeout <= 0 {
				timeout = defaultHealthProbeTimeout
			}
			probeCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			components[idx] = fn(probeCtx)
		}()
	}

	run(0, s.probeDatabase)
	run(1, s.probeRedis)
	run(2, func(c context.Context) types.HealthComponent { return s.probeVectorStore(c, scopeTenantID) })
	run(3, func(c context.Context) types.HealthComponent { return s.probeDocParser(c, scopeTenantID) })
	run(4, func(c context.Context) types.HealthComponent { return s.probeModelPools(c, scopeTenantID) })
	run(5, s.probeIMChannels)
	run(6, func(c context.Context) types.HealthComponent { return s.probeExternalDataSources(c, scopeTenantID) })
	wg.Wait()

	overall := types.HealthStatusHealthy
	for _, comp := range components {
		switch comp.Status {
		case types.HealthStatusDown:
			overall = types.HealthStatusDown
		case types.HealthStatusDegraded:
			if overall != types.HealthStatusDown {
				overall = types.HealthStatusDegraded
			}
		}
	}

	return &types.HealthOverview{
		OverallStatus: overall,
		CheckedAt:     now,
		Components:    components,
	}, nil
}

func (s *HealthOverviewService) probeDatabase(ctx context.Context) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "database",
		Name:      "Relational DB",
		CheckedAt: now,
	}
	if s.db == nil {
		comp.Status = types.HealthStatusUnconfigured
		comp.Message = "database not initialized"
		return comp
	}
	sqlDB, err := s.db.DB()
	if err != nil {
		comp.Status = types.HealthStatusDown
		comp.Message = SanitizeHealthError(err.Error())
		return comp
	}
	start := time.Now()
	err = sqlDB.PingContext(ctx)
	comp.LatencyMs = time.Since(start).Milliseconds()
	dialect := ""
	if s.db.Dialector != nil {
		dialect = s.db.Dialector.Name()
	}
	comp.Details = map[string]any{"dialect": dialect}
	if err != nil {
		comp.Status = types.HealthStatusDown
		comp.Message = SanitizeHealthError(err.Error())
		return comp
	}
	comp.Status = types.HealthStatusHealthy
	return comp
}

func (s *HealthOverviewService) probeRedis(ctx context.Context) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "redis",
		Name:      "Redis Cache",
		CheckedAt: now,
	}
	if s.redisClient == nil {
		comp.Status = types.HealthStatusUnconfigured
		comp.Message = "redis client not configured"
		return comp
	}
	start := time.Now()
	err := s.redisClient.Ping(ctx).Err()
	comp.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		comp.Status = types.HealthStatusDown
		comp.Message = SanitizeHealthError(err.Error())
		return comp
	}
	comp.Status = types.HealthStatusHealthy
	return comp
}

func normalizeRetrieveDriversForEnv(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var out []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		d := strings.ToLower(strings.TrimSpace(part))
		if d == "" {
			continue
		}
		if d == "paradedb" || d == "pgvector" {
			d = "postgres"
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return strings.Join(out, ",")
}

func (s *HealthOverviewService) probeVectorStore(ctx context.Context, tenantID uint64) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "vector_store",
		Name:      "Vector Engine",
		CheckedAt: now,
	}
	start := time.Now()
	driver := strings.ToLower(strings.TrimSpace(os.Getenv("RETRIEVE_DRIVER")))
	var stores []*types.VectorStore
	if s.vectorStoreRepo != nil && tenantID > 0 {
		rows, err := s.vectorStoreRepo.List(ctx, tenantID)
		if err != nil {
			comp.LatencyMs = time.Since(start).Milliseconds()
			comp.Status = types.HealthStatusDown
			comp.Message = SanitizeHealthError(err.Error())
			comp.Details = map[string]any{"driver": driver, "store_count": 0}
			return comp
		}
		stores = rows
	}

	if len(stores) == 0 && driver != "" {
		envStores := types.BuildEnvVectorStores(normalizeRetrieveDriversForEnv(driver), os.Getenv)
		for i := range envStores {
			st := envStores[i]
			stores = append(stores, &st)
		}
	}

	comp.Details = map[string]any{
		"driver":      driver,
		"store_count": len(stores),
	}

	if len(stores) == 0 {
		comp.LatencyMs = time.Since(start).Milliseconds()
		if driver == "" {
			comp.Status = types.HealthStatusUnconfigured
			comp.Message = "RETRIEVE_DRIVER not set"
			return comp
		}
		comp.Status = types.HealthStatusDegraded
		comp.Message = "unsupported or unconfigured RETRIEVE_DRIVER"
		return comp
	}

	healthyCount := 0
	var lastErr string
	for _, st := range stores {
		if st == nil {
			continue
		}
		if (st.EngineType == types.PostgresRetrieverEngineType && st.ConnectionConfig.UseDefaultConnection) ||
			st.EngineType == types.SQLiteRetrieverEngineType {
			if s.db == nil {
				lastErr = "backing database unavailable"
				continue
			}
			sqlDB, err := s.db.DB()
			if err != nil {
				lastErr = SanitizeHealthError(err.Error())
				continue
			}
			if err := sqlDB.PingContext(ctx); err != nil {
				lastErr = SanitizeHealthError(err.Error())
				continue
			}
			healthyCount++
			continue
		}
		if s.vectorStoreSvc == nil {
			lastErr = "vector store service unavailable"
			continue
		}
		if _, err := s.vectorStoreSvc.TestConnection(ctx, st.EngineType, st.ConnectionConfig); err != nil {
			lastErr = SanitizeHealthError(err.Error())
		} else {
			healthyCount++
		}
	}
	comp.LatencyMs = time.Since(start).Milliseconds()
	comp.Details["healthy_stores"] = healthyCount
	switch {
	case healthyCount == len(stores):
		comp.Status = types.HealthStatusHealthy
	case healthyCount > 0:
		comp.Status = types.HealthStatusDegraded
		comp.Message = lastErr
	default:
		comp.Status = types.HealthStatusDown
		comp.Message = lastErr
	}
	return comp
}

func (s *HealthOverviewService) resolveMineruEndpoint(ctx context.Context, tenantID uint64) string {
	if ep := strings.TrimSpace(os.Getenv("MINERU_ENDPOINT")); ep != "" {
		return ep
	}
	if s.tenantSvc == nil {
		return ""
	}
	if root, err := s.tenantSvc.GetCompanyRootTenant(ctx); err == nil && root != nil && root.ParserEngineConfig != nil {
		if ep := strings.TrimSpace(root.ParserEngineConfig.MinerUEndpoint); ep != "" {
			return ep
		}
	}
	if tenantID > 0 {
		if t, err := s.tenantSvc.GetTenantByID(ctx, tenantID); err == nil && t != nil && t.ParserEngineConfig != nil {
			if ep := strings.TrimSpace(t.ParserEngineConfig.MinerUEndpoint); ep != "" {
				return ep
			}
		}
	}
	return ""
}

func (s *HealthOverviewService) probeHTTPEndpoint(ctx context.Context, rawURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := s.sharedHTTPClient().Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode >= 500 {
		return &httpStatusError{code: resp.StatusCode}
	}
	return nil
}

type httpStatusError struct {
	code int
}

func (e *httpStatusError) Error() string {
	return http.StatusText(e.code)
}

func (s *HealthOverviewService) probeDocParser(ctx context.Context, tenantID uint64) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "doc_parser",
		Name:      "Document Parser",
		CheckedAt: now,
	}
	docReaderAddr := strings.TrimSpace(os.Getenv("DOCREADER_ADDR"))
	mineruEndpoint := s.resolveMineruEndpoint(ctx, tenantID)
	comp.Details = map[string]any{
		"docreader_configured": docReaderAddr != "",
		"mineru_configured":    mineruEndpoint != "",
	}
	if docReaderAddr == "" && mineruEndpoint == "" {
		comp.Status = types.HealthStatusUnconfigured
		comp.Message = "docreader and mineru not configured"
		return comp
	}

	start := time.Now()
	if docReaderAddr != "" && s.docReader != nil {
		engines, err := s.docReader.ListEngines(ctx, nil)
		comp.LatencyMs = time.Since(start).Milliseconds()
		comp.Details["engine_count"] = len(engines)
		comp.Details["connected"] = err == nil
		if err != nil {
			comp.Status = types.HealthStatusDown
			comp.Message = SanitizeHealthError(err.Error())
			return comp
		}
		comp.Status = types.HealthStatusHealthy
		return comp
	}
	if docReaderAddr != "" {
		if strings.HasPrefix(docReaderAddr, "http://") || strings.HasPrefix(docReaderAddr, "https://") {
			err := s.probeHTTPEndpoint(ctx, docReaderAddr)
			comp.LatencyMs = time.Since(start).Milliseconds()
			if err != nil {
				comp.Status = types.HealthStatusDown
				comp.Message = SanitizeHealthError(err.Error())
				return comp
			}
			comp.Status = types.HealthStatusHealthy
			return comp
		}
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", docReaderAddr)
		comp.LatencyMs = time.Since(start).Milliseconds()
		if err != nil {
			comp.Status = types.HealthStatusDown
			comp.Message = SanitizeHealthError(err.Error())
			return comp
		}
		_ = conn.Close()
		comp.Status = types.HealthStatusHealthy
		return comp
	}

	err := s.probeHTTPEndpoint(ctx, mineruEndpoint)
	comp.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		comp.Status = types.HealthStatusDown
		comp.Message = SanitizeHealthError(err.Error())
		return comp
	}
	comp.Status = types.HealthStatusHealthy
	return comp
}

func (s *HealthOverviewService) probeModelPools(ctx context.Context, tenantID uint64) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "model_pool",
		Name:      "Model Failover Pools",
		CheckedAt: now,
	}
	if s.poolRepo == nil || tenantID == 0 {
		comp.Status = types.HealthStatusUnconfigured
		return comp
	}
	start := time.Now()
	pools, err := s.poolRepo.List(ctx, tenantID, "")
	if err != nil {
		comp.Status = types.HealthStatusDown
		comp.Message = SanitizeHealthError(err.Error())
		return comp
	}
	var enabledPools []*types.ModelPool
	for _, p := range pools {
		if p != nil && p.Enabled {
			enabledPools = append(enabledPools, p)
		}
	}
	if len(enabledPools) == 0 {
		comp.LatencyMs = time.Since(start).Milliseconds()
		comp.Status = types.HealthStatusUnconfigured
		comp.Details = map[string]any{
			"pool_count":      0,
			"total_members":   0,
			"healthy_members": 0,
			"cooling_members": 0,
		}
		return comp
	}

	type poolMembers struct {
		pool    *types.ModelPool
		members []*types.ModelPoolMember
	}
	var allModelIDs []string
	seenModelID := make(map[string]bool)
	var grouped []poolMembers
	for _, p := range enabledPools {
		ms, mErr := s.poolRepo.Members(ctx, p.ID)
		if mErr != nil {
			comp.LatencyMs = time.Since(start).Milliseconds()
			comp.Status = types.HealthStatusDown
			comp.Message = SanitizeHealthError(mErr.Error())
			return comp
		}
		var active []*types.ModelPoolMember
		for _, m := range ms {
			if m != nil && m.Enabled {
				active = append(active, m)
				if m.ModelID != "" && !seenModelID[m.ModelID] {
					seenModelID[m.ModelID] = true
					allModelIDs = append(allModelIDs, m.ModelID)
				}
			}
		}
		grouped = append(grouped, poolMembers{pool: p, members: active})
	}

	var snapshot map[string]pool.Health
	if s.poolHealth != nil && len(allModelIDs) > 0 {
		snapshot = s.poolHealth.Snapshot(ctx, allModelIDs)
	}

	totalMembers := 0
	healthyMembers := 0
	coolingMembers := 0
	poolSummaries := make([]map[string]any, 0, len(grouped))
	for _, g := range grouped {
		pHealthy := 0
		pCooling := 0
		for _, m := range g.members {
			totalMembers++
			h := snapshot[m.ModelID]
			if h.Cooling && h.Until.After(now) {
				pCooling++
				coolingMembers++
			} else {
				pHealthy++
				healthyMembers++
			}
		}
		poolSummaries = append(poolSummaries, map[string]any{
			"id":         g.pool.ID,
			"name":       g.pool.Name,
			"model_type": g.pool.ModelType,
			"total":      len(g.members),
			"healthy":    pHealthy,
			"cooling":    pCooling,
		})
	}
	comp.LatencyMs = time.Since(start).Milliseconds()
	comp.Details = map[string]any{
		"pool_count":      len(enabledPools),
		"total_members":   totalMembers,
		"healthy_members": healthyMembers,
		"cooling_members": coolingMembers,
		"pools":           poolSummaries,
	}

	switch {
	case totalMembers == 0:
		comp.Status = types.HealthStatusDegraded
		comp.Message = "enabled model pools have zero active members"
	case healthyMembers == 0 && coolingMembers > 0:
		comp.Status = types.HealthStatusDown
		comp.Message = "all model pool members are cooling"
	case coolingMembers > 0:
		comp.Status = types.HealthStatusDegraded
		comp.Message = "some model pool members are cooling"
	default:
		comp.Status = types.HealthStatusHealthy
	}
	return comp
}

func hasCompleteIMChannelCreds(platform string, creds map[string]any) bool {
	if len(creds) == 0 {
		return false
	}
	switch platform {
	case types.IMApprovalChannelDingTalk:
		return firstNonEmptyStr(
			credString(creds, "callback_secret"),
			credString(creds, "app_secret"),
			credString(creds, "client_secret"),
		) != "" || (firstNonEmptyStr(credString(creds, "callback_token"), credString(creds, "token")) != "" &&
			firstNonEmptyStr(credString(creds, "encoding_aes_key"), credString(creds, "aes_key")) != "")
	case types.IMApprovalChannelFeishu:
		return firstNonEmptyStr(
			credString(creds, "encrypt_key"),
			credString(creds, "verification_token"),
		) != ""
	case types.IMApprovalChannelWeCom:
		return credString(creds, "token") != "" &&
			credString(creds, "encoding_aes_key") != "" &&
			credString(creds, "corp_id") != ""
	default:
		return false
	}
}

func (s *HealthOverviewService) probeIMChannels(ctx context.Context) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "im_channels",
		Name:      "IM Channels",
		CheckedAt: now,
	}
	start := time.Now()
	counts := map[string]int{
		types.IMApprovalChannelDingTalk: 0,
		types.IMApprovalChannelFeishu:   0,
		types.IMApprovalChannelWeCom:    0,
	}
	configuredByDB := map[string]bool{}
	if s.db != nil {
		var rows []imChannelRow
		if err := s.db.WithContext(ctx).Table("im_channels").
			Select("platform, enabled, credentials").
			Where("enabled = ? AND deleted_at IS NULL", true).
			Find(&rows).Error; err != nil {
			comp.LatencyMs = time.Since(start).Milliseconds()
			comp.Status = types.HealthStatusDown
			comp.Message = SanitizeHealthError(err.Error())
			return comp
		}
		for _, r := range rows {
			plat := strings.ToLower(strings.TrimSpace(r.Platform))
			if _, ok := counts[plat]; !ok {
				continue
			}
			counts[plat]++
			rawCreds := types.JSON(r.Credentials)
			if plain, decErr := im.DecryptChannelCredentials(rawCreds); decErr == nil {
				rawCreds = plain
			}
			var creds map[string]any
			if len(rawCreds) > 0 && json.Unmarshal(rawCreds, &creds) == nil && hasCompleteIMChannelCreds(plat, creds) {
				configuredByDB[plat] = true
			}
		}
	}

	envConfigured := map[string]bool{
		types.IMApprovalChannelDingTalk: firstNonEmptyStr(
			os.Getenv("DINGTALK_APPROVAL_CALLBACK_SECRET"),
			os.Getenv("DINGTALK_APP_SECRET"),
		) != "" || (firstNonEmptyStr(os.Getenv("DINGTALK_APPROVAL_CALLBACK_TOKEN"), os.Getenv("DINGTALK_CALLBACK_TOKEN")) != "" &&
			firstNonEmptyStr(os.Getenv("DINGTALK_APPROVAL_ENCODING_AES_KEY"), os.Getenv("DINGTALK_CALLBACK_AES_KEY")) != ""),
		types.IMApprovalChannelFeishu: firstNonEmptyStr(
			os.Getenv("FEISHU_VERIFICATION_TOKEN"),
			os.Getenv("FEISHU_ENCRYPT_KEY"),
		) != "",
		types.IMApprovalChannelWeCom: strings.TrimSpace(os.Getenv("WECOM_TOKEN")) != "" &&
			strings.TrimSpace(os.Getenv("WECOM_ENCODING_AES_KEY")) != "" &&
			strings.TrimSpace(os.Getenv("WECOM_CORP_ID")) != "",
	}

	platforms := make([]map[string]any, 0, 3)
	anyConfigured := false
	totalEnabled := 0
	for _, plat := range []string{
		types.IMApprovalChannelDingTalk,
		types.IMApprovalChannelFeishu,
		types.IMApprovalChannelWeCom,
	} {
		isCfg := configuredByDB[plat] || envConfigured[plat]
		if isCfg {
			anyConfigured = true
		}
		totalEnabled += counts[plat]
		platforms = append(platforms, map[string]any{
			"platform":         plat,
			"configured":       isCfg,
			"enabled_channels": counts[plat],
		})
	}

	comp.LatencyMs = time.Since(start).Milliseconds()
	comp.Details = map[string]any{
		"enabled_count": totalEnabled,
		"platforms":     platforms,
	}
	switch {
	case anyConfigured:
		comp.Status = types.HealthStatusHealthy
	case totalEnabled > 0:
		comp.Status = types.HealthStatusDegraded
		comp.Message = "enabled IM channels missing credentials"
	default:
		comp.Status = types.HealthStatusUnconfigured
		comp.Message = "no IM channel credentials configured"
	}
	return comp
}

func (s *HealthOverviewService) probeExternalDataSources(ctx context.Context, tenantID uint64) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "external_datasources",
		Name:      "External Data Sources",
		CheckedAt: now,
	}
	overallStart := time.Now()
	if s.externalDSRepo == nil || tenantID == 0 {
		comp.Status = types.HealthStatusUnconfigured
		return comp
	}
	rows, err := s.externalDSRepo.List(ctx, tenantID)
	if err != nil {
		comp.LatencyMs = time.Since(overallStart).Milliseconds()
		comp.Status = types.HealthStatusDown
		comp.Message = SanitizeHealthError(err.Error())
		return comp
	}
	var enabled []*types.ExternalDataSource
	for _, ds := range rows {
		if ds != nil && ds.Enabled {
			enabled = append(enabled, ds)
		}
	}
	if len(enabled) == 0 {
		comp.LatencyMs = time.Since(overallStart).Milliseconds()
		comp.Status = types.HealthStatusUnconfigured
		comp.Details = map[string]any{"enabled_count": 0, "healthy_count": 0, "failed_count": 0}
		return comp
	}

	type dsResult struct {
		summary map[string]any
		ok      bool
		errMsg  string
	}
	results := make([]dsResult, len(enabled))
	var wg sync.WaitGroup
	for i, ds := range enabled {
		wg.Add(1)
		go func(idx int, src *types.ExternalDataSource) {
			defer wg.Done()
			start := time.Now()
			st := types.HealthStatusHealthy
			errMsg := ""
			password, decErr := utils.DecryptStoredSecret(src.PasswordCipher)
			if decErr != nil {
				st = types.HealthStatusDown
				errMsg = SanitizeHealthError(decErr.Error())
			} else if s.externalDSConnector == nil {
				st = types.HealthStatusDown
				errMsg = "external datasource connector unavailable"
			} else {
				sqlDB, openErr := s.externalDSConnector.Open(ctx, src, password)
				if openErr != nil {
					st = types.HealthStatusDown
					errMsg = SanitizeHealthErrorWithSecrets(openErr.Error(), password)
				} else if sqlDB != nil {
					_ = sqlDB.Close()
				}
			}
			results[idx] = dsResult{
				ok:     st == types.HealthStatusHealthy,
				errMsg: errMsg,
				summary: map[string]any{
					"id":         src.ID,
					"name":       src.Name,
					"driver":     src.Driver,
					"status":     st,
					"latency_ms": time.Since(start).Milliseconds(),
					"message":    errMsg,
				},
			}
		}(i, ds)
	}
	wg.Wait()
	comp.LatencyMs = time.Since(overallStart).Milliseconds()

	healthyCount := 0
	failedCount := 0
	var firstErr string
	summaries := make([]map[string]any, 0, len(results))
	for _, r := range results {
		summaries = append(summaries, r.summary)
		if r.ok {
			healthyCount++
		} else {
			failedCount++
			if firstErr == "" {
				firstErr = r.errMsg
			}
		}
	}
	comp.Details = map[string]any{
		"enabled_count": len(enabled),
		"healthy_count": healthyCount,
		"failed_count":  failedCount,
		"sources":       summaries,
	}
	switch {
	case failedCount == 0:
		comp.Status = types.HealthStatusHealthy
	case healthyCount == 0:
		comp.Status = types.HealthStatusDown
		comp.Message = firstErr
	default:
		comp.Status = types.HealthStatusDegraded
		comp.Message = firstErr
	}
	return comp
}
