package token

import "testing"

// TestIsKeywordMatchesTable checks the IsKeyword switch against keywordTable for every entry. LET and
// STATIC carry Strict:true in the table, which only takes effect when futureKeyword is also true.
func TestIsKeywordMatchesTable(t *testing.T) {
	for literal, want := range keywordTable {
		var wantTok Token
		var wantStrict bool
		if want.futureKeyword {
			wantTok, wantStrict = KEYWORD, want.strict
		} else {
			wantTok, wantStrict = want.token, false
		}
		gotTok, gotStrict := IsKeyword(literal)
		if gotTok != wantTok || gotStrict != wantStrict {
			t.Errorf("IsKeyword(%q) = (%v, %v), want (%v, %v)", literal, gotTok, gotStrict, wantTok, wantStrict)
		}
	}
}

// TestIsKeywordRejectsNonKeywords sweeps a batch of ordinary identifiers (including some that are
// keywords in OTHER languages, or near-misses of real keywords) and confirms none of them are
// misclassified by the switch.
func TestIsKeywordRejectsNonKeywords(t *testing.T) {
	nonKeywords := []string{
		"", "a", "x", "foo", "bar", "console", "window", "document", "Array", "Object",
		"iff", "i", "va", "vars", "fo", "form", "new_", "_new", "tryy", "th1s", "els",
		"caseX", "voidx", "withh", "asyncx", "whilex", "breakx", "catchx", "throww",
		"returnx", "typeofx", "deletex", "switchx", "defaultx", "finallyx", "functionx",
		"continuex", "debuggerx", "instanceofx", "constx", "classx", "enumx", "exportx",
		"extendsx", "importx", "superx", "letx", "staticx", "awaitx", "yieldx", "falsex",
		"truex", "nullx", "IF", "In", "Do", "implements", "interface", "package",
		"private", "protected", "public", "abstract", "goto", "synchronized", "throws",
		"transient", "volatile", "final", "native", "strictfp", "\x00", "if\x00",
	}
	for _, s := range nonKeywords {
		if _, isKW := keywordTable[s]; isKW {
			continue // actually a keyword, skip (shouldn't happen given the list above)
		}
		if tok, strict := IsKeyword(s); tok != 0 || strict {
			t.Errorf("IsKeyword(%q) = (%v, %v), want (0, false)", s, tok, strict)
		}
	}
}
