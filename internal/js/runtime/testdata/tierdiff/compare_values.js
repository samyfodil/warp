// Comparisons whose boolean result is stored, returned or combined rather than only branched on,
// next to compares that only branch, in blocks with and without a branch of their own.
function cb(a, b) { var r = 0; if (a >= 1) { r = (b >= 1); } return r; }
function both(a, b) { var lt = a < b; if (lt) return "lt:" + lt; return "ge:" + (a >= b); }
function store(arr, a, b) { arr[0] = a < b; arr[1] = a <= b; arr[2] = a > b; arr[3] = a >= b; arr[4] = a == b; arr[5] = a !== b; return arr.join(); }
function chain(a, b, c) { return (a < b) === (b < c); }
function loopCmp(n) { var t = 0, f = 0; for (var i = 0; i < n; i++) { var c = i < n / 2; if (c) t++; else f++; } return t + "/" + f; }
function notCmp(a, b) { var x = !(a < b); if (x) return 1; return x ? 2 : 3; }
var out = [];
for (var i = 0; i < 3000; i++) { cb(i & 3, i & 1); both(i, 1500); store([], i, 7); chain(i, 5, 9); notCmp(i, 3); }
var vals = [0, 1, 2, -1, 0.5, NaN, -0, Infinity, "1", undefined, null];
for (var i = 0; i < vals.length; i++) {
  var v = vals[i];
  out.push(cb(v, v) + "|" + both(v, 1) + "|" + store([], v, 1) + "|" + chain(v, 1, v) + "|" + notCmp(v, 1));
}
print(out.join("\n"));
print("loopCmp", loopCmp(10), loopCmp(7), loopCmp(0));
