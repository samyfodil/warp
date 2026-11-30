package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestSystemTimeZoneIdIsPrimary: SystemTimeZoneIdentifier() reports a PRIMARY time-zone identifier,
// so a $TZ naming a legacy IANA Link resolves to the Zone it points at. canonicalTimeZone preserves a
// Link's own spelling (ECMA-402 reports a USER-SUPPLIED identifier unchanged), so the system one needs
// the extra primaryTimeZone step. Visible through Intl.DateTimeFormat's default [[TimeZone]] and
// Temporal.Now.timeZoneId().
func TestSystemTimeZoneIdIsPrimary(t *testing.T) {
	for _, c := range []struct{ zone, want string }{
		{"US/Central", "America/Chicago"},
		{"Japan", "Asia/Tokyo"},
		{"Mexico/BajaSur", "America/Mazatlan"},
		{"Asia/Tokyo", "Asia/Tokyo"}, // NEGATIVE: a primary identifier is already primary
		{"UTC", "UTC"},               // NEGATIVE: the harness zone, unchanged
	} {
		withZone(t, c.zone, func() {
			for _, r := range []struct{ name, src, want string }{
				{"dtf_default_time_zone", `new Intl.DateTimeFormat().resolvedOptions().timeZone`, c.want},
				{"temporal_now_time_zone_id", `Temporal.Now.timeZoneId()`, c.want},
				// NEGATIVE: an EXPLICIT Link keeps its own spelling — this fix must not reach it.
				{"explicit_link_option_kept", `new Intl.DateTimeFormat("en",{timeZone:"US/Eastern"}).resolvedOptions().timeZone`, "US/Eastern"},
			} {
				if got := evalStr(t, r.src); got != r.want {
					t.Errorf("%s/%s: got %q, want %q", c.zone, r.name, got, r.want)
				}
			}
		})
	}
}

// TestSystemTimeZoneIdIsMemoizedPerVM: the system zone is resolved ONCE per VM. With $TZ unset the
// identifier is recovered from /etc/localtime through the host, and systemTimeZoneId() sits on
// Date.prototype.toString's and Intl.DateTimeFormat's construction paths; the answer is cached on the VM,
// next to the zone it was resolved for.
func TestSystemTimeZoneIdIsMemoizedPerVM(t *testing.T) {
	withZone(t, "Asia/Tokyo", func() {
		v := New(mem.New(1<<20, 1<<16), WithHost(testHost))
		if got := v.systemTimeZoneId(); got != "Asia/Tokyo" {
			t.Fatalf("precondition: got %q, want %q", got, "Asia/Tokyo")
		}
		// A sentinel answer. A memoized reader hands it back untouched; one that re-resolves on every
		// call overwrites it with the real identifier.
		v.zoneID = "ZZ/Sentinel"
		if got := v.systemTimeZoneId(); got != "ZZ/Sentinel" {
			t.Errorf("memoized_per_vm: got %q, want %q (the answer was ignored — one readlink per call)", got, "ZZ/Sentinel")
		}
	})
	// The other half: a VM made under another zone resolves its own.
	withZone(t, "Europe/Paris", func() {
		if got := New(mem.New(1<<20, 1<<16), WithHost(testHost)).systemTimeZoneId(); got != "Europe/Paris" {
			t.Errorf("per_vm: got %q, want %q", got, "Europe/Paris")
		}
	})
}
