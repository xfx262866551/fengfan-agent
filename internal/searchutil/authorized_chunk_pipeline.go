package searchutil

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// DefaultExpiryDemoteFactor scales expired-document relevance scores for KBs
// configured with ExpiryPolicyDemote, referencing the canonical types constant.
const DefaultExpiryDemoteFactor = types.DemoteExpiryWeight

// ChunkACLChecker resolves document IDs denied to the current caller within kbIDs.
// Implementations MUST fail closed on error.
type ChunkACLChecker interface {
	DeniedKnowledgeIDsForCaller(ctx context.Context, kbIDs []string) ([]string, error)
}

// ChunkKBPolicyReader resolves KnowledgeBase metadata (including ExpiryRetrievalPolicy)
// across tenants without tenant scoping (required for company/shared/borrowed KBs).
type ChunkKBPolicyReader interface {
	GetKnowledgeBaseByIDs(ctx context.Context, ids []string) ([]*types.KnowledgeBase, error)
}

// AuthorizedChunkPipeline is the unified single-point post-recall authorization
// and document-lifecycle filter shared across hybrid search, alias expansion,
// FAQ/parent-chunk hydration, and graph entity recall.
//
// Invariants enforced uniformly on every path:
//  1. Fail-closed document-level ACL (any ACL lookup error aborts with error);
//  2. Cancelled, missing, or disabled documents/chunks are dropped;
//  3. Per-KB expiry policies: ExpiryPolicyExclude drops expired docs,
//     ExpiryPolicyDemote scales scores by DefaultExpiryDemoteFactor and re-sorts.
type AuthorizedChunkPipeline struct {
	aclChecker   ChunkACLChecker
	kbReader     ChunkKBPolicyReader
	nowFn        func() time.Time
	demoteFactor float64
}

func isNilInterface(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

// NewAuthorizedChunkPipeline constructs an AuthorizedChunkPipeline, normalizing
// any typed-nil interface pointers to true nil so callers never panic on nil receivers.
func NewAuthorizedChunkPipeline(
	aclChecker ChunkACLChecker,
	kbReader ChunkKBPolicyReader,
) *AuthorizedChunkPipeline {
	if isNilInterface(aclChecker) {
		aclChecker = nil
	}
	if isNilInterface(kbReader) {
		kbReader = nil
	}
	return &AuthorizedChunkPipeline{
		aclChecker:   aclChecker,
		kbReader:     kbReader,
		nowFn:        time.Now,
		demoteFactor: DefaultExpiryDemoteFactor,
	}
}

func (p *AuthorizedChunkPipeline) nowUTC() time.Time {
	if p != nil && p.nowFn != nil {
		return p.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (p *AuthorizedChunkPipeline) factor() float64 {
	if p != nil && p.demoteFactor > 0 && p.demoteFactor < 1 {
		return p.demoteFactor
	}
	return DefaultExpiryDemoteFactor
}

// ResolveDeniedKnowledgeSet enforces fail-closed document ACL lookup across kbIDs.
// Returns an error if aclChecker fails so callers never silently fail open.
func (p *AuthorizedChunkPipeline) ResolveDeniedKnowledgeSet(
	ctx context.Context, kbIDs []string,
) (map[string]struct{}, error) {
	if p == nil || isNilInterface(p.aclChecker) || len(kbIDs) == 0 {
		return nil, nil
	}
	unique := uniqueNonEmptyStrings(kbIDs)
	if len(unique) == 0 {
		return nil, nil
	}
	deniedIDs, err := p.aclChecker.DeniedKnowledgeIDsForCaller(ctx, unique)
	if err != nil {
		return nil, err
	}
	if len(deniedIDs) == 0 {
		return nil, nil
	}
	out := make(map[string]struct{}, len(deniedIDs))
	for _, id := range deniedIDs {
		if id != "" {
			out[id] = struct{}{}
		}
	}
	return out, nil
}

// ResolveExpiryPolicies loads per-KB expiry retrieval policies for kbIDs.
// Lookup errors fall back to nil (remind_only) rather than breaking retrieval.
func (p *AuthorizedChunkPipeline) ResolveExpiryPolicies(
	ctx context.Context, kbIDs []string,
) map[string]types.ExpiryRetrievalPolicy {
	if p == nil || isNilInterface(p.kbReader) || len(kbIDs) == 0 {
		return nil
	}
	unique := uniqueNonEmptyStrings(kbIDs)
	if len(unique) == 0 {
		return nil
	}
	kbs, err := p.kbReader.GetKnowledgeBaseByIDs(ctx, unique)
	if err != nil || len(kbs) == 0 {
		return nil
	}
	out := make(map[string]types.ExpiryRetrievalPolicy, len(kbs))
	for _, kb := range kbs {
		if kb == nil || kb.ID == "" {
			continue
		}
		out[kb.ID] = types.NormalizeExpiryRetrievalPolicy(kb.ExpiryRetrievalPolicy)
	}
	return out
}

// FilterIndexedOptions controls optional behavior of FilterIndexedChunks.
type FilterIndexedOptions struct {
	// PreloadedPolicies avoids an extra KB lookup when caller already resolved per-KB expiry policies.
	PreloadedPolicies map[string]types.ExpiryRetrievalPolicy
	// ApplyDemote scales scores of expired chunks on ExpiryPolicyDemote KBs by DefaultExpiryDemoteFactor
	// and stably re-sorts descending by Score. Set false when caller runs downstream applyPerKBDemote.
	ApplyDemote bool
}

func resolveKBID(k *types.Knowledge, fallbackKBID string) string {
	if k != nil && k.KnowledgeBaseID != "" {
		return k.KnowledgeBaseID
	}
	return fallbackKBID
}

// FilterIndexedChunks enforces document ACL (fail-closed), cancelled-document exclusion,
// and per-KB expiry exclude (and optionally demote + re-sort) on recalled IndexWithScore candidates.
func (p *AuthorizedChunkPipeline) FilterIndexedChunks(
	ctx context.Context,
	chunks []*types.IndexWithScore,
	knowledgeMap map[string]*types.Knowledge,
	opts FilterIndexedOptions,
) ([]*types.IndexWithScore, error) {
	if len(chunks) == 0 {
		return nil, nil
	}
	kbIDs := make([]string, 0, len(chunks))
	for _, ch := range chunks {
		if ch == nil {
			continue
		}
		if kbID := resolveKBID(knowledgeMap[ch.KnowledgeID], ch.KnowledgeBaseID); kbID != "" {
			kbIDs = append(kbIDs, kbID)
		}
	}

	denied, err := p.ResolveDeniedKnowledgeSet(ctx, kbIDs)
	if err != nil {
		return nil, err
	}
	policies := opts.PreloadedPolicies
	if policies == nil {
		policies = p.ResolveExpiryPolicies(ctx, kbIDs)
	}
	nowUTC := p.nowUTC()
	factor := p.factor()

	demotedAny := false
	out := make([]*types.IndexWithScore, 0, len(chunks))
	for _, ch := range chunks {
		if ch == nil {
			continue
		}
		k := knowledgeMap[ch.KnowledgeID]
		if k == nil || k.ParseStatus == types.ParseStatusCancelled {
			continue
		}
		if _, isDenied := denied[ch.KnowledgeID]; isDenied {
			continue
		}
		kbID := resolveKBID(k, ch.KnowledgeBaseID)
		if k.ExpiresAt != nil && !k.ExpiresAt.After(nowUTC) {
			pol := policyFor(policies, kbID)
			if pol == types.ExpiryPolicyExclude {
				continue
			}
			if opts.ApplyDemote && pol == types.ExpiryPolicyDemote {
				cp := *ch
				cp.Score = cp.Score * factor
				out = append(out, &cp)
				demotedAny = true
				continue
			}
		}
		out = append(out, ch)
	}
	if demotedAny {
		slices.SortStableFunc(out, func(a, b *types.IndexWithScore) int {
			return cmp.Compare(b.Score, a.Score)
		})
	}
	return out, nil
}

// FilterHydratedChunks enforces document ACL (fail-closed), chunk enabled state,
// cancelled-document exclusion, and per-KB ExpiryPolicyExclude on hydrated Chunk rows
// (used by graph entity recall and direct chunk-ID lookups).
func (p *AuthorizedChunkPipeline) FilterHydratedChunks(
	ctx context.Context,
	chunks []*types.Chunk,
	knowledgeMap map[string]*types.Knowledge,
) ([]*types.Chunk, map[string]types.ExpiryRetrievalPolicy, error) {
	if len(chunks) == 0 {
		return nil, nil, nil
	}
	kbIDs := make([]string, 0, len(chunks))
	for _, ch := range chunks {
		if ch == nil {
			continue
		}
		if kbID := resolveKBID(knowledgeMap[ch.KnowledgeID], ch.KnowledgeBaseID); kbID != "" {
			kbIDs = append(kbIDs, kbID)
		}
	}

	denied, err := p.ResolveDeniedKnowledgeSet(ctx, kbIDs)
	if err != nil {
		return nil, nil, err
	}
	policies := p.ResolveExpiryPolicies(ctx, kbIDs)
	nowUTC := p.nowUTC()

	out := make([]*types.Chunk, 0, len(chunks))
	for _, ch := range chunks {
		if ch == nil || !ch.IsEnabled {
			continue
		}
		k := knowledgeMap[ch.KnowledgeID]
		if k == nil || k.ParseStatus == types.ParseStatusCancelled {
			continue
		}
		if _, isDenied := denied[ch.KnowledgeID]; isDenied {
			continue
		}
		kbID := resolveKBID(k, ch.KnowledgeBaseID)
		if policyFor(policies, kbID) == types.ExpiryPolicyExclude &&
			k.ExpiresAt != nil && !k.ExpiresAt.After(nowUTC) {
			continue
		}
		out = append(out, ch)
	}
	return out, policies, nil
}

func policyFor(policies map[string]types.ExpiryRetrievalPolicy, kbID string) types.ExpiryRetrievalPolicy {
	if policies == nil || kbID == "" {
		return types.ExpiryPolicyRemindOnly
	}
	if pol, ok := policies[kbID]; ok {
		return types.NormalizeExpiryRetrievalPolicy(pol)
	}
	return types.ExpiryPolicyRemindOnly
}

func uniqueNonEmptyStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
