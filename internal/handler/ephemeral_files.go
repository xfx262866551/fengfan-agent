package handler

import (
	"io"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/gin-gonic/gin"
)

// EphemeralFileHandler 会话级临时文件问答 API（tasks.md 任务15 / A20）：
// 上传解析（不入知识库索引）+ 会话文件列表。问答时由 chat pipeline 注入上下文。
type EphemeralFileHandler struct {
	svc *service.EphemeralFileService
}

// NewEphemeralFileHandler constructs the handler.
func NewEphemeralFileHandler(svc *service.EphemeralFileService) *EphemeralFileHandler {
	return &EphemeralFileHandler{svc: svc}
}

// Upload godoc
// @Summary      会话临时文件上传
// @Description  上传文件→docreader 解析为文本（不写知识库/向量库）；返回文件元数据
// @Tags         临时文件
// @Accept       multipart/form-data
// @Produce      json
// @Param        id          path  string true  "空间ID"
// @Param        session_id  path  string true  "会话ID"
// @Param        file        formData file true "文件"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/sessions/{session_id}/files [post]
func (h *EphemeralFileHandler) Upload(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(400, apperrors.NewBadRequestError("file is required"))
		return
	}
	opened, err := fileHeader.Open()
	if err != nil {
		c.JSON(400, apperrors.NewBadRequestError("failed to open uploaded file"))
		return
	}
	defer opened.Close()
	// 先按 20MB 上限截断读取，服务层再做最终校验（避免大文件占满内存）
	raw, err := io.ReadAll(io.LimitReader(opened, 20<<20+1))
	if err != nil {
		c.JSON(500, apperrors.NewInternalServerError("failed to read uploaded file"))
		return
	}
	caller := callerFromContext(c)
	file, err := h.svc.Upload(
		c.Request.Context(), caller.TenantID, caller.UserID,
		c.Param("session_id"), fileHeader.Filename, raw,
	)
	if err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"file": gin.H{
			"id":           file.ID,
			"file_name":    file.FileName,
			"parse_status": file.ParseStatus,
			"expires_at":   file.ExpiresAt,
		},
	})
}

// List godoc
// @Summary      会话临时文件列表
// @Description  返回指定会话的临时文件元数据（不含正文）
// @Tags         临时文件
// @Produce      json
// @Param        id          path string true "空间ID"
// @Param        session_id  path string true "会话ID"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/sessions/{session_id}/files [get]
func (h *EphemeralFileHandler) List(c *gin.Context) {
	caller := callerFromContext(c)
	files, err := h.svc.ListBySession(c.Request.Context(), caller.TenantID, caller.UserID, c.Param("session_id"))
	if err != nil {
		c.JSON(500, apperrors.NewInternalServerError("failed to list session files"))
		return
	}
	items := make([]gin.H, 0, len(files))
	for _, f := range files {
		items = append(items, gin.H{
			"id":           f.ID,
			"file_name":    f.FileName,
			"parse_status": f.ParseStatus,
			"expires_at":   f.ExpiresAt,
			"created_at":   f.CreatedAt,
		})
	}
	c.JSON(200, gin.H{"success": true, "files": items})
}
