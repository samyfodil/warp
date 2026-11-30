// Call sites whose callee changes, small callees that throw (inlining candidates), finally blocks,
// and the stack a throw from a hot callee carries.
function sq(x) { return x * x; }
function callF(f, x) { return f(x); }
var s = 0;
for (var i = 0; i < 3000; i++) s += callF(sq, i & 15);
print("mono", s);
print("swap", callF(function (x) { return x + 1; }, 1), callF(Math.abs, -5), callF(String, 12), callF(sq.bind(null, 3), 9), callF(Number, "0x10"));
try { callF(null, 1); } catch (e) { print("notcallable", e.constructor.name); }
try { callF({}, 1); } catch (e) { print("notcallable2", e.constructor.name); }
try { callF(class K {}, 1); } catch (e) { print("classcall", e.constructor.name); }

// A global function redefined while a caller is hot.
function g1(x) { return x + 1; }
function useG(x) { return g1(x); }
var acc = 0;
for (var i = 0; i < 3000; i++) { if (i === 2000) g1 = function (x) { return x - 1; }; acc += useG(i); }
print("redef", acc);

// A tiny callee that throws on one input.
function check(x) { if (x === 1777) throw new RangeError("bad " + x); return x; }
function loopCheck(n) {
  var t = 0;
  for (var i = 0; i < n; i++) {
    try { t += check(i); } catch (e) { t = -t; print("caught", e.message, t); }
  }
  return t;
}
print("loopCheck", loopCheck(3000));

// The throw escapes the hot function through a finally.
var fin = [];
function thrower(i) { if (i === 2500) throw { code: i }; return i; }
function withFinally(i) { try { return thrower(i); } finally { fin.push(i === 2500 ? "f2500" : null); } }
try { for (var i = 0; i < 3000; i++) withFinally(i); } catch (e) { print("escaped", e.code, fin.filter(Boolean).join(), fin.length); }

// Finally overriding return and break inside hot loops.
function finRet(i) { try { if (i % 2) throw i; return "try"; } catch (e) { return "catch"; } finally { if (i % 3 === 0) return "finally"; } }
var counts = {};
for (var i = 0; i < 3000; i++) { var r = finRet(i); counts[r] = (counts[r] || 0) + 1; }
print("finRet", JSON.stringify(counts));
function finBreak(n) { var c = 0; for (var i = 0; i < n; i++) { try { if (i === 5) throw 1; c++; } catch (e) { c += 100; } finally { if (i === 7) break; } } return c; }
for (var i = 0; i < 300; i++) finBreak(3);
print("finBreak", finBreak(20));

// Error stacks from a throw deep in hot frames.
function lvl3(x) { if (x > 2990) throw new Error("deep " + x); return x; }
function lvl2(x) { return lvl3(x) + 1; }
function lvl1(x) { return lvl2(x) + 1; }
for (var i = 0; i < 3000; i++) {
  try { lvl1(i); } catch (e) { if (i === 2995) print("stack", e.stack.split("\n").slice(0, 4).map(function (l) { return l.trim().split(" ")[1]; }).join(" < ")); }
}

// Throws of every kind from a hot site.
function throwKind(k) {
  switch (k) {
    case 0: return null.x;
    case 1: return undefined();
    case 2: return notDefinedVar;
    case 3: throw 3;
    case 4: throw "str";
    case 5: throw undefined;
    case 6: return new Array(-1);
    case 7: return Symbol() + "";
    case 8: return BigInt(1) + 1;
    case 9: return ({}).x.y;
  }
  return k;
}
var kinds = [];
for (var i = 0; i < 2000; i++) {
  try { throwKind(10); throwKind(i % 10); } catch (e) { if (i >= 1990) kinds.push(e === undefined ? "undef" : typeof e === "object" ? e.constructor.name : typeof e + ":" + e); }
}
print("kinds", kinds.join(","));

// Recursion: hot, deep, and overflowing.
function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2); }
print("fib", fib(20));
function depth(n) { return n === 0 ? 0 : 1 + depth(n - 1); }
for (var i = 0; i < 100; i++) depth(50);
print("depth", depth(1000));
function forever(n) { return forever(n + 1) + 1; }
try { forever(0); } catch (e) { print("overflow", e.constructor.name); }
var afterOverflow = 0;
for (var i = 0; i < 1000; i++) afterOverflow += sq(i & 7);
print("afterOverflow", afterOverflow);

// arguments, rest, defaults, spread, apply, call, bind at hot sites.
function argsLen() { return arguments.length; }
function argsAlias(a) { arguments[0] = 99; return a; }
function argsStrict(a) { "use strict"; arguments[0] = 99; return a; }
function rest(a, ...r) { return a + r.length; }
function defs(a, b = a + 1, c = b * 2) { return a + b + c; }
var t = 0;
for (var i = 0; i < 3000; i++) t += argsLen(1, 2, i) + argsAlias(i) + argsStrict(i) + rest(i, 1, 2) + defs(i);
print("args", t, argsLen(), argsAlias(), argsStrict(), rest(1), defs(1, undefined, 0), defs(1, null));
var arr = [1, 2, 3, 4];
function sum4(a, b, c, d) { return a + b + c + d; }
t = 0;
for (var i = 0; i < 3000; i++) t += sum4(...arr) + sum4.apply(null, arr) + sum4.call(null, 1, 2, 3, 4) + Math.max(...arr);
print("spread", t, sum4(...[1, 2]), sum4.apply(null, { length: 4, 0: 1, 1: 1, 2: 1, 3: 1 }));

// this at a hot call site: sloppy boxing, strict primitive, method vs plain call.
function sloppyThis() { return typeof this; }
function strictThis() { "use strict"; return typeof this; }
var tt = [];
for (var i = 0; i < 3000; i++) { sloppyThis.call(i); strictThis.call(i); }
tt.push(sloppyThis.call(1), strictThis.call(1), sloppyThis.call(null) === typeof globalThis, strictThis.call(null), strictThis(), sloppyThis.call("s"));
print("this", tt.join(","));

// Constructors: new.target, returning objects, subclassing builtins.
function Ctor(x) { if (!new.target) return "no new"; this.x = x; if (x === 2999) return { other: true }; }
var c;
for (var i = 0; i < 3000; i++) c = new Ctor(i);
print("ctor", JSON.stringify(c), Ctor(1), new Ctor(5).x);
class MyArr extends Array { sum() { return this.reduce((a, b) => a + b, 0); } }
var ma;
for (var i = 0; i < 1000; i++) { ma = MyArr.from([i, 1, 2]); }
print("subclass", ma.sum(), ma instanceof MyArr, ma.map(x => x * 2) instanceof MyArr, MyArr.of(1, 2).length);
class A { constructor(v) { this.v = v; } get dbl() { return this.v * 2; } static make(v) { return new this(v); } }
class B extends A { constructor(v) { super(v + 1); } get dbl() { return super.dbl + 1; } }
t = 0;
for (var i = 0; i < 3000; i++) t += B.make(i).dbl;
print("classes", t);
