// NaNs with non-canonical encodings read from typed arrays in hot code must behave as NaN everywhere:
// as keys (SameValueZero), in Object.is, includes, sort and comparisons, and when written back.
var u = new Uint32Array([0xdeadbeef, 0xfff80000, 0x00000001, 0x7ff00000, 0, 0x7ff80000]);
var f = new Float64Array(u.buffer);
function rd(a, i) { return a[i]; }
function wr(a, i, v) { a[i] = v; }
for (var k = 0; k < 3000; k++) { rd(f, k % 3); wr(new Float64Array(1), 0, k); }
for (var i = 0; i < 3; i++) {
  var x = rd(f, i);
  var m = new Map([[NaN, "nan"]]);
  var s = new Set([NaN]);
  var o = {}; o[x] = "key";
  print(i, m.get(x), s.has(x), new Set([x, NaN, f[i]]).size, [NaN].includes(x), [x].includes(NaN), [x].indexOf(x), Object.is(x, NaN), x !== x, x === x, Number.isNaN(x), isNaN(x), String(x), o.NaN, JSON.stringify([x]), Math.max(x, 1), [3, x, 1].sort().join(), x | 0, typeof x);
  var m2 = new Map(); m2.set(x, 1); m2.set(NaN, 2);
  print(i, "map", m2.size, m2.get(NaN), m2.get(0 / 0), [...m2.keys()].length);
  var w = new Map(); w.set(NaN, "first"); w.set(x, "second");
  print(i, "overwrite", w.size, w.get(NaN));
}
