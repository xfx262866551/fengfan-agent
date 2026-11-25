package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// fakeAuditSink captures audit entries for the retry-observer test.
type fakeAuditSink struct {
	entries []*types.AuditLog
}

var _ interfaces.AuditLogService = (*fakeAuditSink)(nil)

func (f *fakeAuditSink) Log(_ context.Context, entry *types.AuditLog) error {
	f.entries = append(f.entries, entry)
	return nil
}

func (f *fakeAuditSink) LogDenied(
	context.Context, *gin.Context, uint64, string, string, types.TenantRole,
) error {
	return nil
}

func (f *fakeAuditSink) List(
	context.Context, uint64, *interfaces.AuditLogQuery,
) ([]*types.AuditLog, error) {
	return nil, nil
}

func (f *fakeAuditSink) Purge(context.Context, int) (int64, error) { return 0, nil }
func (f *fakeAuditSink) PurgeForTenants(context.Context, []uint64, int) (int64, error) {
	return 0, nil
}

func retryAuditContext() context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	return context.WithValue(ctx, types.UserIDContextKey, "user-1")
}

func TestObserveToolRetryAuditsFailuresAndRetries(t *testing.T) {
	sink := &fakeAuditSink{}
	svc := &agentService{audit: sink}
	observer := svc.observeToolRetry()
	require.NotNil(t, observer)
	ctx := retryAuditContext()

	// First attempt success is already covered by tool.invoked; skip it.
	observer(ctx, "search", 1, false, true, "")
	require.Empty(t, sink.entries)

	// First attempt failure is recorded with its error.
	observer(ctx, "query_external_db", 1, false, false, `SQL 语法错误 near "FORM"`)
	require.Len(t, sink.entries, 1)
	first := sink.entries[0]
	require.Equal(t, types.AuditActionToolRetry, first.Action)
	require.Equal(t, types.AuditOutcomeFailed, first.Outcome)
	require.Equal(t, "query_external_db", first.ScopeID)
	require.Equal(t, uint64(7), first.TenantID)
	require.Equal(t, "user-1", first.ActorUserID)
	var firstDetails map[string]any
	require.NoError(t, json.Unmarshal(first.Details, &firstDetails))
	require.Equal(t, float64(1), firstDetails["attempt"])
	require.Equal(t, false, firstDetails["refused"])
	require.Equal(t, `SQL 语法错误 near "FORM"`, firstDetails["error"])

	// The correction succeeds: attempt 2 is recorded as success.
	observer(ctx, "query_external_db", 2, false, true, "")
	require.Len(t, sink.entries, 2)
	require.Equal(t, types.AuditOutcomeSuccess, sink.entries[1].Outcome)

	// A refused third call is recorded as failed and marked refused.
	observer(ctx, "query_external_db", 3, true, false, "已尝试修正一次仍失败")
	require.Len(t, sink.entries, 3)
	require.Equal(t, types.AuditOutcomeFailed, sink.entries[2].Outcome)
	var refusedDetails map[string]any
	require.NoError(t, json.Unmarshal(sink.entries[2].Details, &refusedDetails))
	require.Equal(t, true, refusedDetails["refused"])
	require.Equal(t, float64(3), refusedDetails["attempt"])
}

func TestObserveToolRetryNilAuditIsSafe(t *testing.T) {
	svc := &agentService{}
	require.Nil(t, svc.observeToolRetry(), "no audit sink means no observer")
}
