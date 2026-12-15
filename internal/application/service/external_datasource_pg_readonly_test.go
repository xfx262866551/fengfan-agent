package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestPostgresReadOnlyPrivileges(t *testing.T) {
	match := sqlmock.QueryMatcherFunc(func(expected, actual string) error {
		sql := strings.Join(strings.Fields(actual), " ")
		if strings.Contains(sql, "has_namespace_") {
			return errors.New("invalid PostgreSQL privilege function")
		}
		for _, part := range strings.Split(expected, "|") {
			if !strings.Contains(sql, part) {
				return fmt.Errorf("missing %q in %s", part, sql)
			}
		}
		return nil
	})
	for _, tc := range []struct {
		name   string
		reason string
	}{
		{"select", ""},
		{"superuser", "superuser"},
		{"database create", "CREATE"},
		{"schema create", "CREATE"},
		{"insert", "INSERT"},
		{"update", "UPDATE"},
		{"delete", "DELETE"},
		{"truncate", "TRUNCATE"},
		{"probe error", "fail-closed"},
		{"empty primary", "no user tables"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(match))
			require.NoError(t, err)
			defer db.Close()
			mock.ExpectQuery("SELECT rolsuper|has_database_privilege(current_user, current_database(), 'CREATE')|" +
				"FROM pg_namespace n|has_schema_privilege(current_user, n.oid, 'CREATE')|FROM pg_roles").
				WillReturnRows(sqlmock.NewRows([]string{"super", "db_create", "schema_create"}).
					AddRow(tc.name == "superuser", tc.name == "database create", tc.name == "schema create"))
			if tc.reason != "CREATE" && tc.name != "superuser" {
				mock.ExpectQuery("pg_is_in_recovery()").WillReturnRows(sqlmock.NewRows([]string{"ro"}).AddRow(false))
				mock.ExpectQuery("default_transaction_read_only").WillReturnRows(sqlmock.NewRows([]string{"ro"}).AddRow(false))
				query := mock.ExpectQuery("FROM pg_class c|has_schema_privilege(current_user, n.oid, 'USAGE')|" +
					"has_any_column_privilege(current_user, c.oid, 'INSERT')|" +
					"has_any_column_privilege(current_user, c.oid, 'UPDATE')|" +
					"has_table_privilege(current_user, c.oid, 'DELETE')|" +
					"has_table_privilege(current_user, c.oid, 'TRUNCATE')")
				switch tc.name {
				case "probe error":
					query.WillReturnError(errors.New("catalog unavailable"))
				default:
					rows := sqlmock.NewRows([]string{"table", "insert", "update", "delete", "truncate"})
					if tc.name != "empty primary" {
						rows.AddRow("oa_center.orders", tc.name == "insert", tc.name == "update",
							tc.name == "delete", tc.name == "truncate")
					}
					query.WillReturnRows(rows)
				}
			}
			if tc.name == "select" {
				mock.ExpectExec("CREATE TEMPORARY TABLE").WillReturnError(errors.New("no TEMP"))
			}
			result, err := NewExternalDBReadOnlyVerifier().Verify(context.Background(), db,
				&types.ExternalDataSource{Driver: types.ExternalDBPostgres})
			require.NoError(t, err)
			require.NoError(t, mock.ExpectationsWereMet())
			require.Equal(t, tc.reason == "", result.ReadOnly, result.Evidence)
			require.Contains(t, result.Reason, tc.reason)
		})
	}
}

func TestDemoSeedStopsOnRejectedPostgresCredential(t *testing.T) {
	for _, kind := range []string{"OA", "ERP"} {
		t.Run(kind, func(t *testing.T) {
			svc, db := newERPSeedTestService(t, 1)
			t.Setenv("ENABLE_DEMO_SEED", "true")
			t.Setenv(kind+"_DEMO_READONLY_PASSWORD", testDSNPassword())
			original := oaSchemaEnsurer
			oaSchemaEnsurer = func(context.Context, string) error { return nil }
			t.Cleanup(func() { oaSchemaEnsurer = original })
			svc.verifier = &fakeERPVerifier{res: &ReadOnlyCheckResult{Reason: "schema CREATE"}}
			seed := svc.SeedDemoOADataCenter
			if kind == "ERP" {
				seed = svc.SeedDemoERPDataCenter
			}
			_, err := seed(context.Background(), 1)
			require.ErrorIs(t, err, ErrExternalDBNotReadOnly)
			require.ErrorContains(t, err, "schema CREATE")
			var saved types.ExternalDataSource
			require.NoError(t, db.First(&saved).Error)
			require.False(t, saved.Enabled)
			require.NotNil(t, saved.LastTestOK)
			require.False(t, *saved.LastTestOK)
		})
	}
}
