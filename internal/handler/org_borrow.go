package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// OrgBorrowHandler 借调/分享/再分配（阶段 1d 任务63/64）HTTP 层。
// 与部门管理同属组织面；权限口径见 OrgStructureHandler 注释。
type OrgBorrowHandler struct {
	borrowService interfaces.KBBorrowService
}

// NewOrgBorrowHandler wires the handler.
func NewOrgBorrowHandler(borrowService interfaces.KBBorrowService) *OrgBorrowHandler {
	return &OrgBorrowHandler{borrowService: borrowService}
}

type createBorrowRequestRequest struct {
	// KBIDs 要借调的库 ID 列表。
	KBIDs []string `json:"kb_ids" binding:"required" extensions:"x-agent,x-agent-required,x-agent-maximum=20"`
	// Days 借调天数（不传按默认）。
	Days *int `json:"days" extensions:"x-agent,x-agent-maximum=365"`
	// Reason 申请理由（**API 可选**，既有契约如此；但模型侧必填，因为它
	// 同时是审批卡片上的标签——没有理由，审批人无法判断该不该批）。
	Reason string `json:"reason" extensions:"x-agent,x-agent-required"`
	// Target 可选借调目标（self | department）；仅部门管理者可申请 department（PROD-P1-10）。
	Target string `json:"target" binding:"omitempty,oneof=self department"`
}

type kbBorrowTargetRequester interface {
	CreateBorrowRequestWithTarget(ctx context.Context, caller types.Caller, kbIDs []string, days *int, reason, target string) ([]*types.KBBorrowRequest, error)
}

type reviewBorrowRequestRequest struct {
	// Action approve 或 reject。
	Action string `json:"action" binding:"required,oneof=approve reject" extensions:"x-agent,x-agent-required"`
	Target string `json:"target" binding:"omitempty,oneof=self department"`
	Days   *int   `json:"days"`
	// Comment 审批意见（任务39/A34）：拒绝理由/批准说明，可空；最长 512。
	Comment string `json:"comment" binding:"omitempty,max=512"`
}

type assignGrantRequest struct {
	// UserIDs 要授予该库的成员。
	UserIDs []string `json:"user_ids" binding:"required" extensions:"x-agent,x-agent-required,x-agent-maximum=50"`
}

type sharePersonalKBRequest struct {
	KBID       string `json:"kb_id" binding:"required"`
	TargetUser string `json:"target_user_id" binding:"required"`
	Days       *int   `json:"days"`
}

// CreateBorrowRequest godoc
// @Summary      批量申请借调部门库
// @Description  员工一次勾选多个部门库发起借调申请（天数 1~永久、理由可选）。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        body  body  createBorrowRequestRequest  true  "库列表与天数"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Success      200  {object}  handler.BorrowRequestsTopResponse
// @x-agent      {"id":"borrow.request","role":"viewer","risk":"write","label_param":"reason","always_confirm":true}
// @x-agent-hint "Asks to borrow a department knowledge base. Any member may apply; a department admin reviews it."
// @Router       /tenants/kb-borrow-requests [post]
func (h *OrgBorrowHandler) CreateBorrowRequest(c *gin.Context) {
	ctx := c.Request.Context()
	var req createBorrowRequestRequest
	if !bindJSON(c, &req) {
		return
	}
	var (
		requests []*types.KBBorrowRequest
		err      error
	)
	if req.Target != "" {
		if tr, ok := h.borrowService.(kbBorrowTargetRequester); ok && tr != nil {
			requests, err = tr.CreateBorrowRequestWithTarget(ctx, orgCaller(c), req.KBIDs, req.Days, req.Reason, req.Target)
		} else {
			requests, err = h.borrowService.CreateBorrowRequest(ctx, orgCaller(c), req.KBIDs, req.Days, req.Reason)
		}
	} else {
		requests, err = h.borrowService.CreateBorrowRequest(ctx, orgCaller(c), req.KBIDs, req.Days, req.Reason)
	}
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"count": len(req.KBIDs)})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"requests": requests})
}

// ListPendingBorrowRequests godoc
// @Summary      待审批借调申请
// @Description  部门管理者查看本部门（公司管理者看全公司）的待审批借调申请。
// @Tags         组织架构
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Success      200  {object}  handler.BorrowRequestsTopResponse
// @x-agent      {"id":"borrow.list_pending","risk":"read","max_items":100}
// @x-agent-hint "Borrow requests waiting for the caller\u2019s review. Scoped to the bases the caller administers."
// @Router       /tenants/kb-borrow-requests/pending [get]
func (h *OrgBorrowHandler) ListPendingBorrowRequests(c *gin.Context) {
	ctx := c.Request.Context()
	requests, err := h.borrowService.ListPendingBorrowRequests(ctx, orgCaller(c))
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"requests": requests})
}

// ListMyBorrowRequests godoc
// @Summary      我的借调申请
// @Description  返回当前用户自己提交的借调申请记录。
// @Tags         组织架构
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Success      200  {object}  handler.BorrowRequestsTopResponse
// @x-agent      {"id":"borrow.list_mine","risk":"read","max_items":100}
// @x-agent-hint "The caller\u2019s own borrow requests and their review state."
// @Router       /tenants/kb-borrow-requests/mine [get]
func (h *OrgBorrowHandler) ListMyBorrowRequests(c *gin.Context) {
	ctx := c.Request.Context()
	caller := orgCaller(c)
	requests, err := h.borrowService.ListMyBorrowRequests(ctx, caller.UserID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"requests": requests})
}

// ReviewBorrowRequest godoc
// @Summary      审批借调申请
// @Description  部门管理者批准/拒绝。批准时 target=self（只给申请人）或 department（借到本部门，仅管理者可选）。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        id    path  string                       true  "申请 ID" extensions(x-agent=id)
// @Param        body  body  reviewBorrowRequestRequest   true  "审批动作与去向"
// @Success      200  {object}  handler.BorrowRequestTopResponse
// @Security     Bearer
// @x-agent      {"id":"borrow.review","role":"viewer","risk":"destructive","label_param":"id"}
// @x-agent-hint "Approves or rejects a borrow request. Grants read access to a base, so it always asks first."
// @Router       /tenants/kb-borrow-requests/{id}/review [post]
func (h *OrgBorrowHandler) ReviewBorrowRequest(c *gin.Context) {
	ctx := c.Request.Context()
	requestID := strings.TrimSpace(c.Param("id"))
	if requestID == "" {
		c.Error(apperrors.NewValidationError("申请 ID 不能为空"))
		return
	}
	var req reviewBorrowRequestRequest
	if !bindJSON(c, &req) {
		return
	}
	approve := req.Action == "approve"
	request, err := h.borrowService.ReviewBorrowRequest(ctx, orgCaller(c), requestID, approve, req.Target, req.Days, strings.TrimSpace(req.Comment))
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"request_id": requestID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"request": request})
}

// ListMyGrants godoc
// @Summary      我的授权
// @Description  返回当前用户生效中的借调/分享/分配授权（角标：借调剩X天/分享自XX）。
// @Tags         组织架构
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Success      200  {object}  handler.KBGrantsTopResponse
// @x-agent      {"id":"borrow.list_grants_mine","risk":"read","max_items":100}
// @x-agent-hint "Bases currently granted to the caller (borrowed, shared or assigned), with expiry."
// @Router       /tenants/kb-grants/mine [get]
func (h *OrgBorrowHandler) ListMyGrants(c *gin.Context) {
	ctx := c.Request.Context()
	caller := orgCaller(c)
	grants, err := h.borrowService.ListMyGrants(ctx, caller.UserID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"grants": grants})
}

// ListGrantedByMe godoc
// @Summary      我发出的授权
// @Description  返回当前用户作为授权方发出且仍生效的授权（取消入口数据源）。
// @Tags         组织架构
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Success      200  {object}  handler.KBGrantsTopResponse
// @x-agent      {"id":"borrow.list_granted_by_me","risk":"read","max_items":100}
// @x-agent-hint "Bases the caller has granted to others."
// @Router       /tenants/kb-grants/granted-by-me [get]
func (h *OrgBorrowHandler) ListGrantedByMe(c *gin.Context) {
	ctx := c.Request.Context()
	caller := orgCaller(c)
	grants, err := h.borrowService.ListGrantedByMe(ctx, caller.UserID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"grants": grants})
}

// ListDepartmentBorrowGrants returns active borrow-to-department grants for
// departments managed by the caller so department managers can distribute them to members.
func (h *OrgBorrowHandler) ListDepartmentBorrowGrants(c *gin.Context) {
	ctx := c.Request.Context()
	grants, err := h.borrowService.ListDepartmentBorrowGrants(ctx, orgCaller(c))
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"grants": grants})
}

// AssignDepartmentGrant godoc
// @Summary      分配借到本部门的授权
// @Description  部门管理者把「借到本部门」的授权分配给本部门成员（全部/部分）。被分配者不能再转授。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        id    path  string                true  "授权 ID" extensions(x-agent=grant_id)
// @Param        body  body  assignGrantRequest    true  "成员列表"
// @Success      200  {object}  handler.KBGrantsTopResponse
// @Security     Bearer
// @x-agent      {"id":"borrow.assign_grant","role":"viewer","risk":"destructive","label_param":"grant_id"}
// @x-agent-hint "Assigns a department grant to a member. Changes who can read a base, so it always asks first."
// @Router       /tenants/kb-grants/{id}/assign [post]
func (h *OrgBorrowHandler) AssignDepartmentGrant(c *gin.Context) {
	ctx := c.Request.Context()
	grantID := strings.TrimSpace(c.Param("id"))
	if grantID == "" {
		c.Error(apperrors.NewValidationError("授权 ID 不能为空"))
		return
	}
	var req assignGrantRequest
	if !bindJSON(c, &req) {
		return
	}
	grants, err := h.borrowService.AssignDepartmentGrant(ctx, orgCaller(c), grantID, req.UserIDs)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"grant_id": grantID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"grants": grants})
}

// RevokeGrant godoc
// @Summary      取消授权
// @Description  授权方或公司管理者随时取消，立即生效（借调/分享/再分配通用）。
// @Tags         组织架构
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Param        id  path  string  true  "授权 ID" extensions(x-agent=grant_id)
// @Success      200  {object}  handler.OKResponse
// @x-agent      {"id":"borrow.revoke_grant","role":"viewer","risk":"destructive","label_param":"grant_id"}
// @x-agent-hint "Revokes a grant. The other party loses read access immediately; always asks first."
// @Router       /tenants/kb-grants/{id} [delete]
func (h *OrgBorrowHandler) RevokeGrant(c *gin.Context) {
	ctx := c.Request.Context()
	grantID := strings.TrimSpace(c.Param("id"))
	if grantID == "" {
		c.Error(apperrors.NewValidationError("授权 ID 不能为空"))
		return
	}
	if err := h.borrowService.RevokeGrant(ctx, orgCaller(c), grantID); err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"grant_id": grantID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// SharePersonalKB godoc
// @Summary      分享个人库
// @Description  库主把个人库分享给本公司同事（1 天~永久）；被分享人不能再转授。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        body  body  sharePersonalKBRequest  true  "库与分享对象"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /tenants/kb-shares-personal [post]
func (h *OrgBorrowHandler) SharePersonalKB(c *gin.Context) {
	ctx := c.Request.Context()
	var req sharePersonalKBRequest
	if !bindJSON(c, &req) {
		return
	}
	grant, err := h.borrowService.SharePersonalKB(ctx, orgCaller(c), req.KBID, req.TargetUser, req.Days)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"kb_id": req.KBID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"grant": grant})
}
