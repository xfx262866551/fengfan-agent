package handler

import (
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/gin-gonic/gin"
)

// MemoryArbitrationHandler 用户长期记忆的写入/确认/查询/删除 API（A14）。
// 作用域：调用者本人（user_memory_entries 按 user_id 分区）。
type MemoryArbitrationHandler struct {
	svc *service.MemoryArbitrationService
}

// NewMemoryArbitrationHandler constructs the handler.
func NewMemoryArbitrationHandler(svc *service.MemoryArbitrationService) *MemoryArbitrationHandler {
	return &MemoryArbitrationHandler{svc: svc}
}

// List godoc
// @Summary      我的记忆条目
// @Description  返回调用者已确认的长期记忆
// @Tags         记忆
// @Produce      json
// @Param        id  path string true "空间ID" extensions(x-agent=workspace_id)
// @Success      200 {object} handler.MemoriesEnvelope
// @Security     Bearer
// @x-agent      {"id":"memory.list","risk":"read","max_items":100}
// @x-agent-hint "The caller’s own confirmed long-term memories. Personal to the signed-in user; nobody else sees them."
// @Router       /tenants/{id}/memories [get]
func (h *MemoryArbitrationHandler) List(c *gin.Context) {
	caller := callerFromContext(c)
	memories, err := h.svc.ListMemories(c.Request.Context(), caller.UserID)
	if err != nil {
		c.JSON(500, apperrors.NewInternalServerError("failed to list memories"))
		return
	}
	c.JSON(200, gin.H{"success": true, "memories": memories})
}

// Put godoc
// @Summary      写入/确认记忆
// @Description  无冲突直接写入；与既有记忆冲突时返回 409 + 冲突详情，
// @Description  用户确认后带 confirmed=true 重放即覆盖。
// @Tags         记忆
// @Accept       json
// @Produce      json
// @Param        id    path string true "空间ID" extensions(x-agent=workspace_id)
// @Param        key   path string true "记忆主题" extensions(x-agent=memory_key)
// @Param        body  body   object true "{value: string, confirmed: bool, source?: string}"
// @Success      200 {object} handler.SuccessResponse
// @Failure      409 {object} map[string]any
// @Security     Bearer
// @Router       /tenants/{id}/memories/{key} [put]
//
// 任务192/A103：记忆写入**刻意不纳入操作目录**。个人长期记忆是「我是谁」的
// 事实，一旦能被对话批量改写，纠正成本极高且难以审计；写入保留在设置页由
// 用户显式操作。目录只提供 memory.list 供助手读取上下文。
func (h *MemoryArbitrationHandler) Put(c *gin.Context) {
	var body struct {
		Value     string `json:"value" binding:"required"`
		Confirmed bool   `json:"confirmed"`
		Source    string `json:"source"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	caller := callerFromContext(c)
	key := c.Param("key")
	ctx := c.Request.Context()

	// 未显式确认时先做冲突检测：冲突 → 409 交用户确认（A14 仲裁语义）
	if !body.Confirmed {
		conflict, err := h.svc.DetectConflict(ctx, caller.UserID, key, body.Value)
		if err != nil {
			c.JSON(500, apperrors.NewInternalServerError("failed to check memory conflict"))
			return
		}
		if conflict != nil {
			c.JSON(409, gin.H{"success": false, "conflict": conflict})
			return
		}
	}
	source := body.Source
	if source == "" {
		source = "conversation"
	}
	if err := h.svc.ConfirmWrite(ctx, caller.UserID, key, body.Value, source); err != nil {
		c.JSON(500, apperrors.NewInternalServerError("failed to write memory"))
		return
	}
	c.JSON(200, gin.H{"success": true})
}

// Delete godoc
// @Summary      删除记忆
// @Description  软删调用者的一条记忆（可恢复）
// @Tags         记忆
// @Param        id   path string true "空间ID"
// @Param        key  path string true "记忆主题"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/memories/{key} [delete]
func (h *MemoryArbitrationHandler) Delete(c *gin.Context) {
	caller := callerFromContext(c)
	if err := h.svc.DeleteMemory(c.Request.Context(), caller.UserID, c.Param("key")); err != nil {
		c.JSON(500, apperrors.NewInternalServerError("failed to delete memory"))
		return
	}
	c.JSON(200, gin.H{"success": true})
}
