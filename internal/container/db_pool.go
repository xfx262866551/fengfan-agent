package container

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
)

// isPgBouncerTransactionMode reports whether DB_PGBOUNCER_MODE is enabled so
// GORM opens PostgreSQL with PreferSimpleProtocol: true (required for PgBouncer
// transaction pooling, which cannot share server-side prepared statements).
func isPgBouncerTransactionMode() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("DB_PGBOUNCER_MODE")))
	return v == "true" || v == "1" || v == "yes" || v == "transaction"
}

// resolveDirectMigrateHostPort returns the PostgreSQL host/port for golang-migrate.
// When PgBouncer sits on DB_HOST:DB_PORT in transaction-pool mode, schema migrations
// (which rely on session-level advisory locks) can target DB_DIRECT_HOST/DB_DIRECT_PORT
// directly while falling back to DB_HOST/DB_PORT when unset.
func resolveDirectMigrateHostPort() (string, string) {
	host := strings.TrimSpace(os.Getenv("DB_DIRECT_HOST"))
	if host == "" {
		host = os.Getenv("DB_HOST")
	}
	port := strings.TrimSpace(os.Getenv("DB_DIRECT_PORT"))
	if port == "" {
		port = os.Getenv("DB_PORT")
	}
	return host, port
}

// applyDBPoolConfig tunes database/sql pool bounds from env (DB_MAX_OPEN_CONNS,
// DB_MAX_IDLE_CONNS, DB_CONN_MAX_LIFETIME_SEC, DB_CONN_MAX_IDLE_TIME_SEC).
func applyDBPoolConfig(ctx context.Context, sqlDB *sql.DB) {
	applyDBMaxOpenConns(ctx, sqlDB)
	if raw := strings.TrimSpace(os.Getenv("DB_MAX_IDLE_CONNS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			sqlDB.SetMaxIdleConns(n)
		} else {
			logger.Warnf(ctx, "Ignoring invalid DB_MAX_IDLE_CONNS=%q: want a non-negative integer", raw)
		}
	}
	if raw := strings.TrimSpace(os.Getenv("DB_CONN_MAX_LIFETIME_SEC")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			sqlDB.SetConnMaxLifetime(time.Duration(n) * time.Second)
		} else {
			logger.Warnf(ctx, "Ignoring invalid DB_CONN_MAX_LIFETIME_SEC=%q: want a non-negative integer", raw)
		}
	}
	if raw := strings.TrimSpace(os.Getenv("DB_CONN_MAX_IDLE_TIME_SEC")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			sqlDB.SetConnMaxIdleTime(time.Duration(n) * time.Second)
		} else {
			logger.Warnf(ctx, "Ignoring invalid DB_CONN_MAX_IDLE_TIME_SEC=%q: want a non-negative integer", raw)
		}
	}
}

// applyDBMaxOpenConns caps the main database pool at DB_MAX_OPEN_CONNS.
//
// Unset or 0 keeps database/sql's default of no limit. Without a cap, a burst
// of parallel requests opens one connection each and the server starts
// refusing them past max_connections ("sorry, too many clients already");
// with a cap, the excess requests wait for a free connection instead.
// Invalid values are logged and ignored so a typo cannot break startup.
func applyDBMaxOpenConns(ctx context.Context, sqlDB *sql.DB) {
	raw := strings.TrimSpace(os.Getenv("DB_MAX_OPEN_CONNS"))
	if raw == "" {
		return
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		logger.Warnf(ctx, "Ignoring invalid DB_MAX_OPEN_CONNS=%q: want a non-negative integer", raw)
		return
	}
	sqlDB.SetMaxOpenConns(n)
	if n > 0 {
		logger.Infof(ctx, "Database connection pool capped at %d open connections", n)
	}
}
