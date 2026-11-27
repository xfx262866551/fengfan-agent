package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type inheritanceTenantRepoFake struct {
	interfaces.TenantRepository
	root *types.Tenant
}

func (f *inheritanceTenantRepoFake) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return f.root, nil
}

type inheritanceTenantServiceFake struct {
	interfaces.TenantService
	tenants map[uint64]*types.Tenant
	root    *types.Tenant
}

func (f *inheritanceTenantServiceFake) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return f.tenants[id], nil
}

func (f *inheritanceTenantServiceFake) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return f.root, nil
}

type inheritanceKnowledgeServiceFake struct {
	interfaces.KnowledgeService
	byTenant map[uint64][]*types.Knowledge
}

func (f *inheritanceKnowledgeServiceFake) ListKnowledgeByKnowledgeBaseID(
	ctx context.Context, _ string,
) ([]*types.Knowledge, error) {
	tid := types.MustTenantIDFromContext(ctx)
	return f.byTenant[tid], nil
}

func TestDepartmentTenantInheritsCompanyRootSettingsAndRetrievalConfig(t *testing.T) {
	t.Parallel()

	rootDefault := &types.DefaultSettings{
		ChatModelID:      "root-chat",
		EmbeddingModelID: "root-emb",
		RerankModelID:    "root-rr",
	}
	rootRC := &types.RetrievalConfig{
		RerankModelID:    "root-rr",
		EmbeddingTopK:    30,
		VectorThreshold:  0.25,
		RerankThreshold:  0.25,
		KeywordThreshold: 0.3,
	}
	root := &types.Tenant{ID: 1, DefaultSettings: rootDefault, RetrievalConfig: rootRC}
	deptPartial := &types.Tenant{
		ID: 11,
		DefaultSettings: &types.DefaultSettings{
			ChatModelID: "dept-chat",
		},
	}
	deptEmpty := &types.Tenant{ID: 12}

	tenantSvc := &inheritanceTenantServiceFake{
		tenants: map[uint64]*types.Tenant{1: root, 11: deptPartial, 12: deptEmpty},
		root:    root,
	}

	modelSvc := &modelService{tenantService: tenantSvc}
	gotEmpty := modelSvc.workspaceDefaultSettings(context.Background(), 12)
	require.NotNil(t, gotEmpty)
	require.Equal(t, "root-chat", gotEmpty.ChatModelID)
	require.Equal(t, "root-rr", gotEmpty.RerankModelID)

	gotPartial := modelSvc.workspaceDefaultSettings(context.Background(), 11)
	require.NotNil(t, gotPartial)
	require.Equal(t, "dept-chat", gotPartial.ChatModelID, "explicit department override stays intact")
	require.Equal(t, "root-emb", gotPartial.EmbeddingModelID, "missing slot inherits company root")
	require.Equal(t, "root-rr", gotPartial.RerankModelID, "missing slot inherits company root")

	kbSvc := &knowledgeBaseService{tenantRepo: &inheritanceTenantRepoFake{root: root}}
	require.Equal(t, rootRC, kbSvc.effectiveRetrievalConfig(context.Background(), deptEmpty))

	sessSvc := &sessionService{
		tenantService: tenantSvc,
		modelService:  &rerankModelFake{},
	}
	deptCtx := context.WithValue(context.Background(), types.TenantInfoContextKey, deptEmpty)
	require.Equal(t, rootRC, sessSvc.effectiveRetrievalConfig(deptCtx))
	require.Equal(t, "root-rr", sessSvc.resolveKnowledgeQARerankModel(deptCtx, ""))
}

func TestBuildKBDocumentListing_UsesTargetTenantExecutionContext(t *testing.T) {
	t.Parallel()

	sessSvc := &sessionService{
		knowledgeService: &inheritanceKnowledgeServiceFake{
			byTenant: map[uint64][]*types.Knowledge{
				1: {{
					ID:           "doc-root-1",
					Title:        "风帆科技差旅住宿报销制度",
					FileType:     "md",
					EnableStatus: "enabled",
				}},
			},
		},
	}

	callerCtx := types.WithExecutionTenant(context.Background(), 11)
	chatManage := &types.ChatManage{
		PipelineRequest: types.PipelineRequest{
			SearchTargets: types.SearchTargets{{
				Type:            types.SearchTargetTypeKnowledgeBase,
				KnowledgeBaseID: "kb-company-1",
				TenantID:        1,
			}},
		},
	}

	listing := sessSvc.buildKBDocumentListing(callerCtx, chatManage)
	require.Contains(t, listing, "风帆科技差旅住宿报销制度 (md)")
}
