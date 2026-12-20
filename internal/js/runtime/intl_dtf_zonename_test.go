package runtime

import (
	"fmt"
	"testing"
)

// Time-zone names follow ICU's TimeZoneFormat (intl_icu_tz.go): specific names with no fallback to
// standard, the localized GMT format, generic names with UTS 35 Type Fallback, partial and generic
// location names. Every expectation below is Node 26's (ICU 78.3).
func TestDateTimeFormatZoneNames(t *testing.T) {
	const lrm = string(rune(0x200e))
	const jan = "Date.UTC(2026,0,15,12,0)"
	const jul = "Date.UTC(2026,6,15,12,0)"
	cases := []struct{ locale, zone, style, at, want string }{
		// Type Fallback: a zone with no daylight time within 184 days takes the metazone's standard
		// name for a generic request (Phoenix vs Denver, both America_Mountain).
		{"en", "America/Phoenix", "longGeneric", jan, "Mountain Standard Time"},
		{"en", "America/Denver", "longGeneric", jan, "Mountain Time"},
		{"en", "America/Phoenix", "shortGeneric", jan, "MST"},
		{"en", "America/Denver", "shortGeneric", jan, "MT"},
		{"en", "Asia/Tokyo", "longGeneric", jan, "Japan Standard Time"},
		{"de", "Asia/Tokyo", "longGeneric", jan, "Japanische Normalzeit"},
		{"ja", "Asia/Tokyo", "longGeneric", jan, "日本標準時"},
		{"fr", "Asia/Tokyo", "longGeneric", jan, "heure normale du Japon"},
		{"ru", "Asia/Tokyo", "longGeneric", jan, "Япония, стандартное время"},
		{"en", "Asia/Shanghai", "longGeneric", jan, "China Standard Time"},
		{"en", "America/Sao_Paulo", "longGeneric", jan, "Brasilia Standard Time"},
		{"en", "Asia/Riyadh", "longGeneric", jan, "Arabian Standard Time"},
		{"en", "Asia/Kolkata", "longGeneric", jan, "India Standard Time"},
		{"en", "Asia/Dubai", "longGeneric", jan, "Gulf Standard Time"},
		{"en", "Africa/Nairobi", "longGeneric", jan, "East Africa Time"},
		{"en", "Asia/Bangkok", "longGeneric", jan, "Indochina Time"},
		{"en", "Asia/Jakarta", "longGeneric", jan, "Western Indonesia Time"},
		{"en", "America/Los_Angeles", "longGeneric", jan, "Pacific Time"},
		{"en", "America/Los_Angeles", "longGeneric", jul, "Pacific Time"},
		{"en", "America/New_York", "longGeneric", jan, "Eastern Time"},
		{"de", "Europe/Berlin", "longGeneric", jan, "Mitteleuropäische Zeit"},
		{"en", "Europe/Paris", "longGeneric", jan, "Central European Time"},
		{"en", "Australia/Sydney", "longGeneric", jan, "Australian Eastern Time"},
		{"en", "Australia/Sydney", "longGeneric", jul, "Australian Eastern Time"},

		// Specific names.
		{"en", "Asia/Tokyo", "long", jan, "Japan Standard Time"},
		{"en", "America/Phoenix", "long", jan, "Mountain Standard Time"},
		{"en", "America/Denver", "long", jul, "Mountain Daylight Time"},
		{"en", "America/Los_Angeles", "short", jul, "PDT"},
		{"en", "America/Los_Angeles", "short", jan, "PST"},
		{"ko", "Asia/Seoul", "short", jan, "GMT+9"},
		{"en", "Pacific/Apia", "long", jan, "Samoa Standard Time"},
		{"en", "Europe/Simferopol", "long", jan, "Moscow Standard Time"},
		{"en", "America/Nuuk", "long", jan, "Greenland Standard Time"},
		{"en", "Asia/Calcutta", "long", jan, "India Standard Time"},

		// Europe/London: metazone GMT has no daylight or generic name, so summer's short name is the
		// localized GMT and the generic name is the region's location name; en-GB names BST itself.
		{"en", "Europe/London", "longGeneric", jan, "United Kingdom Time"},
		{"en", "Europe/London", "shortGeneric", jul, "United Kingdom Time"},
		{"en", "Europe/London", "short", jul, "GMT+1"},
		{"en", "Europe/London", "short", jan, "GMT"},
		{"en", "Europe/London", "long", jul, "British Summer Time"},
		{"en-GB", "Europe/London", "short", jul, "BST"},
		{"fr", "Europe/London", "longGeneric", jan, "heure : Royaume-Uni"},

		// Generic location ("Los Angeles Time") and partial location ("São Paulo (Ortszeit)").
		{"en", "Asia/Kolkata", "shortGeneric", jan, "India Time"},
		{"en", "America/Indiana/Knox", "longGeneric", jan, "Central Time"},
		{"en", "America/Boise", "shortGeneric", jan, "MT"},
		{"en", "Australia/Broken_Hill", "longGeneric", jan, "Australian Central Time"},
		{"en-GB", "America/Los_Angeles", "shortGeneric", jan, "Los Angeles Time"},
		{"de", "America/Sao_Paulo", "shortGeneric", jan, "São Paulo (Ortszeit)"},
		{"en", "Asia/Urumqi", "longGeneric", jan, "Ürümqi Time"},
		{"zh", "Asia/Shanghai", "shortGeneric", jan, "中国时间"},
		{"en", "Antarctica/Troll", "longGeneric", jan, "Troll Station Time"},

		// tzdata gives Casablanca and Dublin negative daylight saving time; ICU's rearguard form reads
		// Casablanca's +01 as standard time and Dublin's summer as its daylight time.
		{"en", "Africa/Casablanca", "long", jan, "GMT+01:00"},
		{"en", "Africa/Casablanca", "long", jul, "GMT+01:00"},
		{"en", "Europe/Dublin", "long", jan, "Greenwich Mean Time"},
		{"en", "Europe/Dublin", "long", jul, "Irish Standard Time"},
		{"en", "Antarctica/Troll", "long", jul, "GMT+02:00"},

		// Localized GMT, in the locale's digits; UTC aliases and offset zones.
		{"ar-EG", "Asia/Kolkata", "shortOffset", jan, "غرينتش+٥:٣٠"},
		{"hi-u-nu-deva", "Asia/Kolkata", "short", jan, "IST"},
		{"fa", "Asia/Tehran", "longOffset", jan, lrm + "+۰۳:۳۰ گرینویچ"},
		{"en", "Etc/GMT+5", "long", jan, "GMT-05:00"},
		{"en", "Etc/GMT+5", "shortGeneric", jan, "GMT-5"},
		{"en", "UTC", "short", jan, "UTC"},
		{"en", "UTC", "long", jan, "Coordinated Universal Time"},
		{"en", "UTC", "longGeneric", jan, "GMT+00:00"},
		{"en", "Etc/GMT", "shortOffset", jan, "GMT+0"},
		{"fr", "UTC", "long", jan, "temps universel coordonné"},
		{"en", "+05:30", "long", jan, "GMT+05:30"},
		{"en", "-03:00", "shortGeneric", jan, "GMT-3"},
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

// Intl.Locale.prototype.getTimeZones is ICU's canonical zones of the region, as Node 26 reports them.
func TestLocaleGetTimeZonesByRegion(t *testing.T) {
	cases := []struct{ locale, want string }{
		{"en-IN", `["Asia/Calcutta"]`},
		{"pt-PT", `["Atlantic/Azores","Atlantic/Madeira","Europe/Lisbon"]`},
		{"en-UA", `["Europe/Kiev","Europe/Simferopol"]`},
		{"en-419", `[]`},
		{"en-AQ", `["Antarctica/Casey","Antarctica/Davis","Antarctica/DumontDUrville","Antarctica/Mawson","Antarctica/McMurdo","Antarctica/Palmer","Antarctica/Rothera","Antarctica/Syowa","Antarctica/Troll","Antarctica/Vostok"]`},
		{"und-US", `["America/Adak","America/Anchorage","America/Boise","America/Chicago","America/Denver","America/Detroit","America/Indiana/Knox","America/Indiana/Marengo","America/Indiana/Petersburg","America/Indiana/Tell_City","America/Indiana/Vevay","America/Indiana/Vincennes","America/Indiana/Winamac","America/Indianapolis","America/Juneau","America/Kentucky/Monticello","America/Los_Angeles","America/Louisville","America/Menominee","America/Metlakatla","America/New_York","America/Nome","America/North_Dakota/Beulah","America/North_Dakota/Center","America/North_Dakota/New_Salem","America/Phoenix","America/Sitka","America/Yakutat","Pacific/Honolulu"]`},
	}
	for _, c := range cases {
		if got := evalString(t, fmt.Sprintf(`JSON.stringify(new Intl.Locale(%q).getTimeZones())`, c.locale)); got != c.want {
			t.Errorf("%s getTimeZones() = %s, want %s", c.locale, got, c.want)
		}
	}
	// 001's are the zones of no region, without Etc/Unknown.
	const world = `var z = new Intl.Locale("und-001").getTimeZones(); [z.includes("Etc/Unknown"), z.includes("Etc/GMT+5"), z.includes("Etc/UTC")].join()`
	if got := evalString(t, world); got != "false,true,true" {
		t.Errorf("und-001 getTimeZones() has Etc/Unknown, Etc/GMT+5, Etc/UTC = %s, want false,true,true", got)
	}
}
