package runtime

import "testing"

// TestEscapeUnescapeKernels: escape and unescape, warmed so machine code calls their kernels, over
// ASCII, two- three- and four-byte characters and lone surrogates, every malformed escape, and
// surrogates that pair across an escape (also with a literal high surrogate just before the first
// escape, compared as strings, since a pair kept as two lone surrogates has the same code units);
// String.fromCodePoint with a high surrogate before a code point past U+FFFF whose low bits look like
// a low surrogate. The want is what node v26.0.0 prints.
func TestEscapeUnescapeKernels(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"escape and unescape", `(function(){
var out = [];
function codes(s) { var r = []; for (var i = 0; i < s.length; i++) r.push(s.charCodeAt(i).toString(16)); return r.join(" "); }
var w = ["abc", "a b", "é", "€", "😀", "\ud800", "\udfff", "xÿĀ", "@*_+-./", "%", "\u{1dc00}"];
var h = 0;
for (var i = 0; i < 300; i++) { var e = escape(w[i % w.length] + i); h += e.length + unescape(e).length; if (unescape(e) !== w[i % w.length] + i) out.push("bad " + i); }
out.push(h);
for (var j = 0; j < w.length; j++) out.push(escape(w[j]));
var u = ["%41%u0042", "%", "%4", "%u004", "%uZZZZ", "%u%41", "%e9", "%ud83d%ude00", "%uD83D\ude00", "\ud83d%uDE00", "%ud83d%ud83d%ude00", "%ud800x%udc00", "%udc00%ud800", "%ud83d\u{1dc00}", "é%41ü%u20ac", "%FF%80%7f"];
for (var i = 0; i < 300; i++) h += unescape(u[i % u.length]).length;
out.push(h);
for (var j = 0; j < u.length; j++) out.push(codes(unescape(u[j])));
var eq = [["\ud83d%uDE00", "\ud83d\ude00"], ["%ud83d\ude00", "\ud83d\ude00"], ["%uD83D%uDE00", "\ud83d\ude00"], ["x\ud83d%uDE00", "x\ud83d\ude00"], ["\ud7ff%uDE00", "\ud7ff\ude00"], ["%ud800%u{1dc00}", "\ud800%u{1dc00}"]];
for (var i = 0; i < 300; i++) { var p = eq[i % eq.length]; if (unescape(p[0]) !== p[1]) out.push("ne " + (i % eq.length)); }
out.push(unescape("%41").length, escape().length, unescape(), escape(12.5), unescape({toString: function () { return "%u0041"; }}));
out.push(codes(String.fromCodePoint(0xD800, 0x1DC00)), codes(String.fromCodePoint(0xDBFF, 0x10FC00, 0xDC00)));
for (var i = 0; i < 300; i++) h += String.fromCodePoint(0xD800, 0x1DC00 + (i % 3)).length;
out.push(h, escape("\u0080".repeat(3000)).length, unescape("%u20ac".repeat(3000)).length);
return out.join("|");
})()`,
		`4244|abc|a%20b|%E9|%u20AC|%uD83D%uDE00|%uD800|%uDFFF|x%FF%u0100|@*_+-./|%25|%uD837%uDC00|5068|41 42|25|25 34|25 75 30 30 34|25 75 5a 5a 5a 5a|25 75 41|e9|d83d de00|d83d de00|d83d de00|d83d d83d de00|d800 78 dc00|dc00 d800|d83d d837 dc00|e9 41 fc 20ac|ff 80 7f|1|9|undefined|12.5|A|d800 d837 dc00|dbff dbff dc00 dc00|5968|9000|3000`}})
}
