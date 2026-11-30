package runtime

import "testing"

func TestAddLikelySubtags(t *testing.T) {
	for _, tc := range []struct{ lang, script, region, wl, ws, wr string }{
		{"en", "", "", "en", "Latn", "US"},
		{"en", "", "GB", "en", "Latn", "GB"},
		{"ja", "", "", "ja", "Jpan", "JP"},
		{"zh", "", "TW", "zh", "Hant", "TW"},
		{"zh", "Hant", "", "zh", "Hant", "TW"},
		{"sr", "", "", "sr", "Cyrl", "RS"},
		{"sr", "Latn", "", "sr", "Latn", "RS"},
		{"und", "Cyrl", "", "ru", "Cyrl", "RU"},
		{"und", "", "RU", "ru", "Cyrl", "RU"},
	} {
		gl, gs, gr, ok := addLikelySubtags(tc.lang, tc.script, tc.region)
		if !ok || gl != tc.wl || gs != tc.ws || gr != tc.wr {
			t.Errorf("addLikelySubtags(%q,%q,%q) = %q,%q,%q,%v; want %q,%q,%q,true",
				tc.lang, tc.script, tc.region, gl, gs, gr, ok, tc.wl, tc.ws, tc.wr)
		}
	}
	// An unregistered language has no table entry at any specificity: report failure rather than
	// inventing a script/region, so the caller leaves the locale alone.
	if _, _, _, ok := addLikelySubtags("qzz", "", ""); ok {
		t.Error("addLikelySubtags invented subtags for an unknown language")
	}
}

func TestRemoveLikelySubtags(t *testing.T) {
	for _, tc := range []struct{ lang, script, region, wl, ws, wr string }{
		{"en", "Latn", "US", "en", "", ""},
		{"en", "Latn", "GB", "en", "", "GB"},
		{"ja", "Jpan", "JP", "ja", "", ""},
		{"zh", "Hant", "TW", "zh", "", "TW"},
		{"zh", "Hans", "CN", "zh", "", ""},
		{"sr", "Latn", "RS", "sr", "Latn", ""},
	} {
		gl, gs, gr := removeLikelySubtags(tc.lang, tc.script, tc.region)
		if gl != tc.wl || gs != tc.ws || gr != tc.wr {
			t.Errorf("removeLikelySubtags(%q,%q,%q) = %q,%q,%q; want %q,%q,%q",
				tc.lang, tc.script, tc.region, gl, gs, gr, tc.wl, tc.ws, tc.wr)
		}
	}
}

// UTS 35 §3.2.1: a multi-valued territoryAlias picks the replacement that matches the likely territory
// for the language (and script), else the first listed. Single-valued ones are unaffected.
func TestResolveTerritoryAlias(t *testing.T) {
	for _, tc := range []struct {
		region, lang, script, want string
	}{
		{"SU", "ru", "", "RU"}, // likely region for ru is RU, which is in the list
		{"SU", "hy", "", "AM"}, // Armenian → AM, also in the list
		{"SU", "et", "", "EE"},
		{"SU", "lt", "", "LT"},
		{"SU", "en", "", "RU"}, // English's likely region (US) is not in the list → first
		{"AN", "nl", "", "CW"}, // multi-valued {CW SX BQ}; nl's likely region NL is absent → first
		{"CS", "sr", "", "RS"}, // {RS ME}; sr → RS
		{"DD", "de", "", "DE"}, // single-valued
		{"XX", "en", "", ""},   // not an alias at all
	} {
		got, ok := resolveTerritoryAlias(tc.region, tc.lang, tc.script)
		if tc.want == "" {
			if ok {
				t.Errorf("resolveTerritoryAlias(%q,%q,%q) = %q,true; want not-found", tc.region, tc.lang, tc.script, got)
			}
			continue
		}
		if !ok || got != tc.want {
			t.Errorf("resolveTerritoryAlias(%q,%q,%q) = %q,%v; want %q,true", tc.region, tc.lang, tc.script, got, ok, tc.want)
		}
	}
}
