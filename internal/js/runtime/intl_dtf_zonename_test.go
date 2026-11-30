package runtime

import (
	"fmt"
	"testing"
)

// UTS 35's Type Fallback decides which of a metazone's name forms answers a GENERIC time-zone
// request ("v"/"vvvv", ECMA-402 timeZoneName: "shortGeneric"/"longGeneric"): a zone that observes no
// daylight time in the ±184-day window around the instant takes the STANDARD form, whether or not
// the metazone publishes a generic name (America/Phoenix vs Denver, both America_Mountain).
// ECMA-402 leaves the rendering implementation-defined, so test262 cannot see this. Values marked
// "(CLDR 48)" or "(gap)" deliberately differ from Node 23 / ICU 76 for a reason named in the comment.
func TestDateTimeFormatGenericZoneNameTypeFallback(t *testing.T) {
	const jan = "Date.UTC(2026,0,15,12,0)" // northern winter
	const jul = "Date.UTC(2026,6,15,12,0)" // northern summer
	cases := []struct{ locale, zone, style, at, want string }{
		// ── the spec's worked example, and its control ────────────────────────────────
		// Phoenix and Denver share metazone America_Mountain (long generic "Mountain Time"); Phoenix
		// never observes DST so it takes the standard form, Denver keeps the generic one.
		{"en", "America/Phoenix", "longGeneric", jan, "Mountain Standard Time"},
		{"en", "America/Denver", "longGeneric", jan, "Mountain Time"},
		{"en", "America/Phoenix", "shortGeneric", jan, "MST"},
		{"en", "America/Denver", "shortGeneric", jan, "MT"},

		// ── DST-free zones take the standard form, in every locale ────────────────────
		// Every metazone below publishes all three long forms in CLDR 48, so the generic one is declined.
		{"en", "Asia/Tokyo", "longGeneric", jan, "Japan Standard Time"},
		{"de", "Asia/Tokyo", "longGeneric", jan, "Japanische Normalzeit"},
		{"ja", "Asia/Tokyo", "longGeneric", jan, "日本標準時"},
		{"fr", "Asia/Tokyo", "longGeneric", jan, "heure normale du Japon"},
		{"ru", "Asia/Tokyo", "longGeneric", jan, "Япония, стандартное время"},
		{"en", "Asia/Shanghai", "longGeneric", jan, "China Standard Time"},
		{"en", "America/Sao_Paulo", "longGeneric", jan, "Brasilia Standard Time"},
		{"en", "Asia/Riyadh", "longGeneric", jan, "Arabian Standard Time"},

		// Controls: a metazone with only a standard name reads the same either way.
		{"en", "Asia/Kolkata", "longGeneric", jan, "India Standard Time"},
		{"en", "Asia/Dubai", "longGeneric", jan, "Gulf Standard Time"},
		{"en", "Africa/Nairobi", "longGeneric", jan, "East Africa Time"},
		{"en", "Asia/Bangkok", "longGeneric", jan, "Indochina Time"},
		{"en", "Asia/Jakarta", "longGeneric", jan, "Western Indonesia Time"},

		// ── DST zones keep the generic form, on BOTH sides of their transition ────────
		// The window is ±184 days, so a zone that observes DST at all reads "generic" all year.
		{"en", "America/Los_Angeles", "longGeneric", jan, "Pacific Time"},
		{"en", "America/Los_Angeles", "longGeneric", jul, "Pacific Time"},
		{"en", "America/New_York", "longGeneric", jan, "Eastern Time"},
		{"de", "Europe/Berlin", "longGeneric", jan, "Mitteleuropäische Zeit"},
		{"en", "Europe/Paris", "longGeneric", jan, "Central European Time"},
		// …including a southern-hemisphere zone, whose daylight season straddles the year boundary.
		// (CLDR 48) renamed this metazone's generic form; ICU 76 still says "Eastern Australia Time".
		{"en", "Australia/Sydney", "longGeneric", jan, "Australian Eastern Time"},
		{"en", "Australia/Sydney", "longGeneric", jul, "Australian Eastern Time"},

		// ── the SPECIFIC forms are untouched by Type Fallback ─────────────────────────
		{"en", "Asia/Tokyo", "long", jan, "Japan Standard Time"},
		{"en", "America/Phoenix", "long", jan, "Mountain Standard Time"},
		{"en", "America/Denver", "long", jul, "Mountain Daylight Time"},
		{"en", "America/Los_Angeles", "short", jul, "PDT"},
		{"en", "America/Los_Angeles", "short", jan, "PST"},

		// ── (gap) no generic-location format ("VVVV") yet ─────────────────────────────
		// When neither the zone nor its metazone answers a generic request, UTS 35 falls to the generic
		// location format, which needs CLDR exemplar cities and territory names we do not carry; a
		// per-zone standard name or the localized GMT offset answers instead.
		{"en", "Europe/London", "longGeneric", jan, "Greenwich Mean Time"},
		{"en", "Asia/Kolkata", "shortGeneric", jan, "GMT+5:30"},
	}
	for _, c := range cases {
		src := fmt.Sprintf(`(function(){
var p = new Intl.DateTimeFormat(%q, {timeZone:%q, timeZoneName:%q}).formatToParts(%s);
for (var i = 0; i < p.length; i++) if (p[i].type === "timeZoneName") return p[i].value;
return "<none>";})()`, c.locale, c.zone, c.style, c.at)
		if got := evalString(t, src); got != c.want {
			t.Errorf("%s %s %s at %s = %q, want %q", c.locale, c.zone, c.style, c.at, got, c.want)
		}
	}
}
