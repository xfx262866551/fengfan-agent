package service

import (
	"context"
	"errors"
	"testing"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务171/A67：共享路径上的 private 拦截与「空模型 = 跟随公司默认」放行。

// existsChat 是一个只为「非 nil」而存在的 chat.Chat：checkAgentModels-
// ResolvableForShare 只看公司默认对话模型能不能解析出来，不真调用它。
type existsChat struct{}

func (existsChat) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	return nil, errors.New("not implemented")
}

func (existsChat) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	return nil, errors.New("not implemented")
}

func (existsChat) GetModelName() string { return "exists" }
func (existsChat) GetModelID() string   { return "exists" }

type privateShareAgentRepo struct {
	interfaces.CustomAgentRepository
	agent *types.CustomAgent
}

func (r *privateShareAgentRepo) GetAgentByID(context.Context, string, uint64) (*types.CustomAgent, error) {
	return r.agent, nil
}

// private 智能体是创建者的个人资产，不跨组织共享；想共享必须先由
// Admin/Owner 转成 department。
func TestShareAgentRejectsPrivateAgent(t *testing.T) {
	svc := &agentShareService{agentRepo: &privateShareAgentRepo{agent: &types.CustomAgent{
		ID: "ag-priv", TenantID: 84, Visibility: types.AgentVisibilityPrivate,
		Config: types.CustomAgentConfig{ModelID: "m-chat", KBSelectionMode: "none"},
	}}}

	_, err := svc.ShareAgent(context.Background(), "ag-priv", "org-1", "user-1", 84, types.OrgRoleViewer)

	require.Error(t, err)
	var appErr *werrors.AppError
	require.True(t, errors.As(err, &appErr), "want a forbidden AppError, got %T: %v", err, err)
	assert.Equal(t, 403, appErr.HTTPCode)
	assert.Contains(t, err.Error(), "个人私密智能体不可跨组织共享")
}

func TestCheckAgentModelsResolvableForShare(t *testing.T) {
	rerankAgent := &types.CustomAgent{
		ID: "ag", TenantID: 84, Visibility: types.AgentVisibilityDepartment,
		// KBSelectionMode 非 none 且默认工具含 search_knowledge → 需要重排模型。
		Config: types.CustomAgentConfig{AllowedTools: []string{"search_knowledge"}},
	}
	noRerankAgent := &types.CustomAgent{
		ID: "ag", TenantID: 84, Visibility: types.AgentVisibilityDepartment,
		Config: types.CustomAgentConfig{KBSelectionMode: "none"},
	}
	withModels := &types.CustomAgent{
		ID: "ag", TenantID: 84, Visibility: types.AgentVisibilityDepartment,
		Config: types.CustomAgentConfig{ModelID: "m-chat", RerankModelID: "m-rerank"},
	}

	t.Run("fully pinned agent needs no workspace default", func(t *testing.T) {
		err := checkAgentModelsResolvableForShare(
			context.Background(), &stubModelService{}, withModels)
		assert.NoError(t, err)
	})

	t.Run("empty chat model resolves through the workspace default", func(t *testing.T) {
		err := checkAgentModelsResolvableForShare(context.Background(),
			&stubModelService{chatModel: existsChat{}}, noRerankAgent)
		assert.NoError(t, err)
	})

	t.Run("empty chat model with no workspace default is refused", func(t *testing.T) {
		err := checkAgentModelsResolvableForShare(context.Background(),
			&stubModelService{}, noRerankAgent)
		assert.ErrorIs(t, err, ErrAgentNotConfigured)
	})

	t.Run("empty rerank model resolves through the workspace default", func(t *testing.T) {
		err := checkAgentModelsResolvableForShare(context.Background(),
			&stubModelService{
				chatModel:       existsChat{},
				availableModels: []*types.Model{{ID: "m-rerank", Type: types.ModelTypeRerank, Status: types.ModelStatusActive}},
			}, rerankAgent)
		assert.NoError(t, err)
	})

	t.Run("empty rerank model with no workspace default is refused", func(t *testing.T) {
		err := checkAgentModelsResolvableForShare(context.Background(),
			&stubModelService{chatModel: existsChat{}}, rerankAgent)
		assert.ErrorIs(t, err, ErrAgentNotConfigured)
	})

	t.Run("a nil model service skips the check (partial wiring)", func(t *testing.T) {
		assert.NoError(t, checkAgentModelsResolvableForShare(context.Background(), nil, rerankAgent))
	})
}
