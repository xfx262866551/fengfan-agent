package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/common"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/observability"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// 任务180/A91：团队实时态势的 HTTP 面（design D5）。
//
// 三个端点，全部由服务层做范围裁剪，handler 只负责参数与传输：
//
//	GET /tenants/:id/office/presence              快照（可 ?dept_tenant_id= 下钻）
//	GET /tenants/:id/office/stream                SSE（心跳 + 350ms 节流合并）
//	GET /tenants/:id/office/members/:user_id/timeline  脱敏时间轴
//
// **隐私**：响应体只可能是 types 包里的白名单 DTO，本文件不拼装任何自由字段。

const (
	// officeSSEHeartbeat 是心跳间隔；客户端断线探测与中间件超时靠它保活。
	officeSSEHeartbeat = 20 * time.Second
	// officeSSEThrottle 是推送节流窗口（design D5 要求 350ms 合并）。
	officeSSEThrottle = 350 * time.Millisecond
	// officeSSEMaxDuration 是单连接最长存活时间，到点主动收尾（避免僵尸连接）。
	officeSSEMaxDuration = 30 * time.Minute
)

// OfficeCollaborationServicePort 是处理器看到的最小服务面。
type OfficeCollaborationServicePort interface {
	ResolveScope(ctx context.Context, pathTenantID uint64, requestedDept uint64) (*service.OfficeScope, error)
	Presence(ctx context.Context, scope *service.OfficeScope) (*types.OfficePresenceSnapshot, error)
	Timeline(ctx context.Context, scope *service.OfficeScope, targetUserID string) (*types.OfficeMemberTimeline, error)
	// AISeatActivity 任务187/A98：AI 工位只读脱敏运行摘要（近 7 日）。
	AISeatActivity(ctx context.Context, scope *service.OfficeScope, userID string) (*types.OfficeAIRunSummary, error)
}

// OfficeStreamSource 是 SSE 需要的订阅面（与聚合器解耦，便于测试注入）。
type OfficeStreamSource interface {
	Subscribe(tenantID uint64, userID string) *service.PresenceSubscriber
	Unsubscribe(sub *service.PresenceSubscriber)
	// TouchUserActivity 任务184/A95：SSE 建立即视为在线活跃。
	TouchUserActivity(tenantID uint64, userID string)
}

// OfficeWeatherPort 任务209/A115：只读园区天气查询窄接口。
type OfficeWeatherPort interface {
	GetWeather(ctx context.Context, lat, lon *float64) types.OfficeWeatherSnapshot
}

// OfficeAvatarSelfUpdater 任务209/A115：本人自助更新 3D 数字形象窄接口。
type OfficeAvatarSelfUpdater interface {
	UpdateSelfAvatar(ctx context.Context, userID, variant string) (string, error)
}

// OfficeKnockPort 任务220/A126：3D 数字办公室「空间轻协同（敲门轻会话与安全卡片共享）」窄接口。
type OfficeKnockPort interface {
	SendKnock(ctx context.Context, pathTenantID uint64, req types.OfficeKnockCreateRequest) (*types.OfficeKnockItem, error)
	ListInbox(ctx context.Context, pathTenantID uint64) ([]*types.OfficeKnockItem, error)
	AckKnock(ctx context.Context, pathTenantID uint64, knockID, action string) (*types.OfficeKnockItem, error)
}

// OfficeFocusPort 任务224/P1-12：本人专注勿扰状态切换窄接口。
type OfficeFocusPort interface {
	SetFocusMode(ctx context.Context, pathTenantID uint64, focus bool) (bool, error)
}

// OfficeCollaborationHandler 暴露实时态势与时间轴。
type OfficeCollaborationHandler struct {
	service OfficeCollaborationServicePort
	stream  OfficeStreamSource
	weather OfficeWeatherPort
	avatars OfficeAvatarSelfUpdater
	knocks  OfficeKnockPort
	focus   OfficeFocusPort
}

// NewOfficeCollaborationHandler 构造处理器。
func NewOfficeCollaborationHandler(
	svc OfficeCollaborationServicePort, stream OfficeStreamSource,
) *OfficeCollaborationHandler {
	h := &OfficeCollaborationHandler{service: svc, stream: stream}
	if fp, ok := svc.(OfficeFocusPort); ok {
		h.focus = fp
	}
	return h
}

// WithFocus 显式注入本人专注勿扰服务。
func (h *OfficeCollaborationHandler) WithFocus(focus OfficeFocusPort) *OfficeCollaborationHandler {
	h.focus = focus
	return h
}

// WithWeatherAndAvatar 任务209/A115：可选注入服务端天气缓存服务与本人自助换装服务。
func (h *OfficeCollaborationHandler) WithWeatherAndAvatar(
	weather OfficeWeatherPort, avatars OfficeAvatarSelfUpdater,
) *OfficeCollaborationHandler {
	h.weather = weather
	h.avatars = avatars
	return h
}

// WithKnocks 任务220/A126：可选注入空间轻协同敲门服务。
func (h *OfficeCollaborationHandler) WithKnocks(knocks OfficeKnockPort) *OfficeCollaborationHandler {
	h.knocks = knocks
	return h
}

// writeOfficeError 把服务层错误映射成 HTTP 状态。
func (h *OfficeCollaborationHandler) writeOfficeError(c *gin.Context, err error) {
	ctx := c.Request.Context()
	switch {
	case errors.Is(err, service.ErrOfficeForbidden):
		// 越权统一 403；不区分「不存在」与「无权」——后者会变成探测面。
		c.Error(apperrors.NewForbiddenError(service.ErrOfficeForbidden.Error()))
	case errors.Is(err, service.ErrOfficeInvalid):
		c.Error(apperrors.NewBadRequestError(service.ErrOfficeInvalid.Error()))
	case errors.Is(err, service.ErrOfficeKnockNotFound):
		c.Error(apperrors.NewNotFoundError(service.ErrOfficeKnockNotFound.Error()))
	case errors.Is(err, service.ErrOfficeKnockRateLimited):
		c.Header("Retry-After", "30")
		c.Error(apperrors.NewTooManyRequestsError(service.ErrOfficeKnockRateLimited.Error()))
	default:
		if appErr, ok := err.(*apperrors.AppError); ok {
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(apperrors.NewInternalServerError("Failed to handle office collaboration request"))
	}
}

// officePathTenantID 读路径里的租户 ID（PathTenantMatch 已保证与调用者匹配）。
func officePathTenantID(c *gin.Context) (uint64, bool) {
	raw := c.Param("id")
	if raw == "" {
		return 0, false
	}
	parsed, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || parsed == 0 {
		return 0, false
	}
	return parsed, true
}

// GetPresence godoc
// @Summary      团队实时工作态势快照
// @Description  公司管理员看全公司（可 ?dept_tenant_id= 下钻），部门管理员仅本部门，员工仅本人
// @Tags         OfficeCollaboration
// @Produce      json
// @Param        id path string true "部门租户ID" extensions(x-agent=workspace_id)
// @Param        dept_tenant_id query int false "下钻的部门租户" extensions(x-agent)
// @Success      200 {object} handler.DataResponse{data=types.OfficePresenceSnapshot}
// @Security     Bearer
// @x-agent      {"id":"office.presence","risk":"read"}
// @x-agent-hint "The digital-office presence snapshot, already trimmed to what the caller may see (company / department / self). Whitelist fields only: status, coarse topic label, counts."
// @Router       /tenants/{id}/office/presence [get]
func (h *OfficeCollaborationHandler) GetPresence(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	var requestedDept uint64
	if raw := c.Query("dept_tenant_id"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			c.Error(apperrors.NewBadRequestError("invalid dept_tenant_id"))
			return
		}
		requestedDept = parsed
	}
	scope, err := h.service.ResolveScope(c.Request.Context(), tenantID, requestedDept)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	snapshot, err := h.service.Presence(c.Request.Context(), scope)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": snapshot})
}

// StreamPresence godoc
// @Summary      团队实时态势 SSE（心跳 + 350ms 节流合并，单用户 ≤3 路）
// @Tags         OfficeCollaboration
// @Produce      text/event-stream
// @Router       /tenants/{id}/office/stream [get]
func (h *OfficeCollaborationHandler) StreamPresence(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	var requestedDept uint64
	if raw := c.Query("dept_tenant_id"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			c.Error(apperrors.NewBadRequestError("invalid dept_tenant_id"))
			return
		}
		requestedDept = parsed
	}
	// 先算范围：越权必须在建立长连接之前拒掉，不能先 200 再断。
	scope, err := h.service.ResolveScope(c.Request.Context(), tenantID, requestedDept)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	sub := h.stream.Subscribe(caller.TenantID, caller.UserID)
	if sub == nil {
		// 单用户并发上限：明确 429 + Retry-After，别让前端无限重连。
		c.Header("Retry-After", "5")
		c.JSON(http.StatusTooManyRequests, gin.H{
			"success": false,
			"error":   gin.H{"message": "too many concurrent presence streams"},
		})
		return
	}
	defer h.stream.Unsubscribe(sub)
	h.stream.TouchUserActivity(caller.TenantID, caller.UserID)

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	defer observability.DefaultCollector.TrackSSEStream(c)()

	ctx := c.Request.Context()
	// 首帧：立刻给一份完整快照，前端不必再发一次请求。
	initial := h.presenceSnapshot(ctx, scope)
	if initial == nil {
		return
	}
	h.writePresenceFrame(c, initial, "snapshot", "presence")
	lastOrgVersion := initial.OrgVersion

	heartbeat := time.NewTicker(officeSSEHeartbeat)
	defer heartbeat.Stop()
	deadline := time.NewTimer(officeSSEMaxDuration)
	defer deadline.Stop()
	// 节流：350ms 内的多次变更合并成一帧。
	//
	// 任务180/A91 返工 P1-1：原实现创建 timer 后立即 Stop() 并排空 C，之后写
	// `if throttle.Stop() { throttle.Reset(...) }` —— Stop 对已停的 timer 永远
	// 返回 false，Reset 永不执行，SSE 建立后**永远发不出 update 帧**
	// （复核 :18081 实测 sse_updates_received=0）。
	//
	// 现在用明确的 pending/windowOpen 状态机：
	//   收到变更 → 窗口未开启才 Reset 打开 350ms 窗口；
	//   窗口到点 → 有 pending 就发帧并复位。
	// 只在窗口未开启时 Reset，避免持续变更不断推迟发送时机。
	throttle := time.NewTimer(time.Hour)
	if !throttle.Stop() {
		<-throttle.C
	}
	defer throttle.Stop()
	pending := false
	windowOpen := false

	for {
		select {
		case <-ctx.Done():
			return
		case <-common.ServerShutdownChan():
			return
		case <-deadline.C:
			// 到点主动收尾，让客户端重连（也避免连接泄漏）。
			_, _ = c.Writer.WriteString("event: close\ndata: {\"reason\":\"max_duration\"}\n\n")
			c.Writer.Flush()
			return
		case <-heartbeat.C:
			// SSE 注释行也是最轻的心跳：客户端会忽略，但连接不会空闲超时。
			// F1-fix：检测写入错误——客户端已断开时立即退出，释放并发槽位。
			if _, err := c.Writer.WriteString(": ping\n\n"); err != nil {
				return // client gone; defer will Unsubscribe
			}
			c.Writer.Flush()
		case <-sub.Ch:
			pending = true
			if !windowOpen {
				windowOpen = true
				throttle.Reset(officeSSEThrottle)
			}
		case <-throttle.C:
			windowOpen = false
			if !pending {
				continue
			}
			pending = false
			snapshot := h.presenceSnapshot(ctx, scope)
			if snapshot == nil {
				continue
			}
			eventName, eventKind := "update", "presence"
			if snapshot.OrgVersion != lastOrgVersion {
				eventName, eventKind = "org_changed", "org_changed"
				lastOrgVersion = snapshot.OrgVersion
			}
			h.writePresenceFrame(c, snapshot, eventName, eventKind)
		}
	}
}

// presenceSnapshot 按当前 scope 取完整快照（白名单）。
func (h *OfficeCollaborationHandler) presenceSnapshot(
	ctx context.Context, scope *service.OfficeScope,
) *types.OfficePresenceSnapshot {
	snapshot, err := h.service.Presence(ctx, scope)
	if err != nil {
		logger.Warnf(ctx, "office presence push failed: %v", err)
		return nil
	}
	return snapshot
}

// writePresenceFrame 写一帧完整 SSE 快照。任务184/A95：前端原子替换 items，
// 因此 zones/org_version/company_brand/计数/scope 必须与 items 同帧到达。
func (h *OfficeCollaborationHandler) writePresenceFrame(
	c *gin.Context, snapshot *types.OfficePresenceSnapshot, eventName, eventKind string,
) {
	if snapshot == nil {
		return
	}
	msg := &types.OfficeSSEMessage{
		Type:           eventKind,
		EventKind:      eventKind,
		Items:          snapshot.Items,
		OrgVersion:     snapshot.OrgVersion,
		CompanyBrand:   snapshot.CompanyBrand,
		Zones:          snapshot.Zones,
		TotalMembers:   snapshot.TotalMembers,
		WorkingMembers: snapshot.WorkingMembers,
		Scope:          snapshot.Scope,
		ScopeTenantID:  snapshot.ScopeTenantID,
		GeneratedAt:    snapshot.GeneratedAt,
		EventSeq:       snapshot.EventSeq,
	}
	payload, marshalErr := json.Marshal(msg)
	if marshalErr != nil {
		return
	}
	_, _ = c.Writer.WriteString("event: " + eventName + "\n")
	_, _ = c.Writer.WriteString("data: " + string(payload) + "\n\n")
	c.Writer.Flush()
}

// GetMemberTimeline godoc
// @Summary      员工近 7 日脱敏推进时间轴与产出计数
// @Tags         OfficeCollaboration
// @Produce      json
// @Param        id path string true "部门租户ID" extensions(x-agent=workspace_id)
// @Param        user_id path string true "同事的用户ID" extensions(x-agent=member_user_id)
// @Param        dept_tenant_id query int false "下钻的部门租户" extensions(x-agent)
// @Success      200 {object} handler.DataResponse{data=types.OfficeMemberTimeline}
// @Security     Bearer
// @x-agent      {"id":"office.member_timeline","risk":"read"}
// @x-agent-hint "One colleague's 7-day de-identified activity timeline and output counts. Reading another department's member answers 403."
// @Router       /tenants/{id}/office/members/{user_id}/timeline [get]
func (h *OfficeCollaborationHandler) GetMemberTimeline(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	// 任务183/A94 补齐：非法 dept_tenant_id 必须显式 400，不能静默当「全公司」。
	// 静默忽略会让「部门管理员本想查本部门」变成一次越权范围查询——
	// 虽然 ResolveScope 仍会裁剪，但错误参数换来的 403 会让人排错排半天。
	var requestedDept uint64
	if raw := c.Query("dept_tenant_id"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			c.Error(apperrors.NewBadRequestError("invalid dept_tenant_id"))
			return
		}
		requestedDept = parsed
	}
	scope, err := h.service.ResolveScope(c.Request.Context(), tenantID, requestedDept)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	timeline, err := h.service.Timeline(c.Request.Context(), scope, c.Param("user_id"))
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": timeline})
}

// GetAISeatActivity godoc
// @Summary      AI 数字员工工位的只读脱敏运行摘要（近 7 日）
// @Tags         OfficeCollaboration
// @Produce      json
// @Param        id path string true "部门租户ID" extensions(x-agent=workspace_id)
// @Param        user_id path string true "AI 工位的复合ID（ai:<kind>:<entity>）" extensions(x-agent=seat_user_id)
// @Success      200 {object} handler.DataResponse{data=types.OfficeAIRunSummary}
// @Security     Bearer
// @x-agent      {"id":"office.ai_seat_activity","risk":"read"}
// @x-agent-hint "Read-only 7-day run summary of an AI employee seat: activity type, result enum, duration and counts. Never prompts, answers or file names."
// @Router       /tenants/{id}/office/ai-seats/{user_id}/activity [get]
//
// 任务187/A98：AI 工位抽屉的数据源。
//
// 隐私边界由服务层白名单 DTO 保证：只返回活动类型/结果枚举/时间/耗时与计数，
// **物理上不含**系统提示词、原始问答、个人库名与运行错误原文。
// 权限与 timeline 一致走 ResolveScope；实体不在可见 AI 工位集合内一律 403。
func (h *OfficeCollaborationHandler) GetAISeatActivity(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	var requestedDept uint64
	if raw := c.Query("dept_tenant_id"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			c.Error(apperrors.NewBadRequestError("invalid dept_tenant_id"))
			return
		}
		requestedDept = parsed
	}
	scope, err := h.service.ResolveScope(c.Request.Context(), tenantID, requestedDept)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	summary, err := h.service.AISeatActivity(c.Request.Context(), scope, c.Param("user_id"))
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": summary})
}

// GetWeather 任务209/A115：返回带服务端缓存与季节兜底的园区天气快照（零外网报错）。
func (h *OfficeCollaborationHandler) GetWeather(c *gin.Context) {
	if h.weather == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data": types.OfficeWeatherSnapshot{
				TemperatureC:   20.0,
				SceneWeather:   "clear",
				ConditionLabel: "晴朗",
				Source:         "default",
				Degraded:       true,
				UpdatedAt:      time.Now().Format(time.RFC3339),
			},
		})
		return
	}
	var latPtr, lonPtr *float64
	if rawLat := c.Query("lat"); rawLat != "" {
		if parsed, err := strconv.ParseFloat(rawLat, 64); err == nil {
			latPtr = &parsed
		}
	}
	if rawLon := c.Query("lon"); rawLon != "" {
		if parsed, err := strconv.ParseFloat(rawLon, 64); err == nil {
			lonPtr = &parsed
		}
	}
	snap := h.weather.GetWeather(c.Request.Context(), latPtr, lonPtr)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": snap})
}

// UpdateMyAvatar 任务209/A115：任意已登录用户自助更换自己的 3D 员工手办/萌宠形象。
func (h *OfficeCollaborationHandler) UpdateMyAvatar(c *gin.Context) {
	if h.avatars == nil {
		c.Error(apperrors.NewInternalServerError("avatar service unavailable"))
		return
	}
	var req types.OfficeAvatarUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("invalid request body"))
		return
	}
	userID := orgCaller(c).UserID
	if userID == "" {
		userID = types.CallerFromContext(c.Request.Context()).UserID
	}
	saved, err := h.avatars.UpdateSelfAvatar(c.Request.Context(), userID, req.AvatarVariant)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"avatar_variant": saved},
	})
}

// UpdateMyFocus 任务224/P1-12：切换本人 3D 办公室专注勿扰模式（同时支持 /office/focus 与 /tenants/:id/office/focus）。
func (h *OfficeCollaborationHandler) UpdateMyFocus(c *gin.Context) {
	if h.focus == nil {
		c.Error(apperrors.NewInternalServerError("office focus service unavailable"))
		return
	}
	var pathTenantID uint64
	if rawTenant := c.Param("id"); rawTenant != "" {
		parsed, ok := officePathTenantID(c)
		if !ok {
			c.Error(apperrors.NewBadRequestError("invalid tenant id"))
			return
		}
		pathTenantID = parsed
	}
	var req types.OfficeFocusUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.FocusMode == nil {
		c.Error(apperrors.NewBadRequestError("focus_mode boolean is required"))
		return
	}
	saved, err := h.focus.SetFocusMode(c.Request.Context(), pathTenantID, *req.FocusMode)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"focus_mode": saved},
	})
}

// SendKnock 任务220/A126：向可见范围内的在线真人同事发送「敲门轻会话」及零信任校验后的知识卡/画布引用。
func (h *OfficeCollaborationHandler) SendKnock(c *gin.Context) {
	if h.knocks == nil {
		c.Error(apperrors.NewInternalServerError("office knock service unavailable"))
		return
	}
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	var req types.OfficeKnockCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError(err.Error()))
		return
	}
	created, err := h.knocks.SendKnock(c.Request.Context(), tenantID, req)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": created})
}

// ListKnocksInbox 任务220/A126：查询当前登录员工收到的待响应敲门轻会话卡片。
func (h *OfficeCollaborationHandler) ListKnocksInbox(c *gin.Context) {
	if h.knocks == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": []*types.OfficeKnockItem{}})
		return
	}
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	items, err := h.knocks.ListInbox(c.Request.Context(), tenantID)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

// AckKnock 任务220/A126：接收方接受或忽略一条敲门轻会话邀请。
func (h *OfficeCollaborationHandler) AckKnock(c *gin.Context) {
	if h.knocks == nil {
		c.Error(apperrors.NewInternalServerError("office knock service unavailable"))
		return
	}
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	var req types.OfficeKnockAckRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError(err.Error()))
		return
	}
	updated, err := h.knocks.AckKnock(c.Request.Context(), tenantID, c.Param("knock_id"), req.Action)
	if err != nil {
		h.writeOfficeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": updated})
}
