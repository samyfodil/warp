// Hot loops whose values change kind part-way (where a specialized loop must fall back), closures over
// loop variables, arrays changing shape under a loop, and for-in / for-of over mutating objects.
function kindFlip(n, flipAt, to) {
  var acc = 0;
  for (var i = 0; i < n; i++) {
    var v = i === flipAt ? to : i;
    acc = acc + v;
  }
  return acc;
}
for (var i = 0; i < 100; i++) kindFlip(30, -1, 0);
print("flip", kindFlip(3000, 1500, 0.25), kindFlip(3000, 1500, "s").length, kindFlip(3000, 1500, null), kindFlip(3000, 1500, undefined), kindFlip(3000, 1500, { valueOf() { return 1e10; } }), kindFlip(3000, 1500, 10n === 10n));

function loopCounterFlip(n) { var c = 0; for (var i = 0; i < n; i += (i > 2000 ? 0.5 : 1)) c++; return c; }
print("counterFlip", loopCounterFlip(2010));

function arrSum(a) { var s = 0; for (var i = 0; i < a.length; i++) s += a[i]; return s; }
var ints = [];
for (var i = 0; i < 3000; i++) ints.push(i);
print("ints", arrSum(ints));
ints[1000] = 0.5;
print("toDouble", arrSum(ints));
ints[2000] = "x";
print("toGeneric", arrSum(ints).length);
var holes = [1, , 3];
holes[10] = 4;
print("holes", arrSum(holes));
var sparse = []; sparse[100000] = 1;
print("sparse", arrSum(sparse));
print("typed", arrSum(new Float64Array([1.5, 2.5])), arrSum(new Int32Array([2147483647, 1])), arrSum(new Uint32Array([4294967295, 1])), arrSum(new Uint8ClampedArray([300, -5])));
print("strings", arrSum("12345"), arrSum({ length: 3, 0: 1, 1: 2, 2: 3 }));

// The array shrinks/grows while a hot loop walks it.
var shrink = [];
for (var i = 0; i < 3000; i++) shrink.push(i);
var walked = 0;
for (var i = 0; i < shrink.length; i++) { if (i === 1000) shrink.length = 1500; walked++; }
print("shrink", walked, shrink.length);
var grown = [1, 2, 3], steps = 0;
for (var i = 0; i < grown.length && i < 3000; i++) { if (grown.length < 3000) grown.push(i); steps++; }
print("grow", steps, grown.length);

// Out of bounds reads, negative indexes, a frozen array, a non-writable length.
function at(a, i) { return a[i]; }
function put(a, i, v) { a[i] = v; return a.length; }
var base = [0, 1, 2];
for (var i = 0; i < 3000; i++) at(base, i % 3);
print("oob", at(base, 3), at(base, -1), at(base, 2 ** 32), at(base, 1e300));
var pa = [];
for (var i = 0; i < 3000; i++) put(pa, i, i);
print("put", put(pa, 5000, 1), put(pa, -1, 1), put(pa, "7", "seven"), pa[7], put(pa, 2 ** 32 - 1, 1), pa.length, put(pa, 2 ** 32 - 2, 1));
var fa = Object.freeze([1, 2]);
print("frozenArr", put(fa, 0, 9), put(fa, 2, 9), fa.join());
var nl = [1, 2]; Object.defineProperty(nl, "length", { writable: false });
print("fixedLen", put(nl, 0, 7), put(nl, 5, 7), nl.join(), nl.length);

// Closures capturing per-iteration bindings, and a closure that escapes a hot loop.
var fns = [];
for (let i = 0; i < 3000; i++) fns.push(() => i);
var cs = 0;
for (var i = 0; i < fns.length; i++) cs += fns[i]();
print("let", cs, fns[17](), fns[2999]());
var vfns = [];
for (var j = 0; j < 5; j++) vfns.push(function () { return j; });
print("var", vfns.map(function (f) { return f(); }).join(""));
function counter() { var c = 0; return { inc: function () { return ++c; }, get: function () { return c; } }; }
var ctr = counter();
for (var i = 0; i < 3000; i++) ctr.inc();
print("counter", ctr.get());
function makeAdders(n) { var a = []; for (let i = 0; i < n; i++) { let k = i * 2; a.push(function (x) { k += x; return k; }); } return a; }
var ad = makeAdders(100);
var as = 0;
for (var r = 0; r < 30; r++) for (var i = 0; i < 100; i++) as += ad[i](1);
print("adders", as);

// for-in while adding and deleting keys; for-of over a Map and a Set mutated during iteration.
var fo = { a: 1, b: 2, c: 3, d: 4 };
var keys = [];
for (var k in fo) { keys.push(k); if (k === "a") { delete fo.c; fo.e = 5; } }
print("forin", keys.join(""));
var inherit = Object.create({ inh: 1, sh: 2 });
inherit.own = 1; inherit.sh = 3;
var ik = [];
for (var k in inherit) ik.push(k);
print("forinProto", ik.join(","));
function countKeys(o) { var n = 0; for (var k in o) n++; return n; }
var ck = 0;
for (var i = 0; i < 3000; i++) ck += countKeys(i % 2 ? { x: 1, y: 2 } : [1, 2, 3]);
print("countKeys", ck, countKeys("abc"), countKeys(null), countKeys(5));
var mp = new Map([[1, "a"], [2, "b"]]);
var mk = [];
for (var [k, v] of mp) { mk.push(k + v); if (k < 5) mp.set(k + 2, v + v); if (k === 1) mp.delete(2); }
print("mapIter", mk.join(","));
var st = new Set([1]);
var sk = 0;
for (var v of st) { if (v < 3000) st.add(v + 1); sk += v; }
print("setIter", sk, st.size);

// Labeled break/continue out of nested hot loops.
function labeled(n) {
  var c = 0;
  outer: for (var i = 0; i < n; i++) {
    for (var j = 0; j < n; j++) {
      if (j === i) continue outer;
      if (i * j > 2000) break outer;
      c += j;
    }
  }
  return c;
}
print("labeled", labeled(100));

// do/while with a condition changing kind, and a switch inside a hot loop.
function dw(n) { var x = n, c = 0; do { x = x >= 1 ? x / 2 : (x > 0.5 ? x - 0.5 : 0); c++; } while (x); return c; }
print("dowhile", dw(1024), dw(0.75), dw(3));
function sw(n) { var r = 0; for (var i = 0; i < n; i++) { switch (i % 5) { case 0: r += 1; case 1: r += 2; break; case 2: r *= 1; continue; case 3: r -= 1; default: r += 10; } } return r; }
print("switch", sw(3000));
