package database

// Rollback compatibility for a database that is ahead of the binary's migration
// set (docs/production-readiness-crosscheck.md, M-3).
//
// golang-migrate's Up() first asks the source whether the version recorded in the
// database exists as a file, and aborts otherwise:
//
//	no migration found for version 197: file does not exist
//
// That check is right for the forward direction and wrong for a rollback. After
// 000193–000197 are applied, the previous release (whose source stops at 000192)
// dies at startup even though its own code runs fine against the newer schema: the
// schema only gained columns, tables and policies, and nothing it reads was
// removed. With AUTO_MIGRATE=true — the compose and Helm default — that makes the
// documented rollback path ("restore the previous binary") unusable, and a node
// restarted mid-rollout crash-loops.
//
// The fix is to treat "database is ahead of my source" as a skip rather than a
// failure: the schema is newer, nothing for this binary to apply, so start. It is
// deliberately narrow:
//
//   - only forward-ahead skips; a dirty database still fails the normal path
//   - the gap is logged loudly, and the version is still reported, so an operator
//     can see the binary is older than the schema
//   - an unknown source version (empty or unreadable directory) does not skip;
//     falling through to the original error is safer than guessing

import (
	"context"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/golang-migrate/migrate/v4/source"
)

// maxSourceVersion returns the highest migration version present in sourceURL, or
// 0 when it cannot be determined.
//
// The driver interface exposes only First/Next, so the walk stops at io.EOF and
// returns the last version seen. A directory with no migrations yields 0, which
// callers treat as "unknown" and never as "safe to skip".
func maxSourceVersion(sourceURL string) uint {
	driver, err := source.Open(sourceURL)
	if err != nil {
		return 0
	}
	defer func() { _ = driver.Close() }()

	version, err := driver.First()
	if err != nil {
		return 0
	}
	maxVersion := version
	for {
		next, nErr := driver.Next(version)
		if nErr != nil {
			break
		}
		version = next
		if version > maxVersion {
			maxVersion = version
		}
	}
	return maxVersion
}

// databaseAheadOfSource reports whether the version recorded in the database is
// higher than any migration this binary ships. Requires a clean (non-dirty) state:
// a dirty database must go through dirty handling, not be waved through.
func databaseAheadOfSource(dbVersion uint, dbDirty bool, sourceURL string) bool {
	if dbDirty || dbVersion == 0 {
		return false
	}
	maxVersion := maxSourceVersion(sourceURL)
	if maxVersion == 0 {
		return false
	}
	return dbVersion > maxVersion
}

// logRollbackSkip explains a skip so the operator is not left guessing why the
// binary stopped applying migrations.
func logRollbackSkip(ctx context.Context, dbVersion, sourceVersion uint) {
	logger.Warnf(ctx,
		"Database schema version %d is newer than this build's latest migration (%d). "+
			"Skipping migrations: this binary appears to be older than the schema, which is the "+
			"expected state after a rollback. The application will start against the newer schema. "+
			"If this is not a deliberate rollback, deploy the matching binary or set AUTO_MIGRATE=false "+
			"only if you are certain the schema is compatible.",
		dbVersion, sourceVersion)
}
