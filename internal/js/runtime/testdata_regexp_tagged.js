// RegExp captures differential (docs/47, TestRegExpTaggedNode): every pattern x subject runs exec
// (a global/sticky walk for g and y), and each result prints its index, its groups and which groups
// participated. testdata_regexp_tagged.txt is this program's value under node 26 -- regenerate it with
//   node -p 'eval(require("fs").readFileSync("internal/vm/testdata_regexp_tagged.js","utf8"))' \
//     > internal/vm/testdata_regexp_tagged.txt
(function(){
  var P = [
    ["(\\w+)@(\\w+)\\.com", ""], ["(\\w+)@(\\w+)\\.com", "g"], ["(\\w+)@(\\w+)\\.com", "y"],
    ["(a|ab)(c|bcd)(d*)", ""], ["(ab|a)(bc|c)?", "g"], ["(?:(a)|b)+", ""], ["(?:(a)|(b))+", "g"],
    ["((a)|b)+", ""], ["(a)|b", "g"], ["(?:(a)|b|(c))+?d", "g"], ["((a)|(b)|(c))+", "g"],
    ["(a+)(a*)", ""], ["(a+?)(a*)", ""], ["(a*?)(a+)", "g"], ["(a?)(ab)?b", "g"], ["(x)?y", "g"],
    ["(x)??y", "g"], ["(a){2}", "g"], ["(a){1,3}?", "g"], ["((a)|b){2,3}", "g"], ["(?:(a)|b){2}c", "g"],
    ["(\\b\\w)", "g"], ["(^a)|(b$)", "gm"], ["()", "g"], ["(a)()", "g"], ["(()a)+", "g"], ["(?:(a)|())b", "g"],
    ["([ab]+?)b", "g"], ["(.)(.)?(.)?", "g"], ["(?:(x)y)*z", "g"], ["(?:x(y)?)+", "g"], ["(a(b(c)))", "g"],
    ["(\\d+)-(\\d+)", "g"], ["^(\\w+)\\s(\\w+)$", "m"], ["(\\w+)\\s(\\w+)", "gy"], ["(k)(s)", "gi"],
    ["(\\u212a)", "iu"], ["(\\u017f)(t)", "giu"], ["(.)(x)", "gu"], ["(.)(x)", "g"], ["(\\ud83d)(.)", "g"],
    ["([^a])\\b(\\w)", "g"], ["(\\B.)", "g"], ["(a.c)", "gs"], ["(a.c)", "g"], ["(\u00e9+)(x?)", "gi"],
    // the old pipeline keeps these (backreference, lookaround, a quantified group that can match empty)
    ["(a)\\1", "g"], ["(\\w)\\1(x)?", "g"], ["(?=(a))a(b)?", "g"], ["(?<=(a))(b)", "g"], ["(a*)*b", "g"],
    ["(a|)+b", "g"], ["(?:a?)+?(b)", "g"], ["(?<n>a)(?<m>b)?", "g"],
  ];
  var S = [
    "please write to john.smith_42@example.com before friday", "a@b.com x@y.com zz@q.com", "abcd", "ab",
    "abab", "bab", "aaa", "aab", "abcbcd", "xyxyxyz", "xxy", "abc ab\nba", "", "k s K S", "\u212ak \u017ft",
    "\ud83d\ude00x\ud83dx", "a\nc a\u2028c", "\u00e9\u00c9x", "55-1234 1-2", "cat dog\nbird fox", "aabxx",
  ];
  function esc(s) { // every UTF-16 unit outside printable ASCII as \uXXXX: lone surrogates survive stdout
    var o = "";
    for (var k = 0; k < s.length; k++) {
      var c = s.charCodeAt(k);
      o += c >= 0x20 && c < 0x7f ? s[k] : "\\u" + (0x10000 + c).toString(16).slice(1);
    }
    return o;
  }
  function show(m) {
    if (m === null) return "null";
    var d = "";
    for (var k = 0; k < m.length; k++) d += m[k] === undefined ? "u" : "d";
    return m.index + ":" + esc(m.join("|")) + ":" + d;
  }
  var out = [];
  for (var i = 0; i < P.length; i++) {
    for (var j = 0; j < S.length; j++) {
      var re = new RegExp(P[i][0], P[i][1]);
      if (re.global || re.sticky) {
        var r = [], m, n = 0;
        while (n++ < 40 && (m = re.exec(S[j])) !== null) {
          r.push(show(m));
          if (m[0] === "") re.lastIndex++;
        }
        out.push(i + "," + j + " " + r.join(";"));
      } else {
        out.push(i + "," + j + " " + show(re.exec(S[j])));
      }
    }
  }
  // the literal path (no RegExp object): exec of a literal in a loop
  var lit = [];
  for (var j = 0; j < S.length; j++) {
    lit.push(show(/(\w+)@(\w+)\.com/.exec(S[j])) + "/" + show(/(?:(a)|b)+/.exec(S[j])) + "/" + show(/(a+?)(a*)/y.exec(S[j])));
  }
  out.push(lit.join(" "));
  return out.join("\n");
})()
