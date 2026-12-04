package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// OrgStructureHandler 组织架构（阶段 1d）HTTP 层。
//
// RBAC 说明：部门是「公司级」资源而不是租户内资源——公司管理者的判定需要
// 连表查 tenant_members × tenants.parent_id，路由层的角色守卫（只看当前
// active 租户的角色）表达不了，所以这里统一走 Viewer() 作认证下限，
// 真正的 403 由 OrgStructureService.requireCompanyAdmin 落地。
// 普通员工调用管理端接口一律 403（A50④ 的负对照）。
type OrgStructureHandler struct {
	orgService    interfaces.OrgStructureService
	borrowService interfaces.KBBorrowService
}

// NewOrgStructureHandler wires the handler.
func NewOrgStructureHandler(orgService interfaces.OrgStructureService, borrowService interfaces.KBBorrowService) *OrgStructureHandler {
	return &OrgStructureHandler{orgService: orgService, borrowService: borrowService}
}

type createDepartmentRequest struct {
	Name string `json:"name" binding:"required" extensions:"x-agent,x-agent-required"` // 部门名称
}

type departmentStatusRequest struct {
	Status string `json:"status" binding:"required,oneof=active disabled" extensions:"x-agent"` // active 恢复 / disabled 停用
}

type setDepartmentManagerRequest struct {
	UserID string `json:"user_id" binding:"required" extensions:"x-agent"` // 目标用户ID
}

type createJoinRequestRequest struct {
	DeptTenantID uint64 `json:"dept_tenant_id" binding:"required" extensions:"x-agent"`          // 目标部门ID
	Reason       string `json:"reason" binding:"required" extensions:"x-agent,x-agent-required"` // 申请理由
}

type reviewJoinRequestRequest struct {
	Action string `json:"action" binding:"required,oneof=approve reject" extensions:"x-agent"` // approve 或 reject
}

// AddDepartmentMember godoc
// @Summary      添加真实员工账号入驻部门
// @Description  公司管理员可为全公司任一活跃部门（含直接新建系统员工账号或拉入已有账号）办理入驻；本部门管理员仅可将已注册账号作为成员拉入本部门。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        id    path  string                            true  "目标部门 ID"
// @Param        body  body  types.AddDepartmentMemberRequest  true  "入驻信息"
// @Success      200   {object}  map[string]interface{}
// @Failure      403   {object}  map[string]string
// @Security     Bearer
// @Router       /tenants/departments/{id}/members [post]
func (h *OrgStructureHandler) AddDepartmentMember(c *gin.Context) {
	ctx := c.Request.Context()
	departmentID, ok := parseDepartmentID(c)
	if !ok {
		return
	}
	var req types.AddDepartmentMemberRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.orgService.AddDepartmentMember(ctx, orgCaller(c), departmentID, req)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"department_id": departmentID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func orgCaller(c *gin.Context) types.Caller {
	return types.CallerFromContext(c.Request.Context())
}

// bindJSON parses the request body; on failure it has already written the
// error to the gin context.
func bindJSON(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		c.Error(apperrors.NewValidationError("invalid request body").WithDetails(err.Error()))
		return false
	}
	return true
}

func parseDepartmentID(c *gin.Context) (uint64, bool) {
	raw := strings.TrimSpace(c.Param("id"))
	if raw == "" {
		c.Error(apperrors.NewValidationError("部门 ID 不能为空"))
		return 0, false
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || v == 0 {
		c.Error(apperrors.NewValidationError("部门 ID 不合法"))
		return 0, false
	}
	return v, true
}

// CreateDepartment godoc
// @Summary      创建部门
// @Description  公司管理者创建部门（子租户）。部门创建后不可改名、不可删除，只能停用。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        body  body  createDepartmentRequest  true  "部门名称"
// @Success      200 {object} handler.DepartmentTopResponse
// @Failure      403   {object}  map[string]string
// @Security     Bearer
// @x-agent      {"id":"org.department_create","role":"admin","risk":"write","label_param":"name","always_confirm":true}
// @x-agent-hint "Creates a department under the company. Company admins only. This changes the organisation structure, so it always asks first."
// @Router       /tenants/departments [post]
func (h *OrgStructureHandler) CreateDepartment(c *gin.Context) {
	ctx := c.Request.Context()
	var req createDepartmentRequest
	if !bindJSON(c, &req) {
		return
	}
	dept, err := h.orgService.CreateDepartment(ctx, orgCaller(c), req.Name)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"name": req.Name})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"department": dept})
}

// ListDepartments godoc
// @Summary      部门列表
// @Description  返回公司内全部部门（含停用的）与成员数。任何登录用户可读，供加入申请页选部门。
// @Tags         组织架构
// @Produce      json
// @Success      200 {object} handler.DepartmentsTopResponse
// @Security     Bearer
// @x-agent      {"id":"org.department_list","risk":"read","max_items":100}
// @x-agent-hint "The company's department tree with headcounts, visible to any member."
// @Router       /tenants/departments [get]
func (h *OrgStructureHandler) ListDepartments(c *gin.Context) {
	ctx := c.Request.Context()
	departments, err := h.orgService.ListDepartments(ctx)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"departments": departments})
}

// ListDepartmentKBs godoc
// @Summary      部门库目录
// @Description  全公司可见的部门库元数据目录（仅名称/所属部门/文档数，不含内容）；已停用部门的库不出现。
// @Tags         组织架构
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /tenants/departments/kbs [get]
func (h *OrgStructureHandler) ListDepartmentKBs(c *gin.Context) {
	ctx := c.Request.Context()
	entries, err := h.orgService.ListCompanyDepartmentKBs(ctx)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries})
}

// SetDepartmentStatus godoc
// @Summary      停用 / 恢复部门
// @Description  公司管理者停用或恢复部门。部门不可删除；停用后成员权限与知识库冻结由检索/详情层执行。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        id    path  string                   true  "部门 ID" extensions(x-agent=department_id)
// @Param        body  body  departmentStatusRequest  true  "目标状态"
// @Success      200 {object} handler.DepartmentTopResponse
// @Security     Bearer
// @x-agent      {"id":"org.department_set_status","role":"admin","risk":"destructive","target":"org.department_get","label":"name"}
// @x-agent-hint "Disables or restores a department. Disabling stops members from reaching it. Company admins only; always asks first."
// @Router       /tenants/departments/{id}/status [put]
func (h *OrgStructureHandler) SetDepartmentStatus(c *gin.Context) {
	ctx := c.Request.Context()
	departmentID, ok := parseDepartmentID(c)
	if !ok {
		return
	}
	var req departmentStatusRequest
	if !bindJSON(c, &req) {
		return
	}
	dept, err := h.orgService.SetDepartmentStatus(ctx, orgCaller(c), departmentID, req.Status)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"department_id": departmentID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"department": dept})
}

// SetDepartmentManager godoc
// @Summary      指定部门管理者
// @Description  公司管理者从公司员工中选一人设为某部门管理者，立即生效（无需重新登录）。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        id    path  string                       true  "部门 ID" extensions(x-agent=department_id)
// @Param        body  body  setDepartmentManagerRequest  true  "目标用户"
// @Success      200 {object} handler.DepartmentTopResponse
// @Security     Bearer
// @x-agent      {"id":"org.department_set_manager","role":"admin","risk":"destructive","target":"org.department_get","label":"name"}
// @x-agent-hint "Appoints a department manager. Company admins only; always asks first."
// @Router       /tenants/departments/{id}/managers [post]
func (h *OrgStructureHandler) SetDepartmentManager(c *gin.Context) {
	ctx := c.Request.Context()
	departmentID, ok := parseDepartmentID(c)
	if !ok {
		return
	}
	var req setDepartmentManagerRequest
	if !bindJSON(c, &req) {
		return
	}
	info, err := h.orgService.SetDepartmentManager(ctx, orgCaller(c), departmentID, req.UserID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"department_id": departmentID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"manager": info})
}

// UnsetDepartmentManager godoc
// @Summary      取消部门管理者
// @Description  把该用户在本部门的管理权限降为普通成员。彻底移出部门走成员管理接口。
// @Tags         组织架构
// @Produce      json
// @Param        id       path  string  true  "部门 ID" extensions(x-agent=department_id)
// @Param        user_id  path  string  true  "用户 ID" extensions(x-agent=user_id)
// @Success      200 {object} handler.DepartmentTopResponse
// @Security     Bearer
// @x-agent      {"id":"org.department_unset_manager","role":"admin","risk":"destructive","target":"org.department_get","label":"name"}
// @x-agent-hint "Removes a department manager. Company admins only; always asks first."
// @Router       /tenants/departments/{id}/managers/{user_id} [delete]
func (h *OrgStructureHandler) UnsetDepartmentManager(c *gin.Context) {
	ctx := c.Request.Context()
	departmentID, ok := parseDepartmentID(c)
	if !ok {
		return
	}
	userID := strings.TrimSpace(c.Param("user_id"))
	if userID == "" {
		c.Error(apperrors.NewValidationError("用户 ID 不能为空"))
		return
	}
	if err := h.orgService.UnsetDepartmentManager(ctx, orgCaller(c), departmentID, userID); err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"department_id": departmentID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// GetDepartment godoc
// @Summary      单个部门详情
// @Description  按 ID 读一个部门的名称、状态与成员数。任何登录用户可读（与部门列表同口径）。
// @Tags         组织架构
// @Produce      json
// @Param        id path string true "部门 ID" extensions(x-agent=department_id)
// @Success      200 {object} handler.DataResponse{data=types.DepartmentSummary}
// @Failure      404 {object} map[string]string
// @Security     Bearer
// @x-agent      {"id":"org.department_get","risk":"read"}
// @x-agent-hint "One department by id: name, status and member count. Use it to confirm which department a change is about to touch."
// @Router       /tenants/departments/{id} [get]
func (h *OrgStructureHandler) GetDepartment(c *gin.Context) {
	ctx := c.Request.Context()
	departmentID, ok := parseDepartmentID(c)
	if !ok {
		return
	}
	dept, err := h.orgService.GetDepartmentByID(ctx, departmentID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"department_id": departmentID})
		c.Error(err)
		return
	}
	var officeCfg *types.TenantOfficeConfig
	if dept.OfficeConfig != nil {
		floor := dept.OfficeConfig.FloorNo
		if floor < 1 {
			floor = 1
		}
		officeCfg = &types.TenantOfficeConfig{
			ZoneColor: dept.OfficeConfig.ZoneColor,
			FloorNo:   floor,
			SortOrder: dept.OfficeConfig.SortOrder,
			ZoneStyle: dept.OfficeConfig.ZoneStyle,
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": types.DepartmentSummary{
		ID: dept.ID, Name: dept.Name, ParentID: dept.ParentID,
		Status: dept.Status, OfficeConfig: officeCfg, CreatedAt: dept.CreatedAt,
	}})
}

// ListDepartmentManagers godoc
// @Summary      部门管理者列表
// @Description  公司或本部门管理者可查看该部门的管理者名单。
// @Tags         组织架构
// @Produce      json
// @Param        id  path  string  true  "部门 ID"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /tenants/departments/{id}/managers [get]
func (h *OrgStructureHandler) ListDepartmentManagers(c *gin.Context) {
	ctx := c.Request.Context()
	departmentID, ok := parseDepartmentID(c)
	if !ok {
		return
	}
	managers, err := h.orgService.ListDepartmentManagers(ctx, orgCaller(c), departmentID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"department_id": departmentID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"managers": managers})
}

// ListCompanyMembers godoc
// @Summary      公司员工列表（设部门管理者用）
// @Description  返回公司根租户与全部部门内的 active 员工（去重，含姓名/邮箱/所属部门），本公司员工可读（设管理者/分享个人库选人）。
// @Tags         组织架构
// @Produce      json
// @Success      200 {object} handler.CompanyMembersTopResponse
// @Failure      403 {object} map[string]string
// @Security     Bearer
// @x-agent      {"id":"org.company_members","risk":"read","max_items":200}
// @x-agent-hint "Every member of the company with their department and role, for picking a department manager."
// @Router       /tenants/company-members [get]
func (h *OrgStructureHandler) ListCompanyMembers(c *gin.Context) {
	ctx := c.Request.Context()
	members, err := h.orgService.ListCompanyMembers(ctx, orgCaller(c))
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"members": members})
}

// CreateJoinRequest godoc
// @Summary      提交加入部门申请
// @Description  无部门用户选择部门并提交申请（理由可选），状态为待审批。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        body  body  createJoinRequestRequest  true  "部门与理由"
// @Success      200 {object} handler.JoinRequestTopResponse
// @Security     Bearer
// @x-agent      {"id":"org.join_request_create","role":"viewer","risk":"write","label_param":"reason","always_confirm":true}
// @x-agent-hint "Asks to join a department. Any member may apply; a company admin reviews it."
// @Router       /tenants/join-requests [post]
func (h *OrgStructureHandler) CreateJoinRequest(c *gin.Context) {
	ctx := c.Request.Context()
	var req createJoinRequestRequest
	if !bindJSON(c, &req) {
		return
	}
	request, err := h.orgService.CreateJoinRequest(ctx, orgCaller(c), req.DeptTenantID, req.Reason)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"dept_tenant_id": req.DeptTenantID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"request": request})
}

// ListMyJoinRequests godoc
// @Summary      我的加入申请
// @Description  返回当前用户自己的加入申请记录。
// @Tags         组织架构
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /tenants/join-requests/mine [get]
func (h *OrgStructureHandler) ListMyJoinRequests(c *gin.Context) {
	ctx := c.Request.Context()
	caller := orgCaller(c)
	requests, err := h.orgService.ListMyJoinRequests(ctx, caller.UserID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"requests": requests})
}

// ListPendingJoinRequests godoc
// @Summary      待审批加入申请
// @Description  公司管理者查看全公司所有部门的待审批申请。
// @Tags         组织架构
// @Produce      json
// @Success      200 {object} handler.JoinRequestsTopResponse
// @Security     Bearer
// @x-agent      {"id":"org.join_request_list","role":"admin","risk":"read","max_items":100}
// @x-agent-hint "Pending join requests awaiting review. Company admins only."
// @Router       /tenants/join-requests [get]
func (h *OrgStructureHandler) ListPendingJoinRequests(c *gin.Context) {
	ctx := c.Request.Context()
	requests, err := h.orgService.ListPendingJoinRequests(ctx, orgCaller(c))
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"requests": requests})
}

// ReviewJoinRequest godoc
// @Summary      审批加入申请
// @Description  action=approve 批准（成为部门成员并自动建个人库）；action=reject 拒绝（可重新申请）。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        id    path  string                    true  "申请 ID" extensions(x-agent=request_id)
// @Param        body  body  reviewJoinRequestRequest  true  "审批动作"
// @Success      200 {object} handler.JoinRequestTopResponse
// @Security     Bearer
// @x-agent      {"id":"org.join_request_review","role":"admin","risk":"write","label_param":"request_id","always_confirm":true}
// @x-agent-hint "Approves or rejects a join request. Moving a person into a department is an organisation change, so it always asks first."
// @Router       /tenants/join-requests/{id}/review [post]
func (h *OrgStructureHandler) ReviewJoinRequest(c *gin.Context) {
	ctx := c.Request.Context()
	requestID := strings.TrimSpace(c.Param("id"))
	if requestID == "" {
		c.Error(apperrors.NewValidationError("申请 ID 不能为空"))
		return
	}
	var req reviewJoinRequestRequest
	if !bindJSON(c, &req) {
		return
	}
	approve := req.Action == "approve"
	request, err := h.orgService.ReviewJoinRequest(ctx, orgCaller(c), requestID, approve)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"request_id": requestID})
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"request": request})
}
