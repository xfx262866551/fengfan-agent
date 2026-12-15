package tools

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type webSearchMissSpy struct {
	calls    int
	query    string
	rejected int
	ctx      context.Context
}

func (r *webSearchMissSpy) RecordSearchZeroHit(ctx context.Context, query string, rejected int) {
	r.calls++
	r.query, r.rejected, r.ctx = query, rejected, ctx
}

type webSearchFailureProvider struct {
	fakeWebSearchProvider
	searchErr error
	fetchErr  error
}

func (p *webSearchFailureProvider) Search(ctx context.Context, req types.WebSearchRequest) ([]*types.WebSearchResult, error) {
	if p.searchErr != nil {
		return p.results, p.searchErr
	}
	return p.fakeWebSearchProvider.Search(ctx, req)
}

func (p *webSearchFailureProvider) Fetch(ctx context.Context, url string) (*types.WebPage, error) {
	if p.fetchErr != nil {
		return nil, p.fetchErr
	}
	return p.fakeWebSearchProvider.Fetch(ctx, url)
}

func TestWebSearchZeroHitBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        string
		rows        []*types.WebSearchResult
		searchErr   error
		fetchErr    error
		wantCalls   int
		wantCount   int
		wantSuccess bool
		wantError   bool
	}{
		{name: "empty", args: `{"query":"  missing evidence  "}`, wantCalls: 1, wantSuccess: true},
		{name: "all invalid", args: `{"query":"missing evidence","content":true}`,
			rows:      []*types.WebSearchResult{nil, {URL: ""}, {URL: "javascript:bad"}, {URL: "javascript:bad"}},
			wantCalls: 1, wantSuccess: true},
		{name: "valid with duplicate", args: `{"query":"q"}`,
			rows:      []*types.WebSearchResult{{URL: "https://example.com/a"}, {URL: "https://example.com/a#b"}},
			wantCount: 1, wantSuccess: true},
		{name: "provider network error", args: `{"query":"q"}`, searchErr: errors.New("network unavailable"), wantError: true},
		{name: "provider auth error", args: `{"query":"q"}`, searchErr: errors.New("unauthorized"), wantError: true},
		{name: "provider rows with error", args: `{"query":"q"}`,
			rows: []*types.WebSearchResult{{URL: "https://example.com/a"}}, searchErr: errors.New("partial failure"), wantError: true},
		{name: "invalid json", args: `{`, wantError: true},
		{name: "blank query", args: `{"query":" "}`, wantError: true},
		{name: "invalid count", args: `{"query":"q","count":0}`},
		{name: "invalid filter", args: `{"query":"q","freshness":"invalid"}`},
		{name: "page fetch error retains hit", args: `{"query":"q","content":true}`,
			rows:     []*types.WebSearchResult{{URL: "https://example.com/a", Snippet: "evidence"}},
			fetchErr: errors.New("page unavailable"), wantCount: 1, wantSuccess: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &webSearchFailureProvider{fakeWebSearchProvider: fakeWebSearchProvider{results: tc.rows, filtered: true},
				searchErr: tc.searchErr, fetchErr: tc.fetchErr}
			recorder := &webSearchMissSpy{}
			tool := NewWebSearchTool(provider, 5).WithZeroHitRecorder(recorder)
			ctx := context.WithValue(t.Context(), types.TenantIDContextKey, uint64(11))
			result, err := tool.Execute(ctx, []byte(tc.args))
			require.Equal(t, tc.wantError, err != nil)
			require.Equal(t, tc.wantSuccess, result.Success)
			require.Equal(t, tc.wantCalls, recorder.calls)
			if tc.wantCalls > 0 {
				require.Equal(t, "missing evidence", recorder.query)
				require.Zero(t, recorder.rejected, "web misses must use reason=no_results")
				require.Equal(t, ctx, recorder.ctx, "retain session, tenant and evaluation context")
			}
			if tc.wantSuccess {
				require.Equal(t, tc.wantCount, result.Data["count"])
			}
			if tc.fetchErr != nil {
				rows := result.Data["results"].([]map[string]interface{})
				require.Equal(t, "evidence", rows[0]["snippet"])
				require.NotEqual(t, "success", rows[0]["page_status"])
			}
		})
	}
}

func TestWebSearchZeroHitOptionalRecorderAndMissingProvider(t *testing.T) {
	result, err := NewWebSearchTool(&fakeWebSearchProvider{}, 5).Execute(t.Context(), []byte(`{"query":"q"}`))
	require.NoError(t, err)
	require.True(t, result.Success)
	recorder := &webSearchMissSpy{}
	result, err = NewWebSearchTool(nil, 5).WithZeroHitRecorder(recorder).Execute(t.Context(), []byte(`{"query":"q"}`))
	require.Error(t, err)
	require.False(t, result.Success)
	require.Zero(t, recorder.calls)
}
