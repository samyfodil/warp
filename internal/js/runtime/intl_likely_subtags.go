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
