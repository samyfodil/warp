package runtime

import "testing"

// The polled loops work in blocks of pollBlock (1024) iterations or units, and a few of them step more
// than one unit at a time (a surrogate pair, a %XX or %uXXXX escape), so a block edge can fall inside
// one. Each program below puts the edge at every offset around that step and checks the answer
// against a loop written without the builtin.
var blockEdgePrograms = []struct{ name, src string }{
	{"uri and escape", `
var bad = [];
function rep(c, n) { var s = ""; for (var i = 0; i < n; i++) s += c; return s; }
for (var k = 1018; k <= 1030; k++) {
  var a = rep("a", k);
  if (encodeURIComponent(a + "😀b") !== a + "%F0%9F%98%80b") bad.push("enc pair " + k);
  if (decodeURIComponent(a + "%F0%9F%98%80b") !== a + "😀b") bad.push("dec pair " + k);
  if (decodeURI(a + "%2F") !== a + "%2F") bad.push("decodeURI reserved " + k);
  if (decodeURIComponent(a + "%2F") !== a + "/") bad.push("dec reserved " + k);
  if (encodeURI(a + " #") !== a + "%20#") bad.push("encodeURI " + k);
  if (escape(a + "€!") !== a + "%u20AC%21") bad.push("escape " + k);
  if (unescape(a + "%u20AC%21") !== a + "€!") bad.push("unescape u " + k);
  if (unescape(a + "%E9%zz%u12") !== a + "é%zz%u12") bad.push("unescape tail " + k);
  var threw = false;
  try { encodeURIComponent(a + "\ud800") } catch (e) { threw = e instanceof URIError }
  if (!threw) bad.push("lone surrogate " + k);
  threw = false;
  try { decodeURIComponent(a + "%E2%82") } catch (e) { threw = e instanceof URIError }
  if (!threw) bad.push("truncated escape " + k);
}
var mix = "";
for (var i = 0; i < 3000; i++) mix += i % 7 === 0 ? "😀" : i % 5 === 0 ? "€" : i % 3 === 0 ? " " : "x";
if (decodeURIComponent(encodeURIComponent(mix)) !== mix) bad.push("round trip");
if (unescape(escape(mix)) !== mix) bad.push("escape round trip");
bad.length === 0 ? "ok" : bad.join(",")`},
	{"well-formed and lastIndexOf", `
var bad = [];
function rep(c, n) { var s = ""; for (var i = 0; i < n; i++) s += c; return s; }
for (var k = 1018; k <= 1030; k++) {
  var a = rep("a", k);
  if (!(a + "😀b").isWellFormed()) bad.push("pair " + k);
  if ((a + "\ud83d" + "b").isWellFormed()) bad.push("lone high " + k);
  if ((a + "\ude00").isWellFormed()) bad.push("lone low " + k);
  if ((a + "\ud83d" + "b").toWellFormed() !== a + "�" + "b") bad.push("to " + k);
  if ((a + "😀b").toWellFormed() !== a + "😀b") bad.push("to pair " + k);
  var s = "xy" + a + "xy" + a + "z";
  if (s.lastIndexOf("xy") !== 2 + k) bad.push("lastIndexOf " + k);
  if (s.lastIndexOf("xy", 1 + k) !== 0) bad.push("lastIndexOf from " + k);
  if (s.lastIndexOf("q") !== -1) bad.push("lastIndexOf miss " + k);
  if (s.lastIndexOf("xy", 2) !== 0) bad.push("lastIndexOf 2 " + k);
}
bad.length === 0 ? "ok" : bad.join(",")`},
	{"indexOf, includes and lastIndexOf", `
var bad = [];
function rep(c, n) { var s = ""; for (var i = 0; i < n; i++) s += c; return s; }
function codes(s) { var u = []; for (var i = 0; i < s.length; i++) u.push(s.charCodeAt(i)); return u }
function toInt(p) { return p === undefined || p !== p ? 0 : Math.trunc(p) }
function at(h, n, i) { var j = 0; while (j < n.length && h[i + j] === n[j]) j++; return j === n.length }
function refIndex(h, n, p) {
  var from = Math.min(Math.max(toInt(p), 0), h.length);
  if (n.length === 0) return from;
  for (var i = from; i + n.length <= h.length; i++) if (at(h, n, i)) return i;
  return -1;
}
function refLast(h, n, p) {
  var pos = p === undefined || p !== p ? Infinity : Math.trunc(p);
  for (var i = Math.min(Math.max(pos, 0), h.length - n.length); i >= 0; i--) if (at(h, n, i)) return i;
  return -1;
}
var hs = ["", "a", "ab", "abcabc", "\u00e9", "\u00e9a", "a\u00e9a", "\ud83d\ude00a\ud83d\ude00", "\ud83dx", "x\ude00",
  rep("a", 300) + "b", "\u00e9" + rep("a", 300) + "b", rep("ab", 150) + "\u00e9" + rep("ab", 150)];
var ns = ["", "a", "b", "ab", "\u00e9", "\ud83d\ude00", "\ud83d", "\ude00", "x", "zz", rep("a", 50), rep("a", 50) + "b", rep("ab", 30)];
var ps = [undefined, NaN, 0, 1, 2, 63, 64, 300, -1, 1e9], hcs = hs.map(codes), ncs = ns.map(codes);
for (var a = 0; a < hs.length; a++) for (var b = 0; b < ns.length; b++) for (var c = 0; c < ps.length; c++) {
  var h = hs[a], n = ns[b], p = ps[c], hc = hcs[a], nc = ncs[b], tag = a + "/" + b + "/" + c;
  if (h.indexOf(n, p) !== refIndex(hc, nc, p)) bad.push("indexOf " + tag);
  if (h.includes(n, p) !== (refIndex(hc, nc, p) >= 0)) bad.push("includes " + tag);
  if (h.lastIndexOf(n, p) !== refLast(hc, nc, p)) bad.push("lastIndexOf " + tag);
}
bad.length === 0 ? "ok" : bad.slice(0, 12).join(",")`},
	{"string iterator", `
var bad = [];
function rep(c, n) { var s = ""; for (var i = 0; i < n; i++) s += c; return s; }
function ref(s) {
  var out = [];
  for (var i = 0; i < s.length; ) {
    var c = s.codePointAt(i), n = c > 0xffff ? 2 : 1;
    out.push(s.slice(i, i + n)); i += n;
  }
  return out;
}
var strs = ["", "a", "ab", "\u00e9", "\u20ac", "\ud83d\ude00", "a\ud83d\ude00b", "\ud83d", "\ude00", "\ud83da", "a\ude00",
  "\ud83d\ud83d\ude00", "\ude00\ud83d", "x" + "\ud83d".concat("\ude00") + "y", "\ud800\udc00\udbff\udfff", "\uffff\ufffd",
  rep("a\u00e9\u20ac\ud83d\ude00\ud83d", 700)];
for (var q = 0; q < strs.length; q++) {
  var s = strs[q], r = ref(s), spread = [...s], from = Array.from(s), loop = [];
  for (var ch of s) loop.push(ch);
  if (spread.length !== r.length || from.length !== r.length || loop.length !== r.length) bad.push("length " + q);
  for (var i = 0; i < r.length; i++) if (spread[i] !== r[i] || from[i] !== r[i] || loop[i] !== r[i]) { bad.push("piece " + q + "/" + i); break; }
  var it = s[Symbol.iterator](), n = 0, step;
  while (!(step = it.next()).done) n++;
  if (n !== r.length || !it.next().done) bad.push("next " + q);
}
bad.length === 0 ? "ok" : bad.join(",")`},
	{"typed array loops", `
var bad = [];
function same(t, f) { for (var i = 0; i < t.length; i++) if (t[i] !== f(i)) return false; return true; }
var ns = [0, 1, 1023, 1024, 1025, 2047, 2048, 2049, 3000];
for (var q = 0; q < ns.length; q++) {
  var n = ns[q], t = new Uint8Array(n);
  for (var i = 0; i < n; i++) t[i] = (i * 7) & 255;
  if (!same(t.slice(), function (i) { return (i * 7) & 255 })) bad.push("slice " + n);
  var r = t.slice().reverse();
  if (!same(r, function (i) { return ((n - 1 - i) * 7) & 255 })) bad.push("reverse " + n);
  if (!same(t.toReversed(), function (i) { return ((n - 1 - i) * 7) & 255 })) bad.push("toReversed " + n);
  var f = t.slice().fill(9, 1, n - 1);
  if (!same(f, function (i) { return i > 0 && i < n - 1 ? 9 : (i * 7) & 255 })) bad.push("fill " + n);
  var u = new Uint8Array(n); u.set(t);
  if (!same(u, function (i) { return (i * 7) & 255 })) bad.push("set " + n);
  var o = t.slice(); o.set(o.subarray(1));
  if (n > 1 && !same(o.subarray(0, n - 1), function (i) { return ((i + 1) * 7) & 255 })) bad.push("set overlap " + n);
  var w = new Uint8Array(n); w.set(Array.prototype.slice.call(t));
  if (!same(w, function (i) { return (i * 7) & 255 })) bad.push("set array " + n);
  var s = t.slice().sort();
  for (var j = 1; j < n; j++) if (s[j - 1] > s[j]) { bad.push("sort " + n); break; }
  if (!same(t.toSorted(), function (i) { return s[i] })) bad.push("toSorted " + n);
  if (!same(new Uint16Array(t), function (i) { return (i * 7) & 255 })) bad.push("from typed " + n);
  if (!same(new Uint8Array(Array.prototype.slice.call(t)), function (i) { return (i * 7) & 255 })) bad.push("from array " + n);
  if (!same(t.map(function (x) { return x }), function (i) { return (i * 7) & 255 })) bad.push("map " + n);
  if (t.filter(function (x) { return x < 128 }).length !== Array.prototype.filter.call(t, function (x) { return x < 128 }).length) bad.push("filter " + n);
}
bad.length === 0 ? "ok" : bad.join(",")`},
	{"regexp and spread", `
var bad = [];
function rep(c, n) { var s = ""; for (var i = 0; i < n; i++) s += c; return s; }
var ns = [0, 1, 63, 64, 65, 1023, 1024, 1025, 2049, 5000];
for (var q = 0; q < ns.length; q++) {
  var n = ns[q], ascii = rep("a,", n), wide = rep("é,", n);
  var p = ascii.split(/,/), w = wide.split(/,/), c = ascii.split(/(,)/);
  if (p.length !== n + 1 || w.length !== n + 1 || c.length !== 2 * n + 1) bad.push("split lengths " + n);
  for (var i = 0; i < n; i++) if (p[i] !== "a" || w[i] !== "é") { bad.push("split pieces " + n); break; }
  if (ascii.replace(/a/g, "bb") !== rep("bb,", n)) bad.push("replace " + n);
  if (wide.replace(/,/g, "$&$&") !== rep("é,,", n)) bad.push("replace template " + n);
  var m = ascii.match(/a/g);
  if (n === 0 ? m !== null : m.length !== n) bad.push("match " + n);
  var arr = []; for (var i = 0; i < n; i++) arr.push(i);
  var sp = [...arr], st = new Set(arr), mp = new Map(arr.map(function (x) { return [x, x] }));
  if (sp.length !== n || st.size !== n || mp.size !== n) bad.push("spread/set/map " + n);
  for (var i = 0; i < n; i++) if (sp[i] !== i) { bad.push("spread order " + n); break; }
  if (ascii.replaceAll(",", ";") !== rep("a;", n) || ascii.split(",").length !== n + 1) bad.push("replaceAll/split " + n);
  var u = arr.slice(); u.unshift(-1);
  if (u.length !== n + 1 || u[0] !== -1 || (n > 0 && u[n] !== n - 1)) bad.push("unshift " + n);
  var ts = arr.toSpliced(0, 1);
  if (ts.length !== Math.max(n - 1, 0) || (n > 1 && ts[0] !== 1)) bad.push("toSpliced " + n);
}
bad.length === 0 ? "ok" : bad.join(",")`},
}

func TestBlockEdges(t *testing.T) {
	for _, p := range blockEdgePrograms {
		for tier, opts := range map[string][]Option{"bytecode": nil, "native": {WithNative()}} {
			if got := evalStrTier(t, p.src, opts...); got != "ok" {
				t.Errorf("%s/%s: %s", p.name, tier, got)
			}
		}
	}
}
