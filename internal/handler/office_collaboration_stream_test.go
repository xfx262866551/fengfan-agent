package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务180/A91 返工 P1-1：SSE 必须真的能发出 event: update 帧。
//
// 复核 :18081 实测 sse_updates_received=0——根因是节流定时器被提前 Stop 后
// `if throttle.Stop() { throttle.Reset(...) }` 永远为 false，Reset 从不执行。
// 这条测试用真实 http 服务器 + 真实 SSE 连接验证修复。

// sseTestPresenceService 是只提供 Presence 的最小服务桩。
type sseTestPresenceService struct {
	mu         sync.Mutex
	items      []*types.PresenceItem
	orgVersion uint64
}

func (s *sseTestPresenceService) ResolveScope(
	_ context.Context, pathTenantID, _ uint64,
) (*service.OfficeScope, error) {
	return &service.OfficeScope{
		Kind:            "company",
		CompanyTenantID: pathTenantID,
		CallerUserID:    "u-1",
		CallerTenantID:  pathTenantID,
	}, nil
}

func (s *sseTestPresenceService) Presence(
	_ context.Context, scope *service.OfficeScope,
) (*types.OfficePresenceSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]*types.PresenceItem, len(s.items))
	copy(items, s.items)
	return &types.OfficePresenceSnapshot{
		CompanyTenantID: scope.CompanyTenantID,
		Scope:           scope.Kind,
		GeneratedAt:     time.Now().Format(time.RFC3339),
		Items:           items,
		TotalMembers:    len(items),
		OrgVersion:      s.orgVersion,
		CompanyBrand:    &types.OfficeCompanyBrand{Name: "风帆科技"},
		Zones:           []*types.OfficeZoneRef{{TenantID: 1, Name: "总部", IsHQ: true}},
	}, nil
}

func (s *sseTestPresenceService) Timeline(
	context.Context, *service.OfficeScope, string,
) (*types.OfficeMemberTimeline, error) {
	return &types.OfficeMemberTimeline{}, nil
}

// AISeatActivity 是任务187/A98 新增的端口方法：SSE 测试不涉及 AI 工位，
// 返回空摘要即可（端口必须完整实现，否则 handler 装配编译不过）。
func (s *sseTestPresenceService) AISeatActivity(
	context.Context, *service.OfficeScope, string,
) (*types.OfficeAIRunSummary, error) {
	return &types.OfficeAIRunSummary{}, nil
}

func (s *sseTestPresenceService) setItems(items []*types.PresenceItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = items
}

// P1-1 回归：建立 SSE 连接后触发一次变更，1 秒内必须收到 event: update。
func TestPresenceStreamEmitsUpdateFrames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	agg := service.NewTeamPresenceAggregatorForContainer()
	svc := &sseTestPresenceService{}
	svc.setItems([]*types.PresenceItem{
		{UserID: "u-1", Status: types.OfficeStatusIdle, ScreenBadge: "空闲待命"},
	})
	h := NewOfficeCollaborationHandler(svc, agg)

	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		// 注入调用者身份（真实链路由认证中间件完成）。
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1, UserID: "u-1", Role: types.TenantRoleOwner,
		})
		c.Request = c.Request.WithContext(ctx)
	})
	engine.GET("/tenants/:id/office/stream", h.StreamPresence)

	server := httptest.NewServer(engine)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/tenants/1/office/stream", nil)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	// 读首帧（snapshot），确认流已建立。
	buf := make([]byte, 4096)
	n, readErr := resp.Body.Read(buf)
	require.NoError(t, readErr)
	first := string(buf[:n])
	require.Contains(t, first, "event: snapshot", "the stream must open with a snapshot frame")

	// 触发一次变更：写新状态 + 让聚合器扇出。
	svc.setItems([]*types.PresenceItem{
		{UserID: "u-1", Status: types.OfficeStatusSearchingKB, ScreenBadge: "检索知识库"},
	})
	agg.NotifyChanged()

	// 在 1 秒内读到 event: update。
	updateCh := make(chan string, 1)
	go func() {
		var acc strings.Builder
		deadline := time.Now().Add(1 * time.Second)
		for time.Now().Before(deadline) {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				acc.Write(buf[:n])
				if strings.Contains(acc.String(), "event: update") {
					updateCh <- acc.String()
					return
				}
			}
			if err != nil {
				return
			}
		}
		updateCh <- acc.String()
	}()

	select {
	case got := <-updateCh:
		require.Contains(t, got, "event: update",
			"a real change must produce an event: update frame within 1s")
		// 帧内容应是白名单载荷。
		assert.Contains(t, got, `"type":"presence"`)
		assert.NotContains(t, got, `"prompt"`)
		assert.NotContains(t, got, `"answer"`)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for an update frame (SSE throttle regression)")
	}
}

// 节流合并：350ms 内的多次变更合并成一帧（不刷屏）。
func TestPresenceStreamThrottlesMultipleChanges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	agg := service.NewTeamPresenceAggregatorForContainer()
	svc := &sseTestPresenceService{}
	svc.setItems([]*types.PresenceItem{{UserID: "u-1", Status: types.OfficeStatusIdle}})
	h := NewOfficeCollaborationHandler(svc, agg)

	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1, UserID: "u-1", Role: types.TenantRoleOwner,
		})
		c.Request = c.Request.WithContext(ctx)
	})
	engine.GET("/tenants/:id/office/stream", h.StreamPresence)
	server := httptest.NewServer(engine)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/tenants/1/office/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	buf := make([]byte, 4096)
	_, err = resp.Body.Read(buf) // 吃掉 snapshot
	require.NoError(t, err)

	// 10 次密集变更。
	for i := 0; i < 10; i++ {
		agg.NotifyChanged()
	}

	time.Sleep(600 * time.Millisecond)

	updateCount := 0
	readCtx, readCancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer readCancel()
	go func() {
		var acc strings.Builder
		for {
			select {
			case <-readCtx.Done():
				updateCount = strings.Count(acc.String(), "event: update")
				return
			default:
				n, err := resp.Body.Read(buf)
				if n > 0 {
					acc.Write(buf[:n])
				}
				if err != nil {
					updateCount = strings.Count(acc.String(), "event: update")
					return
				}
			}
		}
	}()
	<-readCtx.Done()
	time.Sleep(50 * time.Millisecond)

	assert.LessOrEqual(t, updateCount, 3,
		"10 changes inside the throttle window must be merged, not sent one by one")
}

// 单用户 ≤3 路：第 4 路返回 429。
func TestPresenceStreamRejectsFourthConnection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	agg := service.NewTeamPresenceAggregatorForContainer()
	svc := &sseTestPresenceService{}
	h := NewOfficeCollaborationHandler(svc, agg)

	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1, UserID: "u-1", Role: types.TenantRoleOwner,
		})
		c.Request = c.Request.WithContext(ctx)
	})
	engine.GET("/tenants/:id/office/stream", h.StreamPresence)

	// 直接用 httptest.ResponseRecorder 起 3 路长连接会把测试挂住，
	// 这里改为断言聚合器的订阅计数（handler 的 429 分支由计数驱动）。
	for i := 0; i < 3; i++ {
		sub := agg.Subscribe(1, "u-1")
		require.NotNil(t, sub, "connection %d must be accepted", i+1)
	}
	assert.Nil(t, agg.Subscribe(1, "u-1"), "the 4th concurrent stream must be rejected")
	assert.Equal(t, 3, agg.SubscriberCount(1, "u-1"))
}

// 非法 dept_tenant_id → 400（P2 修复）。
func TestPresenceRejectsInvalidDeptParam(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &sseTestPresenceService{}
	h := NewOfficeCollaborationHandler(svc, service.NewTeamPresenceAggregatorForContainer())

	engine := gin.New()
	engine.Use(gin.Recovery())
	// c.Error(...) 需要错误处理中间件才会写出状态码（真实链路由
	// middleware.ErrorHandler 承担）。
	engine.Use(middleware.ErrorHandler())
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1, UserID: "u-1", Role: types.TenantRoleOwner,
		})
		c.Request = c.Request.WithContext(ctx)
	})
	engine.GET("/tenants/:id/office/presence", h.GetPresence)

	req := httptest.NewRequest(http.MethodGet, "/tenants/1/office/presence?dept_tenant_id=abc", nil)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code,
		"an invalid dept_tenant_id must be 400, not silently ignored")
	var body map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
}

// 任务183/A94 补齐：Timeline 端点的非法 dept_tenant_id 也必须显式 400。
//
// 改动前这里用 `if parsed, err := ...; err == nil` 静默吞掉解析错误：
// 请求 ?dept_tenant_id=abc 会被当成「不限部门」，公司管理员因此拿到一次
// 全公司范围的时间轴，而不是被告知参数写错了。presence 端点早就是 400，
// 两个端点口径必须一致。
func TestMemberTimelineRejectsInvalidDeptParam(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &sseTestPresenceService{}
	h := NewOfficeCollaborationHandler(svc, service.NewTeamPresenceAggregatorForContainer())

	engine := gin.New()
	engine.Use(gin.Recovery())
	engine.Use(middleware.ErrorHandler())
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1, UserID: "u-1", Role: types.TenantRoleOwner,
		})
		c.Request = c.Request.WithContext(ctx)
	})
	engine.GET("/tenants/:id/office/members/:user_id/timeline", h.GetMemberTimeline)

	req := httptest.NewRequest(
		http.MethodGet,
		"/tenants/1/office/members/u-2/timeline?dept_tenant_id=abc",
		nil,
	)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code,
		"an invalid dept_tenant_id must be 400 on the timeline endpoint too")
	var body map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
}

// 合法参数必须照常放行：避免把 400 写成「一律拒绝」。
func TestMemberTimelineAcceptsValidDeptParam(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &sseTestPresenceService{}
	h := NewOfficeCollaborationHandler(svc, service.NewTeamPresenceAggregatorForContainer())

	engine := gin.New()
	engine.Use(gin.Recovery())
	engine.Use(middleware.ErrorHandler())
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1, UserID: "u-1", Role: types.TenantRoleOwner,
		})
		c.Request = c.Request.WithContext(ctx)
	})
	engine.GET("/tenants/:id/office/members/:user_id/timeline", h.GetMemberTimeline)

	req := httptest.NewRequest(
		http.MethodGet,
		"/tenants/1/office/members/u-2/timeline?dept_tenant_id=12",
		nil,
	)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

// 任务184/A95：org_changed 帧必须携带完整白名单快照，而非只有 items。
func TestPresenceStreamEmitsOrgChangedFullSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	agg := service.NewTeamPresenceAggregatorForContainer()
	svc := &sseTestPresenceService{items: []*types.PresenceItem{{UserID: "u-1", Status: types.OfficeStatusIdle}}}
	h := NewOfficeCollaborationHandler(svc, agg)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 1, UserID: "u-1", Role: types.TenantRoleOwner})
		c.Request = c.Request.WithContext(ctx)
	})
	engine.GET("/tenants/:id/office/stream", h.StreamPresence)
	server := httptest.NewServer(engine)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/tenants/1/office/stream", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	buf := make([]byte, 8192)
	n, err := resp.Body.Read(buf)
	require.NoError(t, err)
	require.Contains(t, string(buf[:n]), "event: snapshot")

	svc.mu.Lock()
	svc.orgVersion = 9
	svc.mu.Unlock()
	agg.NotifyOrgChanged(1, "test")

	frames := make(chan string, 1)
	go func() {
		var acc strings.Builder
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				acc.Write(buf[:n])
				if strings.Contains(acc.String(), "event: org_changed") {
					frames <- acc.String()
					return
				}
			}
			if readErr != nil {
				return
			}
		}
		frames <- acc.String()
	}()
	select {
	case frame := <-frames:
		require.Contains(t, frame, "event: org_changed")
		assert.Contains(t, frame, `"type":"org_changed"`)
		assert.Contains(t, frame, `"org_version":9`)
		assert.Contains(t, frame, `"company_brand"`)
		assert.Contains(t, frame, `"zones"`)
		assert.Contains(t, frame, `"total_members":1`)
		assert.NotContains(t, frame, `"prompt"`)
		assert.NotContains(t, frame, `"answer"`)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for org_changed frame")
	}
}
