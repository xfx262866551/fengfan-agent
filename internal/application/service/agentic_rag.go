package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/searchutil"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// MaxAgenticSubQueries bounds parallel sub-query decomposition (`<= 3`).
	MaxAgenticSubQueries = searchutil.MaxAgenticSubQueries
	// MaxAgenticCorrectiveHops physically locks corrective follow-up retrieval to at most 1 hop.
	MaxAgenticCorrectiveHops     = searchutil.MaxAgenticCorrectiveHops
	defaultSufficiencyScoreFloor = searchutil.DefaultSufficiencyScoreFloor
)

type agenticRAGDepthKey struct{}

func agenticRAGDepth(ctx context.Context) int {
	if v, ok := ctx.Value(agenticRAGDepthKey{}).(int); ok {
		return v
	}
	return 0
}

func withAgenticRAGDepth(ctx context.Context, depth int) context.Context {
	return context.WithValue(ctx, agenticRAGDepthKey{}, depth)
}

func DecomposeCompoundQuery(query string) []string {
	return searchutil.DecomposeCompoundQuery(query)
}

func BuildCorrectiveFollowupQuery(
	originalQuery string,
	subQueries []string,
	results []*types.SearchResult,
	scoreFloor float64,
) (string, bool) {
	return searchutil.BuildCorrectiveFollowupQuery(originalQuery, subQueries, results, scoreFloor)
}

func FuseSearchResultListsRRF(lists [][]*types.SearchResult, limit int) []*types.SearchResult {
	return searchutil.FuseSearchResultListsRRF(lists, limit)
}

func ExecuteCorrectiveSearch(
	ctx context.Context,
	query string,
	limit int,
	scoreFloor float64,
	searchOne func(ctx context.Context, subQuery string) ([]*types.SearchResult, error),
) (results []*types.SearchResult, hopsUsed int, subQueries []string, err error) {
	return searchutil.ExecuteCorrectiveSearch(ctx, query, limit, scoreFloor, searchOne)
}
