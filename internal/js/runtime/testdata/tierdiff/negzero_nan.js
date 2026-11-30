// -0 and NaN through hot compares, branches, keys and conversions.
function lt(a, b) { return a < b; }
function le(a, b) { return a <= b; }
function gt(a, b) { return a > b; }
function ge(a, b) { return a >= b; }
function eq(a, b) { return a == b; }
function seq(a, b) { return a === b; }
function sne(a, b) { return a !== b; }
function br(a, b) { if (a < b) return "lt"; if (a >= b) return "ge"; return "neither"; }
function brn(a, b) { if (!(a < b)) return "notlt"; return "lt"; }
function brle(a, b) { if (a <= b) return 1; else return 0; }
function loopcmp(a, n) { var c = 0; for (var i = 0; i < n; i++) if (a > i) c++; return c; }
function tern(x) { return x ? "t" : "f"; }
function not(x) { return !x; }

var w = 0;
for (var i = 0; i < 3000; i++) {
  w += lt(i, 7) + le(i, 7) + gt(i, 7) + ge(i, 7) + eq(i, 7) + seq(i, 7) + sne(i, 7) + brle(i, 9);
  w += br(i, 100).length + brn(i, 100).length + tern(i).length + not(i);
}
print("warm", w, loopcmp(5, 10));

var vals = [NaN, -0, 0, 1, -1, Infinity, -Infinity, 0.5, "1", "", "NaN", undefined, null, true];
for (var a = 0; a < vals.length; a++) {
  var row = [];
  for (var b = 0; b < vals.length; b++) {
    var x = vals[a], y = vals[b];
    row.push((lt(x, y) ? 1 : 0) + (le(x, y) ? 2 : 0) + (gt(x, y) ? 4 : 0) + (ge(x, y) ? 8 : 0) + (eq(x, y) ? 16 : 0) + (seq(x, y) ? 32 : 0) + (sne(x, y) ? 64 : 0));
  }
  print("cmp", a, row.join(","), br(x, 0), brn(x, 0), brle(x, 0), tern(x), not(x), loopcmp(x, 3));
}

function negz(x) { return x * -1; }
function addz(a, b) { return a + b; }
function subz(a, b) { return a - b; }
for (var i = 0; i < 3000; i++) { negz(i); addz(i, i); subz(i, 1); }
print("negz", Object.is(negz(0), -0), Object.is(addz(-0, -0), -0), Object.is(addz(-0, 0), 0), Object.is(subz(-0, 0), -0), Object.is(subz(0, 0), 0), Object.is(subz(-0, -0), 0));
print("1/x", 1 / negz(0), 1 / addz(-0, -0), 1 / Math.min(0, -0), 1 / Math.max(-0, 0), 1 / Math.round(-0.4), 1 / Math.ceil(-0.5), 1 / Math.trunc(-0.9), 1 / Math.sign(-0));
print("abs", 1 / Math.abs(-0), Math.abs(-2147483648), Math.abs(NaN));
print("str", String(-0), (-0).toString(), [-0] + "", JSON.stringify(-0), JSON.stringify([-0, NaN]), (-0).toFixed(1), `${-0}`);

var arr = [10, 20, 30];
function at(a, k) { return a[k]; }
for (var i = 0; i < 3000; i++) at(arr, i % 3);
print("index", at(arr, -0), at(arr, 0), at(arr, NaN), at(arr, "0"), at(arr, 1.0), at(arr, 1.5), at(arr, -1), at(arr, 3));
var o = { "0": "zero", "-0": "negzero", "NaN": "nan" };
print("keys", at(o, -0), at(o, "-0"), at(o, NaN), at(o, 0));

var m = new Map();
m.set(-0, "z"); m.set(NaN, "n");
print("map", m.get(0), m.get(-0), m.get(NaN), m.get(0 / 0), m.size, Object.is([...m.keys()][0], 0));
var s = new Set([NaN, NaN, 0, -0]);
print("set", s.size, s.has(NaN), s.has(-0));
print("includes", [NaN].includes(NaN), [NaN].indexOf(NaN), [-0].includes(0), [0].indexOf(-0), [1, 2, NaN].lastIndexOf(NaN));

function sw(x) {
  switch (x) { case 0: return "zero"; case NaN: return "nan"; case "0": return "szero"; default: return "other"; }
}
for (var i = 0; i < 3000; i++) sw(i & 1);
print("switch", sw(-0), sw(0), sw(NaN), sw("0"), sw(false));

function minmax(n) { var lo = Infinity, hi = -Infinity; for (var i = 0; i < n; i++) { var v = (i % 5) - 2; lo = Math.min(lo, v * 0); hi = Math.max(hi, v * 0); } return [1 / lo, 1 / hi]; }
print("minmax", minmax(10).join(","));

function nanacc(n) { var x = 0; for (var i = 0; i < n; i++) { x = x + (i === 77 ? NaN : 1); } return x; }
for (var i = 0; i < 100; i++) nanacc(10);
print("nanacc", nanacc(10), nanacc(100));

function toInt(x) { return x | 0; }
for (var i = 0; i < 3000; i++) toInt(i + 0.5);
print("toInt", toInt(NaN), toInt(-0), Object.is(toInt(-0), 0), toInt(-0.5), toInt(2147483648.5), toInt(-2147483649), toInt("12"), toInt({ valueOf() { return 7.9; } }));
function isNaNs(x) { return x !== x; }
for (var i = 0; i < 3000; i++) isNaNs(i);
print("isnan", isNaNs(NaN), isNaNs(0 / 0), isNaNs(-0), isNaNs("a"), isNaNs(Number("a")));
