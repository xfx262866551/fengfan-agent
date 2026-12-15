package service

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type agentWebSearchClient struct{ interfaces.WebClient }

func (*agentWebSearchClient) Capabilities() types.WebSearchCapabilities {
	return types.WebSearchCapabilities{}
}
func (*agentWebSearchClient) Search(context.Context, types.WebSearchRequest) ([]*types.WebSearchResult, error) {
	return nil, nil
}

type agentWebSearchResolver struct{}

func (*agentWebSearchResolver) Resolve(context.Context, string) (interfaces.WebClient, error) {
	return &agentWebSearchClient{}, nil
}

type agentWebMissRepo struct {
	interfaces.NoAnswerRecordRepository
	mu   sync.Mutex
	rows []*types.NoAnswerRecord
	err  error
}

func (r *agentWebMissRepo) Create(_ context.Context, row *types.NoAnswerRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	copy := *row
	r.rows = append(r.rows, &copy)
	return nil
}

func TestAgentServiceWebSearchRecorderWiringDedupAndEval(t *testing.T) {
	repo := &agentWebMissRepo{}
	svc := &agentService{webSearchService: &agentWebSearchResolver{}}
	svc.SetSearchZeroHitRecorder(NewSearchZeroHitRecorder(repo))
	registry := tools.NewToolRegistry()
	cfg := &types.AgentConfig{AllowedTools: []string{tools.ToolWebSearch}, WebSearchEnabled: true}
	require.NoError(t, svc.registerTools(t.Context(), registry, cfg, nil, nil, "web-session"))
	tool, err := registry.GetTool(tools.ToolWebSearch)
	require.NoError(t, err)
	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(11))
	ctx = context.WithValue(ctx, types.SessionIDContextKey, "web-session")
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 11, UserID: "web-user", Role: types.TenantRoleViewer})
	for _, args := range []string{`{"query":"  Missing   Evidence  "}`, `{"query":"missing evidence"}`} {
		result, execErr := tool.Execute(ctx, []byte(args))
		require.NoError(t, execErr)
		require.True(t, result.Success)
	}
	// Concurrent retries must still produce exactly one persisted record.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { _, _ = tool.Execute(ctx, []byte(`{"query":"MISSING EVIDENCE"}`)) })
	}
	wg.Wait()
	require.Len(t, repo.rows, 1, "registration must inject the shared non-nil recorder")
	require.Equal(t, "no_results", repo.rows[0].Reason)
	require.Equal(t, "web-session", repo.rows[0].SessionID)
	require.Equal(t, uint64(11), repo.rows[0].TenantID)
	require.Equal(t, "web-user", repo.rows[0].UserID)
	for _, evalCtx := range []context.Context{
		types.WithUsageScene(ctx, types.SceneEval),
		context.WithValue(ctx, types.EvalSuperviseKBsContextKey, map[string]struct{}{"kb-1": {}}),
	} {
		result, execErr := tool.Execute(evalCtx, []byte(`{"query":"evaluation only"}`))
		require.NoError(t, execErr)
		require.True(t, result.Success)
	}
	require.Len(t, repo.rows, 1)
	otherSession := context.WithValue(ctx, types.SessionIDContextKey, "other-session")
	_, err = tool.Execute(otherSession, []byte(`{"query":"missing evidence"}`))
	require.NoError(t, err)
	require.Len(t, repo.rows, 2, "deduplication is scoped to the session")
}

func TestAgentServiceWebSearchRecorderFailureDoesNotFailSearch(t *testing.T) {
	repo := &agentWebMissRepo{err: errors.New("database unavailable")}
	tool := tools.NewWebSearchTool(&agentWebSearchClient{}, 5).WithZeroHitRecorder(NewSearchZeroHitRecorder(repo))
	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(11))
	result, err := tool.Execute(ctx, []byte(`{"query":"missing"}`))
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, 0, result.Data["count"])
}
