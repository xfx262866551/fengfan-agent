package service

import (
	"context"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务83/A64⑦：模型「设为默认」。同类型只能一个默认，且要同时写
// 模型行的 is_default 和工作区的 DefaultSettings 槽位——只写一处会让
// DefaultFor 投影把旧默认又抬回来。

type defaultSetModelRepo struct {
	interfaces.ModelRepository
	models  []*types.Model
	updated []*types.Model
}

func (r *defaultSetModelRepo) GetByID(_ context.Context, _ uint64, id string) (*types.Model, error) {
	for _, m := range r.models {
		if m.ID == id {
			return m, nil
		}
	}
	return nil, nil
}

func (r *defaultSetModelRepo) List(
	_ context.Context, _ uint64, modelType types.ModelType, _ types.ModelSource,
) ([]*types.Model, error) {
	out := make([]*types.Model, 0, len(r.models))
	for _, m := range r.models {
		if modelType == "" || m.Type == modelType {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *defaultSetModelRepo) Update(_ context.Context, m *types.Model) error {
	r.updated = append(r.updated, m)
	return nil
}

type defaultSetTenantSvc struct {
	interfaces.TenantService
	root    *types.Tenant
	updated *types.Tenant
}

func (s *defaultSetTenantSvc) current() *types.Tenant {
	if s.updated != nil {
		return s.updated
	}
	return s.root
}

func (s *defaultSetTenantSvc) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.current(), nil
}

func (s *defaultSetTenantSvc) GetTenantByID(context.Context, uint64) (*types.Tenant, error) {
	return s.current(), nil
}

func (s *defaultSetTenantSvc) UpdateTenant(_ context.Context, tenant *types.Tenant) (*types.Tenant, error) {
	s.updated = tenant
	return tenant, nil
}

func modelDefaultCtx(tenantID uint64) context.Context {
	return context.WithValue(context.Background(), types.TenantIDContextKey, tenantID)
}

func defaultFlag(v bool) *bool { return &v }

func newDefaultSetService(root *types.Tenant, models ...*types.Model) (
	*modelService, *defaultSetModelRepo, *defaultSetTenantSvc,
) {
	repo := &defaultSetModelRepo{models: models}
	tenants := &defaultSetTenantSvc{root: root}
	svc := &modelService{repo: repo, tenantService: tenants}
	return svc, repo, tenants
}

func TestSetModelDefaultWritesRowAndWorkspaceSlot(t *testing.T) {
	root := &types.Tenant{ID: 1, DefaultSettings: &types.DefaultSettings{ChatModelID: "chat-old"}}
	svc, repo, tenants := newDefaultSetService(root,
		&types.Model{ID: "chat-old", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive, IsDefault: true},
		&types.Model{ID: "chat-new", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	)

	model, err := svc.SetModelDefault(modelDefaultCtx(1), "chat-new", nil, defaultFlag(true))

	require.NoError(t, err)
	assert.True(t, model.IsDefault)
	assert.Equal(t, []string{"KnowledgeQA"}, model.DefaultFor)
	assert.Equal(t, "chat-new", tenants.updated.DefaultSettings.ChatModelID,
		"workspace slot must move so the old default is not projected again")
	assert.False(t, repo.models[0].IsDefault, "同类型第二个默认必须自动取消")
	var cleared bool
	for _, m := range repo.updated {
		if m.ID == "chat-old" {
			cleared = true
			assert.False(t, m.IsDefault)
		}
	}
	assert.True(t, cleared, "old default must be persisted as cleared")
}

func TestSetModelDefaultClearsWhenUnset(t *testing.T) {
	root := &types.Tenant{ID: 1, DefaultSettings: &types.DefaultSettings{ChatModelID: "chat-1"}}
	svc, _, tenants := newDefaultSetService(root,
		&types.Model{ID: "chat-1", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive, IsDefault: true},
	)

	model, err := svc.SetModelDefault(modelDefaultCtx(1), "chat-1", nil, defaultFlag(false))

	require.NoError(t, err)
	assert.False(t, model.IsDefault)
	assert.Empty(t, model.DefaultFor)
	assert.Empty(t, tenants.updated.DefaultSettings.ChatModelID)
}

func TestSetModelDefaultWritesExplicitPurposeSet(t *testing.T) {
	root := &types.Tenant{ID: 1, DefaultSettings: &types.DefaultSettings{}}
	svc, _, tenants := newDefaultSetService(root,
		&types.Model{ID: "chat-1", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	)

	model, err := svc.SetModelDefault(
		modelDefaultCtx(1), "chat-1",
		[]string{"KnowledgeQA", types.ModelDefaultPurposeUtility}, nil,
	)

	require.NoError(t, err)
	assert.Equal(t, []string{"KnowledgeQA", types.ModelDefaultPurposeUtility}, model.DefaultFor)
	assert.Equal(t, "chat-1", tenants.updated.DefaultSettings.ChatModelID)
	assert.Equal(t, "chat-1", tenants.updated.DefaultSettings.UtilityModelID)
}

func TestSetModelDefaultRejectsDepartmentTenant(t *testing.T) {
	root := &types.Tenant{ID: 1, DefaultSettings: &types.DefaultSettings{}}
	svc, repo, tenants := newDefaultSetService(root,
		&types.Model{ID: "chat-1", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	)

	_, err := svc.SetModelDefault(modelDefaultCtx(5), "chat-1", nil, defaultFlag(true))

	require.Error(t, err)
	appErr, ok := apperrors.IsAppError(err)
	require.True(t, ok)
	assert.Equal(t, apperrors.ErrForbidden, appErr.Code)
	assert.Empty(t, repo.updated)
	assert.Nil(t, tenants.updated)
}

func TestSetModelDefaultRejectsPurposeTheModelCannotServe(t *testing.T) {
	root := &types.Tenant{ID: 1, DefaultSettings: &types.DefaultSettings{}}
	svc, _, _ := newDefaultSetService(root,
		&types.Model{ID: "embed-1", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive},
	)

	_, err := svc.SetModelDefault(
		modelDefaultCtx(1), "embed-1", []string{types.ModelDefaultPurposeUtility}, nil)

	require.Error(t, err)
	appErr, ok := apperrors.IsAppError(err)
	require.True(t, ok)
	assert.Equal(t, apperrors.ErrBadRequest, appErr.Code)
}

func TestSetModelDefaultRejectsUnknownPurpose(t *testing.T) {
	root := &types.Tenant{ID: 1, DefaultSettings: &types.DefaultSettings{}}
	svc, _, _ := newDefaultSetService(root,
		&types.Model{ID: "chat-1", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	)

	_, err := svc.SetModelDefault(modelDefaultCtx(1), "chat-1", []string{"nonsense"}, nil)

	require.Error(t, err)
	appErr, ok := apperrors.IsAppError(err)
	require.True(t, ok)
	assert.Equal(t, apperrors.ErrBadRequest, appErr.Code)
}

func TestSetModelDefaultRejectsInactiveAndMissingModels(t *testing.T) {
	root := &types.Tenant{ID: 1, DefaultSettings: &types.DefaultSettings{}}
	svc, _, _ := newDefaultSetService(root,
		&types.Model{ID: "chat-down", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusDownloading},
	)

	_, err := svc.SetModelDefault(modelDefaultCtx(1), "chat-down", nil, defaultFlag(true))
	require.Error(t, err)

	_, err = svc.SetModelDefault(modelDefaultCtx(1), "missing", nil, defaultFlag(true))
	assert.ErrorIs(t, err, ErrModelNotFound)
}

// 设第二个同类型默认：旧的 is_default 与槽位一起换掉，不会出现两个默认。
func TestSetModelDefaultSecondOfTypeReplacesFirst(t *testing.T) {
	root := &types.Tenant{ID: 1, DefaultSettings: &types.DefaultSettings{ChatModelID: "chat-a"}}
	svc, _, tenants := newDefaultSetService(root,
		&types.Model{ID: "chat-a", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive, IsDefault: true},
		&types.Model{ID: "chat-b", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	)

	_, err := svc.SetModelDefault(modelDefaultCtx(1), "chat-b", nil, defaultFlag(true))
	require.NoError(t, err)

	models, err := svc.ListModels(modelDefaultCtx(1))
	require.NoError(t, err)
	defaultForChat := 0
	for _, m := range models {
		if m.Type == types.ModelTypeKnowledgeQA && m.IsDefault {
			defaultForChat++
		}
	}
	assert.Equal(t, 1, defaultForChat, "同类型只能有一个默认")
	assert.Equal(t, "chat-b", tenants.updated.DefaultSettings.ChatModelID)
}
