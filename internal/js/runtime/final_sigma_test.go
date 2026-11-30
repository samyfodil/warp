package runtime

import (
	"testing"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// GREEK CAPITAL LETTER SIGMA is the only language-insensitive CONDITIONAL mapping in
// SpecialCasing.txt. The discriminating case is a preceding character that is BOTH Cased and
// Case_Ignorable — U+0345 COMBINING GREEK YPOGEGRAMMENI: the Before-C scan must SKIP it as
// case-ignorable rather than accept it as the cased letter, so "ͅΣ" lowercases to
// "ͅσ" (plain sigma) and not "ͅς".
//
// Every other row here already passes through x/text/cases unchanged; they are kept so a future
// rewrite of lowerFullCase cannot regress the segmentation while fixing the sigma. The row marked
// "the fix" is the one that fails when lowerFullCase degrades to cases.Lower(Und).String — assert
// that explicitly below, so this test cannot pass with the fix removed.
func TestFinalSigmaLowercase(t *testing.T) {
	cases_ := []struct{ name, in, want string }{
		{"lone sigma", "Σ", "σ"},
		{"after cased letter", "AΣ", "aς"},
		{"after astral cased letter", "\U0001D4A2Σ", "\U0001D4A2ς"},
		{"after full stop (Case_Ignorable)", "A.Σ", "a.ς"},
		{"after soft hyphen (Cf)", "A­Σ", "a­ς"},
		{"after combining mark (Mn)", "A\U0001D242Σ", "a\U0001D242ς"},
		{"the fix: after U+0345 alone", "ͅΣ", "ͅσ"},
		{"after alpha then U+0345", "ᾼΣ", "ᾳς"},
		{"before cased letter", "AΣB", "aσb"},
		{"before astral cased letter", "AΣ\U0001D4A2", "aσ\U0001D4A2"},
		{"before full stop then cased", "AΣ.b", "aσ.b"},
		{"before soft hyphen then cased", "AΣ­B", "aσ­b"},
		{"before combining mark then cased", "AΣ\U0001D242B", "aσ\U0001D242b"},
		{"before U+0345 at end", "AΣͅ", "aςͅ"},
		{"before U+0345 then cased", "AΣͅΑ", "aσͅα"},
		{"two sigmas", "AΣΣA", "aσσa"},
		{"no sigma at all", "Aẞﬀ", "aßﬀ"},
	}
	for _, tc := range cases_ {
		if got := lowerFullCase(tc.in, language.Und); got != tc.want {
			t.Errorf("%s: lowerFullCase(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}

	// Ablation: the plain x/text answer must DIFFER on the discriminating row, so a regression that
	// drops the Final_Sigma decision cannot leave this test green.
	const discriminating = "ͅΣ"
	if cases.Lower(language.Und).String(discriminating) == "ͅσ" {
		t.Fatal("x/text now agrees on the U+0345 case — this test no longer discriminates; re-derive it")
	}
}
