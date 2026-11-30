// Operations whose result nothing uses but whose evaluation throws or calls user code: a tier that
// drops an unused speculative op (or its guard) loses the throw, the valueOf call or the TDZ error.
function t(f) { try { f(); return "none"; } catch (e) { return e.constructor.name; } }
for (var i = 0; i < 200; i++) t(function () { var a = i, b = 2; a + b; a * b; -a; a < b; a | b; a >>> b; });
print("plus", t(function () { +0n; }), t(function () { var x = 1n; +x; }), t(function () { +Symbol(); }));
print("add", t(function () { 1n + 1; }), t(function () { var a = 1n, b = 1; a + b; }), t(function () { "str" + { valueOf: String.prototype.valueOf }; }));
print("sub", t(function () { 1n - 1; }), t(function () { Symbol() - 1; }), t(function () { 2 * Symbol(); }), t(function () { 1 / 1n; }), t(function () { 1n % 0n; }));
print("bits", t(function () { 1n >>> 0n; }), t(function () { var s = Symbol(); s | 0; }), t(function () { 1n << 1; }), t(function () { ~Symbol(); }), t(function () { -Symbol(); }));
print("cmp", t(function () { Symbol() < 1; }), t(function () { 1n > Symbol(); }), t(function () { var o = { valueOf() { throw new RangeError(); } }; o < 1; }), t(function () { var o = { [Symbol.toPrimitive]() { throw new EvalError(); } }; o == 1; }));
var log = [];
var counted = { valueOf: function () { log.push("v"); return 1; }, toString: function () { log.push("s"); return "1"; } };
print("calls", t(function () { counted * 2; counted + 1; -counted; counted < 1; counted | 0; counted >>> 1; counted == 1; `${counted}`; +counted; ~counted; }), log.join(""));
class Derived extends Object {
  constructor(probe) {
    if (probe) { try { (() => { this; })(); } catch (e) { print("this", e.constructor.name); } }
    super();
  }
}
new Derived(true);
print("tdz", t(function () { early; let early = 1; }), t(function () { typeof early2; let early2 = 1; }));
function loopUnused(n, v) { for (var i = 0; i < n; i++) { i * v; i + v; } return n; }
for (var i = 0; i < 300; i++) loopUnused(3, i);
log = [];
print("loop", t(function () { loopUnused(3, counted); }), log.join(""), t(function () { loopUnused(2, 1n); }));
