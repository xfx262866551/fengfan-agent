package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务171/A67：handler 层的可见性入站校验与状态码映射。

// visibilityAgentService 记录收到的 agent 与 visibility 指针，并按脚本返回错误。
type visibilityAgentService struct {
	interfaces.CustomAgentService
	createErr   error
	updateErr   error
	savedAgent  *types.CustomAgent
	savedVisib  *string
	updateCalls int
}

func (s *visibilityAgentService) CreateAgent(
	_ context.Context, agent *types.CustomAgent,
) (*types.CustomAgent, error) {
	s.savedAgent = agent
	if s.createErr != nil {
		return nil, s.createErr
	}
	return agent, nil
}

func (s *visibilityAgentService) GetAgentByID(context.Context, string) (*types.CustomAgent, error) {
	return &types.CustomAgent{ID: "agent-1", Name: "x"}, nil
}

func (s *visibilityAgentService) UpdateAgent(
	_ context.Context, agent *types.CustomAgent, _ *string, visibility *string,
) (*types.CustomAgent, error) {
	s.updateCalls++
	s.savedAgent = agent
	s.savedVisib = visibility
	if s.updateErr != nil {
		return nil, s.updateErr
	}
	return agent, nil
}

// newVisibilityRouter 造一个带角色中间件的路由，让 ctx 里带上 Caller。
func newVisibilityRouter(t *testing.T, svc interfaces.CustomAgentService, role types.TenantRole) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), uint64(11))
		c.Set(types.UserIDContextKey.String(), "user-me")
		c.Set(types.TenantRoleContextKey.String(), string(role))
		c.Next()
	})
	r.Use(middleware.ErrorHandler())
	h := &CustomAgentHandler{service: svc}
	r.POST("/agents", h.CreateAgent)
	r.PUT("/agents/:id", h.UpdateAgent)
	r.PATCH("/agents/:id", h.PatchAgent)
	return r
}

func postVisibilityAgent(t *testing.T, svc interfaces.CustomAgentService, role types.TenantRole, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/agents", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	newVisibilityRouter(t, svc, role).ServeHTTP(rec, req)
	return rec
}

func TestCreateAgentHandlerPassesVisibilityThrough(t *testing.T) {
	svc := &visibilityAgentService{}
	rec := postVisibilityAgent(t, svc, types.TenantRoleAdmin,
		`{"name":"a","visibility":"department","config":{"agent_mode":"smart-reasoning"}}`)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.NotNil(t, svc.savedAgent)
	assert.Equal(t, "department", svc.savedAgent.Visibility,
		"the handler must forward the requested visibility to the service")
}

// 非法值在 handler 入口就 400，不进服务层（服务层同样会拦，双保险）。
func TestCreateAgentHandlerRejectsIllegalVisibility(t *testing.T) {
	svc := &visibilityAgentService{}
	rec := postVisibilityAgent(t, svc, types.TenantRoleAdmin,
		`{"name":"a","visibility":"team","config":{"agent_mode":"smart-reasoning"}}`)

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "visibility")
	assert.Nil(t, svc.savedAgent, "an invalid visibility must not reach the service")
}

// 服务层的 403（普通员工传 department）必须原样透出，不能被吞成 500。
// 回归守卫：EnsureCreationDefaults 会把空可见性归一成列默认值 'department'。
// 若不把原始请求值放回，普通员工「不传可见性」会被误判成显式请求 department
// 而吃到 403——那是本任务最关键的角色红线，不能反过来挡住正常创建。
func TestCreateAgentHandlerOmittedVisibilityIsNotForbidden(t *testing.T) {
	svc := &visibilityAgentService{}
	rec := postVisibilityAgent(t, svc, types.TenantRoleContributor,
		`{"name":"a","config":{"agent_mode":"smart-reasoning"}}`)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.NotNil(t, svc.savedAgent)
	assert.Empty(t, svc.savedAgent.Visibility,
		"an omitted visibility must reach the service as empty so it can default to private")
}

func TestCreateAgentHandlerSurfacesForbiddenVisibility(t *testing.T) {
	svc := &visibilityAgentService{createErr: werrors.NewForbiddenError("仅部门或公司管理员可将智能体共享到部门")}
	rec := postVisibilityAgent(t, svc, types.TenantRoleContributor,
		`{"name":"a","visibility":"department","config":{"agent_mode":"smart-reasoning"}}`)

	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "仅部门或公司管理员")
}

// 服务层的 400（非法白名单）同样原样透出。
func TestCreateAgentHandlerSurfacesInvalidVisibility(t *testing.T) {
	svc := &visibilityAgentService{createErr: service.ErrAgentVisibilityInvalid}
	rec := postVisibilityAgent(t, svc, types.TenantRoleAdmin,
		`{"name":"a","visibility":"team","config":{"agent_mode":"smart-reasoning"}}`)

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

func TestUpdateAgentHandlerPassesVisibilityThrough(t *testing.T) {
	svc := &visibilityAgentService{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/agents/agent-1",
		strings.NewReader(`{"name":"a","visibility":"private","config":{"agent_mode":"smart-reasoning"}}`))
	req.Header.Set("Content-Type", "application/json")
	newVisibilityRouter(t, svc, types.TenantRoleAdmin).ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotNil(t, svc.savedVisib, "PUT must forward the visibility pointer, not drop it")
	assert.Equal(t, "private", *svc.savedVisib)
}

// 未传 visibility 时必须是 nil（保持原值），不能是空串——否则服务层无法区分
// 「用户没改」和「用户显式清空」。
func TestUpdateAgentHandlerOmittedVisibilityStaysNil(t *testing.T) {
	svc := &visibilityAgentService{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/agents/agent-1",
		strings.NewReader(`{"name":"a","config":{"agent_mode":"smart-reasoning"}}`))
	req.Header.Set("Content-Type", "application/json")
	newVisibilityRouter(t, svc, types.TenantRoleAdmin).ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Nil(t, svc.savedVisib)
}

// 他人 private 智能体：服务层返 ErrAgentNotFound → 404（不暴露存在性）。
func TestUpdateAgentHandlerMapsPrivateAgentToNotFound(t *testing.T) {
	svc := &visibilityAgentService{updateErr: service.ErrAgentNotFound}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/agents/agent-1",
		strings.NewReader(`{"name":"a","config":{"agent_mode":"smart-reasoning"}}`))
	req.Header.Set("Content-Type", "application/json")
	newVisibilityRouter(t, svc, types.TenantRoleContributor).ServeHTTP(rec, req)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

// PATCH 的非法可见性同样在入口 400。
func TestPatchAgentHandlerRejectsIllegalVisibility(t *testing.T) {
	svc := &visibilityAgentService{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/agents/agent-1",
		strings.NewReader(`{"visibility":"everyone"}`))
	req.Header.Set("Content-Type", "application/json")
	newVisibilityRouter(t, svc, types.TenantRoleAdmin).ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Zero(t, svc.updateCalls, "an invalid visibility must not reach the service")
}
