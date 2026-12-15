package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEvalNL2SQLResponseConsistency(t *testing.T) {
	for _, raw := range []string{
		"SELECT COUNT(*) AS claim_count FROM claims",
		"NOT_ANSWERABLE", "", "无法回答", "SELECT 3 -- comment", "NOT_ANSWERABLE SELECT 3",
	} {
		t.Run(raw, func(t *testing.T) {
			ds := &NL2SQLGoldenDataset{
				SchemaSQL:     "CREATE TABLE claims(id INTEGER)",
				SeedSQL:       "INSERT INTO claims VALUES (1), (2), (3)",
				AllowedTables: []string{"claims"},
				Cases: []NL2SQLGoldenCase{
					{ID: "answer", Question: "count claims", GoldSQL: "SELECT COUNT(*) AS claim_count FROM claims"},
					{ID: "refusal", Question: "unavailable data", ExpectUnanswerable: true},
				},
			}
			out, err := EvaluateNL2SQLDataset(context.Background(), ds, fakeSQLGenerator{fn: func(string) string { return raw }}, nil)
			require.NoError(t, err)
			require.Len(t, out.CaseDiagnostics, 2)
			parsed := ParseNL2SQLResponse(raw)
			for _, diag := range out.CaseDiagnostics {
				require.Equal(t, parsed.Kind, diag.Classification)
			}
			require.Equal(t, parsed.Kind == KindNotAnswerable, out.CaseMetrics[1].Passed)
			if parsed.Kind == KindInvalidFormat {
				require.Zero(t, out.Passed)
				require.Equal(t, "response_parse", out.CaseDiagnostics[0].RejectionStage)
				require.NotEmpty(t, out.CaseDiagnostics[0].FailureReason)
			}
			if parsed.Kind == KindSQL {
				require.True(t, out.CaseMetrics[0].Passed, "%+v", out.CaseDiagnostics[0])
				require.NotEmpty(t, out.CaseDiagnostics[0].SQLDigest)
				require.Equal(t, "SELECT COUNT(*) AS claim_count FROM claims", out.CaseDiagnostics[0].SQLSummary)
			}
		})
	}
}
