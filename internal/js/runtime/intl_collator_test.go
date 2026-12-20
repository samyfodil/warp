package runtime

import "testing"

// ResolveLocale may only put a Unicode extension key into resolvedOptions().locale when the
// implementation actually applied it ("en-US-u-co-invalid" must not survive).
func TestCollatorDropsUnsupportedCollation(t *testing.T) {
	cases := []struct{ src, want string }{
		{`new Intl.Collator("en-US-u-co-invalid").resolvedOptions().locale`, "en-US"},
		{`new Intl.Collator("en-US-u-co-invalid").resolvedOptions().collation`, "default"},
		{`new Intl.Collator("en-US-u-co-standard").resolvedOptions().locale`, "en-US"},
		{`new Intl.Collator("en-US-u-co-search").resolvedOptions().locale`, "en-US"},
		{`new Intl.Collator("en-US-u-co-phonebk").resolvedOptions().collation`, "default"}, // no en tailoring
		// de HAS a phonebk tailoring in the CLDR data we ship, so it is honored and reflected.
		{`new Intl.Collator("de-DE-u-co-phonebk").resolvedOptions().collation`, "phonebk"},
		// ICU's collation tree has de and de_AT but no de_DE, so V8's Collator resolves de-DE as de.
		{`new Intl.Collator("de-DE-u-co-phonebk").resolvedOptions().locale`, "de-u-co-phonebk"},
		// An unsupported collation OPTION falls back to the extension, not to the option.
		{`new Intl.Collator("de-u-co-phonebk",{collation:"pinyin"}).resolvedOptions().collation`, "phonebk"},
		{`new Intl.Collator("en-u-co-phonebk",{collation:"pinyin"}).resolvedOptions().collation`, "default"},
		// usage "search" never reports a collation.
		{`new Intl.Collator("de-DE-u-co-phonebk",{usage:"search"}).resolvedOptions().collation`, "default"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}

// ignorePunctuation makes punctuation and spaces ignorable and leaves letters ordered; Thai turns it
// on by default. Expectations are node 26's.
func TestCollatorIgnorePunctuationKeepsLetterOrder(t *testing.T) {
	cases := []struct{ src, want string }{
		{`String(new Intl.Collator("en",{ignorePunctuation:true}).compare("a","b"))`, "-1"},
		{`String(new Intl.Collator("en",{ignorePunctuation:true}).compare("a b","ab"))`, "0"},
		{`String(new Intl.Collator("en",{ignorePunctuation:true}).compare("a-b","ab"))`, "0"},
		{`String(new Intl.Collator("th").compare("ก","ข"))`, "-1"},
		{`["c","a","b"].sort(new Intl.Collator("th").compare).join()`, "a,b,c"},
		{`String("a".localeCompare("b","th"))`, "-1"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}

// usage:"search" must use the locale's CLDR search collation, which for German equates ä/ö/ü/ß with
// ae/oe/ue/ss — so "AE" sorts BEFORE "Ä" under search and after it under sort
// (intl402/Collator/usage-de.js). A locale with no search tailoring keeps its sort order.
func TestCollatorSearchUsesGermanSearchCollation(t *testing.T) {
	cases := []struct{ src, want string }{
		{`["AE","Ä"].sort(new Intl.Collator("de",{usage:"sort"}).compare).join()`, "Ä,AE"},
		{`["AE","Ä"].sort(new Intl.Collator("de",{usage:"search"}).compare).join()`, "AE,Ä"},
		{`["AE","Ä"].sort(new Intl.Collator("de-AT",{usage:"search"}).compare).join()`, "AE,Ä"},
		{`String(new Intl.Collator("de",{usage:"search"}).compare("oe","ö"))`, "-1"},
		{`String(new Intl.Collator("en",{usage:"search"}).compare("AE","Ä"))`, "1"}, // no en tailoring
		{`new Intl.Collator("de",{usage:"search"}).resolvedOptions().locale`, "de"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}
