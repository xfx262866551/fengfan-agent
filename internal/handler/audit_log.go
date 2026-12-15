package handler

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

// AuditLogHandler exposes the per-tenant audit-log feed (PR 6, #1303) as
// well as secure export and retention purge endpoints (Task 158 / A84).
type AuditLogHandler struct {
	auditService    interfaces.AuditLogService
	orgService      interfaces.OrgStructureService
	retentionRunner *service.AuditLogRetentionRunner
}

// NewAuditLogHandler constructs the handler.
func NewAuditLogHandler(auditService interfaces.AuditLogService) *AuditLogHandler {
	return &AuditLogHandler{auditService: auditService}
}

// SetOrgService attaches OrgStructureService for company-root-admin checks on export/purge.
func (h *AuditLogHandler) SetOrgService(org interfaces.OrgStructureService) {
	if h != nil {
		h.orgService = org
	}
}

// SetRetentionRunner attaches AuditLogRetentionRunner for manual retention purge triggers.
func (h *AuditLogHandler) SetRetentionRunner(r *service.AuditLogRetentionRunner) {
	if h != nil {
		h.retentionRunner = r
	}
}

// auditLogListResponse is the response envelope for ListTenantAuditLog. The
// cursor is the integer id of the last entry, or 0 if no more rows remain.
type auditLogListResponse struct {
	Success bool              `json:"success"`
	Data    []*types.AuditLog `json:"data"`
	// NextCursor is the id of the last entry on this page, 0 when it is empty.
	NextCursor uint64 `json:"next_cursor" extensions:"x-agent"`
}

// ListTenantAuditLog godoc
// @Summary      获取空间审计日志
// @Description  返回该空间最近的审计事件，按 id 倒序。游标分页：将上次响应的 next_cursor 作为下一次请求的 after_id。
// @Tags         审计日志
// @Produce      json
// @Param        id        path   string  true   "空间ID" extensions(x-agent=workspace_id)
// @Param        after_id  query  int     false  "游标：返回 id 小于此值的记录（默认从最新开始）"
// @Param        limit     query  int     false  "页大小，1-100，默认 50" extensions(x-agent,x-agent-maximum=100)
// @Param        action    query  string  false  "按 action 精确过滤（如 rbac.member_added / rbac.access_denied）" extensions(x-agent)
// @Param        outcome   query  string  false  "按 outcome 精确过滤（success / denied）" extensions(x-agent)
// @Param        actor     query  string  false  "按 actor_user_id 精确过滤"
// @Success      200  {object}  auditLogListResponse
// @Failure      400  {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Security     ApiKeyAuth
// @x-agent      {"id":"audit.list","role":"admin","risk":"read","max_items":100}
// @x-agent-hint "The workspace audit trail, newest first: who did what, outcome, and when. Auditors and above only. Paging uses next_cursor as after_id."
// @Router       /tenants/{id}/audit-log [get]
// @Security     Bearer
func (h *AuditLogHandler) ListTenantAuditLog(c *gin.Context) {
	ctx := c.Request.Context()
	tenantID, ok := parseTenantIDFromPath(c)
	if !ok {
		// parseTenantIDFromPath has already attached an error to gin.
		return
	}

	// after_id cursor — invalid values are tolerated (treated as "from
	// the top") so a misconfigured client doesn't see a hard 400 on
	// the empty / first request. Tighter validation belongs at the
	// frontend.
	var afterID uint64
	if raw := c.Query("after_id"); raw != "" {
		if v, err := strconv.ParseUint(raw, 10, 64); err == nil {
			afterID = v
		}
	}
	limit := 0 // 0 lets the repository pick its default (50)
	if raw := c.Query("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}

	q := &interfaces.AuditLogQuery{
		AfterID:          afterID,
		Limit:            limit,
		Action:           types.AuditAction(c.Query("action")),
		Outcome:          types.AuditOutcome(c.Query("outcome")),
		ActorUserID:      c.Query("actor"),
		ScopeType:        c.Query("scope_type"),
		ScopeID:          c.Query("scope_id"),
		ExcludeScopeType: "knowledge_base",
		CreatedAfter:     parseAuditTime(c.Query("start_time")),
		CreatedBefore:    parseAuditTime(c.Query("end_time")),
	}

	entries, err := h.auditService.List(ctx, tenantID, q)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"tenant_id": tenantID})
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	// next_cursor is the smallest id in the page (since rows are sorted
	// id DESC). Empty page ⇒ 0, telling the client there's nothing
	// older to fetch.
	var nextCursor uint64
	if n := len(entries); n > 0 {
		nextCursor = entries[n-1].ID
	}

	c.JSON(http.StatusOK, auditLogListResponse{
		Success:    true,
		Data:       entries,
		NextCursor: nextCursor,
	})
}

// ListKnowledgeBaseActivity returns the durable activity projection for one
// knowledge base. The route has already resolved KB access; this handler adds
// an owner-tenant check so organization-shared consumers cannot inspect source
// workspace actors or configuration history.
// @Summary      获取知识库活动记录
// @Description  返回知识库的重要变更与后台任务入口。仅知识库创建者或所属空间管理员可读，共享空间不可读。
// @Description  按 id 倒序；把 next_cursor 作为 after_id 取下一页，返回空列表表示没有更多。
// @Tags         知识库
// @Produce      json
// @Param        id        path   string  true   "知识库ID"  extensions(x-agent=knowledge_base_id)
// @Param        after_id  query  int     false  "游标：返回 id 小于此值的记录"  extensions(x-agent=cursor)
// @Param        limit     query  int     false  "页大小"  minimum(1)  maximum(100)  default(50)  extensions(x-agent,x-agent-maximum=50)
// @Param        action    query  string  false  "按 action 精确过滤，如 knowledge.deleted"  extensions(x-agent)
// @Param        outcome   query  string  false  "结果过滤"  Enums(success,accepted,partial,failed,denied,canceled)  extensions(x-agent)
// @Param        actor     query  string  false  "按 actor_user_id 精确过滤"
// @Success      200  {object}  auditLogListResponse
// @Failure      403  {object}  github_com_Tencent_WeKnora_internal_errors.AppError  "非创建者或管理员，或知识库来自其他空间"
// @Failure      404  {object}  github_com_Tencent_WeKnora_internal_errors.AppError  "知识库不存在"
// @Security     Bearer
// @x-agent      {"id":"knowledge_base.list_activity","risk":"read","role":"contributor"}
// @x-agent-hint "Newest first; only the creator or a workspace admin may read it. Assistant actions carry via=agent."
// @Router       /knowledge-bases/{id}/activity [get]
func (h *AuditLogHandler) ListKnowledgeBaseActivity(c *gin.Context) {
	ctx := c.Request.Context()
	kbID := c.Param("id")
	access, ok := middleware.KBAccessFromContext(c)
	if !ok || access == nil || access.KnowledgeBase == nil || access.KnowledgeBase.ID != kbID {
		c.Error(errors.NewNotFoundError("knowledge base not found"))
		return
	}
	callerTenantID := c.GetUint64(types.TenantIDContextKey.String())
	if callerTenantID == 0 || access.KnowledgeBase.TenantID != callerTenantID {
		c.Error(errors.NewForbiddenError("knowledge base activity is only available in the owner workspace"))
		return
	}
	actorID, _ := types.UserIDFromContext(ctx)
	role := types.TenantRoleFromContext(ctx)
	if access.KnowledgeBase.CreatorID != actorID && !role.HasPermission(types.TenantRoleAdmin) {
		c.Error(errors.NewForbiddenError("knowledge base activity requires creator or admin access"))
		return
	}

	afterID, limit := parseAuditCursor(c)
	q := &interfaces.AuditLogQuery{
		AfterID:     afterID,
		Limit:       limit,
		Action:      types.AuditAction(c.Query("action")),
		Outcome:     types.AuditOutcome(c.Query("outcome")),
		ActorUserID: c.Query("actor"),
		ScopeType:   "knowledge_base",
		ScopeID:     kbID,
	}
	entries, err := h.auditService.List(ctx, access.KnowledgeBase.TenantID, q)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"knowledge_base_id": kbID})
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	var nextCursor uint64
	if n := len(entries); n > 0 {
		nextCursor = entries[n-1].ID
	}
	c.JSON(http.StatusOK, auditLogListResponse{
		Success: true, Data: entries, NextCursor: nextCursor,
	})
}

func parseAuditCursor(c *gin.Context) (uint64, int) {
	var afterID uint64
	if raw := c.Query("after_id"); raw != "" {
		if v, err := strconv.ParseUint(raw, 10, 64); err == nil {
			afterID = v
		}
	}
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	return afterID, limit
}

func parseAuditTime(raw string) *time.Time {
	if raw == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil
	}
	return &parsed
}

// ListSystemAuditLog godoc
// @Summary      获取平台审计日志
// @Description  返回 system-scope（tenant_id=0）的审计事件，覆盖 system.setting_changed / system.admin_promoted / system.admin_revoked 等 SystemAdmin 操作。按 id 倒序的游标分页。
// @Tags         审计日志
// @Produce      json
// @Param        after_id  query  int     false  "游标：返回 id 小于此值的记录（默认从最新开始）"
// @Param        limit     query  int     false  "页大小，1-100，默认 50"
// @Param        action    query  string  false  "按 action 精确过滤（如 system.setting_changed）"
// @Param        outcome   query  string  false  "按 outcome 精确过滤（success / denied）"
// @Param        actor     query  string  false  "按 actor_user_id 精确过滤"
// @Success      200  {object}  auditLogListResponse
// @Failure      500  {object}  github_com_Tencent_WeKnora_internal_errors.AppError
// @Security     ApiKeyAuth
// @Router       /system/admin/audit-log [get]
//
// Mounted on /api/v1/system/admin/audit-log under the SystemAdmin()
// guard. Unlike ListTenantAuditLog this route is *not* tenant-scoped:
// the system_settings table, admin promote/revoke, and the
// apply-default-storage-quota bulk write all emit audit rows with
// tenant_id=0 (see audit_log.go for the action constants). Those rows
// would never surface in any tenant's audit feed, so this endpoint
// fixes the "wrote audit, can't see it" gap.
// @Security     Bearer
func (h *AuditLogHandler) ListSystemAuditLog(c *gin.Context) {
	ctx := c.Request.Context()

	// Cursor / page-size parsing mirrors ListTenantAuditLog so the
	// frontend can share the same call shape; tolerant of garbage
	// because the empty / first request shouldn't bounce.
	var afterID uint64
	if raw := c.Query("after_id"); raw != "" {
		if v, err := strconv.ParseUint(raw, 10, 64); err == nil {
			afterID = v
		}
	}
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}

	q := &interfaces.AuditLogQuery{
		AfterID:     afterID,
		Limit:       limit,
		Action:      types.AuditAction(c.Query("action")),
		Outcome:     types.AuditOutcome(c.Query("outcome")),
		ActorUserID: c.Query("actor"),
	}

	// tenant_id=0 is the system-scope convention; see
	// AuditActionSystemSettingChanged comment in types/audit_log.go.
	entries, err := h.auditService.List(ctx, 0, q)
	if err != nil {
		logger.Error(ctx, err)
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	var nextCursor uint64
	if n := len(entries); n > 0 {
		nextCursor = entries[n-1].ID
	}

	c.JSON(http.StatusOK, auditLogListResponse{
		Success:    true,
		Data:       entries,
		NextCursor: nextCursor,
	})
}

const maxAuditExportRows = 5000

type auditPurgeRequest struct {
	RetentionDays *int `json:"retention_days"`
}

// ExportTenantAuditLog exports a tenant's audit log as CSV (Excel formula-injection sanitized) or JSONL.
// Strictly restricted to company root administrators (non-company-admin -> 403).
// Filters match ListTenantAuditLog so both views stay consistent.
func (h *AuditLogHandler) ExportTenantAuditLog(c *gin.Context) {
	tenantID, ok := parseTenantIDFromPath(c)
	if !ok {
		return
	}
	h.exportAuditLog(c, tenantID, true, fmt.Sprintf("tenant-%d", tenantID))
}

// ExportSystemAuditLog exports system-scope (tenant_id=0) audit logs as CSV or JSONL.
// Strictly restricted to company root administrators.
func (h *AuditLogHandler) ExportSystemAuditLog(c *gin.Context) {
	h.exportAuditLog(c, 0, false, "system")
}

// PurgeTenantAuditLog godoc
// @Summary      清理本空间审计日志（按保留期）
// @Description  仅删除目标租户自己的过期审计行，绝不动 tenant_id=0 或其它租户。
// @Tags         审计日志
// @Produce      json
// @Param        id path string true "空间ID" extensions(x-agent=workspace_id)
// @Success      200 {object} handler.SuccessResponse
// @Security     Bearer
// @x-agent      {"id":"audit.purge","role":"admin","risk":"destructive","label_param":"workspace_id"}
// @x-agent-hint "Deletes this workspace’s expired audit rows per the retention policy. Company admins only and always asks first; rows of other workspaces are never touched."
// @Router       /tenants/{id}/audit-log/purge [post]
func (h *AuditLogHandler) PurgeTenantAuditLog(c *gin.Context) {
	tenantID, ok := parseTenantIDFromPath(c)
	if !ok {
		return
	}
	h.purgeAuditLog(c, tenantID, true)
}

// PurgeSystemAuditLog triggers platform-wide audit retention cleanup from the system-admin audit view.
func (h *AuditLogHandler) PurgeSystemAuditLog(c *gin.Context) {
	h.purgeAuditLog(c, 0, false)
}

func (h *AuditLogHandler) exportAuditLog(c *gin.Context, tenantID uint64, _ bool, label string) {
	ctx := c.Request.Context()
	if !callerIsCompanyAdmin(ctx, h.orgService) {
		c.Error(errors.NewForbiddenError("仅公司管理员可导出审计日志"))
		return
	}
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "csv")))
	if format != "csv" && format != "jsonl" {
		c.Error(errors.NewBadRequestError("不支持的导出格式，仅支持 csv 或 jsonl"))
		return
	}

	excludeScope := ""
	if tenantID != 0 {
		excludeScope = "knowledge_base"
	}
	entries := make([]*types.AuditLog, 0, 100)
	var afterID uint64
	for len(entries) < maxAuditExportRows {
		q := &interfaces.AuditLogQuery{
			AfterID:          afterID,
			Limit:            100,
			Action:           types.AuditAction(c.Query("action")),
			Outcome:          types.AuditOutcome(c.Query("outcome")),
			ActorUserID:      c.Query("actor"),
			ScopeType:        c.Query("scope_type"),
			ScopeID:          c.Query("scope_id"),
			ExcludeScopeType: excludeScope,
			CreatedAfter:     parseAuditTime(c.Query("start_time")),
			CreatedBefore:    parseAuditTime(c.Query("end_time")),
		}
		batch, err := h.auditService.List(ctx, tenantID, q)
		if err != nil {
			logger.ErrorWithFields(ctx, err, map[string]interface{}{"tenant_id": tenantID, "format": format})
			c.Error(errors.NewInternalServerError(err.Error()))
			return
		}
		if len(batch) == 0 {
			break
		}
		entries = append(entries, batch...)
		afterID = batch[len(batch)-1].ID
		if len(batch) < 100 {
			break
		}
	}
	if len(entries) > maxAuditExportRows {
		entries = entries[:maxAuditExportRows]
	}

	var payload []byte
	var contentType string
	var filename string
	if format == "csv" {
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{
			"id", "tenant_id", "actor_user_id", "actor_role", "action",
			"scope_type", "scope_id", "target_type", "target_id", "target_user_id",
			"request_path", "request_method", "outcome", "details", "created_at",
		})
		for _, row := range entries {
			if row == nil {
				continue
			}
			record := []string{
				utils.SanitizeCSVCell(strconv.FormatUint(row.ID, 10)),
				utils.SanitizeCSVCell(strconv.FormatUint(row.TenantID, 10)),
				utils.SanitizeCSVCell(row.ActorUserID),
				utils.SanitizeCSVCell(row.ActorRole),
				utils.SanitizeCSVCell(string(row.Action)),
				utils.SanitizeCSVCell(row.ScopeType),
				utils.SanitizeCSVCell(row.ScopeID),
				utils.SanitizeCSVCell(row.TargetType),
				utils.SanitizeCSVCell(row.TargetID),
				utils.SanitizeCSVCell(row.TargetUserID),
				utils.SanitizeCSVCell(row.RequestPath),
				utils.SanitizeCSVCell(row.RequestMethod),
				utils.SanitizeCSVCell(string(row.Outcome)),
				utils.SanitizeCSVCell(string(row.Details)),
				utils.SanitizeCSVCell(row.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")),
			}
			_ = w.Write(record)
		}
		w.Flush()
		if err := w.Error(); err != nil {
			c.Error(errors.NewInternalServerError(err.Error()))
			return
		}
		payload = append([]byte{0xEF, 0xBB, 0xBF}, buf.Bytes()...)
		contentType = "text/csv; charset=utf-8"
		filename = fmt.Sprintf("audit-logs-%s.csv", label)
	} else {
		var buf bytes.Buffer
		for _, row := range entries {
			if row == nil {
				continue
			}
			line, err := json.Marshal(row)
			if err != nil {
				c.Error(errors.NewInternalServerError(err.Error()))
				return
			}
			buf.Write(line)
			buf.WriteByte('\n')
		}
		payload = buf.Bytes()
		contentType = "application/x-ndjson; charset=utf-8"
		filename = fmt.Sprintf("audit-logs-%s.jsonl", label)
	}

	actorID, _ := types.UserIDFromContext(ctx)
	exportDetails, _ := json.Marshal(map[string]any{
		"format": format,
		"count":  len(entries),
	})
	_ = h.auditService.Log(ctx, &types.AuditLog{
		TenantID:      tenantID,
		ActorUserID:   actorID,
		ActorRole:     string(types.TenantRoleFromContext(ctx)),
		Action:        types.AuditActionAuditExported,
		ScopeType:     "",
		ScopeID:       label,
		RequestPath:   c.FullPath(),
		RequestMethod: c.Request.Method,
		Outcome:       types.AuditOutcomeSuccess,
		Details:       types.JSON(exportDetails),
	})

	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, contentType, payload)
}

func (h *AuditLogHandler) purgeAuditLog(c *gin.Context, tenantID uint64, tenantScoped bool) {
	ctx := c.Request.Context()
	if !callerIsCompanyAdmin(ctx, h.orgService) {
		c.Error(errors.NewForbiddenError("仅公司管理员可执行审计日志保留清理"))
		return
	}
	var req auditPurgeRequest
	if c.Request.Body != nil {
		dec := json.NewDecoder(c.Request.Body)
		if err := dec.Decode(&req); err != nil {
			if err != io.EOF {
				c.Error(errors.NewBadRequestError("请求体格式错误"))
				return
			}
		} else if extraErr := dec.Decode(&struct{}{}); extraErr != io.EOF {
			c.Error(errors.NewBadRequestError("请求体包含多余的非法字符"))
			return
		}
	}
	var days int
	if req.RetentionDays != nil {
		days = *req.RetentionDays
		if days < 1 || days > 3650 {
			c.Error(errors.NewBadRequestError("保留天数必须在 1-3650 之间"))
			return
		}
	} else {
		if h.retentionRunner != nil {
			days = h.retentionRunner.RetentionDays()
		}
		if days < 1 || days > 3650 {
			c.Error(errors.NewBadRequestError("请提供有效的保留天数（1-3650）或配置全局审计保留天数"))
			return
		}
	}

	var deleted int64
	var err error
	if tenantScoped {
		tenantIDs := []uint64{tenantID}
		if h.retentionRunner != nil {
			deleted, err = h.retentionRunner.PurgeForTenantsNow(ctx, tenantIDs, days)
		} else {
			deleted, err = h.auditService.PurgeForTenants(ctx, tenantIDs, days)
		}
	} else {
		if h.retentionRunner != nil {
			deleted, err = h.retentionRunner.PurgeNow(ctx, days)
		} else {
			deleted, err = h.auditService.Purge(ctx, days)
		}
	}
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"retention_days": days})
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	actorID, _ := types.UserIDFromContext(ctx)
	purgeDetails, _ := json.Marshal(map[string]any{
		"retention_days": days,
		"deleted_count":  deleted,
	})
	_ = h.auditService.Log(ctx, &types.AuditLog{
		TenantID:      tenantID,
		ActorUserID:   actorID,
		ActorRole:     string(types.TenantRoleFromContext(ctx)),
		Action:        types.AuditActionAuditPurged,
		ScopeType:     "",
		ScopeID:       strconv.Itoa(days),
		RequestPath:   c.FullPath(),
		RequestMethod: c.Request.Method,
		Outcome:       types.AuditOutcomeSuccess,
		Details:       types.JSON(purgeDetails),
	})

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"retention_days": days,
			"deleted_count":  deleted,
		},
	})
}
