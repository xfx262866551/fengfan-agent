package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务72（A64 / PRD 7.2-52）：模型归公司根租户，部门租户只读共用。

type companyScopeModelRepo struct {
	interfaces.ModelRepository
	listedTenantID uint64
	getTenantID    uint64
	models         []*types.Model
	created        *types.Model
}

func (r *companyScopeModelRepo) List(
	_ context.Context, tenantID uint64, _ types.ModelType, _ types.ModelSource,
) ([]*types.Model, error) {
	r.listedTenantID = tenantID
	out := make([]*types.Model, 0, len(r.models))
	for _, m := range r.models {
		cloned := *m
		out = append(out, &cloned)
	}
	return out, nil
}

func (r *companyScopeModelRepo) GetByID(_ context.Context, tenantID uint64, id string) (*types.Model, error) {
	r.getTenantID = tenantID
	for _, m := range r.models {
		if m.ID == id {
			cloned := *m
			return &cloned, nil
		}
	}
	return nil, nil
}

func (r *companyScopeModelRepo) Create(_ context.Context, m *types.Model) error {
	r.created = m
	return nil
}

type companyScopeTenantSvc struct {
	interfaces.TenantService
	root    *types.Tenant
	tenants []*types.Tenant
}

func (s *companyScopeTenantSvc) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func (s *companyScopeTenantSvc) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	for _, t := range s.tenants {
		if t.ID == id {
			return t, nil
		}
	}
	return nil, nil
}

func (s *companyScopeTenantSvc) ListTenants(context.Context) ([]*types.Tenant, error) {
	return s.tenants, nil
}

func companyModelCtx(tenantID uint64) context.Context {
	return context.WithValue(context.Background(), types.TenantIDContextKey, tenantID)
}

func TestListModelsReadsCompanyRootTenant(t *testing.T) {
	rootID := uint64(1)
	repo := &companyScopeModelRepo{models: []*types.Model{
		{ID: "company-chat", TenantID: rootID, Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	}}
	tenants := &companyScopeTenantSvc{
		root: &types.Tenant{ID: rootID, Name: "公司"},
		tenants: []*types.Tenant{
			{ID: rootID, Name: "公司"},
			{ID: 2, Name: "研发部", ParentID: &rootID},
		},
	}
	svc := &modelService{repo: repo, tenantService: tenants}

	models, err := svc.ListModels(companyModelCtx(2))
	require.NoError(t, err)
	require.Len(t, models, 1)
	assert.Equal(t, rootID, repo.listedTenantID,
		"department tenant must read the company root's model rows (A64⑤)")
}

func TestGetModelByIDResolvesCompanyRootModel(t *testing.T) {
	rootID := uint64(1)
	repo := &companyScopeModelRepo{models: []*types.Model{
		{ID: "m1", TenantID: rootID, Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
	}}
	tenants := &companyScopeTenantSvc{root: &types.Tenant{ID: rootID}}
	svc := &modelService{repo: repo, tenantService: tenants}

	model, err := svc.GetModelByID(companyModelCtx(2), "m1")
	require.NoError(t, err)
	require.NotNil(t, model)
	assert.Equal(t, rootID, repo.getTenantID)
}

func TestCreateModelFromDepartmentTenantForbidden(t *testing.T) {
	rootID := uint64(1)
	repo := &companyScopeModelRepo{}
	tenants := &companyScopeTenantSvc{root: &types.Tenant{ID: rootID}}
	svc := &modelService{repo: repo, tenantService: tenants}

	err := svc.CreateModel(companyModelCtx(2), &types.Model{
		Name: "dept-model", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "仅公司管理员可配置模型")
	assert.Nil(t, repo.created, "department tenant must not write a model row")
}

func TestCreateModelFromCompanyRootStoresRootTenant(t *testing.T) {
	rootID := uint64(1)
	repo := &companyScopeModelRepo{}
	tenants := &companyScopeTenantSvc{root: &types.Tenant{ID: rootID}}
	svc := &modelService{repo: repo, tenantService: tenants}

	model := &types.Model{
		Name: "company-model", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote,
	}
	require.NoError(t, svc.CreateModel(companyModelCtx(rootID), model))
	require.NotNil(t, repo.created)
	assert.Equal(t, rootID, repo.created.TenantID)
}
