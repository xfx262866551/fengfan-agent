package handler

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// HealthOverviewHandler exposes /system/health-overview and /system/health-overview/probe
// strictly to company root admins / system admins (任务160/A86).
type HealthOverviewHandler struct {
	svc    *service.HealthOverviewService
	orgSvc interfaces.OrgStructureService
}

// NewHealthOverviewHandler constructs HealthOverviewHandler.
func NewHealthOverviewHandler(
	svc *service.HealthOverviewService,
	orgSvc interfaces.OrgStructureService,
) *HealthOverviewHandler {
	return &HealthOverviewHandler{svc: svc, orgSvc: orgSvc}
}

// GetHealthOverview godoc
// @Summary      平台健康体检概览
// @Description  一次读取各子系统的最近状态（不主动打上游探测）。
// @Tags         平台健康
// @Produce      json
// @Success      200 {object} handler.DataResponse{data=types.HealthOverview}
// @Security     Bearer
// @x-agent      {"id":"health.overview","risk":"read","max_items":50}
// @x-agent-hint "Overall platform health and per-subsystem status with latencies. Company admins only. Reads cached status; use health.probe to check live."
// @Router       /system/health-overview [get]
func (h *HealthOverviewHandler) GetHealthOverview(c *gin.Context) {
	h.handleProbe(c)
}

// ProbeHealthOverview godoc
// @Summary      平台健康体检探活
// @Description  主动探测各子系统（会打上游），返回最新状态。
// @Tags         平台健康
// @Accept       json
// @Produce      json
// @Success      200 {object} handler.DataResponse{data=types.HealthOverview}
// @Security     Bearer
// @x-agent      {"id":"health.probe","risk":"probe"}
// @x-agent-hint "Runs a live probe against each subsystem and returns the fresh status. Does real work and costs time; do not call in a loop."
// @Router       /system/health-overview/probe [post]
func (h *HealthOverviewHandler) ProbeHealthOverview(c *gin.Context) {
	h.handleProbe(c)
}

func (h *HealthOverviewHandler) handleProbe(c *gin.Context) {
	if h == nil || h.svc == nil {
		c.Error(apperrors.NewInternalServerError("health overview service unavailable"))
		return
	}
	ctx := c.Request.Context()
	if !callerIsCompanyAdmin(ctx, h.orgSvc) {
		c.Error(apperrors.NewForbiddenError("仅公司管理员可查看平台健康体检面板"))
		return
	}
	caller := types.CallerFromContext(ctx)
	overview, err := h.svc.Probe(ctx, caller.TenantID)
	if err != nil {
		c.Error(apperrors.NewInternalServerError("failed to probe platform health"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    overview,
	})
}
