package runtime

// UTS 35 §4.3 Likely Subtags: Add Likely Subtags (maximize) and Remove Likely Subtags (minimize),
// over the generated cldrLikelySubtags table (gen/cldr). ECMA-402 exposes them as
// Intl.Locale.prototype.maximize / minimize, and CanonicalizeUnicodeLocaleId needs maximize to pick a
// replacement out of a multi-valued territoryAlias.

import "strings"

// likelyKey builds a lookup key in the table's own spelling: lowercase language, title-case script,
// upper-case region, joined by "-", with empty fields omitted. An empty language is written "und".
func likelyKey(lang, script, region string) string {
	if lang == "" {
		lang = "und"
	}
	key := lang
	if script != "" {
		key += "-" + script
	}
	if region != "" {
		key += "-" + region
	}
	return key
}

// supplementalRegion is ICU's ulocimp_getRegionForSupplementalData with inferRegion: the region the
// CLDR supplemental tables (timeData, calendarPreferenceData) are read for. That is the -u-rg-
// keyword's region, else the region subtag, else the -u-sd- keyword's, else the likely region
// ("de" → DE, "uz-Arab" → AF), else "001". lang is the tag's language subtag.
func supplementalRegion(tag string) (lang, region string) {
	subs := strings.Split(strings.ToLower(tag), "-")
	lang = subs[0]
	script, rg, sd := "", "", ""
	i := 1
	for ; i < len(subs) && len(subs[i]) > 1; i++ {
		switch s := subs[i]; {
		case len(s) == 4 && s[0] >= 'a' && script == "" && region == "":
			script = strings.ToUpper(s[:1]) + s[1:]
		case region == "" && (len(s) == 2 || len(s) == 3 && s[0] >= '0' && s[0] <= '9'):
			region = strings.ToUpper(s)
		}
	}
	for ; i < len(subs) && subs[i] != "x"; i++ {
		if subs[i] != "u" {
			continue
		}
		for i++; i+1 < len(subs) && len(subs[i]) > 1; i++ {
			switch subs[i] {
			case "rg":
				rg = subdivisionRegion(subs[i+1])
			case "sd":
				sd = subdivisionRegion(subs[i+1])
			}
		}
		break
	}
	switch {
	case rg != "":
		return lang, rg
	case region != "":
		return lang, region
	case sd != "":
		return lang, sd
	}
	if _, _, r, ok := addLikelySubtags(lang, script, ""); ok && r != "" {
		return lang, r
	}
	return lang, "001"
}

// subdivisionRegion is the region of a -u-rg-/-u-sd- value (a unicode_subdivision_id: "gbzzzz",
// "gbsct") as ICU's GetRegionFromKey reads it: three to six characters whose first two are
// letters naming a region ICU knows (no subdivision starts with a numeric region), else "".
func subdivisionRegion(v string) string {
	if len(v) < 3 || len(v) > 6 || !isAlphaStr(v[:2]) {
		return ""
	}
	r := strings.ToUpper(v[:2])
	if i := int(r[0]-'A')*26 + int(r[1]-'A'); icuValidRegions[i/32]&(1<<(i%32)) == 0 {
		return ""
	}
	return r
}

// icuValidRegions is ICU's RegionValidateMap (icu4c common/loclikely.cpp): one bit per two-letter
// region code, AA through ZZ, set for the codes ICU's region data knows.
var icuValidRegions = [22]uint32{
	0xeedf597c, 0xdeddbdef, 0x15943f3f, 0x0e00d580,
	0xb0095c00, 0x0015fb9f, 0x781c068d, 0x0340400f,
	0xf42b1d00, 0xfd4f8141, 0x25d7fffc, 0x0100084b,
	0x538f3c40, 0x40000001, 0xfdf15100, 0x9fbb7ae7,
	0x0410419a, 0x00408557, 0x00004002, 0x00100001,
	0x00400408, 0x00000001,
}

// splitLikely splits a table value (always a full lang-Script-Region) into its three subtags.
func splitLikely(v string) (lang, script, region string) {
	parts := strings.Split(v, "-")
	if len(parts) != 3 {
		return "", "", ""
	}
	return parts[0], parts[1], parts[2]
}

// addLikelySubtags implements Add Likely Subtags for a (language, script, region) triple. It returns
// the maximized triple and whether the lookup succeeded — an unrecognised language yields ok=false, and
// the spec then leaves the locale untouched rather than inventing subtags.
//
// Search order per UTS 35: the most specific partial id first, then less specific, finally
// und-Script. Caller-supplied subtags win; the lookup only FILLS IN what is missing.
func addLikelySubtags(lang, script, region string) (string, string, string, bool) {
	if lang == "" {
		lang = "und"
	}
	// A key is only tried when the subtags it names are present: "en-Latn" before "en", and a language
	// with no entry and no script finds nothing rather than falling to the und row ("qzz" must not get Latn/US).
	var keys []string
	if script != "" && region != "" {
		keys = append(keys, likelyKey(lang, script, region))
	}
	if region != "" {
		keys = append(keys, likelyKey(lang, "", region))
	}
	if script != "" {
		keys = append(keys, likelyKey(lang, script, ""))
	}
	keys = append(keys, likelyKey(lang, "", ""))
	if script != "" {
		keys = append(keys, likelyKey("und", script, ""))
	}
	for _, key := range keys {
		v, ok := cldrLikelySubtags()[key]
		if !ok {
			continue
		}
		vl, vs, vr := splitLikely(v)
		if vl == "" {
			continue
		}
		if lang == "und" {
			lang = vl
		}
		if script == "" {
			script = vs
		}
		if region == "" {
			region = vr
		}
		return lang, script, region, true
	}
	return lang, script, region, false
}

// removeLikelySubtags implements Remove Likely Subtags: maximize, then return the SHORTEST of
// lang / lang-REGION / lang-Script that maximizes back to the same triple. A locale whose language
// cannot be maximized is returned unchanged (there is nothing to prove a subtag redundant against).
func removeLikelySubtags(lang, script, region string) (string, string, string) {
	maxLang, maxScript, maxRegion, ok := addLikelySubtags(lang, script, region)
	if !ok {
		return lang, script, region
	}
	for _, try := range [][3]string{
		{maxLang, "", ""},
		{maxLang, "", maxRegion},
		{maxLang, maxScript, ""},
	} {
		tl, ts, tr, tok := addLikelySubtags(try[0], try[1], try[2])
		if tok && tl == maxLang && ts == maxScript && tr == maxRegion {
			return try[0], try[1], try[2]
		}
	}
	return maxLang, maxScript, maxRegion
}

// maximize / minimize apply the two algorithms to a parsed locale in place. Only the language id is
// touched; variants and extensions ride along unchanged, as ECMA-402 requires.
func (l *uLocale) maximize() {
	lang, script, region, ok := addLikelySubtags(l.lang, l.script, l.region)
	if !ok {
		return
	}
	l.lang, l.script, l.region = lang, script, region
}

func (l *uLocale) minimize() {
	l.lang, l.script, l.region = removeLikelySubtags(l.lang, l.script, l.region)
}

// resolveTerritoryAlias returns the replacement region for a deprecated one, per UTS 35 §3.2.1:
// with a single replacement use it; with several, prefer the likely territory for this language (and
// script, when one is present), falling back to the first listed. `lang`/`script` are the locale's
// OWN subtags — the region being replaced must not feed back into its own resolution.
func resolveTerritoryAlias(region, lang, script string) (string, bool) {
	first, ok := cldrTerritoryAlias()[region]
	if !ok {
		return "", false
	}
	multi, isMulti := cldrTerritoryAliasMulti()[region]
	if !isMulti {
		return first, true
	}
	if _, _, likelyRegion, lok := addLikelySubtags(lang, script, ""); lok {
		for _, r := range multi {
			if r == likelyRegion {
				return r, true
			}
		}
	}
	return first, true
}
