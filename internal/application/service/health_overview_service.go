package service

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const defaultHealthProbeTimeout = 2500 * time.Millisecond

var (
	healthURLCredRe     = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s:@]+):([^/\s@]+)@`)
	healthAuthHeaderRe  = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]+`)
	healthKeyValueSecRe = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|api_key|apikey|access_key|secret_key|app_secret|encrypt_key|encoding_aes_key|dsn|authorization)\s*([=:])\s*([^\s,;'"` + "`" + `]+)`)
	healthPrefixedTokRe = regexp.MustCompile(`\b(?:sk|pk|rk|ghp|xoxb|xoxp|eyJ)[A-Za-z0-9._-]{6,}\b`)
)

// SanitizeHealthError strips URL credentials, key=value passwords/tokens, Bearer headers,
// and API key prefixes so diagnostics can be safely shown in /platform/health (任务160/A86).
func SanitizeHealthError(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = healthURLCredRe.ReplaceAllString(s, "${1}***:***@")
	s = healthAuthHeaderRe.ReplaceAllString(s, "${1} ***")
	s = healthKeyValueSecRe.ReplaceAllString(s, "${1}${2}***")
	s = healthPrefixedTokRe.ReplaceAllString(s, "***")
	runes := []rune(s)
	if len(runes) > 200 {
		s = string(runes[:200]) + "..."
	}
	return s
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
	}
	return s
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
	run(3, s.probeDocParser)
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

func (s *HealthOverviewService) probeVectorStore(ctx context.Context, tenantID uint64) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "vector_store",
		Name:      "Vector Engine",
		CheckedAt: now,
	}
	driver := strings.ToLower(strings.TrimSpace(os.Getenv("RETRIEVE_DRIVER")))
	var stores []*types.VectorStore
	if s.vectorStoreRepo != nil && tenantID > 0 {
		if rows, err := s.vectorStoreRepo.List(ctx, tenantID); err == nil {
			stores = rows
		}
	}

	comp.Details = map[string]any{
		"driver":      driver,
		"store_count": len(stores),
	}

	start := time.Now()
	if len(stores) > 0 && s.vectorStoreSvc != nil {
		healthyCount := 0
		var lastErr string
		for _, st := range stores {
			if st == nil {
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

	if driver == "" {
		comp.Status = types.HealthStatusUnconfigured
		comp.Message = "RETRIEVE_DRIVER not set"
		return comp
	}
	if driver == "postgres" || driver == "paradedb" || driver == "pgvector" || driver == "sqlite" {
		if s.db == nil {
			comp.Status = types.HealthStatusDown
			comp.Message = "backing database unavailable"
			return comp
		}
		sqlDB, err := s.db.DB()
		if err != nil {
			comp.Status = types.HealthStatusDown
			comp.Message = SanitizeHealthError(err.Error())
			return comp
		}
		err = sqlDB.PingContext(ctx)
		comp.LatencyMs = time.Since(start).Milliseconds()
		if err != nil {
			comp.Status = types.HealthStatusDown
			comp.Message = SanitizeHealthError(err.Error())
			return comp
		}
		comp.Status = types.HealthStatusHealthy
		return comp
	}

	comp.Status = types.HealthStatusDegraded
	comp.Message = "remote vector store unverified"
	return comp
}

func (s *HealthOverviewService) probeDocParser(ctx context.Context) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "doc_parser",
		Name:      "Document Parser",
		CheckedAt: now,
	}
	docReaderAddr := strings.TrimSpace(os.Getenv("DOCREADER_ADDR"))
	mineruEndpoint := strings.TrimSpace(os.Getenv("MINERU_ENDPOINT"))
	start := time.Now()
	if s.docReader != nil {
		connected := s.docReader.IsConnected()
		comp.LatencyMs = time.Since(start).Milliseconds()
		comp.Details = map[string]any{
			"docreader_configured": docReaderAddr != "",
			"mineru_configured":    mineruEndpoint != "",
			"connected":            connected,
		}
		if connected {
			comp.Status = types.HealthStatusHealthy
		} else {
			comp.Status = types.HealthStatusDegraded
			comp.Message = "docreader disconnected"
		}
		return comp
	}
	if docReaderAddr == "" && mineruEndpoint == "" {
		comp.Status = types.HealthStatusUnconfigured
		comp.Message = "docreader and mineru not configured"
		return comp
	}
	if strings.HasPrefix(docReaderAddr, "http://") || strings.HasPrefix(docReaderAddr, "https://") {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, docReaderAddr, nil)
		if err == nil {
			cfg := utils.DefaultSSRFSafeHTTPClientConfig()
			cfg.Timeout = s.probeTimeout
			resp, err := utils.NewSSRFSafeHTTPClient(cfg).Do(req)
			comp.LatencyMs = time.Since(start).Milliseconds()
			if err != nil {
				comp.Status = types.HealthStatusDown
				comp.Message = SanitizeHealthError(err.Error())
				return comp
			}
			_ = resp.Body.Close()
			comp.Status = types.HealthStatusHealthy
			return comp
		}
	}
	comp.Status = types.HealthStatusDegraded
	comp.Message = "docreader client unattached"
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
	var allMemberIDs []string
	var grouped []poolMembers
	for _, p := range enabledPools {
		ms, mErr := s.poolRepo.Members(ctx, p.ID)
		if mErr != nil {
			continue
		}
		var active []*types.ModelPoolMember
		for _, m := range ms {
			if m != nil && m.Enabled {
				active = append(active, m)
				allMemberIDs = append(allMemberIDs, m.ID)
			}
		}
		grouped = append(grouped, poolMembers{pool: p, members: active})
	}

	var snapshot map[string]pool.Health
	if s.poolHealth != nil && len(allMemberIDs) > 0 {
		snapshot = s.poolHealth.Snapshot(ctx, allMemberIDs)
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
			h := snapshot[m.ID]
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

func (s *HealthOverviewService) probeIMChannels(ctx context.Context) types.HealthComponent {
	now := time.Now().UTC()
	comp := types.HealthComponent{
		Key:       "im_channels",
		Name:      "IM Channels",
		CheckedAt: now,
	}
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
			Find(&rows).Error; err == nil {
			for _, r := range rows {
				plat := strings.ToLower(strings.TrimSpace(r.Platform))
				if _, ok := counts[plat]; !ok {
					continue
				}
				counts[plat]++
				var creds map[string]any
				if len(r.Credentials) > 0 && json.Unmarshal([]byte(r.Credentials), &creds) == nil && len(creds) > 0 {
					configuredByDB[plat] = true
				}
			}
		}
	}

	envConfigured := map[string]bool{
		types.IMApprovalChannelDingTalk: firstNonEmptyStr(
			os.Getenv("DINGTALK_APPROVAL_CALLBACK_SECRET"),
			os.Getenv("DINGTALK_APP_SECRET"),
			os.Getenv("DINGTALK_SSO_CLIENT_SECRET"),
		) != "",
		types.IMApprovalChannelFeishu: firstNonEmptyStr(
			os.Getenv("FEISHU_VERIFICATION_TOKEN"),
			os.Getenv("FEISHU_ENCRYPT_KEY"),
		) != "",
		types.IMApprovalChannelWeCom: strings.TrimSpace(os.Getenv("WECOM_TOKEN")) != "" &&
			strings.TrimSpace(os.Getenv("WECOM_ENCODING_AES_KEY")) != "",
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
		if isCfg || counts[plat] > 0 {
			anyConfigured = true
		}
		totalEnabled += counts[plat]
		platforms = append(platforms, map[string]any{
			"platform":         plat,
			"configured":       isCfg,
			"enabled_channels": counts[plat],
		})
	}

	comp.Details = map[string]any{
		"enabled_count": totalEnabled,
		"platforms":     platforms,
	}
	if anyConfigured {
		comp.Status = types.HealthStatusHealthy
	} else {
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
	if s.externalDSRepo == nil || tenantID == 0 {
		comp.Status = types.HealthStatusUnconfigured
		return comp
	}
	rows, err := s.externalDSRepo.List(ctx, tenantID)
	if err != nil {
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
					errMsg = SanitizeHealthError(openErr.Error())
				} else {
					if pingErr := sqlDB.PingContext(ctx); pingErr != nil {
						st = types.HealthStatusDown
						errMsg = SanitizeHealthError(pingErr.Error())
					}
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
