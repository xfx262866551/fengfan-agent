package searchutil

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubACLChecker struct {
	denied []string
	err    error
}

func (s *stubACLChecker) DeniedKnowledgeIDsForCaller(_ context.Context, _ []string) ([]string, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.denied, nil
}

type stubKBPolicyReader struct {
	kbs []*types.KnowledgeBase
}

func (s *stubKBPolicyReader) GetKnowledgeBaseByIDs(_ context.Context, _ []string) ([]*types.KnowledgeBase, error) {
	return s.kbs, nil
}

func TestAuthorizedChunkPipeline_FailClosedACL_CancelledAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	past := now.Add(-24 * time.Hour)
	future := now.Add(24 * time.Hour)

	kbReader := &stubKBPolicyReader{kbs: []*types.KnowledgeBase{
		{ID: "kb-excl", ExpiryRetrievalPolicy: types.ExpiryPolicyExclude},
		{ID: "kb-demote", ExpiryRetrievalPolicy: types.ExpiryPolicyDemote},
		{ID: "kb-remind", ExpiryRetrievalPolicy: types.ExpiryPolicyRemindOnly},
	}}

	// 1) Fail-closed when ACL checker errors
	errPipe := NewAuthorizedChunkPipeline(&stubACLChecker{err: errors.New("acl db down")}, kbReader)
	_, err := errPipe.FilterIndexedChunks(context.Background(), []*types.IndexWithScore{
		{ChunkID: "c1", KnowledgeID: "k1", KnowledgeBaseID: "kb-excl", Score: 0.9},
	}, map[string]*types.Knowledge{
		"k1": {ID: "k1", KnowledgeBaseID: "kb-excl"},
	}, FilterIndexedOptions{ApplyDemote: true})
	require.Error(t, err, "ACL error must fail closed")

	// 2) Full invariant filter: drops ACL-denied, cancelled, missing and
	// exclude-expired; demotes demote-expired; keeps remind-expired and fresh.
	pipe := NewAuthorizedChunkPipeline(&stubACLChecker{denied: []string{"k-denied"}}, kbReader)
	pipe.nowFn = func() time.Time { return now }

	kMap := map[string]*types.Knowledge{
		"k-denied":    {ID: "k-denied", KnowledgeBaseID: "kb-remind", ExpiresAt: &future},
		"k-cancelled": {ID: "k-cancelled", KnowledgeBaseID: "kb-remind", ParseStatus: types.ParseStatusCancelled},
		"k-excl-exp":  {ID: "k-excl-exp", KnowledgeBaseID: "kb-excl", ExpiresAt: &past},
		"k-dem-exp":   {ID: "k-dem-exp", KnowledgeBaseID: "kb-demote", ExpiresAt: &past},
		"k-rem-exp":   {ID: "k-rem-exp", KnowledgeBaseID: "kb-remind", ExpiresAt: &past},
		"k-fresh":     {ID: "k-fresh", KnowledgeBaseID: "kb-excl", ExpiresAt: &future},
	}
	in := []*types.IndexWithScore{
		{ChunkID: "c-denied", KnowledgeID: "k-denied", KnowledgeBaseID: "kb-remind", Score: 1.0},
		{ChunkID: "c-cancelled", KnowledgeID: "k-cancelled", KnowledgeBaseID: "kb-remind", Score: 1.0},
		{ChunkID: "c-missing", KnowledgeID: "k-missing", KnowledgeBaseID: "kb-remind", Score: 1.0},
		{ChunkID: "c-excl-exp", KnowledgeID: "k-excl-exp", KnowledgeBaseID: "kb-excl", Score: 1.0},
		{ChunkID: "c-dem-exp", KnowledgeID: "k-dem-exp", KnowledgeBaseID: "kb-demote", Score: 1.0},
		{ChunkID: "c-rem-exp", KnowledgeID: "k-rem-exp", KnowledgeBaseID: "kb-remind", Score: 0.8},
		{ChunkID: "c-fresh", KnowledgeID: "k-fresh", KnowledgeBaseID: "kb-excl", Score: 0.9},
	}

	got, err := pipe.FilterIndexedChunks(context.Background(), in, kMap, FilterIndexedOptions{ApplyDemote: true})
	require.NoError(t, err)
	require.Len(t, got, 3)
	// Demoted item (0.35) must be stably sorted behind fresh (0.9) and remind-only (0.8).
	assert.Equal(t, "c-fresh", got[0].ChunkID)
	assert.InDelta(t, 0.9, got[0].Score, 1e-9)
	assert.Equal(t, "c-rem-exp", got[1].ChunkID)
	assert.InDelta(t, 0.8, got[1].Score, 1e-9)
	assert.Equal(t, "c-dem-exp", got[2].ChunkID)
	assert.InDelta(t, DefaultExpiryDemoteFactor, got[2].Score, 1e-9)

	// 2b) Typed-nil ACL checker & KB policy reader must NOT panic!
	var typedNilACL *stubACLChecker
	var typedNilKB *stubKBPolicyReader
	safePipe := NewAuthorizedChunkPipeline(typedNilACL, typedNilKB)
	safeRes, safeErr := safePipe.FilterIndexedChunks(context.Background(), []*types.IndexWithScore{
		{ChunkID: "c-fresh", KnowledgeID: "k-fresh", KnowledgeBaseID: "kb-excl", Score: 0.9},
	}, kMap, FilterIndexedOptions{ApplyDemote: true})
	require.NoError(t, safeErr)
	require.Len(t, safeRes, 1)

	// 3) Hydrated chunks also drop disabled chunks (!IsEnabled)
	hydrated, policies, err := pipe.FilterHydratedChunks(context.Background(), []*types.Chunk{
		{ID: "ch-disabled", KnowledgeID: "k-fresh", KnowledgeBaseID: "kb-excl", IsEnabled: false},
		{ID: "ch-denied", KnowledgeID: "k-denied", KnowledgeBaseID: "kb-remind", IsEnabled: true},
		{ID: "ch-excl-exp", KnowledgeID: "k-excl-exp", KnowledgeBaseID: "kb-excl", IsEnabled: true},
		{ID: "ch-ok", KnowledgeID: "k-dem-exp", KnowledgeBaseID: "kb-demote", IsEnabled: true},
	}, kMap)
	require.NoError(t, err)
	require.Len(t, hydrated, 1)
	assert.Equal(t, "ch-ok", hydrated[0].ID)
	assert.Equal(t, types.ExpiryPolicyDemote, policies["kb-demote"])
}
