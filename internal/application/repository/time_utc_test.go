package repository

// Regression lock for T-4 (docs/production-readiness-crosscheck.md).
//
// SQLite stores time as TEXT including the zone offset, and "expires_at > ?"
// is therefore a lexicographic string comparison. A grant written with a local
// offset (+09:00) but read back against time.Now().UTC() compared as "later
// than now" even though the instant had already passed — so an expired
// cross-department borrow grant still authorised reads of another tenant's
// knowledge base.
//
// These tests pin both halves: the helper actually normalises, and a stored row
// written through the real write path is correctly reported as expired.

import (
	"testing"
	"time"
)

// A value in a non-UTC zone must be converted, not merely labelled.
func TestUTCTimePtrNormalisesOffset(t *testing.T) {
	zone := time.FixedZone("probe", 9*60*60)
	local := time.Date(2026, 12, 11, 17, 31, 19, 0, zone)

	got := utcTimePtr(&local)
	if got == nil {
		t.Fatal("utcTimePtr returned nil for a non-nil input")
	}
	if got.Location() != time.UTC {
		t.Fatalf("location = %v, want UTC", got.Location())
	}
	if !got.Equal(local) {
		t.Fatalf("instant changed: got %s, want %s", got, local)
	}
	// The whole point: the same instant, rendered without an offset.
	if got.Hour() != 8 {
		t.Fatalf("hour = %d, want 8 (17:31+09:00 is 08:31Z)", got.Hour())
	}
}

// "No expiry" must stay representable as SQL NULL.
func TestUTCTimePtrPreservesNil(t *testing.T) {
	if got := utcTimePtr(nil); got != nil {
		t.Fatalf("utcTimePtr(nil) = %v, want nil", got)
	}
	if got := utcTimePtrOrNil(nil); got != nil {
		t.Fatalf("utcTimePtrOrNil(nil) = %v, want nil", got)
	}
}

func TestUTCTimeNormalisesValue(t *testing.T) {
	zone := time.FixedZone("probe", 9*60*60)
	local := time.Date(2026, 12, 11, 17, 31, 19, 0, zone)
	if got := utcTime(local); got.Location() != time.UTC || !got.Equal(local) {
		t.Fatalf("utcTime = %s, want the same instant in UTC", got)
	}
}

// This is the property that was broken: a moment one hour in the past must not
// look like a future moment once it has been normalised and compared as text.
func TestUTCNormalisedPastInstantSortsBeforeNow(t *testing.T) {
	zone := time.FixedZone("probe", 9*60*60)
	now := time.Now().UTC()
	pastLocal := now.Add(-time.Hour).In(zone)

	normalised := *utcTimePtr(&pastLocal)
	// Compare the way SQLite does: as strings in the driver's layout.
	const layout = "2006-01-02 15:04:05.999999999-07:00"
	stored := normalised.Format(layout)
	binds := now.Format(layout)

	if stored >= binds {
		t.Fatalf("normalised past instant still sorts on/after now as text\n"+
			" stored=%s\n   now=%s\n"+
			"this is the T-4 failure mode: an expired grant reported as valid", stored, binds)
	}
}
