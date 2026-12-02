package handler

import (
	"context"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/gin-gonic/gin"
)

// 任务190/A101（R1.3）：统一待办聚合接口。
//
//	GET /api/v1/me/todos
//
// 一次返回当前登录人的 5 类待办（批示 / 公文审批 / Agent 确认 / 自动化授权 /
// 未读通知），按紧急度 + 时间排序。**严格按调用者身份裁剪**：聚合器内部
// 每路都走既有服务的权限方法，本 handler 不接受任何 userID/tenantID 入参
// ——那会让首页变成越权探测入口。

// MyTodoLister 是聚合器的窄接口（handler 只依赖"能列出来"这一件事）。
type MyTodoLister interface {
	List(ctx context.Context) (*service.MyTodoList, error)
}

// MyTodoHandler 暴露统一待办聚合。
type MyTodoHandler struct {
	aggregator MyTodoLister
}

// NewMyTodoHandler 构造 handler（aggregator 为 nil 时返回空列表而不是 503）。
//
// 为什么 nil 时也返回 200 空列表：首页左栏"我的事"依赖这个端点，返回 503
// 会让整个首页顶一个错误条；而没有待办与"功能未装配"对用户是同一件事
// ——这一栏没内容。
func NewMyTodoHandler(aggregator MyTodoLister) *MyTodoHandler {
	return &MyTodoHandler{aggregator: aggregator}
}

// List godoc
// @Summary 我的统一待办
// @Description 聚合批示 / 公文审批 / Agent 确认 / 自动化授权 / 未读通知，按紧急度排序
// @Tags 待办
// @Produce json
// @Success 200 {object} map[string]interface{} "{items, counts}"
// @Security Bearer
// @Router /me/todos [get]
func (h *MyTodoHandler) List(c *gin.Context) {
	if h == nil || h.aggregator == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data":    &service.MyTodoList{Items: []*service.MyTodo{}, Counts: map[string]int{}},
		})
		return
	}
	list, err := h.aggregator.List(c.Request.Context())
	if err != nil {
		logger.Errorf(c.Request.Context(), "list my todos failed: %v", err)
		c.Error(apperrors.NewInternalServerError("failed to load todos"))
		return
	}
	if list == nil {
		list = &service.MyTodoList{Items: []*service.MyTodo{}, Counts: map[string]int{}}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
}
