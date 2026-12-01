package handler

import (
	"net/http"
	"strconv"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// UpdateDepartment 任务184/A95：公司管理员修改部门名与 3D 空间配置。
//
// @Summary      修改部门名称与空间配置
// @Description  公司管理员专属；仍禁止物理删除部门，写 department.updated 审计并广播 org_changed。
// @Tags         组织架构
// @Accept       json
// @Produce      json
// @Param        id   path      string                     true  "部门 ID"
// @Param        body body      types.DepartmentOfficeUpdate true "部门空间补丁"
// @Success       200  {object}  map[string]interface{}
// @Failure       403  {object}  map[string]string
// @Security     Bearer
// @Router       /tenants/{id}/departments/{dept_id} [patch]
func (h *OrgStructureHandler) UpdateDepartment(c *gin.Context) {
	raw := c.Param("dept_id")
	if raw == "" {
		raw = c.Param("id")
	}
	departmentID, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || departmentID == 0 {
		c.Error(apperrors.NewValidationError("部门 ID 不合法"))
		return
	}
	var req types.DepartmentOfficeUpdate
	if !bindJSON(c, &req) {
		return
	}
	dept, err := h.orgService.UpdateDepartment(c.Request.Context(), orgCaller(c), departmentID, req)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"department": dept})
}
