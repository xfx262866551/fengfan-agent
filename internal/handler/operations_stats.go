package handler

import (
	"strconv"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// OperationsStatsHandler 运营统计报表 API（tasks.md 任务18 / A18 判定面）：
// 聚合 llm_usage 与 no_answer_records，按调用者租户输出时间窗内的
// token 计量、搜索次数与无答案分布。授权：租户 Admin（路由层 RBAC + 此处只取身份）。
type OperationsStatsHandler struct {
	usageRepo    interfaces.LLMUsageRepository
	noAnswerRepo interfaces.NoAnswerRecordRepository
}

// NewOperationsStatsHandler constructs the handler.
func NewOperationsStatsHandler(
	usageRepo interfaces.LLMUsageRepository,
	noAnswerRepo interfaces.NoAnswerRecordRepository,
) *OperationsStatsHandler {
	return &OperationsStatsHandler{usageRepo: usageRepo, noAnswerRepo: noAnswerRepo}
}

// opsStatsResponse 运营统计响应体。
type opsStatsResponse struct {
	Success           bool             `json:"success"`
	Period            string           `json:"period"`
	InputTokens       int64            `json:"input_tokens"`
	OutputTokens      int64            `json:"output_tokens"`
	WebSearchRequests int64            `json:"web_search_requests"`
	NoAnswerCounts    map[string]int64 `json:"no_answer_counts"`
	TotalNoAnswer     int64            `json:"total_no_answer"`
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
	days := 30
	if d := c.Query("days"); d != "" {
		parsed, err := strconv.Atoi(d)
		if err != nil || parsed < 1 || parsed > 365 {
			c.JSON(400, apperrors.NewBadRequestError("days must be an integer between 1 and 365"))
			return
		}
		days = parsed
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
	c.JSON(200, opsStatsResponse{
		Success:           true,
		Period:            strconv.Itoa(days) + "d",
		InputTokens:       input,
		OutputTokens:      output,
		WebSearchRequests: search,
		NoAnswerCounts:    noAnswerCounts,
		TotalNoAnswer:     total,
	})
}
