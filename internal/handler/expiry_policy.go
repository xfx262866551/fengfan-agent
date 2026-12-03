package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// ExpiryPolicyHandler 读写知识库的文档过期检索策略（任务177/A88）。
//
// 权限完全由服务层复用 A32 层级写门判定：个人库仅本人、部门库仅该部门管理员、
// 公司库仅公司管理员。路由只挂认证下限 + KB 归属/写权限守卫，403 由服务层落地。
type ExpiryPolicyHandler struct {
	service ExpiryPolicyServicePort
}

// ExpiryPolicyServicePort 是处理器看到的最小服务面。
type ExpiryPolicyServicePort interface {
	GetPolicy(ctx context.Context, kbID string) (types.ExpiryRetrievalPolicy, error)
	SetPolicy(ctx context.Context, kbID string, policy types.ExpiryRetrievalPolicy) (types.ExpiryRetrievalPolicy, error)
}

// NewExpiryPolicyHandler builds the handler.
func NewExpiryPolicyHandler(svc ExpiryPolicyServicePort) *ExpiryPolicyHandler {
	return &ExpiryPolicyHandler{service: svc}
}

type expiryPolicyResponse struct {
	Policy string `json:"expiry_retrieval_policy" extensions:"x-agent"` // remind_only / demote / exclude
}

// setExpiryPolicyRequest 是 PUT /knowledge-bases/:id/expiry-policy 的请求体。
//
// 抽成具名类型是为了让 swag 生成可被操作目录读到的 body schema——用匿名
// struct 时 swag 不会生成 definition，目录就看不到任何 body 字段，
// op.Build 只能发空 body，handler 必然 400。
type setExpiryPolicyRequest struct {
	// Policy 三档：remind_only（默认，仅提醒）/ demote（降权）/ exclude（过滤）。
	Policy string `json:"expiry_retrieval_policy" binding:"required" enums:"remind_only,demote,exclude" extensions:"x-agent,x-agent-required"`
}

func (h *ExpiryPolicyHandler) writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrExpiryPolicyForbidden):
		c.Error(apperrors.NewForbiddenError(service.ErrExpiryPolicyForbidden.Error()))
	case errors.Is(err, service.ErrExpiryPolicyInvalid):
		c.Error(apperrors.NewBadRequestError(service.ErrExpiryPolicyInvalid.Error()))
	default:
		if appErr, ok := err.(*apperrors.AppError); ok {
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(c.Request.Context(), err, nil)
		_ = c.Error(apperrors.NewInternalServerError("Failed to handle expiry policy"))
	}
}

// GetExpiryPolicy godoc
// @Summary      查询知识库过期检索策略
// @Tags         KnowledgeBase
// @Produce      json
// @Param        id   path  string  true  "知识库ID" extensions(x-agent=knowledge_base_id)
// @Success      200  {object}  handler.DataResponse{data=handler.expiryPolicyResponse}
// @Security     Bearer
// @x-agent      {"id":"knowledge_base.get_expiry_policy","role":"contributor","risk":"read"}
// @x-agent-hint "The base’s expiry policy for stale documents: remind_only, demote or exclude. None of them deletes content."
// @Router       /knowledge-bases/{id}/expiry-policy [get]
func (h *ExpiryPolicyHandler) GetExpiryPolicy(c *gin.Context) {
	policy, err := h.service.GetPolicy(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    expiryPolicyResponse{Policy: string(policy)},
	})
}

// SetExpiryPolicy godoc
// @Summary      修改知识库过期检索策略
// @Description  remind_only（默认）/ demote（降权）/ exclude（过滤）。三档都不删除原文。
// @Tags         KnowledgeBase
// @Accept       json
// @Produce      json
// @Param        id       path  string                    true  "知识库ID" extensions(x-agent=knowledge_base_id)
// @Param        request  body  setExpiryPolicyRequest    true  "目标策略"
// @Success      200  {object}  handler.DataResponse{data=handler.expiryPolicyResponse}
// @Security     Bearer
// @x-agent      {"id":"knowledge_base.set_expiry_policy","risk":"write","target":"knowledge_base.get_expiry_policy","label":"expiry_retrieval_policy"}
// @x-agent-hint "Changes how expired documents are treated in retrieval: remind_only, demote or exclude. Never deletes the documents themselves."
// @Router       /knowledge-bases/{id}/expiry-policy [put]
func (h *ExpiryPolicyHandler) SetExpiryPolicy(c *gin.Context) {
	var req setExpiryPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("invalid request body"))
		return
	}
	policy, err := h.service.SetPolicy(c.Request.Context(), c.Param("id"),
		types.ExpiryRetrievalPolicy(req.Policy))
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    expiryPolicyResponse{Policy: string(policy)},
	})
}
