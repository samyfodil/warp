//go:build amd64 || arm64

package runtime

import "testing"

// TestCoreRegExpEscape: RegExp.escape in machine code escapes as node does: a first ASCII letter or
// digit, the syntax characters and /, the control escapes, the other punctuators and white space,
// and lone surrogates; any other code point is copied, and a non-string is a TypeError.
func TestCoreRegExpEscape(t *testing.T) {
	runCoreCases(t, []coreCase{{`var cases = ["foo.bar", "1+1", "", "abc", "_x", " a,b-c=d", "\t\n\v\f\r", "\u00e9\u6f22\ud83d\ude00", "\u00a0\u2028\u2029\ufeff\u3000\u1680\u202f\u205f\u2000\u200a",
  "\ud800x\udfff", "/^$\\.*+?()[]{}|", "#&!%:;@~'\x60\"<>", "Zz09", "\u00e9.", "\x00\x1f\x7f"];
var out = cases.map(function (c) { var r = RegExp.escape(c); return JSON.stringify(r).replace("\x7f", "DEL") + ":" + r.length; });
var big = ".".repeat(5000) + "\u00e9";
out.push(RegExp.escape(big).length, RegExp.escape("ab".repeat(3000) + "c").slice(0, 8));
[1, undefined, null, {}, new String("a")].forEach(function (v) { try { RegExp.escape(v); out.push("no"); } catch (e) { out.push(e.constructor.name); } });
try { RegExp.escape(); } catch (e) { out.push(e.constructor.name); }
out.join("|")`,
		`"\\x66oo\\.bar":11|"\\x31\\+1":7|"":0|"\\x61bc":6|"_x":2|"\\x20a\\x2cb\\x2dc\\x3dd":20|"\\t\\n\\v\\f\\r":10|"é漢😀":4|"\\xa0\\u2028\\u2029\\ufeff\\u3000\\u1680\\u202f\\u205f\\u2000\\u200a":58|"\\ud800x\\udfff":13|"\\/\\^\\$\\\\\\.\\*\\+\\?\\(\\)\\[\\]\\{\\}\\|":30|"\\x23\\x26\\x21\\x25\\x3a\\x3b\\x40\\x7e\\x27\\x60\\x22\\x3c\\x3e":52|"\\x5az09":7|"é\\.":3|"\u0000\u001fDEL":3|10001|\x61baba|TypeError|TypeError|TypeError|TypeError|TypeError|TypeError`, 0, false}})
}
