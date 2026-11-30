// Control flow and data structures in hot functions: try/catch/finally with early exits, labeled
// loops, switch fall-through, for-in over changing objects, for-of over mutating arrays and iterators
// that throw or return early, destructuring, spread, closures over loop variables, generators and
// async functions called from hot code, getters in loops.
function tcf(i) {
  var log = "";
  outer: for (var a = 0; a < 3; a++) {
    for (var b = 0; b < 3; b++) {
      try {
        if (b == 1 && i % 4 == 0) continue outer;
        if (b == 2 && i % 4 == 1) break outer;
        if (i % 4 == 2 && a == 1) throw new Error("e" + a + b);
        log += a + "" + b + ",";
      } catch (e) {
        log += "c" + e.message + ",";
        if (i % 8 == 2) return log + "ret";
      } finally {
        log += "f";
        if (i % 8 == 6 && a == 2) return log + "fret";
      }
    }
  }
  return log;
}
var acc = [];
for (var i = 0; i < 3000; i++) { var r = tcf(i); if (i < 8 || i >= 2992) acc.push(r); }
print("tcf", acc.join("|"));

function sw(x) { var r = ""; switch (x) { case 1: r += "a"; case 2: r += "b"; break; case "3": r += "c"; default: r += "d"; case 4: r += "e"; } return r; }
for (var i = 0; i < 3000; i++) sw(i & 7);
print("switch", [0, 1, 2, 3, "3", 4, 5, null, NaN].map(sw).join());

function forin(o, mut) { var ks = []; for (var k in o) { ks.push(k); if (mut) { delete o[mut]; o.added = 1; } } return ks.join(); }
for (var i = 0; i < 3000; i++) forin({ a: 1, b: 2, c: 3 }, i % 3 == 0 ? "b" : null);
var proto = { p1: 1, p2: 2 };
var child = Object.create(proto); child.own = 1; child[1] = 1; child[0] = 0;
print("forin", forin({ a: 1, b: 2, c: 3 }, "b"), forin(child), forin(child, "own"), forin("str"), forin([5, 6]), forin(null), forin(undefined));

function forof(arr, mut) { var out = []; for (var x of arr) { out.push(x); if (mut && arr.length < 8) arr.push(x * 2); } return out.join(); }
for (var i = 0; i < 3000; i++) forof([1, 2, 3], false);
print("forof", forof([1, 2, 3], true), forof("héllo"), forof(new Set([1, 2, 1])), forof(new Map([[1, 2]]).keys()), forof([1, , 3]));
var closed = 0;
function iterable(n, boom) { return { [Symbol.iterator]() { var i = 0; return { next() { if (boom && i == boom) throw new Error("next boom"); return { done: i >= n, value: i++ }; }, return() { closed++; return {}; } }; } }; }
function iter(o, stop) { var s = 0; try { for (var v of o) { s += v; if (v == stop) break; } } catch (e) { s = e.message; } return s; }
for (var i = 0; i < 3000; i++) iter(iterable(5), 2);
print("iterclose", iter(iterable(5), 2), iter(iterable(5)), iter(iterable(5, 2)), closed);

function destr(o) { var { a, b: { c = 10, ...rest } = {}, ...others } = o; var [x, , y = 5, ...zs] = o.arr || []; return [a, c, JSON.stringify(rest), JSON.stringify(others), x, y, zs.length].join(); }
for (var i = 0; i < 3000; i++) destr({ a: i, b: { c: 1, d: 2 }, e: 3, arr: [1, 2, undefined, 4, 5] });
print("destr", destr({ a: 1 }), destr({ a: 1, b: { d: 1 }, arr: "xyz" }), destr({ b: null }.b ? {} : { a: 2, arr: [] }));
try { destr(null); } catch (e) { print("destr null", e.constructor.name); }

function spreads(a, b) { return [...a, ...b, Math.max(...a, ...b)].join() + "|" + JSON.stringify({ ...{ x: 1 }, ...null, ...b, ..."ab" }); }
for (var i = 0; i < 3000; i++) spreads([1, 2], [3]);
print("spread", spreads([1, 2], [3]), spreads("ab", new Set([9])), spreads([], []).length);

var fns = [];
for (var i = 0; i < 5; i++) fns.push(function () { return i; });
for (let j = 0; j < 5; j++) fns.push(function () { return j; });
function callAll() { var s = ""; for (var k = 0; k < fns.length; k++) s += fns[k](); return s; }
for (var i = 0; i < 3000; i++) callAll();
print("closures", callAll());

function* gen(n) { try { for (var i = 0; i < n; i++) { var got = yield i; if (got) i += got; } } finally { closed += 100; } }
function drive(n, skip) { var g = gen(n), s = 0, r; while (!(r = g.next(skip)).done) s += r.value; return s; }
for (var i = 0; i < 3000; i++) drive(5, 0);
print("generator", drive(10, 1), drive(10, 0), closed);
function early() { var g = gen(10); g.next(); g.return(5); return closed; }
for (var i = 0; i < 100; i++) early();
print("genreturn", early());

var order = [];
async function am(x) { order.push("a" + x); await null; order.push("b" + x); return x * 2; }
async function drv(i) { var v = await am(i); order.push("c" + v); return v; }
function hot() { for (var i = 0; i < 300; i++) drv(i); }
hot();
Promise.resolve().then(function () { return drv(1000); }).then(function (v) { print("async", v, order.length, order.slice(0, 6).join(), order.slice(-3).join()); });

function getterLoop(o) { var s = 0; for (var i = 0; i < 5; i++) s += o.g; return s; }
var calls = 0, og = { get g() { return ++calls; } };
for (var i = 0; i < 1000; i++) getterLoop(og);
print("getters", getterLoop(og), calls);

function sparse(a) { var n = 0, s = 0; for (var i = 0; i < a.length; i++) { if (i in a) { n++; s += a[i]; } } return n + ":" + s + ":" + Object.keys(a).length; }
for (var i = 0; i < 3000; i++) sparse([1, 2, 3]);
var sp = [1, , 3]; sp[10] = 4; sp.length = 12;
print("sparse", sparse(sp), sparse([1, 2, 3]), sparse(Object.assign([], { 5: 1 })), sparse(new Array(5)));

function strs(a, b) { var s = a + b; s += "x"; s = s + 1 + 2; return s.length + s + (a < b) + (a + 1 < b + 1); }
for (var i = 0; i < 3000; i++) strs("a", "b");
print("strings", strs("a", "b"), strs("", ""), strs("10", "9"), strs(1, 2), strs("é", "𝔘"), strs([1], [2]), strs({}, null));

function labels(n) { var c = 0; a: { b: { if (n > 0) break a; c += 1; } c += 10; } c += 100; do { c += 1000; if (n) continue; c += 10000; } while (false); return c; }
for (var i = 0; i < 3000; i++) labels(i & 1);
print("labels", labels(0), labels(1));

function evalish(x) { return eval("x + 1"); }
function withArgs() { return arguments.length + [].slice.call(arguments).join(); }
for (var i = 0; i < 500; i++) { evalish(i); withArgs(i, i); }
print("eval", evalish(1), withArgs(1, 2, 3), withArgs());

function tdz(x) { try { return y + x; } catch (e) { return e.constructor.name; } let y = 1; }
function tdz2(x) { if (x) { let y = x; return y; } return typeof z; var z; }
for (var i = 0; i < 3000; i++) { tdz(i); tdz2(i & 1); }
print("tdz", tdz(1), tdz2(0), tdz2(5));
function sw2(o) { with (o) { return typeof a + typeof b; } }
for (var i = 0; i < 100; i++) sw2({ a: 1 });
print("with", sw2({ a: 1, b: "B" }), sw2({}));
