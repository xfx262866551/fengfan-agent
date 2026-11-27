package handler

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// OperationsStatsHandler 运营统计报表 API（任务18/19/21）：
// 租户总量聚合 + 部门维度归因。
type OperationsStatsHandler struct {
	usageRepo    interfaces.LLMUsageRepository
	noAnswerRepo interfaces.NoAnswerRecordRepository
	departments  *service.UsageDepartmentService
}

// NewOperationsStatsHandler constructs the handler.
func NewOperationsStatsHandler(
	usageRepo interfaces.LLMUsageRepository,
	noAnswerRepo interfaces.NoAnswerRecordRepository,
	departments *service.UsageDepartmentService,
) *OperationsStatsHandler {
	return &OperationsStatsHandler{
		usageRepo: usageRepo, noAnswerRepo: noAnswerRepo, departments: departments,
	}
}

// opsStatsResponse 运营统计响应体。
type opsStatsResponse struct {
	Success             bool             `json:"success"`
	Period              string           `json:"period"`
	InputTokens         int64            `json:"input_tokens"`
	OutputTokens        int64            `json:"output_tokens"`
	CacheReadTokens     int64            `json:"cache_read_tokens"`
	CacheCreationTokens int64            `json:"cache_creation_tokens"`
	CacheHitRate        float64          `json:"cache_hit_rate"`
	WebSearchRequests   int64            `json:"web_search_requests"`
	NoAnswerCounts      map[string]int64 `json:"no_answer_counts"`
	TotalNoAnswer       int64            `json:"total_no_answer"`
}

// parseDays 解析 days 查询参数（1-365，默认 30）。
func parseDays(c *gin.Context) (int, bool) {
	raw := c.Query("days")
	if raw == "" {
		return 30, true
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 1 || parsed > 365 {
		c.JSON(400, apperrors.NewBadRequestError("days must be an integer between 1 and 365"))
		return 0, false
	}
	return parsed, true
}

// GetStats godoc
// @Summary      运营统计（按租户聚合）
// @Description  返回时间窗内的 token 计量、服务端搜索次数、无答案记录按原因分布。
// @Tags         运营统计
// @Produce      json
// @Param        id    path  string true  "空间ID"
// @Param        days  query int    false "统计天数（1-365，默认 30）"
// @Success      200 {object} opsStatsResponse
// @Failure      500 {object} errors.AppError
// @Router       /tenants/{id}/operations/stats [get]
func (h *OperationsStatsHandler) GetStats(c *gin.Context) {
	days, ok := parseDays(c)
	if !ok {
		return
	}
	until := time.Now()
	since := until.AddDate(0, 0, -days)

	tenantID := callerFromContext(c).TenantID
	input, output, search, err := h.usageRepo.AggregateByTenant(
		c.Request.Context(), tenantID, since, until)
	if err != nil {
		c.JSON(500, apperrors.NewInternalServerError("failed to aggregate usage"))
		return
	}
	noAnswerCounts, err := h.noAnswerRepo.CountByReason(c.Request.Context(), tenantID, since)
	if err != nil {
		c.JSON(500, apperrors.NewInternalServerError("failed to aggregate no-answer"))
		return
	}
	total := int64(0)
	for _, v := range noAnswerCounts {
		total += v
	}
	var cacheRead, cacheCreation int64
	if cacheAgg, ok := h.usageRepo.(interface {
		AggregateCacheByTenant(ctx context.Context, tenantID uint64, since, until time.Time) (int64, int64, error)
	}); ok {
		if r, w, cErr := cacheAgg.AggregateCacheByTenant(c.Request.Context(), tenantID, since, until); cErr == nil {
			cacheRead, cacheCreation = r, w
		} else {
			// 缓存聚合并非所有实现都支持，但失败必须可见：静默吞错会把
			// "0 缓存命中" 的假象当成真实报表数据。
			logger.Warnf(c.Request.Context(),
				"[OpsStats] aggregate cache usage failed, cache fields reported as 0: tenant=%d err=%v",
				tenantID, cErr)
		}
	}
	var cacheHitRate float64
	if input > 0 && cacheRead > 0 {
		if cacheRead >= input {
			cacheHitRate = 1.0
		} else {
			cacheHitRate = float64(cacheRead) / float64(input)
		}
	}
	c.JSON(200, opsStatsResponse{
		Success:             true,
		Period:              fmt.Sprintf("%dd", days),
		InputTokens:         input,
		OutputTokens:        output,
		CacheReadTokens:     cacheRead,
		CacheCreationTokens: cacheCreation,
		CacheHitRate:        cacheHitRate,
		WebSearchRequests:   search,
		NoAnswerCounts:      noAnswerCounts,
		TotalNoAnswer:       total,
	})
}

// GetDepartmentStats godoc
// @Summary      运营统计（按部门维度）
// @Description  把 llm_usage 按部门子租户分组汇总；根部门置顶，无用量部门补 0 行。
// @Tags         运营统计
// @Produce      json
// @Param        id    path  string true  "空间ID（企业主租户）"
// @Param        days  query int    false "统计天数（1-365，默认 30）"
// @Success      200 {object} service.DepartmentUsageReport
// @Router       /tenants/{id}/operations/departments [get]
func (h *OperationsStatsHandler) GetDepartmentStats(c *gin.Context) {
	days, ok := parseDays(c)
	if !ok {
		return
	}
	until := time.Now()
	since := until.AddDate(0, 0, -days)
	tenantID := callerFromContext(c).TenantID

	report, err := h.departments.ByDepartment(
		c.Request.Context(), tenantID, since, until, fmt.Sprintf("%dd", days))
	if err != nil {
		c.JSON(500, apperrors.NewInternalServerError("failed to aggregate department usage"))
		return
	}
	c.JSON(200, gin.H{"success": true, "report": report})
}
