package handler

import (
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// 外部数据源管理 API（阶段3 任务34/35）。
//
// 权限：全部 Admin 级（租户管理员的活）。客户 OA 凭据的增删改查不应
// 开放给普通成员——能配数据源就等于能决定"公司谁可以问哪些表"。
//
// 密码处理：请求体可带 password（创建/更新时），响应体**永不包含**密码；
// 只返回 password_set: bool。

// ExternalDataSourceHandler 外部数据源管理。
type ExternalDataSourceHandler struct {
	svc service.ExternalDataSourceService
	// query 供 Query Playground 端到端问数（任务124/A25）。nil 时 Playground
	// 返回 503（功能未装配）。
	query *service.ExternalDBQueryService
	// models 用于给 Playground 解析可用 chat 模型（NL2SQL 需要）。nil 时
	// Playground 会给出「未配模型」的可操作错误。
	models interfaces.ModelService
}

// NewExternalDataSourceHandler constructs the handler.
func NewExternalDataSourceHandler(
	svc service.ExternalDataSourceService, query *service.ExternalDBQueryService,
) *ExternalDataSourceHandler {
	return &ExternalDataSourceHandler{svc: svc, query: query}
}

// WireQuery 注入 Playground 问数服务（任务124；nil 时 Playground 返回 503）。
func (h *ExternalDataSourceHandler) WireQuery(q *service.ExternalDBQueryService) {
	h.query = q
}

// WireModels 注入模型目录（Playground 的 NL2SQL 模型解析用）。
func (h *ExternalDataSourceHandler) WireModels(m interfaces.ModelService) {
	h.models = m
}

// externalDSCreateRequest 创建/更新请求体。
type externalDSRequest struct {
	Name     string `json:"name" binding:"required"`
	Driver   string `json:"driver" binding:"required"`
	Host     string `json:"host" binding:"required"`
	Port     int    `json:"port" binding:"required"`
	Database string `json:"database_name" binding:"required"`
	Username string `json:"username" binding:"required"`
	// Password 明文只在请求里出现；留空表示更新时不改密码。
	Password string `json:"password"`
	TLSMode  string `json:"tls_mode"`
}

func (r *externalDSRequest) toInput() service.CreateExternalDataSourceInput {
	return service.CreateExternalDataSourceInput{
		Name: r.Name, Driver: r.Driver, Host: r.Host, Port: r.Port,
		Database: r.Database, Username: r.Username,
		Password: r.Password, TLSMode: r.TLSMode,
	}
}

// tenantIDFromContext 取当前租户；0 表示上下文缺失。
//
// 用 types.CallerFromContext（与 kb_tier_admin / feedback 等企业端点同一来源），
// 而不是 c.GetUint64(types.TenantIDContextKey.String())：后者只认 gin
// context 里的 uint64 值，在 API-key 路径与集成测试里都取不到，
// 会让所有接口返回 401/tenant required。Caller 是认证层统一注入的。
func tenantIDFromContext(c *gin.Context) uint64 {
	return types.CallerFromContext(c.Request.Context()).TenantID
}

// externalDSID 取路径里的数据源 id。
//
// 参数名必须与路由注册一致（routes_enterprise.go 用的是 :ds_id）。
// 曾用 c.Param("id") 而路由是 :ds_id —— 取到空串，导致 GET/Test/Enable
// 全部 404，而 LIST 正常（不取路径参数），排查时很容易误判成租户问题。
func externalDSID(c *gin.Context) string {
	return c.Param("ds_id")
}

// Create godoc
// @Summary 创建外部数据源
// @Tags 企业平台-外部数据源
// @Param id path string true "空间 ID"
// @Router /tenants/{id}/external-data-sources [post]
func (h *ExternalDataSourceHandler) Create(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	if tenantID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "error": "tenant required"})
		return
	}
	var req externalDSRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	ds, err := h.svc.Create(c.Request.Context(), tenantID, req.toInput())
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": ds.View()})
}

// List godoc
// @Summary 列外部数据源
// @Tags 企业平台-外部数据源
// @Produce json
// @Param id path string true "空间 ID" extensions(x-agent=workspace_id)
// @Success 200 {object} handler.DataResponse{data=[]types.ExternalDataSourceView}
// @Security Bearer
// @x-agent {"id":"external_ds.list","role":"admin","risk":"read","max_items":100}
// @x-agent-hint "Configured external databases (OA/ERP data hub) with driver, status and last test result. Company admins only; the password is never returned."
// @Router /tenants/{id}/external-data-sources [get]
func (h *ExternalDataSourceHandler) List(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	if tenantID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "error": "tenant required"})
		return
	}
	rows, err := h.svc.List(c.Request.Context(), tenantID)
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	// 一律走 View：即使服务层出错也不会把密文漏出来。
	views := make([]types.ExternalDataSourceView, 0, len(rows))
	for _, ds := range rows {
		views = append(views, ds.View())
	}
	c.JSON(http.StatusOK, gin.H{
		"success":           true,
		"data":              views,
		"demo_seed_enabled": service.IsDemoSeedEnabled(),
	})
}

// Get godoc
// @Summary 取单个外部数据源
// @Tags 企业平台-外部数据源
// @Produce json
// @Param id path string true "空间 ID" extensions(x-agent=workspace_id)
// @Param ds_id path string true "数据源 ID" extensions(x-agent=ds_id)
// @Success 200 {object} handler.DataResponse{data=types.ExternalDataSourceView}
// @Security Bearer
// @x-agent {"id":"external_ds.get","role":"admin","risk":"read"}
// @x-agent-hint "One external database's configuration summary. Never returns the password."
// @Router /tenants/{id}/external-data-sources/{ds_id} [get]
func (h *ExternalDataSourceHandler) Get(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	ds, err := h.svc.Get(c.Request.Context(), tenantID, externalDSID(c))
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": ds.View()})
}

// Update godoc
// @Summary 更新外部数据源
// @Tags 企业平台-外部数据源
// @Param id path string true "空间 ID"
// @Param ds_id path string true "数据源 ID"
// @Router /tenants/{id}/external-data-sources/{ds_id} [put]
func (h *ExternalDataSourceHandler) Update(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	var req externalDSRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	ds, err := h.svc.Update(c.Request.Context(), tenantID, externalDSID(c), req.toInput())
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": ds.View()})
}

// Delete godoc
// @Summary 删除外部数据源
// @Tags 企业平台-外部数据源
// @Param id path string true "空间 ID"
// @Param ds_id path string true "数据源 ID"
// @Router /tenants/{id}/external-data-sources/{ds_id} [delete]
func (h *ExternalDataSourceHandler) Delete(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	if err := h.svc.Delete(c.Request.Context(), tenantID, externalDSID(c)); err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// Test godoc
// @Summary 测试连接并校验只读
// @Description 建连 + 只读校验；未通过时数据源不得启用
// @Tags 企业平台-外部数据源
// @Param id path string true "空间 ID"
// @Param ds_id path string true "数据源 ID"
// @Router /tenants/{id}/external-data-sources/{ds_id}/test [post]
func (h *ExternalDataSourceHandler) Test(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	res, err := h.svc.Test(c.Request.Context(), tenantID, externalDSID(c))
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"read_only": res.ReadOnly,
		"evidence":  res.Evidence,
		"reason":    res.Reason,
	})
}

// Enable godoc
// @Summary 启用外部数据源
// @Description 仅当只读校验通过时可启用
// @Tags 企业平台-外部数据源
// @Param id path string true "空间 ID"
// @Param ds_id path string true "数据源 ID"
// @Router /tenants/{id}/external-data-sources/{ds_id}/enable [post]
func (h *ExternalDataSourceHandler) Enable(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	if err := h.svc.Enable(c.Request.Context(), tenantID, externalDSID(c)); err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// Disable godoc
// @Summary 停用外部数据源
// @Tags 企业平台-外部数据源
// @Param id path string true "空间 ID"
// @Param ds_id path string true "数据源 ID"
// @Router /tenants/{id}/external-data-sources/{ds_id}/disable [post]
func (h *ExternalDataSourceHandler) Disable(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	if err := h.svc.Disable(c.Request.Context(), tenantID, externalDSID(c)); err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ScanSchema godoc
// @Summary 探测 Schema
// @Description 读取表/列结构；已配好的白名单与敏感标记不会被覆盖
// @Tags 企业平台-外部数据源
// @Produce json
// @Param id path string true "空间 ID" extensions(x-agent=workspace_id)
// @Param ds_id path string true "数据源 ID" extensions(x-agent=ds_id)
// @Success 200 {object} handler.ExternalDSScanResponse
// @Security Bearer
// @x-agent {"id":"external_ds.scan","role":"admin","risk":"probe"}
// @x-agent-hint "Probes the database schema and keeps existing whitelist choices. Hits the external database; do not loop."
// @Router /tenants/{id}/external-data-sources/{ds_id}/scan [post]
func (h *ExternalDataSourceHandler) ScanSchema(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	schema, err := h.svc.ScanSchema(c.Request.Context(), tenantID, externalDSID(c))
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"tables":  len(schema.Tables),
		"columns": len(schema.Columns),
	})
}

// ListTables godoc
// @Summary 表白名单（含未启用项）
// @Tags 企业平台-外部数据源
// @Produce json
// @Param id path string true "空间 ID" extensions(x-agent=workspace_id)
// @Param ds_id path string true "数据源 ID" extensions(x-agent=ds_id)
// @Success 200 {object} handler.DataResponse{data=[]types.ExternalDBTable}
// @Security Bearer
// @x-agent {"id":"external_ds.list_tables","role":"admin","risk":"read","max_items":200}
// @x-agent-hint "Tables of an external database with their enabled flag. Company admins only."
// @Router /tenants/{id}/external-data-sources/{ds_id}/tables [get]
func (h *ExternalDataSourceHandler) ListTables(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	rows, err := h.svc.ListTables(c.Request.Context(), tenantID, externalDSID(c))
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// ListColumns godoc
// @Summary 列清单（含业务名与敏感标记）
// @Tags 企业平台-外部数据源
// @Param id path string true "空间 ID"
// @Param ds_id path string true "数据源 ID"
// @Router /tenants/{id}/external-data-sources/{ds_id}/columns [get]
func (h *ExternalDataSourceHandler) ListColumns(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	rows, err := h.svc.ListColumns(c.Request.Context(), tenantID, externalDSID(c))
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// SetTableEnabled godoc
// @Summary 启用/停用一张表
// @Tags 企业平台-外部数据源
// @Param id path string true "空间 ID"
// @Param ds_id path string true "数据源 ID"
// @Param table path string true "表名"
// @Router /tenants/{id}/external-data-sources/{ds_id}/tables/{table} [put]
func (h *ExternalDataSourceHandler) SetTableEnabled(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	err := h.svc.SetTableEnabled(
		c.Request.Context(), tenantID, externalDSID(c), c.Param("table"), body.Enabled)
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// UpdateColumnMeta godoc
// @Summary 设置列业务名/敏感标记
// @Tags 企业平台-外部数据源
// @Param id path string true "空间 ID"
// @Param ds_id path string true "数据源 ID"
// @Param table path string true "表名"
// @Param column path string true "列名"
// @Router /tenants/{id}/external-data-sources/{ds_id}/tables/{table}/columns/{column} [put]
func (h *ExternalDataSourceHandler) UpdateColumnMeta(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	var body struct {
		BusinessName string `json:"business_name"`
		Sensitive    bool   `json:"sensitive"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	err := h.svc.UpdateColumnMeta(
		c.Request.Context(), tenantID, externalDSID(c),
		c.Param("table"), c.Param("column"), body.BusinessName, body.Sensitive)
	if err != nil {
		writeExternalDSError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// writeExternalDSError 把服务层错误映射成 HTTP 状态码。
// NotFound 不区分"不存在"与"不属于你"——防枚举。
func writeExternalDSError(c *gin.Context, err error) {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) && appErr != nil {
		status := appErr.HTTPCode
		if status == 0 {
			status = http.StatusInternalServerError
		}
		c.JSON(status, gin.H{"success": false, "error": i18n.Localize(c.Request.Context(), appErr.Message)})
		return
	}
	switch {
	case errors.Is(err, service.ErrDemoSeedDisabled):
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
	case errors.Is(err, service.ErrExternalDSNotFound):
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "datasource not found"})
	case errors.Is(err, service.ErrExternalDSInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
	case errors.Is(err, service.ErrExternalDBConnect):
		// 连接失败属于"上游不可用"，502 比 500 更能表达语义；
		// 错误文本已由连接器抹掉密码。
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "error": err.Error()})
	case errors.Is(err, service.ErrExternalDBNotReadOnly):
		// 可写账号：客户端错误（配置问题），不是服务端故障。
		c.JSON(http.StatusUnprocessableEntity, gin.H{"success": false, "error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "internal error"})
	}
}
