package repository

// UTC normalisation for expires_at-style columns (docs/production-readiness-crosscheck.md, T-4).
//
// SQLite has no native timestamp type. The GORM sqlite driver writes a
// time.Time as TEXT including its zone offset ("2026-12-11T17:31:19+09:00"),
// while read paths bind time.Now().UTC() ("2026-12-11T09:31:19Z"). SQLite then
// compares those strings lexicographically, so a value written an hour ago in a
// +09:00 zone compares as *later* than "now" and "expires_at > ?" reports an
// expired grant as valid.
//
// Impact before this fix, on any SQLite deployment (Lite package, macOS
// desktop, DB_DRIVER=sqlite): expired cross-department borrow grants still
// granted read access to other tenants' knowledge bases, and expired documents
// were neither purged nor filtered from retrieval. Postgres uses timestamptz and
// was never affected.
//
// The fix is applied at the write sites rather than through a GORM callback:
// gorm.Config.NowFunc only covers auto-managed created_at/updated_at, and a
// reflection callback that walks every model is more risk than this bug is
// worth. kb_borrow.go already normalised this way, so these helpers follow the
// existing house style.

import "time"

// utcTimePtr returns a UTC copy of t. A nil input stays nil so "no expiry"
// remains representable.
func utcTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	utc := t.UTC()
	return &utc
}

// utcTime returns a UTC copy of t.
func utcTime(t time.Time) time.Time {
	return t.UTC()
}

// utcTimePtrOrNil returns the UTC form for map-based Updates, preserving nil.
// Returning a typed nil pointer (rather than an untyped nil interface) keeps
// GORM writing SQL NULL instead of the zero time.
func utcTimePtrOrNil(t *time.Time) *time.Time {
	return utcTimePtr(t)
}
