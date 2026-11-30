// Loads and calls on values that change type at a hot site: undefined and null receivers, primitives
// with methods, boxed values, getters on primitives' prototypes, typed arrays, strings and BigInts.
function len(x) { return x.length; }
function first(x) { return x[0]; }
function tostr(x) { return x.toString(); }
var s = 0;
for (var i = 0; i < 4000; i++) s += len([1, 2, 3]) + len("ab");
print("len", s);
var vals = [[1, 2], "abc", new Uint8Array(4), { length: 9 }, function (a, b, c) { }, new String("xy"), (function () { return arguments; })(), 5, true, Symbol("q"), 1n];
print("types", vals.map(function (v) { try { return String(len(v)); } catch (e) { return e.constructor.name; } }).join());
for (var k = 0; k < 3; k++) for (var i = 0; i < vals.length; i++) { try { len(vals[i]); } catch (e) { } }
print("again", vals.map(function (v) { try { return String(len(v)); } catch (e) { return e.constructor.name; } }).join());
try { len(undefined); } catch (e) { print("undefined", e.constructor.name, e.message.indexOf("length") >= 0); }
try { len(null); } catch (e) { print("null", e.constructor.name, e.message.indexOf("length") >= 0); }
print("first", [[7], "xyz", new Float64Array([1.5]), { 0: "o" }, 5, null === null].map(function (v) { return String(first(v)); }).join());
try { first(undefined); } catch (e) { print("first undefined", e.constructor.name); }
print("tostr", [1, "a", [1, 2], { }, true, 1n, function f() { }, Symbol("z")].map(function (v) { return tostr(v); }).join("|"));
Number.prototype.extra = function () { return "n" + this; };
String.prototype.extra = function () { return "s" + this; };
Boolean.prototype.extra = function () { return typeof this; };
function extra(x) { return x.extra(); }
for (var i = 0; i < 3000; i++) { extra(1); extra("a"); }
print("protos", extra(1), extra("a"), extra(true), extra.length);
Object.defineProperty(Number.prototype, "self", { get: function () { return typeof this; }, configurable: true });
Object.defineProperty(Number.prototype, "sstrict", { get: function () { "use strict"; return typeof this; }, configurable: true });
function self(x) { return x.self + "/" + x.sstrict; }
print("getters on primitive", self(1), self(2.5), self(NaN));
delete Number.prototype.self; delete Number.prototype.sstrict; delete Number.prototype.extra; delete String.prototype.extra; delete Boolean.prototype.extra;

function arith(a, b) { return a + b; }
for (var i = 0; i < 4000; i++) arith(i, 1);
print("arith", arith(1, 2), arith("a", 1), arith(1, "a"), arith(1.5, 2), arith(2 ** 31, 2 ** 31), arith(2 ** 53, 1), arith(1n, 2n), arith([], {}), arith(null, 1), arith(undefined, 1), arith(true, true));
try { arith(1n, 1); } catch (e) { print("bigint mix", e.constructor.name); }
function cmp(a, b) { return a < b; }
for (var i = 0; i < 4000; i++) cmp(i, 3);
print("cmp", cmp("a", "b"), cmp("10", "9"), cmp(10, "9"), cmp(null, 1), cmp(undefined, 1), cmp(NaN, NaN), cmp(1n, 2), cmp("a", 1));
function idx(a, i) { return a[i]; }
for (var i = 0; i < 4000; i++) idx([1, 2, 3], i & 3);
print("idx", idx([1, 2, 3], -1), idx([1, 2, 3], 1.5), idx([1, 2, 3], "1"), idx("abc", 1), idx([1, 2, 3], 3), idx({ "-0": "negzero" }, -0), idx([1], "length"), idx([1, , 3], 1));
function store(a, i, v) { a[i] = v; return a.length; }
for (var i = 0; i < 4000; i++) store([], i & 7, i);
var arr = [1, 2];
print("store", store(arr, 5, 1), store(arr, "7", 1), store(arr, -1, 1), store(arr, 1.5, 1), store(arr, 4294967294, 1), arr.length, Object.keys(arr).length);
var ta = new Uint8Array(2);
print("typed", store(ta, 0, 300), ta[0], store(ta, 5, 1), ta[5], store(ta, "1", 7), ta[1]);
var frozen = Object.freeze([1, 2]);
print("frozen arr", store(frozen, 0, 9), frozen[0]);
function trunc(x) { return x | 0; }
for (var i = 0; i < 4000; i++) trunc(i * 1.5);
print("trunc", trunc(2 ** 32 + 5), trunc(-1.9), trunc(NaN), trunc(Infinity), trunc("12"), trunc(2 ** 31), trunc(-(2 ** 31) - 1), trunc(1e20));
function sh(x, n) { return [x << n, x >> n, x >>> n]; }
for (var i = 0; i < 4000; i++) sh(i, i & 31);
print("shift", sh(-1, 33).join(), sh(1, 31).join(), sh(2 ** 32, 1).join());
function mod(a, b) { return a % b; }
for (var i = 1; i < 4000; i++) mod(i, 7);
print("mod", mod(-7, 3), mod(7, -3), mod(0, 5), String(mod(-0, 5)), mod(5, 0), mod(5.5, 2), mod(2 ** 53, 3), Object.is(mod(-4, 2), -0));
function div(a, b) { return a / b; }
for (var i = 1; i < 4000; i++) div(i, 7);
print("div", div(1, 0), div(-1, 0), div(0, 0), Object.is(div(-0, 1), -0), div(7, 2), div(2 ** 31, 2));
function mul(a, b) { return a * b; }
for (var i = 1; i < 4000; i++) mul(i, 3);
print("mul", mul(65536, 65536), mul(2 ** 31, 2), Object.is(mul(-1, 0), -0), mul(0.1, 3), mul(94906267, 94906267));
function inc(o) { return ++o.n; }
for (var i = 0; i < 4000; i++) inc({ n: 2147483646 + (i & 3) });
print("inc", inc({ n: 2147483647 }), inc({ n: "5" }), inc({ n: 1.5 }), inc({ n: 9007199254740992 }), String(inc({})), inc({ n: 1n }));
