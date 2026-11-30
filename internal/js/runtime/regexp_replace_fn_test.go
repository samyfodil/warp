package runtime

import "testing"

// TestRegExpReplaceFnSpans: a replacer function on a pristine regexp without captures gets each
// match from its extent (reFastReplaceFnSpans): every match is found before the replacer first runs
// (lastIndex already reset, a nested replace in the replacer), empty and astral matches, a sticky
// regexp, non-string results, a non-ASCII subject, a throw, no match, and the argument list. The
// want is what node v26.0.0 prints.
func TestRegExpReplaceFnSpans(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"replace fn", `(function () {
  var out = [];
  var ESC = {"&": "\\u0026", ">": "\\u003e", "<": "\\u003c"};
  out.push("a<b>&c<<".replace(/[&><]/g, function (m) { return ESC[m]; }));
  out.push("abcabc".replace(/b/g, function (m, p, s) { return "[" + m + p + s.length + "]"; }));
  out.push("abc".replace(/x*/g, function (m, p) { return "<" + p + ">"; }));
  out.push("😀x😀".replace(/(?:)/gu, function (m, p) { return String(p); }));
  out.push("aXbX".replace(/X/g, function () { return "a1".replace(/\d/g, function (d) { return "#" + d; }); }));
  out.push("aaa".replace(/a/g, function (m, p) { return p === 1 ? {toString: function () { return "T"; }} : 7; }));
  var r = /o/g; r.lastIndex = 5; out.push("foo".replace(r, function () { return String(r.lastIndex); }) + "|" + r.lastIndex);
  var y = /a/y; y.lastIndex = 1; out.push("aab".replace(y, function (m, p) { return "y" + p; }) + "|" + y.lastIndex);
  out.push("héllo wörld".replace(/[éö]/g, function (m) { return m.toUpperCase(); }));
  try { "abc".replace(/b/g, function () { throw new Error("boom"); }); } catch (e) { out.push("threw " + e.message); }
  out.push("abc".replace(/z/g, function () { return "never"; }));
  out.push("a.b.c".replace(/\./, function (m, p, s) { return arguments.length + ":" + typeof p; }));
  return out.join("\n");
})()`,
		`a\u003cb\u003e\u0026c\u003c\u003c
a[b16]ca[b46]c
<0>a<1>b<2>c<3>
0😀2x3😀5
aa#1ba#1
7T7
f00|0
ay1b|2
hÉllo wÖrld
threw boom
abc
a3:numberb.c`}})
}
