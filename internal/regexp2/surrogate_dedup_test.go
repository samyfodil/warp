package regexp2

import "testing"

// Two sets, or two literal strings, that differ only in surrogate code units are distinct entries
// of the compiled program's tables. Both tables deduplicated through a key that spelled every
// surrogate as U+FFFD, so the second of /(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/'s sets ran as the
// first, and the pattern never matched a lone low surrogate (util.inspect's escape test).
func TestSurrogateSetsAndStringsStayDistinct(t *testing.T) {
	for _, c := range []struct {
		pat  string
		in   []rune
		want bool
	}{
		{`(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]`, []rune{0xDC00}, true},
		{`(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]`, []rune{0xD800, 0xDC00}, false},
		{`[\uD800-\uDBFF][\uDC00-\uDFFF]`, []rune{0xD800, 0xDC00}, true},
		{`[\uD800-\uDBFF]x[\uDC00-\uDFFF]`, []rune{0xDBFF, 'x', 0xDFFF}, true},
		{`\uD800\uD801y|\uDC00\uDC01z`, []rune{0xDC00, 0xDC01, 'z'}, true},
		{`\uD800\uD801y|\uDC00\uDC01z`, []rune{0xDC00, 0xDC01, 'y'}, false},
	} {
		re, err := Compile(c.pat, ECMAScript)
		if err != nil {
			t.Fatal(err)
		}
		m, err := re.FindRunesMatch(c.in)
		if err != nil {
			t.Fatal(err)
		}
		if got := m != nil; got != c.want {
			t.Errorf("/%s/ on %U: matched %v, want %v", c.pat, c.in, got, c.want)
		}
	}
}
