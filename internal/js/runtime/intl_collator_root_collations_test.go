package runtime

import "testing"

// CLDR defines the "emoji" and "eor" collations in ROOT, so every locale has them: Collator's
// [[LocaleData]][locale].co, AvailableCollations and CollationsOfLocale must agree on them.
// Expected values are node's (ICU): supportedValuesOf("collation") is
// compat,dict,emoji,eor,phonebk,phonetic,pinyin,searchjl,stroke,trad,unihan,zhuyin.
// Closes intl402/Collator/prototype/resolvedOptions/resolved-collation-unicode-extensions-and-options.js,
// whose third row needs an options collation that de supports so ResolveLocale's
// "supportedExtensionAddition is set to the empty String" branch is reached.
func TestRootCollationsAreAvailableEverywhere(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		// ── AvailableCollations ⇔ Collator, the pair test262 checks both ways ───────────────────
		{"A1 supportedValuesOf lists the root pair",
			`var c = Intl.supportedValuesOf("collation"); "" + c.includes("emoji") + "," + c.includes("eor")`, "true,true"},
		{"A2 every listed collation is accepted by Collator somewhere",
			`Intl.supportedValuesOf("collation").filter(function(co){
				return ["en","ar","de","es","hi","ko","ln","si","sv","zh"].every(function(loc){
					return new Intl.Collator(loc, {collation: co}).resolvedOptions().collation !== co })
			}).join(",")`, ""},
		// ── Collator ⇔ Intl.Locale.prototype.collations ─────────────────────────────────────────
		{"A3 getCollations and Collator agree",
			`new Intl.Locale("de").getCollations().filter(function(co){
				return new Intl.Collator("de", {collation: co}).resolvedOptions().collation !== co }).join(",")`, ""},

		// ── ResolveLocale: an option that OVERRIDES the extension clears the extension ──────────
		// The four rows of the test262 file, in its order.
		{"R1 unsupported option leaves the extension alone",
			`var r = new Intl.Collator("de-u-co-phonebk", {collation:"pinyin"}).resolvedOptions(); r.locale + "|" + r.collation`,
			"de-u-co-phonebk|phonebk"},
		{"R2 unsupported extension and unsupported option",
			`var r = new Intl.Collator("en-u-co-phonebk", {collation:"pinyin"}).resolvedOptions(); r.locale + "|" + r.collation`,
			"en|default"},
		{"R3 supported option overrides and drops the extension",
			`var r = new Intl.Collator("de-u-co-phonebk", {collation:"eor"}).resolvedOptions(); r.locale + "|" + r.collation`,
			"de|eor"},
		{"R4 an option equal to the extension keeps it",
			`var r = new Intl.Collator("de-u-co-phonebk", {collation:"phonebk"}).resolvedOptions(); r.locale + "|" + r.collation`,
			"de-u-co-phonebk|phonebk"},
		// The root pair reaches the -u- extension too, for a locale with no tailorings of its own.
		{"R5 a root collation through the extension",
			`var r = new Intl.Collator("en-u-co-eor").resolvedOptions(); r.locale + "|" + r.collation`,
			"en-u-co-eor|eor"},

		// ── what must not change ────────────────────────────────────────────────────────────────
		{"N1 standard and search are never selectable",
			`var c = Intl.supportedValuesOf("collation"); "" + c.includes("standard") + "," + c.includes("search")`, "false,false"},
		{"N2 a tailoring we do not have is still dropped",
			`var r = new Intl.Collator("en-u-co-phonebk").resolvedOptions(); r.locale + "|" + r.collation`, "en|default"},
		{"N3 usage:search still selects no collation",
			`var r = new Intl.Collator("de-u-co-phonebk", {usage:"search"}).resolvedOptions(); r.locale + "|" + r.collation`,
			"de|default"},
		{"N4 getCollations for a bare locale is the root pair",
			`new Intl.Locale("en").getCollations().join(",")`, "emoji,eor"},
	})
}
