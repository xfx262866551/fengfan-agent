package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// EntityAliasHandler 暴露企业实体别名归一词表的管理面（任务176/A87）。
//
// 与个人技能不同，词表**不是**按人隔离的资源：公司词表全公司可用、部门词表
// 该部门可用。所以这里按作用域取参数，由服务层用既有层级写门判定谁能改。
//
// 路由上刻意不挂 g.Admin()：真正该判的是「对这个库/这个租户有没有写权限」，
// 角色守卫表达不了跨部门与库级归属，套在路由层只会得到过宽或过窄的两种错。
// 403 由 service 的 CheckWritableForKB / 租户管理员判定落地。
type EntityAliasHandler struct {
	// 收接口：测试里嵌进来的是 stub，按具体类型接塞不进去。
	service EntityAliasServicePort
}

// EntityAliasServicePort 是处理器看到的最小服务面。
type EntityAliasServicePort interface {
	ListAliases(ctx context.Context, scopeType string, scopeTenant uint64, kbID string) ([]*types.EntityAlias, error)
	CreateAlias(ctx context.Context, in service.EntityAliasWrite) (*types.EntityAlias, error)
	UpdateAlias(ctx context.Context, id string, in service.EntityAliasWrite) (*types.EntityAlias, error)
	SetEnabled(ctx context.Context, scopeType string, scopeTenant uint64, kbID, id string, enabled bool) (*types.EntityAlias, error)
	DeleteAlias(ctx context.Context, scopeType string, scopeTenant uint64, kbID, id string) error
}

// NewEntityAliasHandler builds the handler.
func NewEntityAliasHandler(svc EntityAliasServicePort) *EntityAliasHandler {
	return &EntityAliasHandler{service: svc}
}

// entityAliasRequest is the create/update body.
type entityAliasRequest struct {
	ScopeType     string `json:"scope_type" binding:"required" extensions:"x-agent,x-agent-required"`     // company / department / kb
	ScopeTenantID uint64 `json:"scope_tenant_id" extensions:"x-agent"`                                    // 租户级作用域的目标租户
	KBID          string `json:"kb_id" extensions:"x-agent"`                                              // 库级作用域的目标库
	CanonicalName string `json:"canonical_name" binding:"required" extensions:"x-agent,x-agent-required"` // 标准实体名
	AliasName     string `json:"alias_name" binding:"required" extensions:"x-agent,x-agent-required"`     // 用户口语里的别名
	Enabled       *bool  `json:"enabled" extensions:"x-agent"`                                            // 是否启用
}

// entityAliasResponse is what the frontend reads back.
type entityAliasResponse struct {
	ID            string `json:"id" extensions:"x-agent"`
	ScopeType     string `json:"scope_type" extensions:"x-agent"`
	ScopeTenantID uint64 `json:"scope_tenant_id" extensions:"x-agent"`
	KBID          string `json:"kb_id" extensions:"x-agent"`
	CanonicalName string `json:"canonical_name" extensions:"x-agent"`
	AliasName     string `json:"alias_name" extensions:"x-agent"`
	Enabled       bool   `json:"enabled" extensions:"x-agent"`
	CreatedAt     string `json:"created_at" extensions:"x-agent"`
	UpdatedAt     string `json:"updated_at" extensions:"x-agent"`
}

func toEntityAliasResponse(row *types.EntityAlias) entityAliasResponse {
	if row == nil {
		return entityAliasResponse{}
	}
	return entityAliasResponse{
		ID:            row.ID,
		ScopeType:     row.ScopeType,
		ScopeTenantID: row.TenantID,
		KBID:          row.KBID,
		CanonicalName: row.CanonicalName,
		AliasName:     row.AliasName,
		Enabled:       row.Enabled,
		CreatedAt:     row.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:     row.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

// writeEntityAliasError 把服务层 sentinel 映射成 HTTP 状态。
func (h *EntityAliasHandler) writeEntityAliasError(c *gin.Context, err error) {
	ctx := c.Request.Context()
	switch {
	case errors.Is(err, types.ErrEntityAliasForbidden):
		c.Error(apperrors.NewForbiddenError(types.ErrEntityAliasForbidden.Error()))
	case errors.Is(err, types.ErrEntityAliasNotFound):
		// 任务176/177 返工（P1-3）：用借来的 kb_id 去改别人的词条时，服务层按
		// 「这一作用域里没有这条词条」处理。必须映射成 404，不能落到 500——
		// 500 会让调用方以为是服务故障并重试，也掩盖了这是一次拒绝。
		c.Error(apperrors.NewNotFoundError(types.ErrEntityAliasNotFound.Error()))
	case errors.Is(err, types.ErrEntityAliasInvalid):
		c.Error(apperrors.NewBadRequestError(types.ErrEntityAliasInvalid.Error()))
	case errors.Is(err, types.ErrEntityAliasConflict):
		c.Error(apperrors.NewConflictError(types.ErrEntityAliasConflict.Error()))
	default:
		if appErr, ok := err.(*apperrors.AppError); ok {
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(apperrors.NewInternalServerError("Failed to handle entity alias"))
	}
}

// entityAliasScopeParams 从 query / path 读取作用域参数（列表/启停/删除共用）。
func entityAliasScopeParams(c *gin.Context) (scopeType string, scopeTenant uint64, kbID string, ok bool) {
	scopeType = c.Query("scope_type")
	if scopeType == "" {
		scopeType = c.Param("scope_type")
	}
	kbID = c.Query("kb_id")
	rawTenant := c.Query("scope_tenant_id")
	if rawTenant == "" {
		rawTenant = c.Param("scope_tenant_id")
	}
	if rawTenant != "" {
		parsed, err := strconv.ParseUint(rawTenant, 10, 64)
		if err != nil {
			return "", 0, "", false
		}
		scopeTenant = parsed
	}
	return scopeType, scopeTenant, kbID, true
}

// ListEntityAliases godoc
// @Summary      实体别名词表列表
// @Description  按作用域返回实体别名词表（含已停用）。scope_type=kb 时要求对该库有写权限。
// @Tags         EntityAliases
// @Produce      json
// @Param        scope_type       query  string  true   "company / department / kb" extensions(x-agent)
// @Param        scope_tenant_id  query  int     false  "租户级作用域的目标租户" extensions(x-agent)
// @Param        kb_id            query  string  false  "库级作用域的目标库" extensions(x-agent)
// @Success      200  {object}  handler.DataResponse{data=[]handler.entityAliasResponse}
// @Security     Bearer
// @x-agent      {"id":"entity_alias.list","risk":"read","max_items":200}
// @x-agent-hint "The entity-alias glossary: which spoken names map to one canonical entity. Scoped by company, department or knowledge base."
// @Router       /entity-aliases [get]
func (h *EntityAliasHandler) ListEntityAliases(c *gin.Context) {
	scopeType, scopeTenant, kbID, ok := entityAliasScopeParams(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid scope tenant"))
		return
	}
	rows, err := h.service.ListAliases(c.Request.Context(), scopeType, scopeTenant, kbID)
	if err != nil {
		h.writeEntityAliasError(c, err)
		return
	}
	out := make([]entityAliasResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, toEntityAliasResponse(row))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// CreateEntityAlias godoc
// @Summary      新增实体别名
// @Description  写权限按作用域复用层级写门：公司库仅公司管理员、部门库仅该部门管理员、个人库仅本人
// @Tags         EntityAliases
// @Accept       json
// @Produce      json
// @Param        request body entityAliasRequest true "别名词条"
// @Success      201  {object}  handler.DataResponse{data=handler.entityAliasResponse}
// @Security     Bearer
// @x-agent      {"id":"entity_alias.create","role":"viewer","risk":"write","label_param":"alias_name","always_confirm":true}
// @x-agent-hint "Adds one alias to the glossary. Write permission follows the scope: company bases need a company admin, department bases their admin, personal bases their owner."
// @Router       /entity-aliases [post]
func (h *EntityAliasHandler) CreateEntityAlias(c *gin.Context) {
	var req entityAliasRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("invalid request body"))
		return
	}
	row, err := h.service.CreateAlias(c.Request.Context(), service.EntityAliasWrite{
		ScopeType:     req.ScopeType,
		TenantID:      req.ScopeTenantID,
		KBID:          req.KBID,
		CanonicalName: req.CanonicalName,
		AliasName:     req.AliasName,
		Enabled:       req.Enabled,
	})
	if err != nil {
		h.writeEntityAliasError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": toEntityAliasResponse(row)})
}

// UpdateEntityAlias godoc
// @Summary      更新实体别名
// @Tags         EntityAliases
// @Accept       json
// @Produce      json
// @Success      200  {object}  handler.entityAliasResponse
// @Security     Bearer
// @Router       /entity-aliases/{id} [put]
func (h *EntityAliasHandler) UpdateEntityAlias(c *gin.Context) {
	var req entityAliasRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("invalid request body"))
		return
	}
	row, err := h.service.UpdateAlias(c.Request.Context(), c.Param("id"), service.EntityAliasWrite{
		ScopeType:     req.ScopeType,
		TenantID:      req.ScopeTenantID,
		KBID:          req.KBID,
		CanonicalName: req.CanonicalName,
		AliasName:     req.AliasName,
		Enabled:       req.Enabled,
	})
	if err != nil {
		h.writeEntityAliasError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toEntityAliasResponse(row)})
}

// PatchEntityAlias godoc
// @Summary      启停实体别名
// @Tags         EntityAliases
// @Accept       json
// @Produce      json
// @Success      200  {object}  handler.entityAliasResponse
// @Security     Bearer
// @Router       /entity-aliases/{id} [patch]
func (h *EntityAliasHandler) PatchEntityAlias(c *gin.Context) {
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		c.Error(apperrors.NewBadRequestError("enabled is required"))
		return
	}
	scopeType, scopeTenant, kbID, ok := entityAliasScopeParams(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid scope tenant"))
		return
	}
	row, err := h.service.SetEnabled(c.Request.Context(), scopeType, scopeTenant, kbID, c.Param("id"), *req.Enabled)
	if err != nil {
		h.writeEntityAliasError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": toEntityAliasResponse(row)})
}

// DeleteEntityAlias godoc
// @Summary      删除实体别名（软删）
// @Tags         EntityAliases
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /entity-aliases/{id} [delete]
//
// 任务192/A103：别名删除**刻意不纳入操作目录**。删除是软删且不做二次校验目标
// 存在性，目录里没有可指认的读目标；用户在词表管理页删除，语义更清楚。
func (h *EntityAliasHandler) DeleteEntityAlias(c *gin.Context) {
	scopeType, scopeTenant, kbID, ok := entityAliasScopeParams(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid scope tenant"))
		return
	}
	if err := h.service.DeleteAlias(c.Request.Context(), scopeType, scopeTenant, kbID, c.Param("id")); err != nil {
		h.writeEntityAliasError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
