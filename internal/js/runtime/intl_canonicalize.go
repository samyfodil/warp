package runtime

import (
	"sort"
	"strings"

	"golang.org/x/text/language"
)

// CanonicalizeUnicodeLocaleId (ECMA-402) with CLDR alias replacement, on top of the structural parse in
// intl_locale.go:
//
//   - base language_id: golang.org/x/text/language with All canonicalization MINUS SuppressScript
//     (ECMA-402 keeps a redundant script, en-Latn-US stays), covering legacy/grandfathered/deprecated/
//     macrolanguage aliases (cmn→zh, ji→yi, de-DD→de-DE, i-klingon→tlh);
//   - -u- keyword type values: the generated CLDR bcp47 alias tables (cldrTypeAliases).
//
// x/text mangles the -u-/-t- extensions (it drops the type value), so they are handled here and
// x/text only sees the base language_id.

// baseCanon canonicalizes a language_id the ECMA-402 way: x/text's aliases WITHOUT SuppressScript.
var baseCanon = language.All &^ language.SuppressScript

// canonicalizeLangTag returns the canonical form of a BCP-47 tag and whether it is structurally valid
// (IsStructurallyValidLanguageTag). A well-formed tag with unregistered subtags is still valid.
func canonicalizeLangTag(tag string) (canon string, ok bool) {
	l, valid := canonicalizeUnicodeLocale(tag)
	if !valid {
		// A tag failing the unicode_locale_id structural parse is invalid → RangeError. IRREGULAR
		// grandfathered tags (i-klingon, en-GB-oed) are invalid; REGULAR ones (art-lojban, zh-guoyu)
		// are handled via applyComplexLangAlias.
		return "", false
	}
	l.canonicalizeAliases()
	return l.compose(), true
}

// canonicalizeAliases is the CLDR alias-replacement half of CanonicalizeUnicodeLocaleId, applied to an
// already parsed locale. Intl.Locale runs it AGAIN after ApplyOptionsToTag and the -u- keyword options.
func (l *uLocale) canonicalizeAliases() {
	l.applyComplexLangAlias() // CLDR complex (multi-subtag) language aliases x/text misses (sgn-GR→gss)
	l.canonicalizeBase()      // language/script/region aliases + case via x/text
	l.canonicalizeVariants()  // variant aliases (heploc→alalc97) then re-sort + dedup
	l.canonicalizeExtensions()
}

// applyComplexLangAlias applies a CLDR complex (multi-subtag) languageAlias: a key like "sgn-gr"
// (language+region) or "aa-saaho" (language+variant) replaces those subtags with a canonical language_id.
// Only the multi-subtag aliases live here; the simple language aliases (cmn→zh, ji→yi) are x/text's job.
func (l *uLocale) applyComplexLangAlias() {
	// language + region (e.g. sgn-GR → gss: the region is consumed by the replacement).
	if l.region != "" {
		if repl, ok := cldrComplexLangAlias()[l.lang+"-"+strings.ToLower(l.region)]; ok {
			l.setLanguageID(repl)
			l.region = ""
		}
	}
	// language + a variant (e.g. aa-saaho → ssy, art-lojban → jbo: the variant is consumed).
	for i := 0; i < len(l.variants); i++ {
		if repl, ok := cldrComplexLangAlias()[l.lang+"-"+l.variants[i]]; ok {
			l.setLanguageID(repl)
			l.variants = append(l.variants[:i:i], l.variants[i+1:]...)
			i--
		}
	}
}

// setLanguageID overwrites language/script/region from a CLDR replacement language_id (which may itself
// carry a script/region), keeping the existing variants.
func (l *uLocale) setLanguageID(id string) {
	l.lang, l.script, l.region = "", "", ""
	for _, sub := range strings.Split(id, "-") {
		switch {
		case l.lang == "":
			l.lang = strings.ToLower(sub)
		case l.script == "" && isScript(sub):
			l.script = titleCase(sub)
		case l.region == "" && isRegion(sub):
			l.region = strings.ToUpper(sub)
		}
	}
}

// canonicalizeVariants replaces each variant with its CLDR alias, then re-sorts and de-dups (the alias may
// collide with an existing variant or reorder the sequence).
func (l *uLocale) canonicalizeVariants() {
	if len(l.variants) == 0 {
		return
	}
	// A variant COMBINATION alias ("und-hepburn-heploc" → "und-alalc97") replaces a whole sorted run;
	// check it before the per-variant aliases, which would leave hepburn behind.
	if repl, ok := cldrComplexLangAlias()["und-"+strings.Join(l.variants, "-")]; ok {
		l.variants = nil
		for _, sub := range strings.Split(repl, "-") {
			if sub != "und" {
				l.variants = append(l.variants, sub)
			}
		}
	}
	seen := map[string]bool{}
	out := l.variants[:0]
	for _, v := range l.variants {
		if a, ok := cldrVariantAlias()[v]; ok {
			v = a
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	l.variants = out
	sort.Strings(l.variants)
}

// canonicalizeBase replaces the language/script/region with their CLDR-canonical forms (aliases, macro-
// language, case), leaving the (already-sorted) variants in place. Variants are excluded from the x/text
// round-trip because x/text canonicalizes only the language_id core.
func (l *uLocale) canonicalizeBase() {
	// A simple language alias (cnr→sr-ME, mo→ro) replaces the language, and adds the replacement's script/
	// region ONLY where the input has none (input subtags win: sh→sr-Latn but sh-Cyrl→sr-Cyrl). x/text's
	// alias data lags CLDR (misses cnr), so apply ours first; x/text then only normalizes case/macro.
	if repl, ok := cldrLangAlias()[l.lang]; ok {
		var rl, rs, rr string
		for _, sub := range strings.Split(repl, "-") {
			switch {
			case rl == "":
				rl = strings.ToLower(sub)
			case rs == "" && isScript(sub):
				rs = titleCase(sub)
			case rr == "" && isRegion(sub):
				rr = strings.ToUpper(sub)
			}
		}
		l.lang = rl
		if l.script == "" {
			l.script = rs
		}
		if l.region == "" {
			l.region = rr
		}
	}
	// A deprecated region (SU→RU, 810→RU, CS→RS) or script (Qaai→Zinh) canonicalizes via the CLDR
	// territory/script aliases — x/text does not apply these. A multi-valued territoryAlias is resolved
	// against this locale's own language/script (resolveTerritoryAlias), so hy-SU → hy-AM, not hy-RU.
	if l.region != "" {
		if r, ok := resolveTerritoryAlias(l.region, l.lang, l.script); ok {
			l.region = r
		}
	}
	if l.script != "" {
		if s, ok := cldrScriptAlias()[l.script]; ok {
			l.script = s
		}
	}
	// Canonicalize ONLY the language subtag via x/text; script/region are not round-tripped because
	// x/text drops subtags it does not recognize (de-RT → de). On a parse failure keep the language.
	// A language.ValueError (well-formed but unregistered) still returns `und`, so tolerating it would
	// rewrite "xx" to "und": only replace a subtag x/text RECOGNIZES.
	t, err := baseCanon.Parse(l.lang)
	if err != nil {
		return
	}
	s := t.String()
	if s == "" {
		return
	}
	for i, sub := range strings.Split(s, "-") { // take the language (and a script the alias adds if we have none)
		switch {
		case i == 0:
			l.lang = strings.ToLower(sub)
		case l.script == "" && isScript(sub):
			l.script = titleCase(sub)
		case l.region == "" && isRegion(sub):
			l.region = strings.ToUpper(sub)
		}
	}
}

// canonicalizeExtensions applies CLDR type-value aliases to each -u- keyword (calendar/collation/…)
// and to the -t- transformed extension. UTS 35 §3.2.1 canonicalizes the tlang exactly like the outer
// unicode_language_id — it is a language_id, so the same alias replacement applies to it (en-t-iw is
// en-t-he) — and replaces deprecated tvalue subtags with their preferred value.
func (l *uLocale) canonicalizeExtensions() {
	for i := range l.uKeys {
		l.uKeys[i].val = canonUType(l.uKeys[i].key, l.uKeys[i].val)
	}
	if l.tLang != nil {
		l.tLang.applyComplexLangAlias()
		l.tLang.canonicalizeBase()
		l.tLang.canonicalizeVariants()
	}
	for i := range l.tFields {
		l.tFields[i].val = canonTValue(l.tFields[i].key, l.tFields[i].val)
	}
}

// cldrTransformTypeAliases are the deprecated tvalue subtags of the CLDR bcp47 transform keys — the
// `alias` attributes of common/bcp47/transform*.xml. Almost every one of those aliases is an ICU
// transform id ("NFC", "Case-Fold", "Hex/Unicode") that is not a well-formed tvalue subtag at all and
// therefore can never appear in a language tag; m0's "Names" is the one that is.
var cldrTransformTypeAliases = map[string]map[string]string{
	"m0": {"names": "prprname"},
}

// canonTValue replaces a deprecated tvalue with its preferred value. A tvalue may be several subtags,
// each aliased independently.
func canonTValue(key, val string) string {
	m := cldrTransformTypeAliases[key]
	if m == nil {
		return val
	}
	if c, ok := m[val]; ok {
		return c
	}
	if !strings.Contains(val, "-") {
		return val
	}
	parts := strings.Split(val, "-")
	for i, p := range parts {
		if c, ok := m[p]; ok {
			parts[i] = c
		}
	}
	return strings.Join(parts, "-")
}

// canonUType canonicalizes a -u- keyword's type value: a whole-value alias wins (e.g. islamicc), else each
// hyphen-joined subtag is aliased independently (a multi-subtag type like a codepoint list stays as-is).
func canonUType(key, val string) string {
	// UTS 35 §3.2.1: a keyword type of "true" is REMOVED ("de-u-kf-true" is "de-u-kf"), so the getters
	// report the canonical value. A -t- tvalue keeps "true" (see canonTValue).
	if val == "" || val == "true" {
		return ""
	}
	// -u-sd- subdivision and -u-rg- region-override values canonicalize via the CLDR subdivision aliases
	// (they are subdivision ids), not the bcp47 keyword tables.
	if key == "sd" || key == "rg" {
		if a, ok := cldrSubdivisionAlias()[val]; ok {
			return a
		}
		return val
	}
	m := cldrTypeAliases()[key]
	if m == nil {
		return val
	}
	if c, ok := m[val]; ok {
		return c
	}
	if !strings.Contains(val, "-") {
		return val
	}
	parts := strings.Split(val, "-")
	for i, p := range parts {
		if c, ok := m[p]; ok {
			parts[i] = c
		}
	}
	return strings.Join(parts, "-")
}
