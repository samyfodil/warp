package runtime

import (
	"sort"
	"strings"
	"testing"
	"time"
)

// The generated tzdata tables (gen/tzdata) are pinned to an IANA release, while time.LoadLocation reads
// whatever the Go toolchain embeds. If the two drift, canonicalTimeZone would hand back a spelling the
// VM then fails to load — a zone that validates but cannot be used. Bumping either side must keep these
// invariants true.
func TestIANATimeZonesAreLoadable(t *testing.T) {
	for lower, canon := range ianaTZSpelling() {
		if strings.ToLower(canon) != lower {
			t.Errorf("ianaTZSpelling()[%q] = %q: key is not the lowercased value", lower, canon)
		}
		if _, err := time.LoadLocation(canon); err != nil {
			t.Errorf("ianaTZSpelling() has %q, which time.LoadLocation rejects: %v", canon, err)
		}
	}
}

// Every non-primary identifier must resolve to an identifier that is itself available and primary,
// otherwise TimeZoneEquals could compare against a zone nothing else can name.
func TestIANATimeZonePrimariesClose(t *testing.T) {
	for id, p := range ianaTZPrimary() {
		if _, ok := ianaTZSpelling()[strings.ToLower(id)]; !ok {
			t.Errorf("ianaTZPrimary() key %q is not an available identifier", id)
		}
		if _, ok := ianaTZSpelling()[strings.ToLower(p)]; !ok {
			t.Errorf("ianaTZPrimary()[%q] = %q, which is not an available identifier", id, p)
		}
		if _, chained := ianaTZPrimary()[p]; chained {
			t.Errorf("ianaTZPrimary()[%q] = %q is itself non-primary (link chain not collapsed)", id, p)
		}
	}
}

// Intl.supportedValuesOf requires a sorted, duplicate-free list, and every entry must be its own
// primary (AvailablePrimaryTimeZoneIdentifiers filters on exactly that).
func TestIANATimeZonePrimaryList(t *testing.T) {
	if !sort.StringsAreSorted(ianaTZPrimaryIdentifiers) {
		t.Error("ianaTZPrimaryIdentifiers is not sorted")
	}
	seen := map[string]bool{}
	for _, id := range ianaTZPrimaryIdentifiers {
		if seen[id] {
			t.Errorf("ianaTZPrimaryIdentifiers has duplicate %q", id)
		}
		seen[id] = true
		if p, ok := ianaTZPrimary()[id]; ok {
			t.Errorf("ianaTZPrimaryIdentifiers has %q, whose primary is %q", id, p)
		}
	}
	// ECMA-402 folds Etc/UTC, Etc/GMT and GMT into UTC, so UTC must be present and those three absent.
	if !seen["UTC"] {
		t.Error("ianaTZPrimaryIdentifiers is missing UTC")
	}
	for _, id := range []string{"Etc/UTC", "Etc/GMT", "GMT"} {
		if seen[id] {
			t.Errorf("ianaTZPrimaryIdentifiers has %q, which must fold to UTC", id)
		}
	}
}

// canonicalTimeZone must match case-insensitively but report the canonical spelling, and must NOT fold
// a Link to its primary (resolvedOptions().timeZone reports the identifier as given).
func TestCanonicalTimeZoneCaseAndLinks(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"us/eastern", "US/Eastern"},
		{"US/EASTERN", "US/Eastern"},
		{"america/new_york", "America/New_York"},
		{"AMERICA/ARGENTINA/BUENOS_AIRES", "America/Argentina/Buenos_Aires"},
		{"asia/calcutta", "Asia/Calcutta"}, // a Link: NOT folded to Asia/Kolkata
		{"etc/gmt+3", "Etc/GMT+3"},
		{"utc", "UTC"},
		{"cet", "CET"},
	} {
		got, ok := canonicalTimeZone(tc.in)
		if !ok || got != tc.want {
			t.Errorf("canonicalTimeZone(%q) = %q,%v; want %q,true", tc.in, got, ok, tc.want)
		}
	}
	if _, ok := canonicalTimeZone("Not/AZone"); ok {
		t.Error("canonicalTimeZone accepted a nonexistent zone")
	}
}

// primaryTimeZone is what TimeZoneEquals compares.
func TestPrimaryTimeZone(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Asia/Calcutta", "Asia/Kolkata"},
		{"Asia/Kolkata", "Asia/Kolkata"},
		{"US/Eastern", "America/New_York"},
		{"CET", "Europe/Brussels"},
		{"EST", "America/Panama"},
		{"Etc/GMT", "UTC"},
		{"Etc/UTC", "UTC"},
		{"GMT", "UTC"},
		{"Etc/Zulu", "UTC"},
		{"UTC", "UTC"},
		{"Etc/GMT+3", "Etc/GMT+3"}, // a real zone, not a UTC alias
	} {
		if got := primaryTimeZone(tc.in); got != tc.want {
			t.Errorf("primaryTimeZone(%q) = %q; want %q", tc.in, got, tc.want)
		}
	}
}

// A time-zone identifier is ASCII. The fallback in canonicalTimeZone resolves an unknown name by
// asking time.LoadLocation, which searches the HOST's zoneinfo DIRECTORY — a file open, and on a
// case-insensitive, Unicode-case-folding filesystem (APFS) not a byte-exact one: "ß" folds to "ss",
// so "europe/brußels" resolved to Europe/Brussels on macOS and nowhere else
// (intl402/DateTimeFormat/timezone-invalid.js). These must be rejected on every host.
func TestCanonicalTimeZoneRejectsNonASCIISpellings(t *testing.T) {
	for _, id := range []string{
		"europe/brußels",   // ß folds to "ss" on APFS
		"Europe/İstanbul",  // dotted capital I
		"asıa/baku",        // dotless i
		"Europe/Brussels ", // trailing NBSP
		"MEZ", "Pacific Time", "cnsha", "invalid", "",
	} {
		if canon, ok := canonicalTimeZone(id); ok {
			t.Errorf("canonicalTimeZone(%q) = %q, true; want rejected", id, canon)
		}
	}
	// The ASCII spellings the table and the fallback are there for still resolve.
	for _, id := range []string{"us/eastern", "Europe/Brussels", "America/Argentina/Buenos_Aires", "Etc/GMT+1"} {
		if _, ok := canonicalTimeZone(id); !ok {
			t.Errorf("canonicalTimeZone(%q) rejected a valid identifier", id)
		}
	}
}
