package repository

import (
	"context"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// 任务149/A75：运营看板所需的聚合查询。
//
// 三条原则贯穿本文件：
//  1. **绝不返回对话正文**：所有 SELECT 只取计量列，不 join messages；
//  2. **时间窗必带**：所有查询都强制 since/until，避免全表扫；
//  3. **租户范围由调用方传入**：handler 负责把「调用者可见的租户集合」算好，
//     仓储不做权限判断——但正因为如此，SQL 里必须只认参数里的集合。

// OpsUserRow 是员工榜 / 单人画像的一行。
type OpsUserRow struct {
	UserID              string    `json:"user_id"`
	UserName            string    `json:"user_name"`
	TenantID            uint64    `json:"tenant_id"`
	DepartmentName      string    `json:"department_name"`
	ActiveDays          int64     `json:"active_days"`
	Calls               int64     `json:"calls"`
	InputTokens         int64     `json:"input_tokens"`
	OutputTokens        int64     `json:"output_tokens"`
	CacheReadTokens     int64     `json:"cache_read_tokens"`
	CacheCreationTokens int64     `json:"cache_creation_tokens"`
	CacheHitRate        float64   `json:"cache_hit_rate"`
	ImageCount          int64     `json:"image_count"`
	WebSearches         int64     `json:"web_searches"`
	EstimatedCostMicros int64     `json:"estimated_cost_micros"`
	ReasoningOnCalls    int64     `json:"reasoning_on_calls"`
	LastActiveAt        time.Time `json:"last_active_at"`
	TopScenes           string    `json:"top_scenes"` // "chat_rag,external_db"
	TopAgents           string    `json:"top_agents"` // "智能推理,公文助手"
}

// OpsActivityRow 是单人行为流水的一行（元数据，无正文）。
type OpsActivityRow struct {
	CreatedAt           time.Time `json:"created_at"`
	Scene               string    `json:"scene"`
	AgentName           string    `json:"agent_name"`
	ToolsUsed           string    `json:"tools_used"`
	ReasoningEffort     string    `json:"reasoning_effort"`
	Provider            string    `json:"provider"`
	Model               string    `json:"model"`
	ModelID             string    `json:"model_id"`
	PoolID              string    `json:"pool_id"`
	FailoverFromModelID string    `json:"failover_from_model_id"`
	InputTokens         int64     `json:"input_tokens"`
	OutputTokens        int64     `json:"output_tokens"`
	UnitCount           int64     `json:"unit_count"`
	DurationMS          int64     `json:"duration_ms"`
	EstimatedCostMicros int64     `json:"estimated_cost_micros"`
}

// OpsModelRow 是按真实模型/供应商统计的一行。
type OpsModelRow struct {
	ModelID             string  `json:"model_id"`
	Model               string  `json:"model"`
	Provider            string  `json:"provider"`
	ModelType           string  `json:"model_type"`
	Calls               int64   `json:"calls"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheHitRate        float64 `json:"cache_hit_rate"`
	FailoverInCalls     int64   `json:"failover_in_calls"`  // 作为「切到」目标出现
	FailoverOutCalls    int64   `json:"failover_out_calls"` // 作为「被切走」的源
	AvgDurationMS       float64 `json:"avg_duration_ms"`
	EstimatedCostMicros int64   `json:"estimated_cost_micros"`
}

// OpsOverview 是公司总览。
type OpsOverview struct {
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheHitRate        float64 `json:"cache_hit_rate"`
	ImageCount          int64   `json:"image_count"`
	VoiceSeconds        int64   `json:"voice_seconds"`
	ActiveUsers         int64   `json:"active_users"`
	EstimatedCostMicros int64   `json:"estimated_cost_micros"`
	FailoverCount       int64   `json:"failover_count"`
	TotalCalls          int64   `json:"total_calls"`
	AvgDurationMS       float64 `json:"avg_duration_ms"`
}

func calcCacheHitRate(cacheRead, input int64) float64 {
	if input <= 0 || cacheRead <= 0 {
		return 0
	}
	if cacheRead >= input {
		return 1.0
	}
	return float64(cacheRead) / float64(input)
}

// OpsRepository 是运营看板的数据访问。
type OpsRepository interface {
	Overview(ctx context.Context, tenantIDs []uint64, since, until time.Time) (*OpsOverview, error)
	Users(
		ctx context.Context, tenantIDs []uint64, since, until time.Time,
		limit int, orderBy string, search string, departmentTenantID uint64,
	) ([]*OpsUserRow, error)
	UserActivities(
		ctx context.Context, tenantIDs []uint64, userID string, since, until time.Time, limit int,
	) ([]*OpsActivityRow, error)
	Models(ctx context.Context, tenantIDs []uint64, since, until time.Time) ([]*OpsModelRow, error)
}

type opsRepository struct{ db *gorm.DB }

// NewOpsRepository builds the dashboard repository.
func NewOpsRepository(db *gorm.DB) OpsRepository { return &opsRepository{db: db} }

func (r *opsRepository) Overview(
	ctx context.Context, tenantIDs []uint64, since, until time.Time,
) (*OpsOverview, error) {
	out := &OpsOverview{}
	if len(tenantIDs) == 0 {
		return out, nil
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(SUM(input_tokens), 0),
  COALESCE(SUM(output_tokens), 0),
  COALESCE(SUM(cache_read_tokens), 0),
  COALESCE(SUM(cache_creation_tokens), 0),
  COALESCE(SUM(CASE WHEN scene = ? THEN unit_count ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN scene = ? THEN unit_count ELSE 0 END), 0),
  COUNT(DISTINCT NULLIF(user_id, '')),
  COALESCE(SUM(estimated_cost_micros), 0),
  COALESCE(SUM(CASE WHEN failover_from_model_id IS NOT NULL AND failover_from_model_id <> '' THEN 1 ELSE 0 END), 0),
  COUNT(*),
  COALESCE(AVG(NULLIF(duration_ms, 0)), 0)
FROM llm_usage
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ?`,
		types.SceneMarketingImage, types.SceneASRVoice, tenantIDs, since, until,
	).Row().Scan(
		&out.InputTokens, &out.OutputTokens, &out.CacheReadTokens, &out.CacheCreationTokens,
		&out.ImageCount, &out.VoiceSeconds, &out.ActiveUsers,
		&out.EstimatedCostMicros, &out.FailoverCount, &out.TotalCalls, &out.AvgDurationMS,
	)
	if err != nil {
		return nil, err
	}
	out.CacheHitRate = calcCacheHitRate(out.CacheReadTokens, out.InputTokens)
	return out, nil
}

func (r *opsRepository) Users(
	ctx context.Context, tenantIDs []uint64, since, until time.Time,
	limit int, orderBy string, search string, departmentTenantID uint64,
) ([]*OpsUserRow, error) {
	if len(tenantIDs) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	// orderBy 只允许白名单，避免把用户输入拼进 ORDER BY。
	order := "estimated_cost_micros DESC"
	switch orderBy {
	case "tokens":
		order = "tokens DESC"
	case "calls":
		order = "calls DESC"
	case "active":
		order = "active_days DESC"
	}

	q := `
SELECT
  user_id,
  MAX('') AS user_name,
  MAX(tenant_id) AS tenant_id,
  MAX('') AS department_name,
  COUNT(DISTINCT DATE(created_at)) AS active_days,
  COUNT(*) AS calls,
  COALESCE(SUM(input_tokens), 0) AS input_tokens,
  COALESCE(SUM(output_tokens), 0) AS output_tokens,
  COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens,
  COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation_tokens,
  COALESCE(SUM(CASE WHEN scene = ? THEN unit_count ELSE 0 END), 0) AS image_count,
  COALESCE(SUM(web_search_requests), 0) AS web_searches,
  COALESCE(SUM(estimated_cost_micros), 0) AS estimated_cost_micros,
  COALESCE(SUM(CASE WHEN reasoning_effort <> '' AND reasoning_effort <> 'off' THEN 1 ELSE 0 END), 0) AS reasoning_on_calls,
  COALESCE(SUM(input_tokens + output_tokens), 0) AS tokens,
  MAX(created_at) AS last_active_raw
FROM llm_usage
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ? AND user_id <> ''`
	args := []any{types.SceneMarketingImage, tenantIDs, since, until}
	if departmentTenantID != 0 {
		q += " AND tenant_id = ?"
		args = append(args, departmentTenantID)
	}
	if search != "" {
		// 只按 user_id 前缀匹配：姓名不在 llm_usage 里（隐私），
		// 由上层用用户表补名后再过滤。
		q += " AND user_id LIKE ?"
		args = append(args, search+"%")
	}
	q += " GROUP BY user_id ORDER BY " + order + " LIMIT ?"
	args = append(args, limit)

	type rawOpsUserRow struct {
		OpsUserRow
		LastActiveRaw string `gorm:"column:last_active_raw"`
	}
	var rawRows []rawOpsUserRow
	if err := r.db.WithContext(ctx).Raw(q, args...).Scan(&rawRows).Error; err != nil {
		return nil, err
	}
	rows := make([]*OpsUserRow, 0, len(rawRows))
	userIDs := make([]string, 0, len(rawRows))
	for i := range rawRows {
		rCopy := rawRows[i].OpsUserRow
		rCopy.CacheHitRate = calcCacheHitRate(rCopy.CacheReadTokens, rCopy.InputTokens)
		rCopy.LastActiveAt = parseOpsTimestamp(rawRows[i].LastActiveRaw)
		rows = append(rows, &rCopy)
		if rCopy.UserID != "" {
			userIDs = append(userIDs, rCopy.UserID)
		}
	}
	if len(userIDs) > 0 {
		topScenes, err := r.topColumnByUser(ctx, "scene", tenantIDs, userIDs, since, until, departmentTenantID, 3)
		if err != nil {
			return nil, err
		}
		topAgents, err := r.topColumnByUser(ctx, "agent_name", tenantIDs, userIDs, since, until, departmentTenantID, 3)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			row.TopScenes = topScenes[row.UserID]
			row.TopAgents = topAgents[row.UserID]
		}
	}
	return rows, nil
}

func parseOpsTimestamp(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (r *opsRepository) topColumnByUser(
	ctx context.Context,
	col string,
	tenantIDs []uint64,
	userIDs []string,
	since, until time.Time,
	departmentTenantID uint64,
	topN int,
) (map[string]string, error) {
	if col != "scene" && col != "agent_name" {
		return nil, nil
	}
	q := `
SELECT user_id, ` + col + ` AS val, COUNT(*) AS n
FROM llm_usage
WHERE tenant_id IN ? AND user_id IN ? AND created_at >= ? AND created_at <= ? AND ` + col + ` <> ''`
	args := []any{tenantIDs, userIDs, since, until}
	if departmentTenantID != 0 {
		q += " AND tenant_id = ?"
		args = append(args, departmentTenantID)
	}
	q += " GROUP BY user_id, " + col + " ORDER BY user_id, n DESC, " + col + " ASC"

	var pairs []struct {
		UserID string
		Val    string
		N      int64
	}
	if err := r.db.WithContext(ctx).Raw(q, args...).Scan(&pairs).Error; err != nil {
		return nil, err
	}
	grouped := make(map[string][]string, len(userIDs))
	for _, p := range pairs {
		v := strings.TrimSpace(p.Val)
		if v == "" || len(grouped[p.UserID]) >= topN {
			continue
		}
		grouped[p.UserID] = append(grouped[p.UserID], v)
	}
	out := make(map[string]string, len(grouped))
	for uid, vals := range grouped {
		out[uid] = strings.Join(vals, ",")
	}
	return out, nil
}

func (r *opsRepository) UserActivities(
	ctx context.Context, tenantIDs []uint64, userID string, since, until time.Time, limit int,
) ([]*OpsActivityRow, error) {
	if len(tenantIDs) == 0 || userID == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var rows []*OpsActivityRow
	err := r.db.WithContext(ctx).Raw(`
SELECT created_at, scene, agent_name, tools_used, reasoning_effort,
       provider, model, model_id, COALESCE(pool_id, '') AS pool_id,
       COALESCE(failover_from_model_id, '') AS failover_from_model_id,
       input_tokens, output_tokens, unit_count, duration_ms, estimated_cost_micros
FROM llm_usage
WHERE tenant_id IN ? AND user_id = ? AND created_at >= ? AND created_at <= ?
ORDER BY created_at DESC
LIMIT ?`, tenantIDs, userID, since, until, limit).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *opsRepository) Models(
	ctx context.Context, tenantIDs []uint64, since, until time.Time,
) ([]*OpsModelRow, error) {
	if len(tenantIDs) == 0 {
		return nil, nil
	}
	var rows []*OpsModelRow
	err := r.db.WithContext(ctx).Raw(`
SELECT
  COALESCE(model_id, '') AS model_id,
  COALESCE(model, '') AS model,
  COALESCE(provider, '') AS provider,
  COALESCE(model_type, '') AS model_type,
  COUNT(*) AS calls,
  COALESCE(SUM(input_tokens), 0) AS input_tokens,
  COALESCE(SUM(output_tokens), 0) AS output_tokens,
  COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens,
  COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation_tokens,
  COALESCE(SUM(CASE WHEN failover_from_model_id IS NOT NULL AND failover_from_model_id <> '' THEN 1 ELSE 0 END), 0) AS failover_in_calls,
  0 AS failover_out_calls,
  COALESCE(AVG(NULLIF(duration_ms, 0)), 0) AS avg_duration_ms,
  COALESCE(SUM(estimated_cost_micros), 0) AS estimated_cost_micros
FROM llm_usage
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ?
GROUP BY model_id, model, provider, model_type
ORDER BY calls DESC`, tenantIDs, since, until).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		row.CacheHitRate = calcCacheHitRate(row.CacheReadTokens, row.InputTokens)
	}
	// failover_out：某个 model_id 作为「被切走」的源出现了几次。
	out, err := r.failoverOutCounts(ctx, tenantIDs, since, until)
	if err != nil {
		return nil, err
	}
	assigned := make(map[string]bool, len(out))
	for _, row := range rows {
		if row.ModelID == "" || assigned[row.ModelID] {
			continue
		}
		if cnt := out[row.ModelID]; cnt > 0 {
			row.FailoverOutCalls = cnt
			assigned[row.ModelID] = true
		}
	}
	// 仅出现在 failover_from_model_id 而本窗内 0 次直接记录的源渠道，也须在模型表中可见。
	var missingIDs []string
	for modelID := range out {
		if !assigned[modelID] {
			missingIDs = append(missingIDs, modelID)
		}
	}
	if len(missingIDs) > 0 {
		modelMeta := make(map[string]*types.Model, len(missingIDs))
		var models []*types.Model
		if mErr := r.db.WithContext(ctx).
			Where("id IN ? AND deleted_at IS NULL", missingIDs).
			Find(&models).Error; mErr == nil {
			for _, m := range models {
				modelMeta[m.ID] = m
			}
		}
		for _, modelID := range missingIDs {
			synth := &OpsModelRow{
				ModelID:          modelID,
				Model:            modelID,
				FailoverOutCalls: out[modelID],
			}
			if m := modelMeta[modelID]; m != nil {
				if um := m.EffectiveUpstreamModel(); um != "" {
					synth.Model = um
				}
				synth.Provider = m.Parameters.Provider
				synth.ModelType = string(m.Type)
			}
			rows = append(rows, synth)
		}
	}
	return rows, nil
}

func (r *opsRepository) failoverOutCounts(
	ctx context.Context, tenantIDs []uint64, since, until time.Time,
) (map[string]int64, error) {
	var rows []struct {
		ModelID string
		N       int64
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT failover_from_model_id AS model_id, COUNT(*) AS n
FROM llm_usage
WHERE tenant_id IN ? AND created_at >= ? AND created_at <= ?
  AND failover_from_model_id IS NOT NULL AND failover_from_model_id <> ''
GROUP BY failover_from_model_id`, tenantIDs, since, until).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, row := range rows {
		out[row.ModelID] = row.N
	}
	return out, nil
}
