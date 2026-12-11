package container

// One-off normalisation of legacy SQLite timestamp text (docs/production-readiness-crosscheck.md, T-4).
//
// The write-path fix in internal/application/repository/time_utc.go only covers
// rows written after this upgrade. Rows already on disk were written in local
// time ("2026-12-11T17:31:19+09:00"), and SQLite compares timestamp TEXT
// lexicographically against a UTC bound ("...09:31:19Z"), so a grant that expired
// an hour ago still reads as valid. Confirmed against a real SQLite database: a
// legacy row is still counted as valid with the code fix alone.
//
// Postgres stores a real timestamptz and is unaffected, so this only runs for
// SQLite. The rewrite is idempotent: already-UTC rows match nothing.

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"gorm.io/gorm"
)

// legacyTimestampTargets lists the table/column pairs whose liveness decisions
// depend on a lexicographic timestamp comparison, plus the model used for a
// parameterised update. Table and column names are compile-time constants; they
// are additionally checked against an allowlist and quoted by GORM.
var legacyTimestampTargets = []struct {
	table  string
	column string
}{
	{"kb_access_requests", "expires_at"},
	{"kb_borrow_grants", "expires_at"},
	{"agent_prompts", "expires_at"},
	{"agent_grants", "expires_at"},
	{"knowledges", "expires_at"},
	{"im_approval_cards", "expires_at"},
}

// timestampLayouts are the layouts the GORM sqlite driver emits. Parsing with each
// in turn keeps this from relying on a single exact string shape.
var timestampLayouts = []string{
	"2006-01-02T15:04:05.999999999-07:00",
	"2006-01-02T15:04:05.999999-07:00",
	"2006-01-02T15:04:05.999-07:00",
	"2006-01-02T15:04:05-07:00",
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999-07:00",
	"2006-01-02 15:04:05-07:00",
}

// normaliseLegacySQLiteTimestamps rewrites stored timestamp text to UTC so that
// "expires_at > ?" compares correctly on SQLite. It is a no-op on Postgres and on
// a second run.
func normaliseLegacySQLiteTimestamps(db *gorm.DB) {
	if db == nil || db.Dialector.Name() != "sqlite" {
		return
	}
	ctx := context.Background()
	total := 0
	for _, target := range legacyTimestampTargets {
		if !legacyTargetAllowed(target.table, target.column) {
			continue
		}
		if !db.Migrator().HasTable(target.table) || !db.Migrator().HasColumn(target.table, target.column) {
			continue
		}
		updated := normaliseLegacyColumn(ctx, db, target.table, target.column)
		if updated > 0 {
			logger.Infof(ctx, "[t4] normalised %d legacy %s.%s timestamps to UTC", updated, target.table, target.column)
			total += updated
		}
	}
	if total > 0 {
		logger.Infof(ctx, "[t4] legacy timestamp normalisation complete: %d rows; expired "+
			"grants and documents now read as expired on SQLite", total)
	}
}

// normaliseLegacyColumn reads the distinct non-UTC values of one column and
// rewrites each to its UTC form.
//
// Values are read into a slice and then updated through a parameterised
// statement keyed on the exact original text; no value is ever interpolated into
// SQL. The identifiers come from legacyTimestampTargets, are validated against the
// allowlist, and are quoted via GORM's Table/Where builders.
func normaliseLegacyColumn(ctx context.Context, db *gorm.DB, table, column string) int {
	var values []string
	// Select only text values that still carry a non-UTC offset.
	if err := db.Table(table).
		Where(column+" IS NOT NULL").
		Where("typeof("+column+") = 'text'").
		Where(column+" LIKE '%+%' OR "+column+" LIKE '%-__:__%'").
		Where(column+" NOT LIKE '%+00:00' AND "+column+" NOT LIKE '%Z'").
		Distinct().
		Pluck(column, &values).Error; err != nil {
		logger.Warnf(ctx, "[t4] scan legacy timestamps in %s.%s: %v", table, column, err)
		return 0
	}

	updated := 0
	for _, raw := range values {
		normalised, ok := toUTCString(raw)
		if !ok || normalised == raw {
			continue
		}
		res := db.Table(table).Where(column+" = ?", raw).UpdateColumn(column, normalised)
		if res.Error != nil {
			logger.Warnf(ctx, "[t4] normalise %s.%s value: %v", table, column, res.Error)
			continue
		}
		updated += int(res.RowsAffected)
	}
	return updated
}

// toUTCString converts a driver-written timestamp to the same layout in UTC.
// An unparseable value is reported false and left untouched rather than corrupted.
func toUTCString(raw string) (string, bool) {
	for _, layout := range timestampLayouts {
		parsed, err := time.Parse(layout, raw)
		if err != nil {
			continue
		}
		return parsed.UTC().Format(layout), true
	}
	return "", false
}

// legacyTargetAllowed is a belt-and-braces identifier allowlist. The values are
// compile-time constants today; this keeps a future refactor from feeding
// caller-controlled text into an identifier position.
func legacyTargetAllowed(table, column string) bool {
	for _, target := range legacyTimestampTargets {
		if target.table == table && target.column == column {
			return true
		}
	}
	return false
}
