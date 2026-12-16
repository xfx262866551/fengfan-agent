package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// ---- stubs ----

type gatingGraphRepo struct {
	interfaces.RetrieveGraphRepository
}

type gatingMessageService struct{ interfaces.MessageService }

type gatingChunkService struct{ interfaces.ChunkService }

func (gatingChunkService) GetRepository() interfaces.ChunkRepository { return nil }

// gatingWebResolver resolves to client/err as configured.
type gatingWebResolver struct {
	client interfaces.WebClient
	err    error
}

func (r *gatingWebResolver) Resolve(context.Context, string) (interfaces.WebClient, error) {
	return r.client, r.err
}

// gatingExternalDBRunner implements only the runner interface (like older stubs).
type gatingExternalDBRunner struct{}

func (gatingExternalDBRunner) RunQuery(
	context.Context, uint64, string, string, string,
) (*tools.ExternalDBRunResult, error) {
	return &tools.ExternalDBRunResult{}, nil
}

// gatingExternalDBChecker additionally reports datasource readiness.
type gatingExternalDBChecker struct {
	gatingExternalDBRunner
	ready      bool
	seenTenant uint64
}

func (c *gatingExternalDBChecker) HasEnabledDataSources(_ context.Context, tenantID uint64) bool {
	c.seenTenant = tenantID
	return c.ready
}

type gatingWorkflowRunner struct{}

func (gatingWorkflowRunner) ListPublishedWorkflowsForTool(context.Context) ([]tools.AgentWorkflowSummary, error) {
	return nil, nil
}

func (gatingWorkflowRunner) RunWorkflowForTool(
	context.Context, string, map[string]any,
) (*tools.AgentWorkflowRunSummary, error) {
	return nil, errors.New("unused")
}

type gatingWorkflowChecker struct {
	gatingWorkflowRunner
	ready bool
}

func (c *gatingWorkflowChecker) HasPublishedWorkflows(context.Context, uint64) bool { return c.ready }

type gatingDocWorkflows struct{}

func (gatingDocWorkflows) Create(context.Context, types.DocumentWorkflowDraftInput) (*types.DocumentWorkflowDetail, error) {
	return nil, errors.New("unused")
}

func (gatingDocWorkflows) Submit(context.Context, string) (*types.DocumentWorkflowDetail, error) {
	return nil, errors.New("unused")
}

type gatingDataSourceRepo struct {
	repository.ExternalDataSourceRepository
	rows       []*types.ExternalDataSource
	err        error
	seenTenant uint64
}

func (r *gatingDataSourceRepo) List(_ context.Context, tenantID uint64) ([]*types.ExternalDataSource, error) {
	r.seenTenant = tenantID
	return r.rows, r.err
}

// ---- helpers ----

func gatingCtx(t *testing.T) context.Context {
	return context.WithValue(t.Context(), types.TenantIDContextKey, uint64(7))
}

func registeredNames(t *testing.T, ctx context.Context, svc *agentService, cfg *types.AgentConfig) []string {
	t.Helper()
	registry := tools.NewToolRegistry()
	require.NoError(t, svc.registerTools(ctx, registry, cfg, nil, nil, "gating-session"))
	return registry.ListTools()
}

func vectorKB() *types.KnowledgeBase {
	kb := &types.KnowledgeBase{ID: "kb"}
	kb.IndexingStrategy.VectorEnabled = true
	return kb
}

// ---- web_search / web_fetch / todo_write ----

func TestToolGatingWebSearchRequiresResolvedProvider(t *testing.T) {
	cfg := func() *types.AgentConfig {
		return &types.AgentConfig{
			AllowedTools:     []string{tools.ToolWebSearch, tools.ToolWebFetch, tools.ToolTodoWrite},
			WebSearchEnabled: true, WebSearchProviderID: "p",
		}
	}
	for _, tc := range []struct {
		name     string
		resolver interfaces.WebSearchService
		want     bool
	}{
		{name: "no web search service", resolver: nil},
		{name: "resolve error", resolver: &gatingWebResolver{err: errors.New("no web search provider configured")}},
		{name: "resolve returns nil client", resolver: &gatingWebResolver{}},
		{name: "provider resolves", resolver: &gatingWebResolver{client: &agentWebSearchClient{}}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &agentService{}
			if tc.resolver != nil {
				svc.webSearchService = tc.resolver
			}
			names := registeredNames(t, gatingCtx(t), svc, cfg())
			if tc.want {
				require.Contains(t, names, tools.ToolWebSearch)
				require.Contains(t, names, tools.ToolTodoWrite, "pure chat with usable web search keeps todo_write")
			} else {
				require.NotContains(t, names, tools.ToolWebSearch)
				require.NotContains(t, names, tools.ToolTodoWrite, "unusable web search counts as off in pure chat")
			}
			require.Contains(t, names, tools.ToolWebFetch, "web_fetch uses the local reader without a provider")
		})
	}
}

func TestToolGatingWebToolsOffWhenSwitchOff(t *testing.T) {
	svc := &agentService{webSearchService: &gatingWebResolver{client: &agentWebSearchClient{}}}
	names := registeredNames(t, gatingCtx(t), svc, &types.AgentConfig{
		AllowedTools: []string{tools.ToolWebSearch, tools.ToolWebFetch},
	})
	require.NotContains(t, names, tools.ToolWebSearch)
	require.NotContains(t, names, tools.ToolWebFetch)
}

// ---- query_external_db ----

func TestToolGatingExternalDB(t *testing.T) {
	cfg := &types.AgentConfig{AllowedTools: []string{tools.ToolQueryExternalDB}}

	require.NotContains(t, registeredNames(t, gatingCtx(t), &agentService{}, cfg), tools.ToolQueryExternalDB)

	// A runner without the optional checker keeps the previous behaviour.
	require.Contains(t, registeredNames(t, gatingCtx(t),
		&agentService{externalDB: gatingExternalDBRunner{}}, cfg), tools.ToolQueryExternalDB)

	notReady := &gatingExternalDBChecker{}
	require.NotContains(t, registeredNames(t, gatingCtx(t),
		&agentService{externalDB: notReady}, cfg), tools.ToolQueryExternalDB)
	require.Equal(t, uint64(7), notReady.seenTenant)

	require.Contains(t, registeredNames(t, gatingCtx(t),
		&agentService{externalDB: &gatingExternalDBChecker{ready: true}}, cfg), tools.ToolQueryExternalDB)

	// The tenant can also come from the caller identity.
	callerCtx := types.WithCaller(t.Context(), types.Caller{TenantID: 9, UserID: "u"})
	viaCaller := &gatingExternalDBChecker{ready: true}
	require.Contains(t, registeredNames(t, callerCtx, &agentService{externalDB: viaCaller}, cfg), tools.ToolQueryExternalDB)
	require.Equal(t, uint64(9), viaCaller.seenTenant)
}

func TestExternalDBQueryServiceHasEnabledDataSources(t *testing.T) {
	ctx := gatingCtx(t)
	for _, tc := range []struct {
		name string
		repo *gatingDataSourceRepo
		want bool
	}{
		{name: "no datasource", repo: &gatingDataSourceRepo{}},
		{name: "only disabled", repo: &gatingDataSourceRepo{rows: []*types.ExternalDataSource{
			{ID: "a", Enabled: false}, nil,
		}}},
		{name: "one enabled", repo: &gatingDataSourceRepo{rows: []*types.ExternalDataSource{
			{ID: "a", Enabled: false}, {ID: "b", Enabled: true},
		}}, want: true},
		{name: "lookup error keeps tool", repo: &gatingDataSourceRepo{err: errors.New("db down")}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewExternalDBQueryService(tc.repo, nil, nil, nil, nil)
			require.Equal(t, tc.want, svc.HasEnabledDataSources(ctx, 7))
			require.Equal(t, uint64(7), tc.repo.seenTenant)
		})
	}
	require.False(t, NewExternalDBQueryService(&gatingDataSourceRepo{}, nil, nil, nil, nil).HasEnabledDataSources(ctx, 0))
	var nilSvc *ExternalDBQueryService
	require.False(t, nilSvc.HasEnabledDataSources(ctx, 7))

	// The real service satisfies the optional interface registerTools checks.
	var _ externalDBAvailabilityChecker = (*ExternalDBQueryService)(nil)
}

// ---- run_agent_workflow / submit_document_workflow ----

func TestToolGatingAgentWorkflow(t *testing.T) {
	cfg := &types.AgentConfig{AllowedTools: []string{tools.ToolRunAgentWorkflow}}
	require.NotContains(t, registeredNames(t, gatingCtx(t), &agentService{}, cfg), tools.ToolRunAgentWorkflow)
	require.Contains(t, registeredNames(t, gatingCtx(t),
		&agentService{agentWorkflows: gatingWorkflowRunner{}}, cfg), tools.ToolRunAgentWorkflow)
	require.NotContains(t, registeredNames(t, gatingCtx(t),
		&agentService{agentWorkflows: &gatingWorkflowChecker{}}, cfg), tools.ToolRunAgentWorkflow)
	require.Contains(t, registeredNames(t, gatingCtx(t),
		&agentService{agentWorkflows: &gatingWorkflowChecker{ready: true}}, cfg), tools.ToolRunAgentWorkflow)
}

func TestAgentWorkflowServiceHasPublishedWorkflows(t *testing.T) {
	svc, _ := newTestWorkflowService(t)
	ctx := context.Background()
	require.False(t, svc.HasPublishedWorkflows(ctx, 10), "no workflow at all")

	def, _, err := svc.Create(ctx, 10, "user-a", WorkflowCreateInput{
		Name: "gating",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger, Config: map[string]any{"trigger_type": "manual"}},
				{ID: "o1", Type: types.WorkflowNodeOutput, Config: map[string]any{"template": "ok"}},
			},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "o1"}},
		},
	})
	require.NoError(t, err)
	require.False(t, svc.HasPublishedWorkflows(ctx, 10), "a draft cannot be run by the assistant")

	_, err = svc.Publish(ctx, 10, "admin", def.ID, true, false)
	require.NoError(t, err)
	require.True(t, svc.HasPublishedWorkflows(ctx, 10))
	require.False(t, svc.HasPublishedWorkflows(ctx, 20), "other tenants do not see it")
	require.False(t, svc.HasPublishedWorkflows(ctx, 0))

	var _ agentWorkflowAvailabilityChecker = (*AgentWorkflowService)(nil)
}

// submit_document_workflow creates a draft from content the agent wrote and
// needs no pre-existing template, so only the nil-service gate applies.
func TestToolGatingDocumentWorkflow(t *testing.T) {
	cfg := &types.AgentConfig{AllowedTools: []string{tools.ToolSubmitDocumentWorkflow}}
	require.NotContains(t, registeredNames(t, gatingCtx(t), &agentService{}, cfg), tools.ToolSubmitDocumentWorkflow)
	require.Contains(t, registeredNames(t, gatingCtx(t),
		&agentService{docWorkflows: gatingDocWorkflows{}}, cfg), tools.ToolSubmitDocumentWorkflow)
}

// ---- search_conversations ----

func TestToolGatingSearchConversations(t *testing.T) {
	cfg := &types.AgentConfig{AllowedTools: []string{tools.ToolSearchConversations}}
	require.NotContains(t, registeredNames(t, gatingCtx(t), &agentService{}, cfg), tools.ToolSearchConversations)
	require.Contains(t, registeredNames(t, gatingCtx(t),
		&agentService{messageService: gatingMessageService{}}, cfg), tools.ToolSearchConversations)
}

// ---- KB-scoped tools: data_analysis / data_schema / query_knowledge_graph ----

func TestToolGatingDataAnalysisRequiresDuckDB(t *testing.T) {
	cfg := toolSurfaceConfig(tools.ToolDataAnalysis)
	svc := newToolSurfaceService(vectorKB())
	require.NotContains(t, registeredNames(t, gatingCtx(t), svc, cfg), tools.ToolDataAnalysis)

	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := gdb.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	svc = newToolSurfaceService(vectorKB())
	svc.duckdb = sqlDB
	require.Contains(t, registeredNames(t, gatingCtx(t), svc, cfg), tools.ToolDataAnalysis)
}

func TestToolGatingDataSchemaRequiresKnowledgeAndChunkServices(t *testing.T) {
	cfg := toolSurfaceConfig(tools.ToolDataSchema)

	svc := newToolSurfaceService(vectorKB())
	require.NotContains(t, registeredNames(t, gatingCtx(t), svc, cfg), tools.ToolDataSchema,
		"no chunk service: registering used to panic on s.chunkService.GetRepository()")

	svc = newToolSurfaceService(vectorKB())
	svc.knowledgeService = nil
	svc.chunkService = gatingChunkService{}
	require.NotContains(t, registeredNames(t, gatingCtx(t), svc, cfg), tools.ToolDataSchema)

	svc = newToolSurfaceService(vectorKB())
	svc.chunkService = gatingChunkService{}
	require.Contains(t, registeredNames(t, gatingCtx(t), svc, cfg), tools.ToolDataSchema)
}

func TestToolGatingKnowledgeGraphRequiresGraphStore(t *testing.T) {
	graphKB := &types.KnowledgeBase{ID: "kb", ExtractConfig: &types.ExtractConfig{Enabled: true}}
	graphKB.IndexingStrategy.VectorEnabled = true
	graphKB.IndexingStrategy.GraphEnabled = true
	cfg := toolSurfaceConfig(tools.ToolSearchKnowledge, tools.ToolQueryKnowledgeGraph)

	svc := newToolSurfaceService(graphKB)
	names := registeredNames(t, gatingCtx(t), svc, cfg)
	require.Contains(t, names, tools.ToolSearchKnowledge)
	require.NotContains(t, names, tools.ToolQueryKnowledgeGraph)

	svc = newToolSurfaceService(graphKB)
	svc.graphRepo = gatingGraphRepo{}
	require.Contains(t, registeredNames(t, gatingCtx(t), svc, cfg), tools.ToolQueryKnowledgeGraph)

	// A graph store alone does not bring the tool back on a non-graph scope.
	svc = newToolSurfaceService(vectorKB())
	svc.graphRepo = gatingGraphRepo{}
	require.NotContains(t, registeredNames(t, gatingCtx(t), svc, cfg), tools.ToolQueryKnowledgeGraph)
}
