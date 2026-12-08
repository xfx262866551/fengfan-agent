package container

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPgBouncerAndDirectMigrateConfig(t *testing.T) {
	t.Run("isPgBouncerTransactionMode parses truthy flags cleanly", func(t *testing.T) {
		for _, raw := range []string{"", "false", "0", "session"} {
			t.Setenv("DB_PGBOUNCER_MODE", raw)
			assert.False(t, isPgBouncerTransactionMode(), "raw=%q", raw)
		}
		for _, raw := range []string{"true", "TRUE", "1", "yes", "transaction"} {
			t.Setenv("DB_PGBOUNCER_MODE", raw)
			assert.True(t, isPgBouncerTransactionMode(), "raw=%q", raw)
		}
	})

	t.Run("resolveDirectMigrateHostPort overrides PgBouncer host/port when set", func(t *testing.T) {
		t.Setenv("DB_HOST", "pgbouncer")
		t.Setenv("DB_PORT", "6432")
		t.Setenv("DB_DIRECT_HOST", "")
		t.Setenv("DB_DIRECT_PORT", "")

		h, p := resolveDirectMigrateHostPort()
		assert.Equal(t, "pgbouncer", h)
		assert.Equal(t, "6432", p)

		t.Setenv("DB_DIRECT_HOST", "postgres-primary")
		t.Setenv("DB_DIRECT_PORT", "5432")
		h, p = resolveDirectMigrateHostPort()
		assert.Equal(t, "postgres-primary", h)
		assert.Equal(t, "5432", p)
	})
}
