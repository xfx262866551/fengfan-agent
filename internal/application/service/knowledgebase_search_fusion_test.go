package service

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestSortByScoreDescBreaksTiesByChunkID(t *testing.T) {
	a := &types.IndexWithScore{ChunkID: "a", Score: 1}
	b := &types.IndexWithScore{ChunkID: "b", Score: 1}
	require.Negative(t, sortByScoreDesc(a, b))
	require.Positive(t, sortByScoreDesc(b, a))
	require.Zero(t, sortByScoreDesc(a, a))
}

func TestBestRanksTiedScoresIgnoreInputOrder(t *testing.T) {
	lists := [][]*types.IndexWithScore{{
		{ChunkID: "c", Score: 1},
		{ChunkID: "a", Score: 1},
		{ChunkID: "b", Score: 1},
		{ChunkID: "high", Score: 2},
		{ChunkID: "a", Score: 0.5},
	}}
	want := map[string]int{"high": 1, "a": 2, "b": 3, "c": 4}
	for range 20 {
		require.Equal(t, want, bestRanks(lists))
		slices.Reverse(lists[0])
	}
}

func TestFuseOrDeduplicateTiedScoresAreRepeatable(t *testing.T) {
	for _, mode := range []string{"vector", "keyword", "hybrid"} {
		t.Run(mode, func(t *testing.T) {
			makeHits := func(reverse bool) []*types.IndexWithScore {
				hits := []*types.IndexWithScore{
					{ChunkID: "c", Score: 1},
					{ChunkID: "a", Score: 1},
					{ChunkID: "b", Score: 1},
				}
				if reverse {
					slices.Reverse(hits)
				}
				return hits
			}
			for i := range 20 {
				var vector, keyword [][]*types.IndexWithScore
				if mode != "keyword" {
					vector = [][]*types.IndexWithScore{makeHits(i%2 == 0)}
				}
				if mode != "vector" {
					keyword = [][]*types.IndexWithScore{makeHits(i%2 != 0)}
				}
				got := fuseOrDeduplicate(context.Background(), vector, keyword, nil)
				require.Len(t, got, 3)
				for rank, id := range []string{"a", "b", "c"} {
					require.Equal(t, id, got[rank].ChunkID)
					wantScore := 1.0
					if mode == "hybrid" {
						wantScore = 61.0 / float64(61+rank)
					}
					require.InDelta(t, wantScore, got[rank].Score, 1e-9)
				}
			}
		})
	}
}

func TestFuseOrDeduplicate_KeywordOnlyRescalesUnboundedBM25(t *testing.T) {
	t.Parallel()

	got := fuseOrDeduplicate(context.Background(), nil, [][]*types.IndexWithScore{{
		{ChunkID: "strong", Score: 16.1239},
		{ChunkID: "mid", Score: 8.06195},
		{ChunkID: "weak", Score: 4.030975},
	}}, nil)

	require.Len(t, got, 3)
	require.Equal(t, "strong", got[0].ChunkID)
	require.InDelta(t, 1.0, got[0].Score, 1e-9)
	require.InDelta(t, 0.5, got[1].Score, 1e-9)
	require.InDelta(t, 0.25, got[2].Score, 1e-9)

	// 0.3*base stays below the composite clamp, so model score can still discriminate.
	require.Less(t, 0.3*got[0].Score, 1.0)
	require.Less(t, 0.3*got[1].Score, 0.3*got[0].Score)
}

func TestFuseOrDeduplicate_KeywordOnlyLeavesUnitIntervalScores(t *testing.T) {
	t.Parallel()

	flat := fuseOrDeduplicate(context.Background(), nil, [][]*types.IndexWithScore{{
		{ChunkID: "a", Score: 1.0},
		{ChunkID: "b", Score: 1.0},
	}}, nil)
	require.Len(t, flat, 2)
	require.InDelta(t, 1.0, flat[0].Score, 1e-9)
	require.InDelta(t, 1.0, flat[1].Score, 1e-9)

	bounded := fuseOrDeduplicate(context.Background(), nil, [][]*types.IndexWithScore{{
		{ChunkID: "high", Score: 0.8},
		{ChunkID: "low", Score: 0.4},
	}}, nil)
	require.Equal(t, "high", bounded[0].ChunkID)
	require.InDelta(t, 0.8, bounded[0].Score, 1e-9)
	require.InDelta(t, 0.4, bounded[1].Score, 1e-9)
}

func TestFuseOrDeduplicate_VectorOnlyKeepsEmbeddingScores(t *testing.T) {
	t.Parallel()

	got := fuseOrDeduplicate(context.Background(), [][]*types.IndexWithScore{{
		{ChunkID: "near", Score: 0.91},
		{ChunkID: "far", Score: 0.22},
	}}, nil, nil)

	require.Equal(t, "near", got[0].ChunkID)
	require.InDelta(t, 0.91, got[0].Score, 1e-9)
	require.InDelta(t, 0.22, got[1].Score, 1e-9)
}

func TestFuseOrDeduplicate_HybridUsesRRFNotRawBM25(t *testing.T) {
	t.Parallel()

	got := fuseOrDeduplicate(context.Background(),
		[][]*types.IndexWithScore{{{ChunkID: "vec", Score: 0.9}}},
		[][]*types.IndexWithScore{{{ChunkID: "kw", Score: 16.1239}}},
		nil,
	)

	require.Len(t, got, 2)
	for _, hit := range got {
		require.Greater(t, hit.Score, 0.0)
		require.Less(t, hit.Score, 1.0)
		require.NotEqual(t, 16.1239, hit.Score)
	}
	// Normalized RRF: rank 1 for one retriever only scores that retriever's
	// share of the total weight (defaults 0.7 / 0.3).
	require.Equal(t, "vec", got[0].ChunkID)
	require.InDelta(t, 0.7, got[0].Score, 1e-9)
	require.InDelta(t, 0.3, got[1].Score, 1e-9)
}

func TestFuseOrDeduplicate_HybridTopOfBothScoresOne(t *testing.T) {
	t.Parallel()

	got := fuseOrDeduplicate(context.Background(),
		[][]*types.IndexWithScore{{{ChunkID: "both", Score: 0.9}, {ChunkID: "vec", Score: 0.8}}},
		[][]*types.IndexWithScore{{{ChunkID: "both", Score: 12}}},
		nil,
	)
	require.Equal(t, "both", got[0].ChunkID)
	require.InDelta(t, 1.0, got[0].Score, 1e-9)
}

// Unit-scale [0, 1] vector lists from distinct groups/sources are merged globally
// by raw cosine similarity before assigning RRF ranks, so a low-score personal KB hit
// cannot steal Rank 1 against stronger company KB hits, while arrival order still
// has zero effect.
func TestFuseOrDeduplicate_HybridRanksEachListOnItsOwn(t *testing.T) {
	t.Parallel()

	docList := []*types.IndexWithScore{
		{ChunkID: "doc-1", Score: 0.81}, {ChunkID: "doc-2", Score: 0.8}, {ChunkID: "doc-3", Score: 0.79},
	}
	faqList := []*types.IndexWithScore{{ChunkID: "faq-2", Score: 0.7}, {ChunkID: "faq-1", Score: 0.93}}
	keywordList := []*types.IndexWithScore{{ChunkID: "faq-1", Score: 7}, {ChunkID: "doc-3", Score: 3}}

	got := fuseOrDeduplicate(context.Background(),
		[][]*types.IndexWithScore{docList, faqList},
		[][]*types.IndexWithScore{keywordList},
		nil,
	)
	require.Equal(t, "faq-1", got[0].ChunkID, "highest cosine similarity plus keyword rank 1")
	require.InDelta(t, 1.0, got[0].Score, 1e-9)

	scores := map[string]float64{}
	for _, hit := range got {
		scores[hit.ChunkID] = hit.Score
	}
	// Global vector ranks: faq-1(1, 0.93), doc-1(2, 0.81), doc-2(3, 0.80), doc-3(4, 0.79), faq-2(5, 0.70).
	require.InDelta(t, 0.7*61.0/62.0, scores["doc-1"], 1e-9)
	require.InDelta(t, 0.7*61.0/65.0, scores["faq-2"], 1e-9)
	require.Greater(t, scores["doc-1"], scores["faq-2"])
}

func TestFuseOrDeduplicate_KeywordOnlyScalesEachList(t *testing.T) {
	t.Parallel()

	got := fuseOrDeduplicate(context.Background(), nil, [][]*types.IndexWithScore{
		{{ChunkID: "pg-top", Score: 20}, {ChunkID: "pg-low", Score: 10}},
		{{ChunkID: "es-top", Score: 4}},
	}, nil)
	scores := map[string]float64{}
	for _, hit := range got {
		scores[hit.ChunkID] = hit.Score
	}
	require.InDelta(t, 1.0, scores["pg-top"], 1e-9)
	require.InDelta(t, 0.5, scores["pg-low"], 1e-9)
	require.InDelta(t, 1.0, scores["es-top"], 1e-9, "each engine's BM25 is scaled by its own best score")
}

func TestRescaleUnboundedScores_IgnoresNonFiniteWhenFindingMax(t *testing.T) {
	t.Parallel()

	hits := []*types.IndexWithScore{
		{ChunkID: "nan", Score: math.NaN()},
		{ChunkID: "top", Score: 10},
		{ChunkID: "low", Score: 5},
		nil,
	}
	rescaleUnboundedScores(hits)
	require.Equal(t, 0.0, hits[0].Score)
	require.InDelta(t, 1.0, hits[1].Score, 1e-9)
	require.InDelta(t, 0.5, hits[2].Score, 1e-9)
}

// The retrievers run concurrently and their lists are appended in goroutine
// completion order; the order of the hits inside a list is whatever the engine
// returned. Neither may influence a chunk's rank: ranks are per-list and read
// after sorting by score (#3796, fixed by #3687).
func TestBestRanks_IsOrderInvariant(t *testing.T) {
	t.Parallel()

	rankLists := func(reversed bool) [][]*types.IndexWithScore {
		docList := []*types.IndexWithScore{
			{ChunkID: "doc-1", Score: 0.81},
			{ChunkID: "doc-2", Score: 0.80},
			{ChunkID: "doc-3", Score: 0.79},
		}
		faqList := []*types.IndexWithScore{
			{ChunkID: "faq-1", Score: 0.93},
			{ChunkID: "faq-2", Score: 0.70},
		}
		keywordList := []*types.IndexWithScore{
			{ChunkID: "faq-1", Score: 7},
			{ChunkID: "doc-3", Score: 3},
		}
		if reversed {
			slices.Reverse(docList)
			slices.Reverse(faqList)
			slices.Reverse(keywordList)
			return [][]*types.IndexWithScore{keywordList, faqList, docList}
		}
		return [][]*types.IndexWithScore{docList, faqList, keywordList}
	}

	// faq-1 tops both of its lists. doc-3 holds rank 2 in the keyword list and
	// rank 3 in the document list, so its best rank is 2.
	want := map[string]int{"doc-1": 1, "doc-2": 2, "doc-3": 2, "faq-1": 1, "faq-2": 2}
	require.Equal(t, want, bestRanks(rankLists(false)))
	require.Equal(t, want, bestRanks(rankLists(true)),
		"shuffling the lists must not change the ranks")
}

// The same property end to end: the list that finishes last must not push its
// best hit behind every hit of the list that finished first.
func TestFuseOrDeduplicate_HybridIgnoresArrivalOrder(t *testing.T) {
	t.Parallel()

	fuse := func(reversed bool) map[string]float64 {
		t.Helper()
		docList := []*types.IndexWithScore{
			{ChunkID: "doc-1", Score: 0.81},
			{ChunkID: "doc-2", Score: 0.80},
		}
		faqList := []*types.IndexWithScore{
			{ChunkID: "faq-1", Score: 0.93},
			{ChunkID: "faq-2", Score: 0.70},
		}
		keywordList := []*types.IndexWithScore{{ChunkID: "faq-1", Score: 7}}

		vectorLists := [][]*types.IndexWithScore{docList, faqList}
		if reversed {
			slices.Reverse(docList)
			slices.Reverse(faqList)
			// The FAQ list is the one that arrives first here.
			vectorLists = [][]*types.IndexWithScore{faqList, docList}
		}
		scores := map[string]float64{}
		for _, hit := range fuseOrDeduplicate(context.Background(), vectorLists,
			[][]*types.IndexWithScore{keywordList}, nil) {
			scores[hit.ChunkID] = hit.Score
		}
		return scores
	}

	// fuseOrDeduplicate writes its RRF scores into the input hits, so each call
	// builds its own fixtures.
	require.Equal(t, fuse(false), fuse(true))
}

// Regression test for multi-tenant storeGroup fusion:
// company KB hits (0.82 / 0.76) must both rank ahead of a weak personal KB noise hit (0.28),
// and same-engine BM25 from a small personal KB must be scaled by globalMax and filtered below 10%.
func TestFuseRetrievalResults_MultiTenantCompanyBeatsPersonalNoise(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	retrieveResults := []*types.RetrieveResult{
		{
			RetrieverEngineType: types.PostgresRetrieverEngineType,
			RetrieverType:       types.VectorRetrieverType,
			Results: []*types.IndexWithScore{
				{ChunkID: "company-1", Score: 0.82},
				{ChunkID: "company-2", Score: 0.76},
			},
		},
		{
			RetrieverEngineType: types.PostgresRetrieverEngineType,
			RetrieverType:       types.VectorRetrieverType,
			Results: []*types.IndexWithScore{
				{ChunkID: "personal-noise", Score: 0.28},
			},
		},
		{
			RetrieverEngineType: types.PostgresRetrieverEngineType,
			RetrieverType:       types.KeywordsRetrieverType,
			Results: []*types.IndexWithScore{
				{ChunkID: "company-1", Score: 18.0},
				{ChunkID: "company-2", Score: 12.0},
			},
		},
		{
			RetrieverEngineType: types.PostgresRetrieverEngineType,
			RetrieverType:       types.KeywordsRetrieverType,
			Results: []*types.IndexWithScore{
				{ChunkID: "personal-kw-mid", Score: 3.6},
				{ChunkID: "personal-kw-tiny", Score: 1.2}, // < 0.1 * 18.0 -> filtered out
			},
		},
	}

	got := fuseRetrievalResults(ctx, retrieveResults, nil)
	ids := make([]string, 0, len(got))
	for _, item := range got {
		ids = append(ids, item.ChunkID)
	}
	require.Contains(t, ids, "company-1")
	require.Contains(t, ids, "company-2")
	require.NotContains(t, ids, "personal-kw-tiny", "tail BM25 hit < 10% of globalMax should be filtered")

	pos := map[string]int{}
	for i, item := range got {
		pos[item.ChunkID] = i
	}
	require.Less(t, pos["company-1"], pos["personal-noise"])
	require.Less(t, pos["company-2"], pos["personal-noise"], "company-2 (0.76) must beat personal noise (0.28)")

	// Same-engine keyword-only path scales against globalMax=18.0, not personal max=3.6.
	kwOnly := fuseRetrievalResults(ctx, []*types.RetrieveResult{
		{
			RetrieverEngineType: types.PostgresRetrieverEngineType,
			RetrieverType:       types.KeywordsRetrieverType,
			Results: []*types.IndexWithScore{
				{ChunkID: "company-1", Score: 18.0},
				{ChunkID: "company-2", Score: 12.0},
			},
		},
		{
			RetrieverEngineType: types.PostgresRetrieverEngineType,
			RetrieverType:       types.KeywordsRetrieverType,
			Results: []*types.IndexWithScore{
				{ChunkID: "personal-kw-mid", Score: 3.6},
				{ChunkID: "personal-kw-tiny", Score: 1.2},
			},
		},
	}, nil)
	require.Len(t, kwOnly, 3)
	require.Equal(t, "company-1", kwOnly[0].ChunkID)
	require.InDelta(t, 1.0, kwOnly[0].Score, 1e-9)
	require.Equal(t, "company-2", kwOnly[1].ChunkID)
	require.InDelta(t, 12.0/18.0, kwOnly[1].Score, 1e-9)
	require.Equal(t, "personal-kw-mid", kwOnly[2].ChunkID)
	require.InDelta(t, 3.6/18.0, kwOnly[2].Score, 1e-9)

	// Unit-bounded globalMax (<= 1.0) still filters <10% tail noise while keeping raw scores and input pointers untouched.
	unitStrong := &types.IndexWithScore{ChunkID: "u-strong", Score: 0.8}
	unitTail := &types.IndexWithScore{ChunkID: "u-tail", Score: 0.05} // < 0.1 * 0.8 = 0.08
	bounded := rescaleSameEngineBM25([][]*types.IndexWithScore{{unitStrong, unitTail}})
	require.Len(t, bounded, 1)
	require.Equal(t, "u-strong", bounded[0].ChunkID)
	require.InDelta(t, 0.8, bounded[0].Score, 1e-9)
	require.NotSame(t, unitStrong, bounded[0], "must shallow-copy kept hits")

	unboundedIn := &types.IndexWithScore{ChunkID: "raw-1", Score: 10.0}
	rescaled := rescaleSameEngineBM25([][]*types.IndexWithScore{{unboundedIn}})
	require.Len(t, rescaled, 1)
	require.InDelta(t, 1.0, rescaled[0].Score, 1e-9)
	require.InDelta(t, 10.0, unboundedIn.Score, 1e-9, "input pointer score must not be mutated")
}
