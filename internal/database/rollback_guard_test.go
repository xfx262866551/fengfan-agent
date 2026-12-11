package database

// Regression lock for M-3 (docs/production-readiness-crosscheck.md).
//
// Reproduced earlier with the real migrate CLI on a real database: after applying
// 000193–000197, running Up with a source that stops at 000192 failed with
//
//	no migration found for version 197: file does not exist
//
// and in release mode handleAutoMigrateError turns that into a fatal startup
// error, so a rollback to the previous release cannot boot. These tests pin the
// guard that turns that case into a skip, and — just as important — pin the cases
// where it must NOT skip.

import (
	"os"
	"path/filepath"
	"testing"
)

func writeMigrations(t *testing.T, dir string, versions []string) {
	t.Helper()
	for _, v := range versions {
		for _, suffix := range []string{".up.sql", ".down.sql"} {
			path := filepath.Join(dir, v+suffix)
			if err := os.WriteFile(path, []byte("-- probe\n"), 0o600); err != nil {
				t.Fatalf("write %s: %v", path, err)
			}
		}
	}
}

// A database ahead of the source is a rollback: skip rather than fail.
func TestDatabaseAheadOfSourceSkipsOnRollback(t *testing.T) {
	dir := t.TempDir()
	writeMigrations(t, dir, []string{"000001_init", "000002_second"})
	sourceURL := "file://" + filepath.ToSlash(dir)

	if !databaseAheadOfSource(5, false, sourceURL) {
		t.Fatal("database at v5 with source max v2 did not skip; a rollback would crash on startup")
	}
}

// Equal versions are the normal steady state: nothing to skip, let Up() report
// ErrNoChange as usual.
func TestDatabaseAtSourceTipDoesNotSkip(t *testing.T) {
	dir := t.TempDir()
	writeMigrations(t, dir, []string{"000001_init", "000002_second"})
	sourceURL := "file://" + filepath.ToSlash(dir)

	if databaseAheadOfSource(2, false, sourceURL) {
		t.Fatal("database at the source tip must not be treated as a rollback")
	}
}

// A database behind the source is the normal upgrade path.
func TestDatabaseBehindSourceDoesNotSkip(t *testing.T) {
	dir := t.TempDir()
	writeMigrations(t, dir, []string{"000001_init", "000002_second", "000003_third"})
	sourceURL := "file://" + filepath.ToSlash(dir)

	if databaseAheadOfSource(1, false, sourceURL) {
		t.Fatal("database behind the source must run migrations, not skip")
	}
}

// A dirty database must go through dirty-state handling, never be waved through.
// Skipping here would leave the operator with a half-applied schema and a running
// application.
func TestDirtyDatabaseNeverSkips(t *testing.T) {
	dir := t.TempDir()
	writeMigrations(t, dir, []string{"000001_init"})
	sourceURL := "file://" + filepath.ToSlash(dir)

	if databaseAheadOfSource(9, true, sourceURL) {
		t.Fatal("dirty database must not be skipped; it needs explicit recovery")
	}
}

// An unreadable or empty source must not be mistaken for "safe to skip": falling
// through to the original error is the safer failure mode.
func TestUnknownSourceVersionDoesNotSkip(t *testing.T) {
	empty := t.TempDir()
	if databaseAheadOfSource(5, false, "file://"+filepath.ToSlash(empty)) {
		t.Fatal("empty source directory was treated as a rollback")
	}
	if databaseAheadOfSource(5, false, "file:///nonexistent/path/probe") {
		t.Fatal("unreadable source directory was treated as a rollback")
	}
}

// Version 0 means "no migration history"; there is nothing to be ahead of.
func TestZeroDatabaseVersionDoesNotSkip(t *testing.T) {
	dir := t.TempDir()
	writeMigrations(t, dir, []string{"000001_init"})
	sourceURL := "file://" + filepath.ToSlash(dir)

	if databaseAheadOfSource(0, false, sourceURL) {
		t.Fatal("fresh database must run the initial migration")
	}
}

// maxSourceVersion must find the highest number, not just the first entry: the
// file driver returns versions in lexical order and 000010 sorts before 000009.
func TestMaxSourceVersionReturnsHighest(t *testing.T) {
	dir := t.TempDir()
	writeMigrations(t, dir, []string{"000001_init", "000009_ninth", "000010_tenth", "000002_second"})
	got := maxSourceVersion("file://" + filepath.ToSlash(dir))
	if got != 10 {
		t.Fatalf("maxSourceVersion = %d, want 10", got)
	}
}
