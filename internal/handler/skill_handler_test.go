package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
)

type fakeUsableSkillLister struct {
	tenantID uint64
	configID string
	skills   []*types.TenantSkillEntity
}

func (f *fakeUsableSkillLister) ListUsableSkills(
	_ context.Context, tenantID uint64, configID string,
) []*types.TenantSkillEntity {
	f.tenantID = tenantID
	f.configID = configID
	return f.skills
}

// fakeSharedAgentLookup 只服务 @技能 选择器需要的共享智能体解析。
type fakeSharedAgentLookup struct {
	agent *types.CustomAgent
	err   error
}

func (f *fakeSharedAgentLookup) GetSharedAgentForTenant(
	_ context.Context, _ uint64, _ types.TenantRole, _ string, _ ...uint64,
) (*types.CustomAgent, error) {
	return f.agent, f.err
}

func newChatSkillRouter(h *SkillHandler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), testSkillTenantID)
		c.Set(types.UserIDContextKey.String(), "caller-1")
		c.Next()
	})
	r.GET("/skills", h.ListSkills)
	return r
}

// 任务172/A67：没有沙箱配置不等于没有技能。
//
// 标准构建（未配沙箱）下这里曾经直接返回空数组，于是 @技能 选择器对企业
// 内置的 15 个纯指令技能和员工自己的个人技能一律不可见——那些技能本来就不
// 依赖沙箱镜像：正文在 row.Instructions 里，由 LoadSkillInstructions 内存直供。
// 这条用例锁住"仍然会去查"这件事。
func TestListSkillsStillListsBuiltinAndPersonalWithoutSandboxConfig(t *testing.T) {
	lister := &fakeUsableSkillLister{
		skills: []*types.TenantSkillEntity{
			{Name: "office-gongwen", Description: "公文", Builtin: true},
			{Name: "my-own-flow", Description: "我自己的", Builtin: true},
		},
	}
	router := newChatSkillRouter(NewSkillHandler(lister, nil, nil))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/skills", nil))

	require.Equal(t, http.StatusOK, w.Code)
	var body struct {
		Success         bool `json:"success"`
		Data            []SkillInfoResponse
		SkillsAvailable bool `json:"skills_available"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.True(t, body.Success)
	require.True(t, body.SkillsAvailable, "no sandbox config must not hide the picker")
	require.Equal(t, testSkillTenantID, lister.tenantID)
	require.Empty(t, lister.configID)
	require.Equal(t, []SkillInfoResponse{
		{Name: "office-gongwen", Description: "公文"},
		{Name: "my-own-flow", Description: "我自己的"},
	}, body.Data)
}

// 负对照：跨组织共享的智能体跑在源租户的沙箱配置上，调用方那里没有那个配置。
// 列出来的技能他一个也调不到，还会把源租户有哪些沙箱技能泄露出去，所以沿用
// 旧的空数组——哪怕这个共享智能体自己的 config 也是空的。
func TestListSkillsHidesThePickerForSharedAgentWithoutSandboxConfig(t *testing.T) {
	lister := &fakeUsableSkillLister{
		skills: []*types.TenantSkillEntity{{Name: "office-gongwen", Description: "公文"}},
	}
	agents := &fakeSharedAgentLookup{agent: &types.CustomAgent{
		ID:       "shared-1",
		TenantID: 99,
		Name:     "别人的智能体",
		Config:   types.CustomAgentConfig{SkillsSelectionMode: "all"},
	}}
	router := newChatSkillRouter(NewSkillHandler(lister, nil, agents))

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/skills?agent_id=shared-1&agent_source_tenant_id=99", nil)
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var body struct {
		Success         bool `json:"success"`
		Data            []SkillInfoResponse
		SkillsAvailable bool `json:"skills_available"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.True(t, body.Success)
	require.Empty(t, body.Data, "a shared agent without a sandbox config must not list skills")
	require.False(t, body.SkillsAvailable)
}

func TestListSkillsReturnsUsableInstalledSkillsForTheSelectedConfig(t *testing.T) {
	lister := &fakeUsableSkillLister{
		skills: []*types.TenantSkillEntity{
			{Name: "ppt-generator", Description: "make ppt"},
		},
	}
	router := newChatSkillRouter(NewSkillHandler(lister, nil, nil))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(
		http.MethodGet, "/skills?sandbox_config_id=cfg-1", nil,
	))

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, testSkillTenantID, lister.tenantID)
	require.Equal(t, "cfg-1", lister.configID)

	var body struct {
		Success         bool `json:"success"`
		Data            []SkillInfoResponse
		SkillsAvailable bool `json:"skills_available"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.True(t, body.Success)
	require.True(t, body.SkillsAvailable)
	require.Equal(t, []SkillInfoResponse{
		{Name: "ppt-generator", Description: "make ppt"},
	}, body.Data)
}
