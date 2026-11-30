// What a tier decides from a value's kind: truthiness, typeof, strict equality, nullish tests and
// TDZ checks, over every kind of value including BigInt, Symbol, ropes, callable objects and proxies.
var vals = [0, -0, NaN, 1, -1, 0.5, Infinity, "", "0", "a", "a" + "b", 0n, 1n, -1n, 2n ** 100n, true, false, null, undefined,
  {}, [], [0], function () {}, class {}, Symbol("s"), new Proxy({}, {}), new Proxy(function () {}, {}), Math.max, (function () {}).bind(null),
  new Number(0), new String(""), new Boolean(false), Object(0n), /re/, new Date(0)];
function truthy(x) { if (x) return 1; return 0; }
function notx(x) { return !x; }
function tern(x) { return x ? "T" : "F"; }
function andor(x) { return (x && "and") || "or"; }
function loopWhile(x) { var c = 0; while (x && c < 3) c++; return c; }
function tof(x) { return typeof x; }
function isStr(x) { return typeof x === "string"; }
function isFn(x) { return typeof x === "function"; }
function isObj(x) { return typeof x === "object"; }
function isUndef(x) { return typeof x === "undefined"; }
function isNum(x) { return typeof x == "number"; }
function nullish(x) { return x == null; }
function notNullish(x) { return x != null; }
function nco(x) { return x ?? "dflt"; }
function optc(x) { return x?.length; }
for (var r = 0; r < 200; r++) for (var i = 0; i < 6; i++) { var v = vals[i]; truthy(v); notx(v); tern(v); andor(v); loopWhile(v); tof(v); isStr(v); isFn(v); isObj(v); isUndef(v); isNum(v); nullish(v); notNullish(v); nco(v); optc(v); }
var lines = [];
for (var i = 0; i < vals.length; i++) {
  var v = vals[i];
  lines.push(i + ":" + truthy(v) + notx(v) + tern(v) + andor(v) + loopWhile(v) + tof(v) + isStr(v) + isFn(v) + isObj(v) + isUndef(v) + isNum(v) + nullish(v) + notNullish(v) + (typeof nco(v)) + (typeof optc(v)));
}
print(lines.join("\n"));

function seq(a, b) { return a === b; }
function sne(a, b) { return a !== b; }
function leq(a, b) { return a == b; }
for (var r = 0; r < 3000; r++) { seq(r, r); sne(r, 1); leq(r, "1"); }
var pairs = [[NaN, NaN], [0, -0], [-0, 0], [1, 1.0], ["ab", "a" + "b"], ["a".repeat(30), "aaaaaaaaaaaaaaa" + "aaaaaaaaaaaaaaa"], [1n, 1n], [2n ** 100n, 2n ** 100n], [1n, 1], [0n, -0n], [null, undefined], [Symbol.iterator, Symbol.iterator], [Symbol("x"), Symbol("x")], [vals[19], vals[19]], [{}, {}], ["1", 1], [true, 1], [0, ""], [null, 0], [undefined, NaN], ["", 0n], [1n, "1"], [new String("a"), "a"]];
var eqs = [];
for (var i = 0; i < pairs.length; i++) eqs.push("" + (+seq(pairs[i][0], pairs[i][1])) + (+sne(pairs[i][0], pairs[i][1])) + (+leq(pairs[i][0], pairs[i][1])));
print("eq", eqs.join(","));

// TDZ: a let read before its initialization in a hot function and through a closure.
function tdz(flag) {
  if (flag) { try { return early; } catch (e) { return e.constructor.name; } }
  let early = 1;
  return early;
}
for (var i = 0; i < 3000; i++) tdz(false);
print("tdz", tdz(false), tdz(true));
function tdzClosure(n) {
  var f = function () { return later * 2; };
  var r = [];
  for (var i = 0; i < n; i++) { try { r.push(f()); } catch (e) { r.push(e.constructor.name); } }
  let later = 5;
  r.push(f());
  return r.join(",");
}
for (var i = 0; i < 300; i++) tdzClosure(1);
print("tdzClosure", tdzClosure(2));
function tdzLoop(n) { var s = 0; for (let i = 0; i < n; i++) { let x = i * 2; s += x; } return s; }
for (var i = 0; i < 300; i++) tdzLoop(5);
print("tdzLoop", tdzLoop(100));
function constAssign() { const c = 1; try { c = 2; } catch (e) { return e.constructor.name + c; } }
for (var i = 0; i < 3000; i++) constAssign();
print("const", constAssign());

// BigInt arithmetic and comparisons next to Numbers at the same sites.
function badd(a, b) { return a + b; }
function blt(a, b) { return a < b; }
for (var i = 0; i < 3000; i++) { badd(i, 1); blt(i, 5); }
print("bigint", badd(1n, 2n), badd(2n ** 64n, 1n), blt(1n, 2), blt(2, 1n), blt(1n, 1.5), blt(2n ** 64n, Infinity), blt(NaN, 1n), badd("x", 1n));
try { badd(1n, 1); } catch (e) { print("mix", e.constructor.name); }
