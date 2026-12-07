package searchutil

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// MaxAgenticSubQueries bounds parallel sub-query decomposition so latency stays predictable.
	MaxAgenticSubQueries = 3
	// MaxAgenticCorrectiveHops physically locks corrective follow-up retrieval to at most 1 hop (zero infinite loops).
	MaxAgenticCorrectiveHops = 1
	// DefaultSufficiencyScoreFloor triggers 1 corrective follow-up hop when top result score falls below this threshold.
	DefaultSufficiencyScoreFloor = 0.42
	agenticRRFK                  = 60.0
)

var (
	multiQuestionSplitRe = regexp.MustCompile(`[？?\n；;]+`)
	compoundCompareRe    = regexp.MustCompile(`(?:对比|比较|区别|差异|同时|分别|以及)`)
	compoundConjSplitRe  = regexp.MustCompile(`(?:以及|同时|分别|和|与|及|、)`)
	cjkOrWordTokenRe     = regexp.MustCompile(`[\p{Han}]{2,8}|[A-Za-z0-9][A-Za-z0-9._-]{1,30}`)
	stopTokens           = map[string]struct{}{
		"请问": {}, "什么": {}, "如何": {}, "怎么": {}, "哪些": {}, "是否": {},
		"以及": {}, "同时": {}, "分别": {}, "对比": {}, "比较": {}, "区别": {},
		"差异": {}, "规定": {}, "制度": {}, "我们": {}, "公司": {}, "一下": {},
		"what": {}, "how": {}, "and": {}, "the": {}, "with": {}, "between": {},
	}
)

// DecomposeCompoundQuery splits a multi-intent or comparative query into at most `MaxAgenticSubQueries`
// focused sub-queries. Simple single-intent questions return `[]string{trimmed}` with zero overhead.
func DecomposeCompoundQuery(query string) []string {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	if utf8.RuneCountInString(q) < 12 {
		return []string{q}
	}

	var candidates []string
	addUnique := func(s string) {
		s = strings.TrimSpace(strings.Trim(s, "，,。：:、 "))
		if utf8.RuneCountInString(s) < 4 {
			return
		}
		for _, existing := range candidates {
			if strings.EqualFold(existing, s) {
				return
			}
		}
		candidates = append(candidates, s)
	}

	parts := multiQuestionSplitRe.Split(q, -1)
	nonEmptyParts := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			nonEmptyParts = append(nonEmptyParts, strings.TrimSpace(p))
		}
	}
	if len(nonEmptyParts) >= 2 {
		for _, p := range nonEmptyParts {
			addUnique(p)
			if len(candidates) >= MaxAgenticSubQueries {
				break
			}
		}
	}

	if len(candidates) <= 1 && compoundCompareRe.MatchString(q) {
		cleaned := strings.NewReplacer("请对比", "", "对比", "", "请比较", "", "比较", "").Replace(q)
		for _, seg := range compoundConjSplitRe.Split(cleaned, -1) {
			addUnique(seg)
			if len(candidates) >= MaxAgenticSubQueries {
				break
			}
		}
	}

	if len(candidates) == 0 {
		return []string{q}
	}
	// Always keep original query at index 0 for holistic scoring and facet sufficiency coverage.
	out := []string{q}
	for _, c := range candidates {
		if !strings.EqualFold(c, q) && len(out) < MaxAgenticSubQueries {
			out = append(out, c)
		}
	}
	return out
}

func extractSalientQueryTerms(query string) []string {
	matches := cjkOrWordTokenRe.FindAllString(query, -1)
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		norm := strings.ToLower(strings.TrimSpace(m))
		if norm == "" {
			continue
		}
		if _, skip := stopTokens[norm]; skip {
			continue
		}
		if _, exists := seen[norm]; exists {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, m)
	}
	return out
}

// BuildCorrectiveFollowupQuery evaluates post-retrieval/rerank sufficiency; if top score is weak or key
// query facets are absent from all retrieved chunks, it returns `(followupQuery, true)` for a single
// corrective hop. Returns `("", false)` when results are already sufficient.
func BuildCorrectiveFollowupQuery(
	originalQuery string,
	subQueries []string,
	results []*types.SearchResult,
	scoreFloor float64,
) (string, bool) {
	if scoreFloor <= 0 {
		scoreFloor = DefaultSufficiencyScoreFloor
	}
	terms := extractSalientQueryTerms(originalQuery)
	if len(results) == 0 {
		if len(terms) >= 2 {
			return strings.Join(terms, " "), true
		}
		return "", false
	}

	corpusBuilder := strings.Builder{}
	topScore := 0.0
	for i, r := range results {
		if r == nil {
			continue
		}
		if r.Score > topScore {
			topScore = r.Score
		}
		if i < 8 {
			corpusBuilder.WriteString(strings.ToLower(r.KnowledgeTitle))
			corpusBuilder.WriteByte(' ')
			corpusBuilder.WriteString(strings.ToLower(r.Content))
			corpusBuilder.WriteByte('\n')
		}
	}
	corpus := corpusBuilder.String()

	var missing []string
	for _, term := range terms {
		if !strings.Contains(corpus, strings.ToLower(term)) {
			missing = append(missing, term)
		}
	}

	if len(subQueries) > 1 {
		for _, sq := range subQueries[1:] {
			sqTerms := extractSalientQueryTerms(sq)
			matchedAny := false
			for _, st := range sqTerms {
				if strings.Contains(corpus, strings.ToLower(st)) {
					matchedAny = true
					break
				}
			}
			if !matchedAny && strings.TrimSpace(sq) != "" {
				return strings.TrimSpace(sq), true
			}
		}
	}

	if len(missing) > 0 && (topScore < scoreFloor || len(missing)*2 >= len(terms)) {
		return strings.Join(missing, " "), true
	}
	if topScore < scoreFloor && len(terms) >= 2 {
		return strings.Join(terms, " "), true
	}
	return "", false
}

// FuseSearchResultListsRRF merges multiple ranked result lists via weighted Reciprocal Rank Fusion (k=60),
// preserving full chunk metadata and boosting primary-query matches slightly (`1.15x`).
func FuseSearchResultListsRRF(lists [][]*types.SearchResult, limit int) []*types.SearchResult {
	type fusedItem struct {
		res      *types.SearchResult
		rrfScore float64
		bestOrig float64
	}
	byID := make(map[string]*fusedItem)
	for listIdx, list := range lists {
		weight := 1.0
		if listIdx == 0 {
			weight = 1.15
		}
		for rank, item := range list {
			if item == nil || item.ID == "" {
				continue
			}
			contrib := weight / (agenticRRFK + float64(rank+1))
			cur, exists := byID[item.ID]
			if !exists {
				cp := *item
				byID[item.ID] = &fusedItem{
					res:      &cp,
					rrfScore: contrib,
					bestOrig: item.Score,
				}
			} else {
				cur.rrfScore += contrib
				if item.Score > cur.bestOrig {
					cur.bestOrig = item.Score
					cur.res.Score = item.Score
				}
			}
		}
	}
	if len(byID) == 0 {
		return nil
	}
	merged := make([]*fusedItem, 0, len(byID))
	for _, v := range byID {
		merged = append(merged, v)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].rrfScore != merged[j].rrfScore {
			return merged[i].rrfScore > merged[j].rrfScore
		}
		return merged[i].bestOrig > merged[j].bestOrig
	})
	if limit > 0 && len(merged) > limit {
		merged = merged[:limit]
	}
	out := make([]*types.SearchResult, len(merged))
	for i, m := range merged {
		out[i] = m.res
	}
	return out
}

// AgenticRAGTrace carries structured metadata when Agentic RAG decomposes compound sub-queries
// or performs a 1-hop post-retrieval corrective follow-up search (Task 224 / P1-01③).
type AgenticRAGTrace struct {
	Enabled         bool     `json:"enabled"`
	SubQueries      []string `json:"sub_queries"`
	CorrectiveHop   bool     `json:"corrective_hop"`
	CorrectiveQuery string   `json:"corrective_query"`
}

func (t AgenticRAGTrace) ToMap() map[string]any {
	return map[string]any{
		"enabled":          t.Enabled,
		"sub_queries":      t.SubQueries,
		"corrective_hop":   t.CorrectiveHop,
		"corrective_query": t.CorrectiveQuery,
	}
}

type agenticRAGTraceSinkKey struct{}

// WithAgenticRAGTraceSink attaches a callback to ctx to observe structured Agentic RAG trace metadata.
func WithAgenticRAGTraceSink(ctx context.Context, sink func(AgenticRAGTrace)) context.Context {
	if ctx == nil || sink == nil {
		return ctx
	}
	return context.WithValue(ctx, agenticRAGTraceSinkKey{}, sink)
}

// EmitAgenticRAGTrace delivers trace metadata to any sink registered on ctx.
func EmitAgenticRAGTrace(ctx context.Context, trace AgenticRAGTrace) {
	if ctx == nil {
		return
	}
	if sink, ok := ctx.Value(agenticRAGTraceSinkKey{}).(func(AgenticRAGTrace)); ok && sink != nil {
		sink(trace)
	}
}

// ExecuteCorrectiveSearch runs parallel decomposed sub-queries + at most 1 corrective follow-up hop
// (`MaxAgenticCorrectiveHops == 1`), fusing all retrieved candidates via RRF.
func ExecuteCorrectiveSearch(
	ctx context.Context,
	query string,
	limit int,
	scoreFloor float64,
	searchOne func(ctx context.Context, subQuery string) ([]*types.SearchResult, error),
) (results []*types.SearchResult, hopsUsed int, subQueries []string, err error) {
	results, hopsUsed, subQueries, _, err = ExecuteCorrectiveSearchWithTrace(ctx, query, limit, scoreFloor, searchOne)
	return results, hopsUsed, subQueries, err
}

// ExecuteCorrectiveSearchWithTrace runs ExecuteCorrectiveSearch and returns structured trace metadata
// whenever compound sub-queries (>1) or a 1-hop corrective search ran.
func ExecuteCorrectiveSearchWithTrace(
	ctx context.Context,
	query string,
	limit int,
	scoreFloor float64,
	searchOne func(ctx context.Context, subQuery string) ([]*types.SearchResult, error),
) (results []*types.SearchResult, hopsUsed int, subQueries []string, trace *AgenticRAGTrace, err error) {
	subQueries = DecomposeCompoundQuery(query)
	if len(subQueries) == 0 {
		return nil, 0, nil, nil, nil
	}

	lists := make([][]*types.SearchResult, len(subQueries))
	errs := make([]error, len(subQueries))
	if len(subQueries) == 1 {
		lists[0], errs[0] = searchOne(ctx, subQueries[0])
	} else {
		var wg sync.WaitGroup
		for i, sq := range subQueries {
			wg.Add(1)
			go func(idx int, qText string) {
				defer wg.Done()
				lists[idx], errs[idx] = searchOne(ctx, qText)
			}(i, sq)
		}
		wg.Wait()
	}

	anyOK := false
	var firstErr error
	for i := range subQueries {
		if errs[i] == nil {
			anyOK = true
		} else if firstErr == nil {
			firstErr = errs[i]
		}
	}
	if !anyOK && firstErr != nil {
		return nil, 0, subQueries, nil, firstErr
	}

	fused := FuseSearchResultListsRRF(lists, limit)
	didCorrectiveHop := false
	correctiveQuery := ""

	// Strictly at most `MaxAgenticCorrectiveHops` (1) corrective follow-up retrieval!
	for hop := 0; hop < MaxAgenticCorrectiveHops; hop++ {
		followup, needed := BuildCorrectiveFollowupQuery(query, subQueries, fused, scoreFloor)
		if !needed || followup == "" || strings.EqualFold(followup, query) {
			break
		}
		didCorrectiveHop = true
		correctiveQuery = followup
		hopRes, hopErr := searchOne(ctx, followup)
		hopsUsed++
		if hopErr == nil && len(hopRes) > 0 {
			lists = append(lists, hopRes)
			fused = FuseSearchResultListsRRF(lists, limit)
		}
		break
	}

	if len(subQueries) > 1 || didCorrectiveHop {
		trace = &AgenticRAGTrace{
			Enabled:         true,
			SubQueries:      append([]string(nil), subQueries...),
			CorrectiveHop:   didCorrectiveHop,
			CorrectiveQuery: correctiveQuery,
		}
		EmitAgenticRAGTrace(ctx, *trace)
	}
	return fused, hopsUsed, subQueries, trace, nil
}
