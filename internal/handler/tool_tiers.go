package handler

import (
	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/gin-gonic/gin"
)

// ToolTierHandler 暴露工具分级目录（任务22 / A13）：编辑器据此按级展示与开关。
type ToolTierHandler struct{}

// NewToolTierHandler constructs the handler.
func NewToolTierHandler() *ToolTierHandler { return &ToolTierHandler{} }

// Catalog godoc
// @Summary      工具分级目录
// @Description  返回 read/write 两级的工具清单，供场景开关与编辑器展示
// @Tags         企业平台
// @Produce      json
// @Success      200 {object} map[string]any
// @Router       /tool-tiers [get]
func (h *ToolTierHandler) Catalog(c *gin.Context) {
	summary := tools.TierSummary()
	tiers := []gin.H{
		{ "tier": string(tools.ToolTierRead), "tools": summary[tools.ToolTierRead] },
		{ "tier": string(tools.ToolTierWrite), "tools": summary[tools.ToolTierWrite] },
	}
	c.JSON(200, gin.H{
		"success": true,
		"tiers":   tiers,
		// 未列出的工具按 write 处理（fail-safe），见 tools.ToolTierOf。
		"default_tier": string(tools.ToolTierWrite),
	})
}