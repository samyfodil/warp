package parser

import "testing"

// 12.9.4.1: a StringLiteral in strict mode code may not contain a LegacyOctalEscapeSequence (`\7`,
// `\101`, `\08`) or a NonOctalDecimalEscapeSequence (`\8`, `\9`).
//
// The lexer's strict flag is decided at scan time, before the directive prologue sets strictness, so
// the check lives in the strictCheck walk. hasLegacyOctalEscape scans StringLit.Raw because Value is
// already decoded; property keys carry KeyLegacyOctalEscape, recorded at translation time.
func TestStrictLegacyOctalEscape(t *testing.T) {
	bad := []struct{ name, src string }{
		{"three-digit", `"use strict"; '\101'`},
		{"one-digit", `"use strict"; '\1'`},
		{"seven", `"use strict"; '\7'`},
		{"zero-then-eight", `"use strict"; '\08'`}, // `0 [lookahead ∈ {8,9}]` is legacy octal, not NUL
		{"non-octal-eight", `"use strict"; '\8'`},
		{"non-octal-nine", `"use strict"; '\9'`},
		{"double-quoted", `"use strict"; "\101"`},
		{"before-directive", `'\101'; "use strict";`}, // the whole Script is strict, prologue or not
		{"in-var-init", `"use strict"; var s = '\101';`},
		{"in-call-arg", `"use strict"; String('\101');`},
		{"in-return", `"use strict"; function f(){ return '\101'; }`},
		{"in-nested-function", `"use strict"; (function(){ return '\101'; });`},
		{"function-own-prologue", `function f(){ "use strict"; return '\101'; }`},
		{"in-array", `"use strict"; ['\101'];`},
		{"in-object-value", `"use strict"; ({k: '\101'});`},
		{"object-string-key", `"use strict"; ({'\101': 1});`},
		{"object-pattern-key", `"use strict"; var {'\101': q} = {};`},
		{"class-method-body", `"use strict"; class K { m(){ return '\101'; } }`},
		{"mid-string", `"use strict"; 'ab\101cd'`},
	}
	for _, c := range bad {
		if _, err := Parse("t.js", c.src); err == nil {
			t.Errorf("%s: accepted %q, want SyntaxError", c.name, c.src)
		}
	}

	// NEGATIVE rows. The first group is the same source without the strict directive (Annex B B.1.2
	// keeps it legal in sloppy code). The rest are escapes that merely look like the rejected ones.
	good := []struct{ name, src string }{
		{"sloppy-three-digit", `'\101'`},
		{"sloppy-non-octal", `'\8'`},
		{"sloppy-object-key", `({'\101': 1});`},
		{"strict-nul", `"use strict"; '\0'`},                     // `\0` with no decimal digit after it
		{"strict-nul-then-letter", `"use strict"; '\0a'`},        //
		{"strict-escaped-backslash", `"use strict"; '\\101'`},    // a backslash then the CHARACTERS 101
		{"strict-hex", `"use strict"; '\x41'`},                   // hex digits are not escape openers
		{"strict-unicode", "\"use strict\"; '\\u0041'"},          // nor are unicode-escape digits
		{"strict-unicode-brace", `"use strict"; '\u{1F600}'`},    //
		{"strict-line-continuation", "\"use strict\"; 'a\\\nb'"}, // backslash + LF
		{"strict-plain-digits", `"use strict"; '101'`},           // no backslash at all
		{"strict-other-escape", `"use strict"; '\n\t\r\b\f\v'`},  //
		{"strict-quote-escape", `"use strict"; 'it\'s'`},         //
		{"strict-numeric-key", `"use strict"; ({'8': 1});`},      // a STRING key that looks numeric
	}
	for _, c := range good {
		if _, err := Parse("t.js", c.src); err != nil {
			t.Errorf("%s: rejected valid %q: %v", c.name, c.src, err)
		}
	}

	// Direct eval inherits the CALLER's strictness, so a legacy octal escape is an error there even
	// with no directive of its own — and legal when the caller is sloppy.
	if _, err := ParseEval("t.js", `'\101'`, true); err == nil {
		t.Error("ParseEval(callerStrict) accepted a legacy octal escape")
	}
	if _, err := ParseEval("t.js", `'\101'`, false); err != nil {
		t.Errorf("ParseEval(sloppy) rejected a legacy octal escape: %v", err)
	}
	// A Module body is always strict.
	if _, err := ParseModule("t.js", `var s = '\101';`); err == nil {
		t.Error("ParseModule accepted a legacy octal escape")
	}
}
