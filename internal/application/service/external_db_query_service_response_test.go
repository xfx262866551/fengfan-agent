package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type seededSQLiteConnector struct{ db *sql.DB }

type countCSVCollector struct{ data []byte }

func (c *countCSVCollector) PersistArtifact(_ context.Context, in tools.ToolArtifactPersistInput) (*types.MessageArtifact, error) {
	c.data = append([]byte(nil), in.Data...)
	return nil, nil
}
func (*countCSVCollector) LoadLastSessionImage(context.Context, string) (string, string, error) {
	return "", "", nil
}

func (c seededSQLiteConnector) Open(context.Context, *types.ExternalDataSource, string) (*sql.DB, error) {
	return sql.Open("sqlite3", "file:r03-count3?mode=memory&cache=shared")
}

type directSQLExecutor struct{}

func (directSQLExecutor) Execute(ctx context.Context, db *sql.DB, query string, maxRows int, timeout time.Duration) (*ExternalQueryResult, error) {
	return NewExternalDBQueryExecutor().Execute(ctx, db, query, maxRows, timeout)
}

type serviceRunnerAdapter struct {
	svc  *ExternalDBQueryService
	dsID string
}

func (a serviceRunnerAdapter) RunQuery(ctx context.Context, tenantID uint64, userID, _ string, question string) (*tools.ExternalDBRunResult, error) {
	return a.svc.RunQuery(ctx, tenantID, userID, a.dsID, question)
}

func TestExternalDBSQLiteCount3ServiceToolEndToEnd(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:r03-count3?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE claims(department TEXT, month INTEGER, status TEXT); INSERT INTO claims VALUES ('研發部',202612,'approved'),('研發部',202612,'approved'),('研發部',202612,'approved'),('銷售部',202612,'approved'),('研發部',202611,'approved'),('研發部',202612,'pending')`)
	require.NoError(t, err)

	svc, gen, metaDB := newQueryService(t)
	ds := seedDatasource(t, svc, metaDB, []struct {
		Name    string
		Enabled bool
	}{{"claims", true}}, []*types.ExternalDBColumn{
		{Table: "claims", ColumnName: "department", DataType: "text"},
		{Table: "claims", ColumnName: "month", DataType: "integer"},
		{Table: "claims", ColumnName: "status", DataType: "text"},
	})
	gen.sql = "SELECT COUNT(*) AS claim_count FROM claims WHERE department = '研發部' AND month = 202612 AND status = 'approved'"
	var sourceCount int64
	require.NoError(t, db.QueryRow(gen.sql).Scan(&sourceCount))
	require.Equal(t, int64(3), sourceCount)
	svc.connector, svc.executor = seededSQLiteConnector{db}, directSQLExecutor{}
	result, err := svc.RunQuery(context.Background(), 100, "test-user", ds.ID, "department 2026-12 approved count")
	require.NoError(t, err)
	require.Equal(t, []string{"claim_count"}, result.Columns)
	require.Equal(t, [][]string{{"3"}}, result.Rows)
	require.Equal(t, 1, result.RowCount)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(100))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "test-user")
	persister := &countCSVCollector{}
	tool := tools.NewExternalDBQueryTool(serviceRunnerAdapter{svc: svc, dsID: ds.ID}).WithArtifactPersister(persister)
	args := []byte("{\"question\":\"department count\"}")
	out, err := tool.Execute(ctx, args)
	require.NoError(t, err)
	require.True(t, out.Success, out.Error)
	require.Equal(t, []string{"claim_count"}, out.Data["columns"])
	require.Equal(t, [][]string{{"3"}}, out.Data["rows"])
	require.EqualValues(t, 1, out.Data["row_count"])
	require.Equal(t, ds.Name, out.Data["data_source_name"])
	require.Equal(t, []string{"claims"}, out.Data["tables"])
	require.NotEmpty(t, out.Data["sql_digest"])
	require.NotContains(t, out.Data["sql_summary"], "研發部")
	csvBytes := persister.data
	require.NotEmpty(t, csvBytes)
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(csvBytes, []byte{0xEF, 0xBB, 0xBF})))
	records, err := reader.ReadAll()
	require.NoError(t, err)
	require.Equal(t, [][]string{{"claim_count"}, {"3"}}, records)
}

func TestNL2SQLResponseClassification(t *testing.T) {
	tests := []struct {
		name, raw string
		kind      NL2SQLResponseKind
		sql       string
	}{
		{"plain select", "SELECT COUNT(*) FROM claims", KindSQL, "SELECT COUNT(*) FROM claims"},
		{"prose fence", "Here is SQL:\n```sql\nSELECT COUNT(*) FROM claims\n```\nDone.", KindSQL, "SELECT COUNT(*) FROM claims"},
		{"exact refusal", " NOT_ANSWERABLE ", KindNotAnswerable, ""},
		{"empty", "  ", KindInvalidFormat, ""},
		{"localized refusal", "无法回答这个问题", KindInvalidFormat, ""},
		{"multiple fences", "```sql\nSELECT 1\n```\n```sql\nSELECT 2\n```", KindInvalidFormat, ""},
		{"multiple statements", "SELECT 1; SELECT 2", KindInvalidFormat, ""},
		{"line comment", "SELECT 1 -- comment", KindInvalidFormat, ""},
		{"block comment", "SELECT /* comment */ 1", KindInvalidFormat, ""},
		{"refusal with sql", "NOT_ANSWERABLE\nSELECT 1", KindInvalidFormat, ""},
		{"prose with sql", "The result is SELECT 1", KindInvalidFormat, ""},
		{"JSON SQL", "{\"sql\":\"SELECT COUNT(*) FROM claims\"}", KindSQL, "SELECT COUNT(*) FROM claims"},
		{"JSON refusal", "{\"answer\":\"NOT_ANSWERABLE\"}", KindNotAnswerable, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseNL2SQLResponse(tc.raw)
			require.Equal(t, tc.kind, got.Kind)
			require.Equal(t, tc.sql, got.SQL)
		})
	}
}

func TestNL2SQLResponseStaticChecksRemainStrict(t *testing.T) {
	checker := NewSQLChecker()
	allow := map[string]struct{}{"claims": {}}
	for _, raw := range []string{
		"```sql\nSELECT * FROM users\n```",
	} {
		parsed := ParseNL2SQLResponse(raw)
		require.Equal(t, KindSQL, parsed.Kind)
		_, err := checker.Check(parsed.SQL, allow, nil, 200)
		require.Error(t, err)
	}
	for _, raw := range []string{"SELECT * FROM claims; SELECT 1", "SELECT * FROM claims -- comment", "```sql\nSELECT * FROM claims; DROP TABLE claims\n```"} {
		parsed := ParseNL2SQLResponse(raw)
		require.Equal(t, KindInvalidFormat, parsed.Kind)
		_, err := checker.Check(parsed.SQL, allow, nil, 200)
		require.Error(t, err)
	}
}
