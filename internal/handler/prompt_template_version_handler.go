package handler

import (
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type promptTemplateVersionResponse struct {
	*types.PromptTemplateVersionEntity
	Variables []string `json:"variables"`
}

func (h *PromptTemplateHandler) ListPromptTemplateVersions(c *gin.Context) {
	before, limit := 0, 20
	for key, target := range map[string]*int{"before_version": &before, "limit": &limit} {
		if raw, present := c.GetQuery(key); present {
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 || (key == "limit" && n > 100) {
				writePromptTemplateError(c, apperrors.NewBadRequestError("版本分页参数无效"))
				return
			}
			*target = n
		}
	}
	result, err := h.svc.ListVersions(c.Request.Context(), types.CallerFromContext(c.Request.Context()),
		c.Param("template_id"), before, limit)
	if mapPromptTemplateError(c, err) {
		return
	}
	versions := make([]promptTemplateVersionResponse, 0, len(result.Versions))
	for _, row := range result.Versions {
		variables := service.DecodePromptTemplateVariables(row.Variables)
		if variables == nil {
			variables = []string{}
		}
		versions = append(versions, promptTemplateVersionResponse{row, variables})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"template_id": result.TemplateID, "current_version": result.CurrentVersion,
		"can_rollback": result.CanRollback, "has_more": result.HasMore,
		"next_before_version": result.NextBeforeVersion, "versions": versions,
	}})
}

func (h *PromptTemplateHandler) RollbackPromptTemplate(c *gin.Context) {
	version, err := strconv.Atoi(c.Param("version"))
	if err != nil || version <= 0 {
		writePromptTemplateError(c, apperrors.NewBadRequestError("目标版本必须是正整数"))
		return
	}
	var in struct {
		ExpectedVersion *int `json:"expected_version"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		writePromptTemplateError(c, apperrors.NewBadRequestError("请求参数格式错误"))
		return
	}
	row, err := h.svc.Rollback(c.Request.Context(), types.CallerFromContext(c.Request.Context()),
		c.Param("template_id"), version, in.ExpectedVersion)
	if mapPromptTemplateError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPromptTemplateResponse(row)})
}
