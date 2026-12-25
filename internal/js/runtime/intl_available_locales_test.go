package runtime

import "testing"

// ECMA-402 LookupSupportedLocales keeps a requested locale only when BestAvailableLocale finds data
// for it, and LookupMatcher must agree: supportedLocalesOf and resolvedOptions classify a tag alike.
func TestIntlSupportedLocalesOfNeedsData(t *testing.T) {
	cases := []struct{ src, want string }{
		{`Intl.NumberFormat.supportedLocalesOf(["en-US","zxx"]).join("|")`, "en-US"},
		{`Intl.Collator.supportedLocalesOf(["de-DE","zxx"]).join("|")`, "de-DE"},
		{`Intl.NumberFormat.supportedLocalesOf(["zxx"]).length + ""`, "0"},
		// A locale with no data falls through to the default, in BOTH directions.
		{`new Intl.NumberFormat("zxx").resolvedOptions().locale`, "en-US"},
		{`new Intl.Collator("zxx").resolvedOptions().locale`, "en-US"},
		// ... and a later requested locale that DOES have data wins over an earlier one that doesn't.
		{`new Intl.NumberFormat(["zxx","de-DE"]).resolvedOptions().locale`, "de-DE"},
		{`Intl.NumberFormat.supportedLocalesOf(["zxx","de-DE"]).join("|")`, "de-DE"},
		// Locales we do have data for are unaffected, extensions and all.
		{`new Intl.NumberFormat("de-DE").resolvedOptions().locale`, "de-DE"},
		{`Intl.NumberFormat.supportedLocalesOf(["en-US-u-nu-latn"]).join("|")`, "en-US-u-nu-latn"},
		// EVERY constructor's supportedLocalesOf goes through the one predicate.
		{`Intl.ListFormat.supportedLocalesOf(["en-US","zxx"]).join("|")`, "en-US"},
		{`Intl.PluralRules.supportedLocalesOf(["zxx"]).length + ""`, "0"},
		{`Intl.DateTimeFormat.supportedLocalesOf(["zxx"]).length + ""`, "0"},
		{`Intl.RelativeTimeFormat.supportedLocalesOf(["zxx"]).length + ""`, "0"},
		{`Intl.DisplayNames.supportedLocalesOf(["zxx"]).length + ""`, "0"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
	for _, c := range []struct {
		svc       intlService
		tag, want string
	}{
		{intlAvailPlurals, "pt-BR", "pt"},
		{intlAvailNumbers, "de-DE", "de-DE"},
		{intlAvailCalendar, "ja-Jpan-JP", "ja"},
		{intlAvailCollation, "zxx-US", ""},
		{intlAvailAny, "de-x-foo", "de"},
	} {
		if got := c.svc.bestAvailableLocale(c.tag); got != c.want {
			t.Errorf("bestAvailableLocale(%d, %q) = %q, want %q", c.svc, c.tag, got, c.want)
		}
	}
}

// Each service resolves against the locales V8 builds from ICU's trees, and its data follows ICU's
// bundle chain. Expectations are node 26's (V8 14.6, ICU 78.3).
func TestIntlLocaleResolutionMatchesV8(t *testing.T) {
	cases := []struct{ src, want string }{
		{`new Intl.NumberFormat("ca-ES-valencia").resolvedOptions().locale`, "ca-ES"},
		{`new Intl.NumberFormat("en-US-u-va-posix-nu-arab").resolvedOptions().locale`, "en-US-u-nu-arab-va-posix"},
		{`new Intl.PluralRules("en-US-u-va-posix").resolvedOptions().locale`, "en-u-va-posix"},
		{`new Intl.PluralRules("pt-BR").resolvedOptions().locale`, "pt"},
		{`new Intl.Collator("de-AT").resolvedOptions().locale`, "de-AT"},
		{`new Intl.NumberFormat("zh-TW").resolvedOptions().locale`, "zh-TW"},
		{`Intl.getCanonicalLocales(["en-US-posix","de-1996-posix","nb","mo","nob","sh"]).join()`, "en-US-u-va-posix,de-1996-posix,nb,ro,sr-Latn"},
		{`Intl.ListFormat.supportedLocalesOf(["yi","ar-001","en-US-u-va-posix"]).join()`, "yi,ar-001,en-US-u-va-posix"},
		{`Intl.PluralRules.supportedLocalesOf(["pt-PT","pt-BR","sr-Latn-BA"]).join()`, "pt-PT,pt-BR,sr-Latn-BA"},
		// ars is ICU's alias of ar_SA, sd_IN of sd_Deva_IN (whose parent is root, not sd).
		{`new Intl.NumberFormat("ars").resolvedOptions().numberingSystem`, "arab"},
		{`new Intl.NumberFormat("sd-IN").resolvedOptions().numberingSystem`, "latn"},
		// pa_Arab's parent is root: no Gurmukhi names.
		{`new Intl.DisplayNames("pa-Arab",{type:"currency"}).of("JPY")`, "JPY"},
		{`new Intl.DisplayNames("vai-Latn",{type:"calendar"}).of("gregory")`, "gregorian"},
		{`new Intl.DisplayNames("vai-Latn",{type:"calendar",fallback:"none"}).of("gregory")+""`, "undefined"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}

func TestIntlErrorMessagesMatchV8(t *testing.T) {
	cases := []struct{ src, want string }{
		{`Intl.getCanonicalLocales("en-")`, "RangeError: Invalid language tag: en-"},
		{`Intl.getCanonicalLocales("EN-u-")`, "RangeError: Invalid language tag: en-u-"},
		{`Intl.getCanonicalLocales("EN-US-u-ca-x")`, "RangeError: Invalid language tag: en-us-u-ca-x"},
		{`(1).toLocaleString("en", null)`, "TypeError: Number.prototype.toLocaleString called on null or undefined"},
		{`(1n).toLocaleString("en", null)`, "TypeError: BigInt.prototype.toLocaleString called on null or undefined"},
		{`new Date(0).toLocaleDateString("en", null)`, "TypeError: Date.prototype.toLocaleDateString called on null or undefined"},
		{`"a".localeCompare("b", "en", null)`, "TypeError: String.prototype.localeCompare called on null or undefined"},
		{`new Intl.PluralRules("en", null)`, "TypeError: Intl.PluralRules called on null or undefined"},
		{`new Intl.ListFormat("en", 5)`, "TypeError: invalid_argument"},
		{`Intl.NumberFormat.supportedLocalesOf("en", null)`, "TypeError: Intl.NumberFormat.supportedLocalesOf called on null or undefined"},
		{`new Intl.Locale("")`, "RangeError: First argument to Intl.Locale constructor can't be empty or missing"},
		{`new Intl.Locale(5)`, "TypeError: First argument to Intl.Locale constructor can't be empty or missing"},
		{`new Intl.Locale("en", null)`, "TypeError: Intl.Locale called on null or undefined"},
		{`new Intl.Locale("en-")`, "RangeError: Incorrect locale information provided"},
		{`new Intl.Locale("en", {language: "abcd"})`, "RangeError: Incorrect locale information provided"},
		{`new Intl.Locale("en", {hourCycle: "h10"})`, "RangeError: Value h10 out of range for locale options property hourCycle"},
		{`new Intl.Locale("en", {calendar: "a"})`, "RangeError: Incorrect locale information provided"},
		{`new Intl.Locale("root")`, "RangeError: Incorrect locale information provided"},
		{`new Intl.DisplayNames("en", {})`, "TypeError: invalid_argument"},
		{`new Intl.DisplayNames("en", {type: "region"}).of("1")`, "RangeError: invalid_argument"},
	}
	for _, c := range cases {
		src := `(function(){ try { ` + c.src + `; return "no error" } catch (e) { return e.name + ": " + e.message } })()`
		if got := evalString(t, src); got != c.want {
			t.Errorf("%s threw %q, want %q", c.src, got, c.want)
		}
	}
}
