package service

import (
	"context"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/models"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务84（任务50 §3.2/§3.3）：CreateModel / UpdateModel / CopyModel 的同名查重。
// 规则：同租户 + 同类型 + 同名（大小写不敏感）唯一；不同类型同名允许；
// 软删除的行不阻塞重建（List 只返回活跃行，等价于 WHERE deleted_at IS NULL）。

type uniqueModelRepo struct {
	interfaces.ModelRepository                // 其余方法 panic（嵌入 nil 接口），保持用例聚焦
	models                     []*types.Model // 只含活跃行（模拟 gorm 软删过滤）
	created                    []*types.Model
	updated                    []*types.Model
}

func (r *uniqueModelRepo) List(
	_ context.Context, _ uint64, modelType types.ModelType, _ types.ModelSource,
) ([]*types.Model, error) {
	out := make([]*types.Model, 0, len(r.models))
	for _, m := range r.models {
		if modelType != "" && m.Type != modelType {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

func (r *uniqueModelRepo) GetByID(_ context.Context, _ uint64, id string) (*types.Model, error) {
	for _, m := range r.models {
		if m.ID == id {
			return m, nil
		}
	}
	return nil, nil
}

func (r *uniqueModelRepo) Create(_ context.Context, m *types.Model) error {
	r.created = append(r.created, m)
	r.models = append(r.models, m)
	return nil
}

func (r *uniqueModelRepo) Update(_ context.Context, m *types.Model) error {
	r.updated = append(r.updated, m)
	return nil
}

func newUniqueModelService(models ...*types.Model) (*modelService, *uniqueModelRepo) {
	repo := &uniqueModelRepo{models: models}
	root := &types.Tenant{ID: 1, DefaultSettings: &types.DefaultSettings{}}
	svc := &modelService{repo: repo, tenantService: &defaultSetTenantSvc{root: root}}
	return svc, repo
}

func uniqueChatModelCtx() context.Context {
	return modelDefaultCtx(1)
}

func assertModelConflict(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	appErr, ok := apperrors.IsAppError(err)
	require.True(t, ok, "must be an AppError the handler can map to 409, got: %v", err)
	assert.Equal(t, apperrors.ErrConflict, appErr.Code)
	assert.Contains(t, appErr.Message, "已存在名为")
}

func TestCreateModelRejectsDuplicateName(t *testing.T) {
	svc, repo := newUniqueModelService(
		&types.Model{ID: "chat-1", TenantID: 1, Name: "glm-5.3-flash", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	)

	err := svc.CreateModel(uniqueChatModelCtx(), &types.Model{
		Name: "glm-5.3-flash", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote,
	})

	assertModelConflict(t, err)
	assert.Empty(t, repo.created, "冲突时不得创建")
}

// 验收②：大小写不同视为同名。
func TestCreateModelRejectsCaseInsensitiveDuplicate(t *testing.T) {
	svc, repo := newUniqueModelService(
		&types.Model{ID: "chat-1", TenantID: 1, Name: "glm-5.3-flash", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	)

	err := svc.CreateModel(uniqueChatModelCtx(), &types.Model{
		Name: "GLM-5.3-FLASH", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote,
	})

	assertModelConflict(t, err)
	assert.Empty(t, repo.created)
}

// 验收③：不同类型同名允许。
func TestCreateModelAllowsSameNameInOtherType(t *testing.T) {
	svc, repo := newUniqueModelService(
		&types.Model{ID: "chat-1", TenantID: 1, Name: "glm-5.3-flash", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	)

	err := svc.CreateModel(uniqueChatModelCtx(), &types.Model{
		Name: "glm-5.3-flash", Type: types.ModelTypeEmbedding, Source: types.ModelSourceRemote,
	})

	require.NoError(t, err)
	require.Len(t, repo.created, 1)
}

// 验收⑤（服务侧）：软删除的行不阻塞重建同名。
func TestCreateModelAllowsRecreateAfterSoftDelete(t *testing.T) {
	svc, repo := newUniqueModelService(
	// List 只返回活跃行：软删的 glm 不在列表里，等价于 WHERE deleted_at IS NULL。
	)

	err := svc.CreateModel(uniqueChatModelCtx(), &types.Model{
		Name: "glm-5.3-flash", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote,
	})

	require.NoError(t, err)
	require.Len(t, repo.created, 1)
}

// 验收④：改名成已有同名 → 被拒绝；改成独名 → 放行。
func TestUpdateModelRenameChecksDuplicate(t *testing.T) {
	svc, repo := newUniqueModelService(
		&types.Model{ID: "chat-1", TenantID: 1, Name: "glm-5.3-flash", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
		&types.Model{ID: "chat-2", TenantID: 1, Name: "bge-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	)

	err := svc.UpdateModel(uniqueChatModelCtx(), &types.Model{
		ID: "chat-1", Name: "BGE-CHAT", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive,
	})
	assertModelConflict(t, err)
	assert.Empty(t, repo.updated, "冲突时不得写库")

	require.NoError(t, svc.UpdateModel(uniqueChatModelCtx(), &types.Model{
		ID: "chat-1", Name: "glm-5.3-flash-renamed", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive,
	}), "改成独名必须放行")
	require.Len(t, repo.updated, 1)

	// 名字没变的更新（例如任务83 的设默认）不触发查重。
	require.NoError(t, svc.UpdateModel(uniqueChatModelCtx(), &types.Model{
		ID: "chat-1", Name: "glm-5.3-flash-renamed", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive,
		IsDefault: true,
	}))
}

// 任务85 方案 C：复制由用户指定行名（行名=调用名），不再自动加后缀；
// 空名返回 400「请指定新模型名」，同名冲突返回 409。
func TestCopyModelRequiresUserNameAndEnforcesUniqueness(t *testing.T) {
	source := &types.Model{
		ID: "chat-1", TenantID: 1, Name: "glm-5.3-flash", Type: types.ModelTypeKnowledgeQA,
		Status: types.ModelStatusActive, Source: types.ModelSourceRemote,
		Parameters: types.ModelParameters{BaseURL: "https://api.example.com/v1"},
	}
	svc, _ := newUniqueModelService(source)

	_, err := svc.CopyModel(uniqueChatModelCtx(), "chat-1", "副本一", "")
	appErr, ok := apperrors.IsAppError(err)
	require.True(t, ok, "empty name must be a readable 400, not an auto suffix")
	assert.Equal(t, apperrors.ErrBadRequest, appErr.Code)
	assert.Contains(t, appErr.Message, "请指定新模型名")

	first, err := svc.CopyModel(uniqueChatModelCtx(), "chat-1", "副本一", "glm-备用")
	require.NoError(t, err)
	assert.Equal(t, "glm-备用", first.Name)
	assert.Equal(t, "副本一", first.DisplayName)
	assert.NotContains(t, first.Parameters.ExtraConfig, models.ExtraRemoteModelName,
		"行名就是调用名，不再写旧别名")

	// 用户输入的名字与同类型已有模型同名 → 409（任务84 的查重）。
	_, err = svc.CopyModel(uniqueChatModelCtx(), "chat-1", "副本二", "GLM-备用")
	require.Error(t, err)
	assertModelConflict(t, err)
}
