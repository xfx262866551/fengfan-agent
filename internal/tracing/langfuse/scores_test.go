package langfuse

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestReportScore_HTTPAndDisabledNoOp(t *testing.T) {
	// Disabled / nil manager must safely no-op.
	var nilMgr *Manager
	require.NoError(t, nilMgr.ReportScore(context.Background(), ScoreInput{TraceID: "t1", Name: "correctness", Value: 0.9}))

	disabled := &Manager{cfg: Config{Enabled: false}}
	require.NoError(t, disabled.ReportScore(context.Background(), ScoreInput{TraceID: "t1", Name: "correctness", Value: 0.9}))

	var gotAuth string
	var gotBody ScoreInput
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/api/public/scores", r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"score-1"}`))
	}))
	defer srv.Close()

	mgr, err := Init(Config{
		Enabled:      true,
		Host:         srv.URL,
		PublicKey:    "pk-test",
		SecretKey:    "sk-test",
		testExporter: tracetest.NewInMemoryExporter(),
	})
	require.NoError(t, err)
	defer func() { _ = mgr.Shutdown(context.Background()) }()

	err = mgr.ReportScore(context.Background(), ScoreInput{
		TraceID: "0123456789abcdef0123456789abcdef",
		Name:    "groundedness",
		Value:   0.92,
		Comment: "s2-judge",
	})
	require.NoError(t, err)
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("pk-test:sk-test"))
	require.Equal(t, wantAuth, gotAuth)
	require.Equal(t, "groundedness", gotBody.Name)
	require.InDelta(t, 0.92, gotBody.Value, 1e-6)
	require.Equal(t, "NUMERIC", gotBody.DataType)

	templates := DefaultJudgeTemplates()
	require.Len(t, templates, 4)
	names := []string{templates[0].ScoreName, templates[1].ScoreName, templates[2].ScoreName, templates[3].ScoreName}
	require.Equal(t, []string{"correctness", "completeness", "groundedness", "relevancy"}, names)
}
