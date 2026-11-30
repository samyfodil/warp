// Built-in functions and constructors reached from hot code: new Map/Set/Date/Promise/Error/Array/
// RegExp/Uint8Array, subclasses of them, call/apply/bind of built-ins, Reflect.construct, built-ins
// patched or shadowed after warm-up, and calls with wrong receivers and odd arguments.
function mkMap(i) { return new Map([[i, i]]); }
function mkSet(i) { return new Set([i, i]); }
function mkDate(i) { return new Date(2020, 0, 1 + (i % 28)); }
function mkErr(i) { return new RangeError("e" + i); }
function mkArr(i) { return new Array(i % 5); }
function mkRe(i) { return new RegExp("a" + (i % 3), "g"); }
function mkTA(i) { return new Uint8Array(i % 7); }
var s = 0;
for (var i = 0; i < 3000; i++) { s += mkMap(i).size + mkSet(i).size + mkDate(i).getDate() + mkErr(i).message.length + mkArr(i).length + mkRe(i).source.length + mkTA(i).length; }
print("construct", s);
print("shapes", mkMap(1).get(1), mkSet(2).has(2), mkDate(0).getMonth(), mkErr(5) instanceof RangeError, mkArr(3).length, mkRe(1).flags, mkTA(5).byteLength);
try { Map(); } catch (e) { print("call Map", e.constructor.name); }
try { new Math.max(); } catch (e) { print("new max", e.constructor.name); }
try { new (function () { }.bind())(); print("new bound ok"); } catch (e) { print("new bound", e.constructor.name); }
print("noNew", typeof Error("x"), Array(3).length, typeof Date(), Object(1) instanceof Number, String(1), typeof Symbol());
try { new Symbol(); } catch (e) { print("new Symbol", e.constructor.name); }

class MyMap extends Map { constructor(x) { super(x); this.extra = 1; } get(k) { return "MyMap " + super.get(k); } }
class MyErr extends Error { constructor(m) { super(m); this.name = "MyErr"; } }
class MyArr extends Array { sum() { return this.reduce(function (a, b) { return a + b; }, 0); } }
class MyPromise extends Promise { }
function mk(C, a) { return new C(a); }
for (var i = 0; i < 3000; i++) { mk(MyMap, [[1, 2]]); mk(MyErr, "m"); mk(MyArr, 3); }
var mm = mk(MyMap, [[1, 2]]);
print("subclass", mm.get(1), mm.extra, mm instanceof Map, mk(MyErr, "boom").toString(), mk(MyErr, "x") instanceof Error, mk(MyArr, 3).length, MyArr.from([1, 2, 3]).sum(), MyArr.of(4, 5).map(function (x) { return x; }) instanceof MyArr);
print("promise", mk(MyPromise, function (res) { res(1); }) instanceof MyPromise, Object.getPrototypeOf(mk(MyPromise, function () { }).then()) === MyPromise.prototype);

function callIt(f, th, a, b) { return f.call(th, a, b); }
function applyIt(f, th, args) { return f.apply(th, args); }
function bindIt(f, th, a) { return f.bind(th, a)(2); }
for (var i = 0; i < 3000; i++) { callIt(Math.max, null, i, 5); applyIt(Math.min, null, [i, 5]); bindIt(Math.pow, null, 2); }
print("call", callIt(Math.max, null, 1, 9), callIt(Array.prototype.concat, [1], [2], 3).join(), callIt(String.prototype.slice, "hello", 1, 3), callIt(Object.prototype.toString, [], 0), callIt(Number.prototype.toFixed, 1.005, 2));
print("apply", applyIt(Math.max, null, [1, 2, 3]), applyIt(Math.max, null, []), applyIt(Array.prototype.slice, [1, 2, 3], [1]).join(), applyIt(String.fromCharCode, null, [72, 105]), applyIt(function () { return arguments.length; }, null, { length: 3 }));
print("bind", bindIt(Math.pow, null, 3), bindIt(Array.prototype.indexOf, [5, 6, 7], 7), bindIt(String.prototype.padStart, "ab", 4), bindIt(function (a, b) { return this.k + a + b; }, { k: 10 }, 1));
for (var bad of [function () { return callIt(String.prototype.slice, null, 1); }, function () { return callIt(Map.prototype.get, {}, 1); }, function () { return applyIt(Math.max, null, 5); }, function () { return callIt(Date.prototype.getTime, {}); }, function () { return callIt(Array.prototype.map, [1], 5); }, function () { return callIt(undefined, null); }, function () { return callIt(Set.prototype.add, new Map(), 1); }]) {
  try { print("bad", bad()); } catch (e) { print("bad", e.constructor.name); }
}

// call/apply/bind patched or shadowed
function viaCall(f) { return f.call(null, 1); }
for (var i = 0; i < 3000; i++) viaCall(Math.abs);
var origCall = Function.prototype.call;
Function.prototype.call = function () { return "patched call"; };
print("patched call", viaCall(Math.abs), viaCall(function (x) { return x; }));
Function.prototype.call = origCall;
print("restored call", viaCall(Math.abs));
var f1 = function (x) { return x + 1; };
f1.call = function () { return "own call"; };
print("own call", viaCall(f1));
var origBind = Function.prototype.bind;
Function.prototype.bind = function () { return function () { return "patched bind"; }; };
print("patched bind", bindIt(Math.pow, null, 2));
Function.prototype.bind = origBind;
print("restored bind", bindIt(Math.pow, null, 2));
var origApply = Function.prototype.apply;
Function.prototype.apply = function () { return "patched apply"; };
print("patched apply", applyIt(Math.max, null, [1, 2]));
Function.prototype.apply = origApply;

// built-in functions replaced on their objects after sites cached them
function useMath(x) { return Math.floor(x) + Math.max(x, 1); }
function useJSON(o) { return JSON.stringify(o); }
function useObj(o) { return Object.keys(o).length; }
function useArr(a) { return Array.isArray(a); }
for (var i = 0; i < 3000; i++) { useMath(i + 0.5); useJSON({ a: i }); useObj({ a: 1 }); useArr([]); }
var oF = Math.floor, oS = JSON.stringify, oK = Object.keys, oI = Array.isArray;
Math.floor = function (x) { return -1; };
JSON.stringify = function () { return "patched json"; };
Object.keys = function () { return [1, 2, 3, 4]; };
Array.isArray = function () { return "patched isArray"; };
print("patched", useMath(2.5), useJSON({}), useObj({}), useArr([]));
Math.floor = oF; JSON.stringify = oS; Object.keys = oK; Array.isArray = oI;
print("restored", useMath(2.5), useJSON({ a: [1, { b: 2 }] }), useObj({ a: 1, b: 2 }), useArr([]), useArr({}));
var Mathsaved = Math;
Math = { floor: function () { return "global Math replaced"; }, max: function () { return 0; } };
print("global", useMath(2.5));
Math = Mathsaved;
print("global restored", useMath(2.5));
Object.defineProperty(Math, "floor", { value: function () { return "frozen floor"; }, writable: false, configurable: true });
print("defineProperty", useMath(2.5));
Object.defineProperty(Math, "floor", { value: oF, writable: true, configurable: true, enumerable: false });
print("restored2", useMath(2.5));

// Array builtins on array-likes, strings, holes and with callbacks that mutate
function viaSlice(a) { return Array.prototype.slice.call(a, 1).join(); }
function viaMap(a, f) { return Array.prototype.map.call(a, f).join(); }
for (var i = 0; i < 3000; i++) { viaSlice([1, 2, 3]); viaMap("abc", function (c) { return c + c; }); }
print("arraylike", viaSlice("abc"), viaSlice({ length: 3, 0: "a", 1: "b", 2: "c" }), viaSlice((function () { return arguments; })(1, 2, 3)), viaMap({ length: 2, 0: 1 }, function (x) { return x; }), viaMap([1, , 3], function (x) { return x * 2; }));
var arr = [1, 2, 3, 4, 5];
print("mutating callbacks", arr.map(function (x, i, a) { if (i == 0) a.length = 3; return x; }).join(), [1, 2, 3].filter(function (x, i, a) { a.push(9); return x < 3; }).join(), [3, 2, 1].sort(function (a, b) { return a - b; }).join(), [1, 2, 3].reduceRight(function (a, b) { return a + "-" + b; }));
print("sort", [3, 1, 2].sort(function () { return 0; }).join(), ["b", undefined, "a", , "c"].sort().join(), [10, 9, 1].sort().join(), [1, 2, 3].sort(function (a, b) { return b - a; }).join(), [2, 1].sort(undefined).join());
try { [1, 2].sort(5); } catch (e) { print("sort bad", e.constructor.name); }
print("indexOf", [NaN].indexOf(NaN), [NaN].includes(NaN), [1, 2, 3].indexOf(3, -1), [1, 2, 3].lastIndexOf(1, -5), "abc".indexOf("", 10), "abc".includes(""), [-0].indexOf(0));
print("strings", "a-b-c".split("-", 2).join(), "abc".split("").join(), "aXbXc".replace(/x/gi, function (m, off) { return off; }), "abc".replace("b", "$&$&"), "x".repeat(3), "  p ".trim() + "|", "abc".at(-1), "ß".toUpperCase(), "İ".toLowerCase().length);
print("numbers", (255).toString(16), (0.1 + 0.2).toFixed(2), (1e21).toString(), (-1.5).toFixed(0), Number("0x1f"), Number(""), Number(" 12 "), parseInt("08"), parseFloat("1e3x"), (123.456).toPrecision(4), Number.MAX_SAFE_INTEGER + 2);
print("json", JSON.stringify({ a: [1, { b: undefined, c: function () { } }], d: new Date(0), e: NaN, f: -0 }), JSON.parse("[1,{\"a\":2}]", function (k, v) { return typeof v == "number" ? v * 2 : v; })[1].a, JSON.stringify("\ud800"), JSON.stringify({ toJSON() { return 7; } }));
