package handler

import (
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/pool"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// 任务148/A74：容灾模型池管理接口（仅公司管理员）。
//
// 职责边界：
//   - 本文件只做「池的增删改查 + 成员编排 + 健康快照 + 手动解除冷却」；
//   - 选路/切备/熔断在 internal/models/pool/，发送请求在 modelService；
//   - 「测活」复用既有模型调试入口（POST /models/:id/debug），不在这里重复实现。

// ModelPoolHandler 暴露池管理面。
type ModelPoolHandler struct {
	repo   repository.ModelPoolRepository
	models interfaces.ModelRepository
	// health 与发送路径共用同一个冷却状态存储（单机内存；Redis 版本后续接入）。
	health pool.HealthStore
}

// NewModelPoolHandler builds the handler.
//
// health 由容器注入，与发送路径共用同一份——否则「切备发生了但面板全绿」。
// 传 nil（单测）时回退到进程内实例。
func NewModelPoolHandler(
	repo repository.ModelPoolRepository, models interfaces.ModelRepository, health pool.HealthStore,
) *ModelPoolHandler {
	if health == nil {
		health = pool.NewMemoryHealth()
	}
	return &ModelPoolHandler{repo: repo, models: models, health: health}
}

// poolWriteTenant 复用模型配置的归属口径：只有公司根租户可以改池。
func (h *ModelPoolHandler) poolWriteTenant(c *gin.Context) (uint64, bool) {
	ctx := c.Request.Context()
	tenant := types.MustTenantIDFromContext(ctx)
	if types.IsSystemAdminFromContext(ctx) {
		return tenant, true
	}
	// 公司管理员 = 根租户的 owner/admin。用上下文里的租户信息判断（0 额外查库）。
	if t, ok := types.TenantInfoFromContext(ctx); ok && t != nil && t.ParentID == nil {
		role := types.TenantRoleFromContext(ctx)
		if role == types.TenantRoleOwner || role == types.TenantRoleAdmin {
			return tenant, true
		}
	}
	_ = c.Error(apperrors.NewForbiddenError("仅公司管理员可配置容灾模型池"))
	return 0, false
}

// ListPools GET /model-pools?model_type=
func (h *ModelPoolHandler) ListPools(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID := types.MustTenantIDFromContext(ctx)
	modelType := types.ModelType(c.Query("model_type"))
	pools, err := h.repo.List(ctx, tenantID, modelType)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": pools})
}

type createPoolRequest struct {
	Name             string `json:"name" binding:"required"`
	ModelType        string `json:"model_type" binding:"required"`
	IsDefault        bool   `json:"is_default"`
	DefaultFor       string `json:"default_for"`
	FailureThreshold int    `json:"failure_threshold"`
	CooldownSeconds  int    `json:"cooldown_seconds"`
}

// CreatePool POST /model-pools
func (h *ModelPoolHandler) CreatePool(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, ok := h.poolWriteTenant(c)
	if !ok {
		return
	}
	var req createPoolRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid model pool payload").WithDetails(err.Error()))
		return
	}
	modelType := types.ModelType(req.ModelType)
	if !validPoolModelType(modelType) {
		_ = c.Error(apperrors.NewBadRequestError("unsupported model_type for a pool"))
		return
	}
	p := &types.ModelPool{
		TenantID:         tenantID,
		Name:             req.Name,
		ModelType:        modelType,
		IsDefault:        req.IsDefault,
		DefaultFor:       req.DefaultFor,
		Strategy:         types.ModelPoolStrategyPriorityWeighted,
		FailureThreshold: req.FailureThreshold,
		CooldownSeconds:  req.CooldownSeconds,
		Enabled:          true,
	}
	if p.FailureThreshold <= 0 {
		p.FailureThreshold = 2
	}
	if p.CooldownSeconds <= 0 {
		p.CooldownSeconds = 60
	}
	if err := h.repo.Create(ctx, p); err != nil {
		_ = c.Error(mapPoolError(err))
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": p})
}

type addPoolMemberRequest struct {
	ModelID  string `json:"model_id" binding:"required"`
	Priority int    `json:"priority"`
	Weight   int    `json:"weight"`
}

// AddMember POST /model-pools/:id/members
//
// Embedding 池的「同款同维」校验在仓储层完成，这里把失败映射成 400：
// 这是配置错误，不是权限或服务器问题。
func (h *ModelPoolHandler) AddMember(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, ok := h.poolWriteTenant(c)
	if !ok {
		return
	}
	p, err := h.repo.Get(ctx, tenantID, c.Param("id"))
	if err != nil {
		_ = c.Error(apperrors.NewNotFoundError("model pool not found"))
		return
	}
	var req addPoolMemberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid member payload").WithDetails(err.Error()))
		return
	}
	if req.Priority <= 0 {
		req.Priority = 10
	}
	if req.Weight <= 0 {
		req.Weight = 1
	}
	member := &types.ModelPoolMember{
		PoolID:   p.ID,
		ModelID:  req.ModelID,
		Priority: req.Priority,
		Weight:   req.Weight,
		Enabled:  true,
	}
	if err := h.repo.AddMember(ctx, p, member); err != nil {
		_ = c.Error(mapPoolError(err))
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": member})
}

// Members GET /model-pools/:id/members
func (h *ModelPoolHandler) Members(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID := types.MustTenantIDFromContext(ctx)
	if _, err := h.repo.Get(ctx, tenantID, c.Param("id")); err != nil {
		_ = c.Error(apperrors.NewNotFoundError("model pool not found"))
		return
	}
	members, err := h.repo.Members(ctx, c.Param("id"))
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": members})
}

// RemoveMember DELETE /model-pools/:id/members/:member_id
func (h *ModelPoolHandler) RemoveMember(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, ok := h.poolWriteTenant(c)
	if !ok {
		return
	}
	if _, err := h.repo.Get(ctx, tenantID, c.Param("id")); err != nil {
		_ = c.Error(apperrors.NewNotFoundError("model pool not found"))
		return
	}
	if err := h.repo.RemoveMember(ctx, c.Param("id"), c.Param("member_id")); err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// DeletePool DELETE /model-pools/:id
func (h *ModelPoolHandler) DeletePool(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, ok := h.poolWriteTenant(c)
	if !ok {
		return
	}
	if err := h.repo.Delete(ctx, tenantID, c.Param("id")); err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// Health GET /model-pools/:id/health
//
// 展示每个成员的冷却状态与最后报错，供管理端绿/黄/红徽标与「手动解除冷却」。
func (h *ModelPoolHandler) Health(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID := types.MustTenantIDFromContext(ctx)
	p, err := h.repo.Get(ctx, tenantID, c.Param("id"))
	if err != nil {
		_ = c.Error(apperrors.NewNotFoundError("model pool not found"))
		return
	}
	members, err := h.repo.Members(ctx, p.ID)
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	ids := make([]string, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.ModelID)
	}
	snapshot := h.health.Snapshot(ctx, ids)
	type memberHealthRow struct {
		ModelID  string `json:"model_id"`
		Priority int    `json:"priority"`
		Weight   int    `json:"weight"`
		Enabled  bool   `json:"enabled"`
		pool.Health
	}
	out := make([]memberHealthRow, 0, len(members))
	for _, m := range members {
		st := snapshot[m.ModelID]
		st.MemberID = m.ModelID
		out = append(out, memberHealthRow{
			ModelID: m.ModelID, Priority: m.Priority, Weight: m.Weight, Enabled: m.Enabled, Health: st,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// ClearCooldown POST /model-pools/:id/members/:model_id/clear-cooldown
func (h *ModelPoolHandler) ClearCooldown(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, ok := h.poolWriteTenant(c)
	if !ok {
		return
	}
	if _, err := h.repo.Get(ctx, tenantID, c.Param("id")); err != nil {
		_ = c.Error(apperrors.NewNotFoundError("model pool not found"))
		return
	}
	h.health.ClearCooldown(ctx, c.Param("model_id"))
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// validPoolModelType 限定可建池的类型。ImageGen 也在内——画图同样要能切备。
func validPoolModelType(t types.ModelType) bool {
	switch t {
	case types.ModelTypeKnowledgeQA, types.ModelTypeEmbedding, types.ModelTypeRerank,
		types.ModelTypeVLLM, types.ModelTypeASR, types.ModelTypeImageGen:
		return true
	}
	return false
}

// mapPoolError turns repository validation into the right HTTP status.
//
// Embedding 同款同维 / 类型不一致 / 模型不存在都是**配置错误** → 400；
// 其余按 500。这样管理端能给出可读提示，而不是「服务器错误」。
func mapPoolError(err error) error {
	switch {
	case errors.Is(err, repository.ErrModelPoolEmbeddingModelMismatch):
		return apperrors.NewBadRequestError("同一 Embedding 池只能使用同一上游模型（向量空间必须一致）")
	case errors.Is(err, repository.ErrModelPoolEmbeddingDimensionMismatch):
		return apperrors.NewBadRequestError("同一 Embedding 池的向量维度必须一致")
	case errors.Is(err, repository.ErrModelPoolTypeMismatch):
		return apperrors.NewBadRequestError("成员模型类型与池类型不一致")
	case errors.Is(err, repository.ErrModelPoolMemberNotFound):
		return apperrors.NewBadRequestError("成员模型不存在或不属于本公司")
	case errors.Is(err, repository.ErrModelPoolInvalid):
		return apperrors.NewBadRequestError("模型池参数不合法")
	}
	return apperrors.NewInternalServerError(err.Error())
}
