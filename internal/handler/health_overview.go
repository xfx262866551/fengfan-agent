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

// GetHealthOverview handles GET /api/v1/system/health-overview.
func (h *HealthOverviewHandler) GetHealthOverview(c *gin.Context) {
	h.handleProbe(c)
}

// ProbeHealthOverview handles POST /api/v1/system/health-overview/probe.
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
