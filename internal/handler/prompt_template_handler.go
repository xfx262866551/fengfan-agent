package handler

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// PromptTemplateHandler 暴露三级提示词模板与首页场景卡接口（任务154/A80）。
//
// 权限不是路由层角色守卫能表达完的：同一个 POST 端点，公司级模板要公司管理员、
// 部门级要该部门管理员、个人级任何员工都行。所以路由只挂「已登录」下限，
// 真正的 403 由 service 按 scope 判定。
type PromptTemplateHandler struct {
	svc *service.PromptTemplateService
}

// NewPromptTemplateHandler 构造 handler。
func NewPromptTemplateHandler(svc *service.PromptTemplateService) *PromptTemplateHandler {
	return &PromptTemplateHandler{svc: svc}
}

func writePromptTemplateError(c *gin.Context, appErr *apperrors.AppError) {
	c.JSON(appErr.HTTPCode, gin.H{
		"success": false,
		"error": gin.H{
			"code":    appErr.Code,
			"message": i18n.Localize(c.Request.Context(), appErr.Message),
			"details": appErr.Details,
		},
	})
}

// mapPromptTemplateError 把 service 错误映射成 HTTP 状态。
// 403/401/404/409/400 各自的语义必须保留：前端靠这些码区分「没权限」「重名」与「不存在」。
func mapPromptTemplateError(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		writePromptTemplateError(c, appErr)
		return true
	}
	writePromptTemplateError(c, apperrors.NewInternalServerError("服务内部错误"))
	return true
}

// promptTemplateResponse 是模板的对外表示。
//
// 为什么要有这层 DTO 而不是直接吐 entity：entity 的 Variables 是 TEXT 列
// （落库存 JSON 数组字符串），直接序列化会变成 `"variables": "[\"周期\"]"` ——
// 前端拿到一个字符串还得再 JSON.parse 一次。这里解成真正的数组，
// 让 / 面板的填空小窗可以直接 v-for。
type promptTemplateResponse struct {
	CurrentVersion     int      `json:"current_version"`
	ID                 string   `json:"id"`
	TenantID           uint64   `json:"tenant_id"`
	Scope              string   `json:"scope"`
	DepartmentTenantID *uint64  `json:"department_tenant_id,omitempty"`
	OwnerUserID        string   `json:"owner_user_id,omitempty"`
	Title              string   `json:"title"`
	GroupName          string   `json:"group_name,omitempty"`
	Body               string   `json:"body"`
	Variables          []string `json:"variables"`
	SortOrder          int      `json:"sort_order"`
	Enabled            bool     `json:"enabled"`
	Editable           *bool    `json:"editable,omitempty"`
	CreatedByUserID    string   `json:"created_by_user_id"`
	CreatedAt          string   `json:"created_at"`
	UpdatedAt          string   `json:"updated_at"`
}

func toPromptTemplateResponse(row *types.PromptTemplateEntity) promptTemplateResponse {
	vars := service.DecodePromptTemplateVariables(row.Variables)
	if vars == nil {
		// 统一成空数组而不是 null，前端少一个判空分支。
		vars = []string{}
	}
	return promptTemplateResponse{
		CurrentVersion:     row.CurrentVersion,
		ID:                 row.ID,
		TenantID:           row.TenantID,
		Scope:              row.Scope,
		DepartmentTenantID: row.DepartmentTenantID,
		OwnerUserID:        row.OwnerUserID,
		Title:              row.Title,
		GroupName:          row.GroupName,
		Body:               row.Body,
		Variables:          vars,
		SortOrder:          row.SortOrder,
		Enabled:            row.Enabled,
		CreatedByUserID:    row.CreatedByUserID,
		CreatedAt:          row.CreatedAt.Format(time.RFC3339),
		UpdatedAt:          row.UpdatedAt.Format(time.RFC3339),
	}
}

func toPromptTemplateResponses(rows []*types.PromptTemplateEntity) []promptTemplateResponse {
	out := make([]promptTemplateResponse, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, toPromptTemplateResponse(row))
	}
	return out
}

// ListPromptTemplates 返回当前用户可见的模板（公司+本部门+个人）。
func (h *PromptTemplateHandler) ListPromptTemplates(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	rows, err := h.svc.ListVisible(c.Request.Context(), caller)
	if mapPromptTemplateError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPromptTemplateResponses(rows)})
}

// ListPromptTemplatesForManage 返回管理页面用的全部可见模板（含授权范围的停用项）与操作权限。
func (h *PromptTemplateHandler) ListPromptTemplatesForManage(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	res, err := h.svc.ListManageable(c.Request.Context(), caller)
	if mapPromptTemplateError(c, err) {
		return
	}
	out := make([]promptTemplateResponse, 0, len(res.Items))
	for _, row := range res.Items {
		if row == nil {
			continue
		}
		dto := toPromptTemplateResponse(row)
		editable := false
		switch types.PromptTemplateScope(row.Scope) {
		case types.PromptTemplateScopeCompany:
			editable = res.Permissions.CanManageCompany
		case types.PromptTemplateScopeDepartment:
			editable = res.Permissions.CanManageDepartment
		case types.PromptTemplateScopePersonal:
			editable = row.OwnerUserID == caller.UserID
		}
		dto.Editable = &editable
		out = append(out, dto)
	}
	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"data":        out,
		"permissions": res.Permissions,
	})
}

// CreatePromptTemplate 建模板。
func (h *PromptTemplateHandler) CreatePromptTemplate(c *gin.Context) {
	var in service.PromptTemplateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writePromptTemplateError(c, apperrors.NewBadRequestError("请求参数格式错误"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	row, err := h.svc.Create(c.Request.Context(), caller, in)
	if mapPromptTemplateError(c, err) {
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": toPromptTemplateResponse(row)})
}

// UpdatePromptTemplate 改模板。
func (h *PromptTemplateHandler) UpdatePromptTemplate(c *gin.Context) {
	// 取 template_id 而不是 id：父组 /tenants/:id 已占用 :id，
	// 同名参数会让这里拿到租户号而不是模板 ID。
	id := c.Param("template_id")
	if id == "" {
		writePromptTemplateError(c, apperrors.NewBadRequestError("缺少模板 ID"))
		return
	}
	var in service.PromptTemplateUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writePromptTemplateError(c, apperrors.NewBadRequestError("请求参数格式错误"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	row, err := h.svc.Update(c.Request.Context(), caller, id, in)
	if mapPromptTemplateError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toPromptTemplateResponse(row)})
}

// DeletePromptTemplate 删模板。
func (h *PromptTemplateHandler) DeletePromptTemplate(c *gin.Context) {
	id := c.Param("template_id")
	if id == "" {
		writePromptTemplateError(c, apperrors.NewBadRequestError("缺少模板 ID"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	if err := h.svc.Delete(c.Request.Context(), caller, id); mapPromptTemplateError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ListScenarioCards 返回首页生效的场景卡。
// source=department/company 表示卡来自哪里；source=default 表示都没配，
// 前端应回退 enterpriseOverrides.ts 的默认 4 卡。
func (h *PromptTemplateHandler) ListScenarioCards(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	rows, source, err := h.svc.ListEffectiveCards(c.Request.Context(), caller)
	if mapPromptTemplateError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "source": source})
}

// ListScenarioCardsForAdmin 返回管理界面用的卡片列表（含停用）。
func (h *PromptTemplateHandler) ListScenarioCardsForAdmin(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	var requested *uint64
	if raw := c.Query("tenant_id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			writePromptTemplateError(c, apperrors.NewBadRequestError("tenant_id 参数必须是正整数"))
			return
		}
		requested = &id
	}
	rows, isCompanyRoot, err := h.svc.ListCardsForAdmin(c.Request.Context(), caller, requested)
	if mapPromptTemplateError(c, err) {
		return
	}
	if rows == nil {
		rows = []*types.WorkspaceScenarioCardEntity{}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "is_company_root": isCompanyRoot})
}

// CreateScenarioCard 建场景卡。
func (h *PromptTemplateHandler) CreateScenarioCard(c *gin.Context) {
	var in service.ScenarioCardInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writePromptTemplateError(c, apperrors.NewBadRequestError("请求参数格式错误"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	row, err := h.svc.CreateCard(c.Request.Context(), caller, in)
	if mapPromptTemplateError(c, err) {
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": row})
}

// UpdateScenarioCard 改场景卡。
func (h *PromptTemplateHandler) UpdateScenarioCard(c *gin.Context) {
	id := c.Param("card_id")
	if id == "" {
		writePromptTemplateError(c, apperrors.NewBadRequestError("缺少卡片 ID"))
		return
	}
	var in service.ScenarioCardUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writePromptTemplateError(c, apperrors.NewBadRequestError("请求参数格式错误"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	row, err := h.svc.UpdateCard(c.Request.Context(), caller, id, in)
	if mapPromptTemplateError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}

// DeleteScenarioCard 删场景卡。
func (h *PromptTemplateHandler) DeleteScenarioCard(c *gin.Context) {
	id := c.Param("card_id")
	if id == "" {
		writePromptTemplateError(c, apperrors.NewBadRequestError("缺少卡片 ID"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	if err := h.svc.DeleteCard(c.Request.Context(), caller, id); mapPromptTemplateError(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
