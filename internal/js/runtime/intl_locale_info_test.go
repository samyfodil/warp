package runtime

import (
	"strings"
	"testing"
)

// A -u- keyword written with no type is the CANONICAL spelling of one written "-true" ("de-u-kf-true"
// and "de-u-kf" are the same tag), and UnicodeExtensionValue reads the substring after the key — which
// there is the EMPTY STRING. So the resolved getters must report "", not "true" and not undefined; an
// ABSENT keyword is the only one that reads back as undefined.
func TestLocaleBareKeywordResolvesToEmptyString(t *testing.T) {
	cases := []struct{ src, want string }{
		{`String(new Intl.Locale("de-u-kf-true").caseFirst)`, ""},
		{`String(new Intl.Locale("de-u-kf").caseFirst)`, ""},
		{`String(new Intl.Locale("de-u-ca").calendar)`, ""},
		{`String(new Intl.Locale("de-u-co").collation)`, ""},
		{`String(new Intl.Locale("de-u-nu").numberingSystem)`, ""},
		// an absent keyword is still undefined — presence, not emptiness, decides
		{`String(new Intl.Locale("de").caseFirst)`, "undefined"},
		{`String(new Intl.Locale("de").calendar)`, "undefined"},
		// the tag itself is unchanged: "true" was already elided when composing
		{`new Intl.Locale("de-u-kf-true").toString()`, "de-u-kf"},
		// and "kn" still reads as the boolean it requests
		{`String(new Intl.Locale("de-u-kn-true").numeric)`, "true"},
		{`String(new Intl.Locale("de-u-kn").numeric)`, "true"},
		{`String(new Intl.Locale("de-u-kn-false").numeric)`, "false"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}

// Intl.Locale.prototype.firstDayOfWeek is the "fw" relevant extension key: the option is ToString'd,
// then WeekdayToString maps the weekday NUMBERS onto the -u-fw- type spelling, and whatever comes out
// must be a well-formed `type` (so "primidi" is a legal first day and "mo" is a RangeError).
func TestLocaleFirstDayOfWeek(t *testing.T) {
	cases := []struct{ src, want string }{
		{`new Intl.Locale("en-u-fw-mon").firstDayOfWeek`, "mon"},
		{`new Intl.Locale("en-u-fw-SUN").firstDayOfWeek`, "sun"},
		{`String(new Intl.Locale("en").firstDayOfWeek)`, "undefined"},
		// "0" and "7" both spell Sunday; a Number option is ToString'd first
		{`new Intl.Locale("en", {firstDayOfWeek: 0}).toString()`, "en-u-fw-sun"},
		{`new Intl.Locale("en", {firstDayOfWeek: "7"}).toString()`, "en-u-fw-sun"},
		{`new Intl.Locale("en", {firstDayOfWeek: 3}).firstDayOfWeek`, "wed"},
		// the option overrides a -u-fw- already in the tag
		{`new Intl.Locale("en-u-fw-WED", {firstDayOfWeek: "fri"}).toString()`, "en-u-fw-fri"},
		// a non-weekday `type` is passed through untouched; ToString(true) is "true", which
		// canonicalizes away to the bare key
		{`new Intl.Locale("en", {firstDayOfWeek: "frank-yung-fong-tang"}).toString()`, "en-u-fw-frank-yung-fong-tang"},
		{`new Intl.Locale("en", {firstDayOfWeek: true}).toString()`, "en-u-fw"},
		{`new Intl.Locale("en", {firstDayOfWeek: null}).toString()`, "en-u-fw-null"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
	// A value that is not a well-formed `type` after WeekdayToString is a RangeError.
	for _, bad := range []string{`""`, `"m"`, `"mo"`, `"longerThan8Chars"`} {
		src := `(function(){try{new Intl.Locale("en",{firstDayOfWeek:` + bad + `})}catch(e){return e.constructor.name}return "none"})()`
		if got := evalString(t, src); got != "RangeError" {
			t.Errorf("firstDayOfWeek %s = %q, want RangeError", bad, got)
		}
	}
	// It is read between "collation" and "hourCycle" — an option bag whose getters throw in turn
	// pins the order.
	order := `(function(){var seen=[];var o={};["language","script","region","variants","calendar",` +
		`"collation","firstDayOfWeek","hourCycle","caseFirst","numeric","numberingSystem"].forEach(function(k){` +
		`Object.defineProperty(o,k,{get:function(){seen.push(k);return undefined}})});` +
		`new Intl.Locale("en",o);return seen.join(",")})()`
	want := "language,script,region,variants,calendar,collation,firstDayOfWeek,hourCycle,caseFirst,numeric,numberingSystem"
	if got := evalString(t, order); got != want {
		t.Errorf("option read order = %q, want %q", got, want)
	}
}

// The seven Intl.Locale info methods. Each is CreateArrayFromListOrRestricted, so the locale's own
// relevant -u- keyword REPLACES the list rather than merely leading it.
func TestLocaleInfoMethods(t *testing.T) {
	cases := []struct{ src, want string }{
		{`JSON.stringify(new Intl.Locale("en").getCalendars())`, `["gregory"]`},
		{`JSON.stringify(new Intl.Locale("en-u-ca-chinese").getCalendars())`, `["chinese"]`},
		{`JSON.stringify(new Intl.Locale("en").getHourCycles())`, `["h12"]`},
		{`JSON.stringify(new Intl.Locale("en-u-hc-h23").getHourCycles())`, `["h23"]`},
		{`JSON.stringify(new Intl.Locale("en").getNumberingSystems())`, `["latn"]`},
		{`JSON.stringify(new Intl.Locale("en-u-nu-arab").getNumberingSystems())`, `["arab"]`},
		// the root collations, plus the tailorings x/text ships for the locale (de has phonebook,
		// and "de-DE" reaches it through the same truncation walk BestAvailableLocale uses)
		{`JSON.stringify(new Intl.Locale("en").getCollations())`, `["emoji","eor"]`},
		{`JSON.stringify(new Intl.Locale("de-DE").getCollations())`, `["emoji","eor","phonebk"]`},
		{`JSON.stringify(new Intl.Locale("de-u-co-phonebk").getCollations())`, `["phonebk"]`},
		// direction comes from the locale's script — inferred by Add Likely Subtags when absent
		{`JSON.stringify(new Intl.Locale("en").getTextInfo())`, `{"direction":"ltr"}`},
		{`JSON.stringify(new Intl.Locale("ar").getTextInfo())`, `{"direction":"rtl"}`},
		{`JSON.stringify(new Intl.Locale("he-IL").getTextInfo())`, `{"direction":"rtl"}`},
		{`JSON.stringify(new Intl.Locale("ur-Latn-PK").getTextInfo())`, `{"direction":"ltr"}`},
		// [[FirstDayOfWeek]] overrides [[FirstDay]] (en's region is US: Sunday) — but only when it
		// names a weekday
		{`JSON.stringify(new Intl.Locale("en").getWeekInfo())`, `{"firstDay":7,"weekend":[6,7]}`},
		{`JSON.stringify(new Intl.Locale("en-u-fw-wed").getWeekInfo())`, `{"firstDay":3,"weekend":[6,7]}`},
		{`JSON.stringify(new Intl.Locale("en-u-fw-mon").getWeekInfo())`, `{"firstDay":1,"weekend":[6,7]}`},
		{`JSON.stringify(new Intl.Locale("en-GB-u-fw-sun").getWeekInfo())`, `{"firstDay":7,"weekend":[6,7]}`},
		{`JSON.stringify(new Intl.Locale("en-u-fw-primidi").getWeekInfo())`, `{"firstDay":7,"weekend":[6,7]}`},
		// TimeZonesOfLocale is only defined for a locale that HAS a region
		{`String(new Intl.Locale("en").getTimeZones())`, "undefined"},
		{`String(new Intl.Locale("en-Latn").getTimeZones())`, "undefined"},
		{`String(Array.isArray(new Intl.Locale("en-US").getTimeZones()))`, "true"},
		// …and its result is a non-empty list of identifiers in code-unit order
		{`String(new Intl.Locale("en-US").getTimeZones().length > 0)`, "true"},
		{`(function(){var z=new Intl.Locale("en-US").getTimeZones();return String(z.join()===z.slice().sort().join())})()`, "true"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
	// Every one of them is a branded method: a non-Locale `this` is a TypeError, and the property is
	// a writable/non-enumerable/configurable data property named after itself.
	for _, m := range []string{"getCalendars", "getCollations", "getHourCycles", "getNumberingSystems",
		"getTextInfo", "getTimeZones", "getWeekInfo"} {
		src := `(function(){try{Intl.Locale.prototype.` + m + `.call({})}catch(e){return e.constructor.name}return "none"})()`
		if got := evalString(t, src); got != "TypeError" {
			t.Errorf("%s.call({}) = %q, want TypeError", m, got)
		}
		src = `Intl.Locale.prototype.` + m + `.name + "/" + Intl.Locale.prototype.` + m + `.length + "/" +
			JSON.stringify(Object.getOwnPropertyDescriptor(Intl.Locale.prototype,"` + m + `").enumerable)`
		if got := evalString(t, src); got != m+"/0/false" {
			t.Errorf("%s shape = %q, want %q", m, got, m+"/0/false")
		}
	}
}

// The per-locale answers are the ones the formatters themselves commit to — a getHourCycles that
// disagrees with what DateTimeFormat formats, or a getNumberingSystems that disagrees with the
// numbering system NumberFormat and DateTimeFormat resolve, is a bug.
func TestLocaleInfoAgreesWithTheFormatters(t *testing.T) {
	want, _, _ := dtfLocaleHourCycles("en")
	if got := evalString(t, `new Intl.DateTimeFormat("en",{hour:"numeric"}).resolvedOptions().hourCycle`); got != want {
		t.Errorf("DateTimeFormat default hourCycle = %q, want %q (getHourCycles reports it)", got, want)
	}
	// Each locale's CLDR defaultNumberingSystem, as node 26.15 (CLDR 48) resolves it.
	for tag, nu := range map[string]string{"en": "latn", "ar": "latn", "ar-EG": "arab", "ar-SA": "arab", "fa": "arabext", "hi": "latn",
		"bn": "beng", "mr": "deva", "ne": "deva", "ur-IN": "arabext", "ps": "arabext", "my": "mymr"} {
		src := `(t => { const ns = new Intl.Locale(t).getNumberingSystems(); return [ns.length, ns[0],
			new Intl.NumberFormat(t).resolvedOptions().numberingSystem,
			new Intl.DateTimeFormat(t).resolvedOptions().numberingSystem,
			new Intl.RelativeTimeFormat(t).resolvedOptions().numberingSystem,
			new Intl.DurationFormat(t).resolvedOptions().numberingSystem].join("/") })("` + tag + `")`
		if want := "1/" + strings.Repeat(nu+"/", 4) + nu; evalString(t, src) != want {
			t.Errorf("%s: getNumberingSystems/NumberFormat/DateTimeFormat/RelativeTimeFormat/DurationFormat = %q, want %q", tag, evalString(t, src), want)
		}
	}
}
