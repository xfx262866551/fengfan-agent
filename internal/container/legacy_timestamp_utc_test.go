package container

// Regression lock for the legacy-row half of T-4
// (docs/production-readiness-crosscheck.md).
//
// The write-path fix only covers rows written after the upgrade. Rows already on
// disk were written in local time, and SQLite compares timestamp TEXT
// lexicographically, so an expired grant stayed valid. Verified on a real SQLite
// database: a seeded legacy row was still counted as valid with the write-path fix
// alone, and was corrected only after normaliseLegacySQLiteTimestamps ran.
//
// These tests pin the conversion and the idempotence.

import (
	"testing"
	"time"
)

func TestToUTCStringConvertsOffsetForm(t *testing.T) {
	// 17:31+09:00 and 08:31Z are the same instant.
	got, ok := toUTCString("2026-12-11T17:31:19.123456+09:00")
	if !ok {
		t.Fatal("toUTCString rejected a driver-written layout")
	}
	if want := "2026-12-11T08:31:19.123456+00:00"; got != want {
		t.Fatalf("toUTCString = %q, want %q", got, want)
	}
}

func TestToUTCStringAcceptsProjectionLayouts(t *testing.T) {
	cases := []string{
		"2026-12-11T17:31:19+09:00",
		"2026-12-11T17:31:19.123+09:00",
		"2026-12-11 17:31:19.123456+09:00",
	}
	for _, raw := range cases {
		if _, ok := toUTCString(raw); !ok {
			t.Errorf("toUTCString rejected %q", raw)
		}
	}
}

// An unparseable value must be reported false so the caller leaves the row alone
// rather than writing a corrupted timestamp.
func TestToUTCStringRejectsGarbage(t *testing.T) {
	for _, raw := range []string{"", "not-a-time", "0000-00-00 00:00:00"} {
		if got, ok := toUTCString(raw); ok {
			t.Errorf("toUTCString(%q) = %q, true; want false", raw, got)
		}
	}
}

// The conversion must be a fixed point: running it twice changes nothing, which is
// what makes the startup hook safe to run on every boot.
func TestToUTCStringIsIdempotent(t *testing.T) {
	first, ok := toUTCString("2026-12-11T17:31:19.123456+09:00")
	if !ok {
		t.Fatal("first pass failed")
	}
	second, ok := toUTCString(first)
	if !ok {
		t.Fatalf("second pass rejected already-normalised %q", first)
	}
	if first != second {
		t.Fatalf("not idempotent: %q -> %q", first, second)
	}
}

// This is the property the fix exists for: after conversion, a past instant sorts
// before a UTC "now" when compared as text the way SQLite compares it.
func TestNormalisedLegacyValueSortsBeforeNow(t *testing.T) {
	zone := time.FixedZone("probe", 9*60*60)
	now := time.Now().UTC()
	pastLocal := now.Add(-time.Hour).In(zone)

	raw := pastLocal.Format("2006-01-02T15:04:05.999999999-07:00")
	normalised, ok := toUTCString(raw)
	if !ok {
		t.Fatalf("failed to normalise %q", raw)
	}
	bind := now.Format("2006-01-02T15:04:05.999999999-07:00")
	if normalised >= bind {
		t.Fatalf("normalised legacy value still sorts on/after now\n got=%s\n now=%s\n"+
			"this is the T-4 failure mode: an expired grant reported as valid", normalised, bind)
	}
}

// The identifier allowlist must reject anything not in the table above, so a
// future refactor cannot feed caller-controlled text into an identifier slot.
func TestLegacyTargetAllowlistRejectsUnknown(t *testing.T) {
	if legacyTargetAllowed("kb_access_requests", "expires_at") != true {
		t.Error("allowlist rejected a known target")
	}
	if legacyTargetAllowed("users", "password_hash") {
		t.Error("allowlist accepted an unknown target")
	}
}
