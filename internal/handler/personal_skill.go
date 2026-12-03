package handler

import (
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

// PersonalSkillHandler serves the pure-instruction skills a person authors for
// themselves (任务172/A67).
//
// There is no by-id cross-user surface on purpose: every method resolves the
// owner from the authenticated context, so "somebody else's skill" and "no such
// skill" are the same 404. A handler that accepted a tenant or user parameter
// would be the one place that could break that.
type PersonalSkillHandler struct {
	// 收接口：测试里嵌进来的是一个 stub，按具体类型接它塞不进去。
	// 容器侧用显式适配 Invoke 把 *service.PersonalSkillService 交进来
	// （见 container.go 的 WithPersonalSkillHandlerAdapter）。
	service service.PersonalSkillReader
}

// NewPersonalSkillHandler builds the handler.
func NewPersonalSkillHandler(svc service.PersonalSkillReader) *PersonalSkillHandler {
	return &PersonalSkillHandler{service: svc}
}

// PersonalSkillRequest is the write body. Visibility fields are absent: they
// come from the token, and accepting them here would let a caller author a
// skill under another identity.
type PersonalSkillRequest struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Instructions string `json:"instructions"`
}

// PersonalSkillResponse is what the frontend reads back. It is the row minus
// the ownership columns, which the frontend has no business seeing.
type PersonalSkillResponse struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Instructions string `json:"instructions"`
	Enabled      bool   `json:"enabled"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

func toPersonalSkillResponse(row *types.PersonalSkill) PersonalSkillResponse {
	return PersonalSkillResponse{
		ID:           row.ID,
		Name:         row.Name,
		Description:  row.Description,
		Instructions: row.Instructions,
		Enabled:      row.Enabled,
		CreatedAt:    row.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:    row.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

// writeError maps the service's sentinels onto HTTP. A not-found is 404 whether
// the row is missing or belongs to someone else, which is the whole point.
func (h *PersonalSkillHandler) writeError(c *gin.Context, err error) {
	ctx := c.Request.Context()
	switch err {
	case service.ErrPersonalSkillNotFound:
		c.Error(errors.NewNotFoundError("Personal skill not found"))
	case service.ErrPersonalSkillNameTaken:
		c.Error(errors.NewConflictError("Personal skill name is already taken"))
	case service.ErrPersonalSkillLimitReached:
		c.Error(errors.NewBadRequestError("Personal skill limit reached"))
	default:
		if appErr, ok := err.(*errors.AppError); ok {
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(errors.NewInternalServerError("Failed to handle personal skill"))
	}
}

// ListPersonalSkills godoc
// @Summary      我的个人技能列表
// @Description  返回当前登录用户自己名下的纯指令型个人技能（含已停用），仅本人可见
// @Tags         PersonalSkills
// @Produce      json
// @Success      200  {array}   handler.PersonalSkillResponse
// @Security     ApiKeyAuth
// @Router       /personal-skills [get]
// @Security     Bearer
func (h *PersonalSkillHandler) ListPersonalSkills(c *gin.Context) {
	rows, err := h.service.ListSkills(c.Request.Context())
	if err != nil {
		h.writeError(c, err)
		return
	}
	out := make([]PersonalSkillResponse, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, toPersonalSkillResponse(row))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// GetPersonalSkill godoc
// @Summary      我的单个个人技能
// @Description  按 ID 读取本人名下的一条个人技能；他人 ID 与不存在的 ID 同为 404
// @Tags         PersonalSkills
// @Produce      json
// @Param        id   path      string  true  "个人技能 ID"
// @Success      200  {object}  handler.PersonalSkillResponse
// @Failure      404  {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Security     ApiKeyAuth
// @Router       /personal-skills/{id} [get]
// @Security     Bearer
func (h *PersonalSkillHandler) GetPersonalSkill(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	row, err := h.service.GetSkill(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPersonalSkillResponse(row)})
}

// CreatePersonalSkill godoc
// @Summary      新建个人技能
// @Description  新建一条纯指令型个人技能。name 须为小写 kebab-case 且不得与 16 个企业内置技能重名（409）；单人上限 50 条（400）
// @Tags         PersonalSkills
// @Accept       json
// @Produce      json
// @Param        request  body      handler.PersonalSkillRequest  true  "技能内容"
// @Success      201      {object}  handler.PersonalSkillResponse
// @Failure      400      {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Failure      409      {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Security     ApiKeyAuth
// @Router       /personal-skills [post]
// @Security     Bearer
func (h *PersonalSkillHandler) CreatePersonalSkill(c *gin.Context) {
	var req PersonalSkillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request parameters").WithDetails(err.Error()))
		return
	}
	row, err := h.service.CreateSkill(c.Request.Context(), service.PersonalSkillWrite{
		Name:         req.Name,
		Description:  req.Description,
		Instructions: req.Instructions,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": toPersonalSkillResponse(row)})
}

// UpdatePersonalSkill godoc
// @Summary      更新个人技能
// @Description  整体替换本人名下一条个人技能的三个文本字段
// @Tags         PersonalSkills
// @Accept       json
// @Produce      json
// @Param        id       path      string                        true  "个人技能 ID"
// @Param        request  body      handler.PersonalSkillRequest  true  "技能内容"
// @Success      200      {object}  handler.PersonalSkillResponse
// @Failure      400      {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Failure      404      {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Failure      409      {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Security     ApiKeyAuth
// @Router       /personal-skills/{id} [put]
// @Security     Bearer
func (h *PersonalSkillHandler) UpdatePersonalSkill(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var req PersonalSkillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request parameters").WithDetails(err.Error()))
		return
	}
	row, err := h.service.UpdateSkill(c.Request.Context(), id, service.PersonalSkillWrite{
		Name:         req.Name,
		Description:  req.Description,
		Instructions: req.Instructions,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPersonalSkillResponse(row)})
}

// PatchPersonalSkill godoc
// @Summary      启停个人技能
// @Description  只切换 enabled，不改文本。他人 ID 与不存在的 ID 同为 404
// @Tags         PersonalSkills
// @Accept       json
// @Produce      json
// @Param        id       path      string                     true  "个人技能 ID"
// @Param        request  body      object                     true  "{\"enabled\": true}"
// @Success      200      {object}  handler.PersonalSkillResponse
// @Failure      404      {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Security     ApiKeyAuth
// @Router       /personal-skills/{id} [patch]
// @Security     Bearer
func (h *PersonalSkillHandler) PatchPersonalSkill(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request parameters").WithDetails(err.Error()))
		return
	}
	if req.Enabled == nil {
		c.Error(errors.NewBadRequestError("enabled is required"))
		return
	}
	row, err := h.service.SetEnabled(c.Request.Context(), id, *req.Enabled)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPersonalSkillResponse(row)})
}

// DeletePersonalSkill godoc
// @Summary      删除个人技能
// @Description  软删除本人名下一条个人技能；他人 ID 与不存在的 ID 同为 404
// @Tags         PersonalSkills
// @Produce      json
// @Param        id   path      string  true  "个人技能 ID"
// @Success      200  {object}  map[string]bool
// @Failure      404  {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Security     ApiKeyAuth
// @Router       /personal-skills/{id} [delete]
// @Security     Bearer
func (h *PersonalSkillHandler) DeletePersonalSkill(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if err := h.service.DeleteSkill(c.Request.Context(), id); err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ImportPersonalSkillMarkdown godoc
// @Summary      粘贴 SKILL.md 解析
// @Description  解析一段 SKILL.md（YAML frontmatter + 正文），返回可编辑的三个字段，不落库
// @Tags         PersonalSkills
// @Accept       json
// @Produce      json
// @Param        request  body      object  true  "{\"markdown\": \"...\"}"
// @Success      200  {object}  handler.PersonalSkillRequest
// @Security     ApiKeyAuth
// @Router       /personal-skills/import [post]
// @Security     Bearer
func (h *PersonalSkillHandler) ImportPersonalSkillMarkdown(c *gin.Context) {
	var req struct {
		Markdown string `json:"markdown"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request parameters").WithDetails(err.Error()))
		return
	}
	parsed, err := h.service.ParseSkillMarkdown(c.Request.Context(), req.Markdown)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": PersonalSkillRequest{
			Name:         parsed.Name,
			Description:  parsed.Description,
			Instructions: parsed.Instructions,
		},
	})
}

// sanitizePersonalSkillID keeps a path id out of the logs verbatim. It is
// caller-supplied and only ever compared, but a log line is still a place a
// malformed id can show up.
func sanitizePersonalSkillID(id string) string {
	return secutils.SanitizeForLog(id)
}
