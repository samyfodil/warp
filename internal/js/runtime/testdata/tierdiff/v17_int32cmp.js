// Relational operators and loops with int32 operands that stop being int32: a bound that turns into a
// double, a counter that overflows, results of |0 and >>>, -0, NaN and strings met after warm-up.
function lt(a, b) { return a < b; }
function le(a, b) { return a <= b; }
function gt(a, b) { return a > b; }
function ge(a, b) { return a >= b; }
function eq(a, b) { return a == b; }
function ne(a, b) { return a != b; }
var fs = [lt, le, gt, ge, eq, ne];
for (var r = 0; r < 500; r++) for (var f = 0; f < fs.length; f++) for (var i = -3; i < 4; i++) fs[f](i, 1);
var vals = [0, -0, 1, -1, 2147483647, -2147483648, 2147483648, -2147483649, 0.5, 1.5, NaN, Infinity, -Infinity, "1", "a", "", null, undefined, true, 1n, 4294967295];
var rows = [];
for (var f = 0; f < fs.length; f++) {
  var row = "";
  for (var i = 0; i < vals.length; i++) for (var j = 0; j < vals.length; j += 2) row += fs[f](vals[i], vals[j]) ? "1" : "0";
  rows.push(row);
}
print("matrix", rows.join("|"));

function loopTo(n) { var c = 0; for (var i = 0; i < n; i++) c++; return c; }
for (var r = 0; r < 500; r++) loopTo(10);
print("bounds", loopTo(10.5), loopTo(0), loopTo(-5), loopTo(NaN), loopTo("7"), loopTo(null), loopTo(undefined), loopTo(true), loopTo(3.0000001), loopTo(1e1));
function loopDown(n) { var c = 0; for (var i = n; i >= 0; i--) c += i; return c; }
for (var r = 0; r < 500; r++) loopDown(10);
print("down", loopDown(10.5), loopDown(-1), loopDown(3), loopDown("4"));
function overflow(start, n) { var c = 0; for (var i = start; i < start + n; i++) c++; return c; }
for (var r = 0; r < 500; r++) overflow(0, 10);
print("overflow", overflow(2147483640, 20), overflow(2147483647, 2), overflow(-2147483648, 3), overflow(4294967290, 10));
function count(a) { var c = 0; for (var i = 0; i < a.length; i++) if (a[i] > 0) c++; return c; }
for (var r = 0; r < 500; r++) count([1, -1, 2]);
print("array", count([1, 2, 3.5, -0.5, "4", NaN, undefined, 2147483648, "-1"]), count([]), count({ length: 3, 0: 1, 1: 1, 2: 1 }), count({ length: 2.5, 0: 1, 1: 1, 2: 1 }));
function cmpResults(x) { return [(x | 0) < x, (x >>> 0) < x, (x << 0) <= x, (x >> 1) < (x >>> 1), ~x < x, -x < x, (+x) > x, x - x === 0, x * 0 === 0].map(Number).join(""); }
for (var r = 0; r < 500; r++) cmpResults(r - 250);
print("derived", [0, -0, 1, -1, 1.5, -1.5, 2147483647, -2147483648, 2147483648, 4294967295, 4294967296, NaN, Infinity, 1e21, "5", null].map(cmpResults).join(" "));
function minmax(a, b) { return a < b ? a : b; }
for (var r = 0; r < 500; r++) minmax(r, 250);
print("select", minmax(1, 2), minmax(2, 1), minmax(-0, 0), Object.is(minmax(0, -0), -0), minmax("a", "b"), minmax(NaN, 1), minmax(1, NaN), minmax(1.5, 1), minmax(1n, 2), minmax(2147483648, 1));
function branchy(x) { if (x < 10) { if (x > 5) return "mid"; return "low"; } else if (x >= 10 && x <= 20) return "high"; return "huge"; }
for (var r = 0; r < 500; r++) branchy(r % 30);
print("branches", [0, 5, 6, 9, 9.5, 10, 20, 20.5, 21, -1, NaN, "7", null, undefined, Infinity, 1e300].map(branchy).join());
function whileDiv(n) { var s = 0; while (n > 0) { s += n % 7; n = (n / 2) | 0; } return s; }
for (var r = 0; r < 500; r++) whileDiv(1000 + r);
print("while", whileDiv(1e9), whileDiv(2 ** 31), whileDiv(-5), whileDiv(2 ** 40));
function sumTo(n) { var s = 0; for (var i = 1; i <= n; i++) s += i; return s; }
for (var r = 0; r < 500; r++) sumTo(100);
print("sum", sumTo(65535), sumTo(65536), sumTo(100000), sumTo(2 ** 17));
function idx(a, i) { return i < a.length ? a[i] : "out"; }
for (var r = 0; r < 500; r++) idx([1, 2, 3], r % 4);
print("index", idx([1, 2, 3], 2), idx([1, 2, 3], 3), idx([1, 2, 3], -1), idx([1, 2, 3], 1.5), idx([1, 2, 3], "1"), idx([1, 2, 3], NaN), idx("abc", 1));
