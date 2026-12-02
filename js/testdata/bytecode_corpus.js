// The corpus of TestBytecodeGolden (engine/bytecode_golden_test.go): programs compiled and marshaled
// to pin what the compiler emits. A line starting with "//// " begins a snippet and names it; the text
// above the first one is ignored. A name starting "module: " compiles as a module, "eval: " as a
// direct-eval unit, and anything else as a script. A name starting "repeat N: " stands for its text N
// times over, $i in each the repetition's index. Snippets are compiled, never run.
//
// Every opcode the compiler can emit, and every optimization switch in internal/compiler, must show
// up here (TestBytecodeCorpusCoversEveryEmittedOp, TestBytecodeCorpusSeesEveryKnob). The hash covers
// the marshaled bytes, source text included, so an edit here moves it as a compiler change does and
// takes a bytecode.Generation bump before the golden can be regenerated.

//// arith
var a = 7, b = 3;
var r = [a + b, a - b, a * b, a / b, a % b, a ** b, -a, +a, ~a, !a,
  a & b, a | b, a ^ b, a << b, a >> b, a >>> b];
//// compare
var a = 1, b = "1";
var r = [a == b, a != b, a === b, a !== b, a < b, a <= b, a > b, a >= b,
  a in {1: 1}, a instanceof Object, typeof a, void a];
//// logical
var a = 0, b = null, c = {};
var r = [a && b, a || c, b ?? c, (a &&= 1), (b ||= 2), (c ??= 3)];
r[0] ||= 1; r[1] &&= 2; r[2] ??= 3;
//// update and compound assignment
var i = 0, o = {n: 1}, a = [1];
i++; ++i; i--; --i; o.n++; --o.n; a[0]++;
o["n"] += 2; a[i] *= 3; o.n **= 2; i <<= 1; i >>>= 1; i %= 3;
//// strings
var s = "a" + "b", t = 'x' + s + 1 + null + undefined + true + 2n;
var u = s + t; u += "c";
var l = (s + t).length, k = String(s).length;
//// numbers
var r = [0, 1, -1, 65535, 65536, 1e21, 0.1, -0, NaN, Infinity, 0x10, 0b11, 0o7, 1_000,
  2n ** 64n, -5n, 7n / 2n, 7n % 2n, 1n << 3n, ~1n];
//// coercion
var a = "5", b = 2;
var r = [a * b, a - 0, +a, a + b, `x${a}y${b}z`, a == 5, null == undefined, NaN != NaN,
  [] + {}, [] == false];
//// conditional and comma
var a = 1, r = a ? "y" : "n", q = a > 0 ? a < 5 ? 1 : 2 : 3, c = (a, a + 1, a + 2);
for (var i = 0, j = 10; i < j; i++, j--) { }
//// typeof
var a = 1;
var r = [typeof a === "number", typeof a == "string", typeof undeclared === "undefined",
  typeof a !== "function", typeof null, typeof Symbol(), typeof 1n, typeof {},
  typeof function () { }];
//// nullish tests
var a = null;
var r = [a == null, a != null, a === null, a !== null, a === undefined, a !== undefined,
  a == undefined, void 0 === a];
if (a == null) r = 1;
//// delete
var o = {a: 1, b: 2}, k = "b";
delete o.a; delete o[k]; delete o["a"];
var a = [1]; delete a[0]; delete globalThis.zz;
//// optional chaining
var o = {f() { return {g: 1}; }};
var r = [o?.f?.().g, o?.["f"]?.(), o.x?.y.z, o.f?.(), o?.x?.[1], (o?.f)()];
//// spread
var a = [1, 2], o = {p: 1};
function f(x, y, z) { return x + y + z; }
var r = [...a, 3, ...a], s = {...o, q: 2, ...null}, c = f(...a, 3), n = new Array(...a),
  m = Math.max(...a);
//// template literals
var a = 1, b = 'x';
var r = `p${a}q${b}r`, s = `${a}`, t = `plain`, u = `${a}${b}`;
function tag(s, ...v) { return s.raw.join('|') + v; }
var w = tag`a${a}\n${b}`, x = tag`bad \unicode`, y = tag``;
//// regexp literals
var r = /a+b/gi, s = /(?<n>x)\d/u, t = /[/]/.source;
var m = "abc".match(/b/), k = "a-b".split(/-/), u = "aXb".replace(/x/i, "-");
//// bigint
var a = 10n, b = 3n;
var r = [a + b, a - b, a * b, a / b, a % b, a ** b, -a, ~a, a & b, a | b, a ^ b, a << b, a >> b,
  a < b, a == 10, a === 10n, typeof a];
a++; --b;
//// scoping
var a = 1; let b = 2; const c = 3;
{ let b = 4; const c = 5; var d = b + c; }
function g() { return a + b + c + d; }
var h = g();
//// temporal dead zone
function f() { return x; let x = 1; }
function g() { { x; } let x; }
function h() { let y = (() => y)(); }
try { f(); } catch (e) { }
//// closures
function counter() {
  var n = 0;
  return { inc() { return ++n; }, get v() { return n; }, add(k) { n += k; return () => n + k; } };
}
var c = counter(); c.inc(); c.add(2);
//// closure capture by value
function mk(a, b) { var k = a * 2; return function (x) { return x + k + b; }; }
var f = mk(1, 2), r = f(3);
for (let i = 0; i < 3; i++) { setTimeout(() => i, 0); }
//// loops
var s = 0;
for (var i = 0; i < 10; i++) { if (i === 3) continue; if (i === 8) break; s += i; }
var j = 0; while (j < 5) j++;
do { j--; } while (j > 0);
outer: for (var a = 0; a < 3; a++) {
  for (var b = 0; b < 3; b++) { if (b == 1) continue outer; if (a == 2) break outer; }
}
//// for in
var o = {a: 1, b: 2}, s = "";
for (var k in o) { s += k + o[k]; }
for (const k in [1, 2]) s += k;
for (var k2 in null) { }
for (let k3 in o) { delete o[k3]; }
//// for of
var a = [1, 2, 3], s = 0;
for (var x of a) s += x;
for (const y of "ab") s += y;
for (let [p, q] of [[1, 2]]) s += p + q;
for (const z of new Set([1])) s += z;
for (var w of a) { if (w == 2) break; }
//// for of map
var m = new Map([[1, 2], [3, 4]]), s = 0;
for (const [k, v] of m) { s += k * v; }
for (const e of m) s += e[0];
for (var [a, b] of m.entries()) s += a;
//// switch
function f(x) {
  switch (x) {
    case 1: return "a";
    case 2: case 3: x++; break;
    default: return "d";
    case "s": { let y = x; return y; }
  }
  return x;
}
var r = f(1) + f(2) + f(9);
//// try catch finally
function f() { try { throw new Error("x"); } catch (e) { return e.message; } finally { g(); } }
function g() { try { return 1; } finally { return 2; } }
function h() {
  try { } catch { }
  try { throw 1; } catch ({message}) { }
  for (var i = 0; i < 2; i++) { try { continue; } finally { break; } }
}
f(); g();
//// throw
function f(x) { if (x) throw new TypeError("t"); throw x; }
try { f(1); } catch (e) { }
try { null.x; } catch (e) { }
try { undefined(); } catch (e) { }
//// labels and blocks
a: { b: { break a; } }
c: for (;;) { d: while (1) { break c; } }
var x = 1; { function inner() { return x; } }
if (x) function annexb() { } else ;
//// calls
function f(a, b) { return a + b; }
var o = {m(x) { return x; }, n: {m: f}};
var r = [f(1, 2), o.m(1), o.n.m(1, 2), o["m"](1), f.call(null, 1, 2), f.apply(null, [1, 2]),
  (0, o.m)(1), new f(1, 2)];
(function () { return 1; })(); (() => 2)();
//// new
function F(a) { this.a = a; }
F.prototype.m = function () { return this.a; };
var f = new F(1), g = new F, h = new (F)(2), k = new F(...[1]), n = new new Function("this.x = 1")();
function nt() { return new.target; }
//// this and arguments
function f() { return this; }
function g() { return arguments.length; }
function h(a, b) { arguments[0] = 9; return a + arguments[1]; }
function k(a) { "use strict"; arguments[0] = 9; return a; }
function l() { return arguments; }
var o = {f, g, h, k, l};
//// parameters
function f(a, b = 2, ...c) { return a + b + c.length; }
function g({x, y = 1}, [z, ...w] = [1]) { return x + y + z; }
function h(a, a2 = a, b = () => a) { var a; return b(); }
var arrow = (a, b = 1, ...r) => a + b + r.length;
//// destructuring
var [a, , b = 2, ...c] = [1, 2, undefined, 4, 5], {x, y: {z = 1} = {}, ...rest} = {x: 1, q: 2};
[a, b] = [b, a]; ({x, y: a} = {x: 1});
var [[d], {e}] = [[1], {e: 2}];
let [f = g()] = []; function g() { return 1; }
for (var [k, v] of [[1, 2]]) { }
//// destructuring in generator and async bodies
function* gen(a) { var [p, q] = a; yield p + q; }
async function af(a) { let [p, , q] = a; await p; return q; }
//// negated literals
var tf = [!0, !1, !!"x", !null];
//// strict equality as branches
function eqb(a, b) { if (a === b) return 1; if (a !== b) return 2; switch (a) { case 1: return 3; case "x": return 4; default: return 5; } }
//// index keys in an object pattern
var {0: a0, 1: a1 = 2, "01": a2, ...ar} = [1, 2];
//// for-of in an async body
async function fa(a, m) { let s = 0; for (const x of a) s += await x; for (const [k, v] of m) s += k * v; return s; }
//// object literals
var k = "dyn", o = {a: 1, "b": 2, 3: 3, [k]: 4, [k + 1]() { return 1; }, get g() { return 1; },
  set g(v) { }, get [k]() { return 1; }, async am() { }, *gen() { }, async *ag() { },
  __proto__: null, f: function () { }, h: () => 1, ["x"]: 5, a2: 1, a3: 2};
//// array literals
var a = [], b = [1, 2, 3], c = [1, , 3], d = [[1], [2, [3]]], e = [1.5, 2.5], f = ["a", "b"],
  g = [{}, {}], h = new Array(5), i = new Array(1, 2), j = Array(3), k = [];
k.push(1); k.push(2);
var l = b.length, m = b[0], n = b[b.length - 1];
b[1] = 5; b[7] = 1;
//// classes
class A {
  x = 1; static s = 2; #p = 3; static #sp = 4;
  constructor(a) { this.a = a; }
  get p() { return this.#p; } set p(v) { this.#p = v; }
  #m() { return this.#p; } m() { return this.#m(); }
  static sm() { return A.#sp; }
  static { A.z = 1; }
  [Symbol.iterator]() { } static async *sg() { }
  has(o) { return #p in o; }
}
class B extends A {
  y = 2;
  constructor() { super(1); super.m(); }
  m() { return super.m() + super.x; }
  static sm() { return super.sm(); }
}
new B().m();
//// class expressions
var C = class Named { static n = Named; m() { return Named; } },
  D = class extends C { }, E = class { constructor() { return {}; } },
  F = class extends null { }, o = {K: class { }};
new E;
class G extends (0, C) { constructor(...a) { super(...a); } }
//// private methods and accessors
class A {
  #a = 1;
  get #g() { return this.#a; } set #g(v) { this.#a = v; }
  static #s() { return 1; } static get #sg() { return 2; }
  test() { this.#g = 5; this.#g += 1; return this.#g + A.#s() + A.#sg + this.#a; }
}
//// generators
function* g(a) { var x = yield a; yield* [1, 2]; yield* h(); return x; }
function* h() { try { yield 1; } finally { yield 2; } }
var it = g(1); it.next(); it.next(2); it.return(3); it.throw(new Error);
//// async
async function f(a) { var x = await a; try { await g(); } catch (e) { } finally { await 1; } return x; }
async function g() { for await (const v of [1, 2]) { } await Promise.resolve(); }
var af = async () => await 1, o = {async m() { await 1; }};
f(1).then(function () { });
//// async generators
async function* ag() { yield 1; yield* [2]; var x = await 3; for await (const v of ag2()) yield v; return x; }
async function* ag2() { yield await 1; }
(async () => { for await (const v of ag()) { } })();
//// symbols and iterators
var o = {[Symbol.iterator]() {
  var i = 0;
  return {next() { return {done: i++ > 2, value: i}; }, return() { return {}; }};
}};
var a = [...o], [x, y] = o;
for (var v of o) { if (v) break; }
for (var w of o) { throw w; }
//// with
var o = {a: 1}, b = 2;
with (o) { a = 3; b = a + b; var c = typeof a; delete a; a++; (function () { return a; })(); }
//// direct eval
var x = 1;
function f() { var y = 2; return eval("x + y"); }
function g() { eval("var z = 3"); return z; }
function h(a = eval("1")) { return a; }
var r = eval("1 + 1"), e = (0, eval)("x");
function k() { "use strict"; return eval("var q = 1; q"); }
class E { #p = 1; static #s = 2; m() { return eval("this.#p + E.#s"); } }
//// new Function and dynamic import
var f = new Function("a", "b", "return a + b"), g = Function("return this")();
var p = import("m"), q = import("n", {with: {type: "json"}});
function h() { return import("o"); }
//// globals
var gv = 1; let gl = 2; const gc = 3;
function gf() { return gv + gl + gc; }
class GK { }
gv = 4; gl = 5; globalThis.zz = gf(); zz2 = 1; delete globalThis.zz2;
typeof undeclaredName;
try { undeclaredName2; } catch (e) { }
//// strict mode
"use strict";
var o = {}; Object.freeze(o);
function f(a) { a = 2; return arguments[0]; }
try { o.x = 1; } catch (e) { }
try { undeclared = 1; } catch (e) { }
try { delete Object.prototype; } catch (e) { }
var g = function () { return this; };
//// explicit resource management
{ using a = {[Symbol.dispose]() { }}; using b = null; var r = 1; }
async function f() {
  await using c = {[Symbol.asyncDispose]() { }};
  for (using d of []) { }
  for (await using e of []) { }
}
//// property update
var o = {a: 1, [1]: 2}, k = "a", a = [0];
var r = [o.a++, ++o.a, o[k]--, --o[k], a[0]++, ++a[0], o["a"]++];
o.a **= 2; o[k] ||= 3; a[0] ??= 4;
//// accessors on prototypes
var o = {get a() { return this._a; }, set a(v) { this._a = v; }}, p = Object.create(o);
p.a = 1;
var r = p.a + o.a;
Object.defineProperty(o, "b", {get() { return 1; }, configurable: true});
//// array methods
var a = [3, 1, 2], s = 0;
a.forEach(function (x) { s += x; });
var r = a.reduce(function (p, q) { return p + q; }, 0), m = a.map(function (x) { return x * 2; });
a.forEach((x, i, arr) => { s += x + i; });
var t = a.map(x => x + 1).reduce((p, q) => p + q, 0), u = a.reduce((p, q) => p + q);
//// array method calls
var a = [3, 1, 2], f = (x) => x;
a.forEach(f);
var r = a.map(f).reduce(function (p, q) { return p + q; }, 0),
  n = a.filter(function (x) { return x > 1; }).length,
  i = a.indexOf(2), j = a.slice(1, 2), k = a.concat([1]), l = a.join("-");
//// builtin folds
var a = [1, 2, 3], o = {k: 1}, s = "hello", m = new Map([[1, 2]]), t = 0;
for (var i = 0; i < 3; i++) {
  t += a.pop(); a.push(i); t += a.shift(); a.push(1);
  if (o.hasOwnProperty("k")) t++;
  t += s.indexOf("l") + s.indexOf("l", 1);
  t += s.slice(1, 3).length + a.slice(0, 1).length;
  t += a.indexOf(2);
  t += m.get(1); if (m.has(1)) m.set(1, t);
}
//// namespace folds
var x = 1.5, s = 0, a = [1], t = "abc";
for (var i = 0; i < 10; i++) {
  s += Math.floor(x) + Math.ceil(x) + Math.trunc(x) + Math.abs(x) + Math.sqrt(x) + Math.round(x)
    + Math.max(x, i) + Math.min(x, i);
  if (Array.isArray(a)) s++;
  if (Number.isInteger(x) || Number.isFinite(x) || Number.isNaN(x)) s++;
  a.push(i); s += t.charCodeAt(i % 3);
}
//// conversion calls
var n = Number("5"), s = String(5), l = String(n).length, b = Boolean(n), o = Object(1), str = String("x");
function f(x) { return Number(x) + String(x).length; }
var p = parseInt("5") + parseFloat("1.5") + isNaN(n);
//// regexp folds
var s = "abc", n = 0;
for (var i = 0; i < 4; i++) {
  if (/b/.test(s)) n++;
  var m = /(a)(b)/.exec(s);
  if (/^a/.test(s)) n++;
  var parts = s.split(/,/);
  n += parts.length + (m ? m.length : 0);
  if (/x|y/.test(s)) n--;
}
//// counted loops
var s = 0, a = [1, 2, 3, 4, 5, 6, 7, 8];
for (var i = 0; i < 8; i = i + 1) { s = s + a[i]; }
for (var j = 0; j < a.length; j++) { s += a[j] * 2; }
for (var k = a.length - 1; k >= 0; k--) { s -= a[k]; }
for (var q = 0; q < 4; q++) { a[q] = q; }
//// packed number arrays
function sum(a) { var s = 0; for (var i = 0; i < a.length; i++) { s += a[i]; } return s; }
function fill(n) { var a = new Array(n); for (var i = 0; i < n; i++) { a[i] = i * 2; } return a; }
var r = sum(fill(100)), b = [];
for (var i = 0; i < 10; i++) { b[i] = i; b.push(i); }
//// scalar replaced new Array
function f(n) {
  var a = new Array(8);
  for (var i = 0; i < 8; i++) { a[i] = i; }
  var s = 0;
  for (var j = 0; j < 8; j++) { s += a[j]; }
  return s + n;
}
function g() { var a = new Array(4); a[0] = 1; a[1] = 2; a[2] = 3; a[3] = 4; return a[0] + a[3]; }
f(1); g();
//// array reserve
function f(n) { var a = []; for (var i = 0; i < n; i++) { a.push(i); } return a; }
function g() { var r = []; r.push(1); r.push(2); return r; }
function h() { var a = [], b = []; for (var i = 0; i < 3; i++) { a.push(i); b.push(a); } return b; }
//// inlining and call splice
function sq(x) { return x * x; }
function add(a, b) { return a + b; }
function f(n) { var s = 0; for (var i = 0; i < n; i++) { s = add(s, sq(i)); } return s; }
var g = function (x) { return x + 1; }, h = (x) => x * 2;
function k(n) { var t = 0; for (var i = 0; i < n; i++) { t += g(i) + h(i); } return t; }
f(10); k(10);
//// factories
function make(a, b) { return {a: a, b: b, sum() { return this.a + this.b; }}; }
function pt(x, y) { return [x, y]; }
var s = 0;
for (var i = 0; i < 4; i++) { var p = make(i, 1); s += p.sum() + pt(i, i)[0]; }
//// object literals in loops
var s = 0;
for (var i = 0; i < 5; i++) {
  var o = {a: i, b: i + 1, c: "x", d: true, e: null}; s += o.a + o.b;
  var p = {x: i, y: o}; s += p.y.a;
  var q = {u: 1, v: 2, w: 3, a: 4, b: 5, c: 6, d: 7, e: 8, f: 9, g: 10}; s += q.g;
}
//// string building
var s = "", t = "";
for (var i = 0; i < 10; i++) { s += "a"; s = s + i; t = t + s.length + "-"; }
var u = s + t, n = (s + t).length, c = s[0] + s.charAt(1) + s[s.length - 1], l = s.length + t.length;
var k = "k" + (u.length);
//// string indexing
var s = "hello", n = 0;
for (var i = 0; i < s.length; i++) { if (s[i] === "l") n++; n += s.charCodeAt(i); n += s.codePointAt(i); }
var c = s.charAt(0), d = s.substring(1), e = s.toUpperCase();
//// property access
var o = {a: {b: {c: 1}}}, k = "a";
var r = [o.a.b.c, o["a"].b, o[k].b.c, o.a["b"]["c"], o.z, o.a.z];
o.a.b.c = 2; o[k] = 1; o.n = 2; o["m"] = 3; o[1] = 4; o[-1] = 5; o[o.n] = 6;
var f = o.f; var g = o.a.b.c.toFixed;
//// function properties
function f() { }
f.p = 1; f.prototype.q = 2; f.length; f.name;
var g = function () { }, h = () => { }, i = class { }, j = {m() { }, n: function () { }, o: () => { }};
var k = f.bind(null, 1), l = k.name;
//// prototype inheritance
function A() { this.x = 1; }
A.prototype.m = function () { return this.x; };
function B() { A.call(this); this.y = 2; }
B.prototype = Object.create(A.prototype); B.prototype.constructor = B;
var b = new B(); b.m(); b instanceof A; Object.setPrototypeOf(b, null); b.__proto__ = A.prototype;
//// exceptions in loops
var s = 0;
for (var i = 0; i < 5; i++) {
  try { if (i % 2) throw i; s += i; } catch (e) { s -= e; continue; } finally { s++; }
}
function f() { for (var x of [1, 2]) { try { return x; } finally { s++; } } }
//// closures in loops
var fs = [];
for (let i = 0; i < 3; i++) { fs.push(() => i); }
for (var j = 0; j < 3; j++) { fs.push(function () { return j; }); }
for (const k of [1, 2]) { fs.push(() => k); }
for (let k in {a: 1}) { fs.push(() => k); }
var s = 0; for (var f of fs) s += f();
//// recursion
function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2); }
function fact(n) { if (n <= 1) { return 1; } return n * fact(n - 1); }
var f = function g(n) { return n ? g(n - 1) : 0; };
var r = fib(10) + fact(5) + f(3);
//// class accessors and statics
class P {
  static get s() { return 1; } get a() { return 2; } set a(v) { } static set s(v) { }
  get ["c" + 1]() { return 3; } static [Symbol.hasInstance](x) { return true; }
}
var p = new P(); p.a = 1; P.s = 2; p.c1; 1 instanceof P;
//// miscellaneous operators
var a = 1, b = [1, 2], o = {};
var r = [a in b, "x" in o, !(a in b), typeof typeof a, void 0, -(-a), +(+a), !!a, ~~a, a++ + ++a,
  a-- - --a, (a, b), a ? b : o, a ?? b, null ?? a, a || b, a && b];
//// static blocks and fields
class A {
  static a = 1; static b = A.a + 1; static #c = 2;
  static { var t = A.b + A.#c; A.d = t; }
  static e = (() => A.a)();
  x = this; y = () => this; ["z" + 1] = 3; static [Symbol.toStringTag] = "A";
}
new A();
//// arguments variants
function a() { return arguments.length; }
function b(x) { return arguments[0] + x; }
function c(x) { x = 1; return arguments[0]; }
function d() { "use strict"; return arguments.length + arguments[0]; }
function e(...r) { return arguments.length + r.length; }
function f(x = 1) { return arguments.length; }
var g = () => 1;
function h() { return (() => arguments.length)(); }
//// sloppy mode oddities
function f(a, a) { return a; }
var o = {a: 1, a: 2};
var yield_ = 1, let_ = 2;
if (1) function g() { }
var h = function () { return typeof this; };
with ({}) { }
010; "\07";
//// constant pools
var a = [0.5, 1.5, 2.5, 3.5, 4.5, 5.5, 6.5, 7.5, 8.5, 9.5, 10.5, 11.5, 12.5, 13.5, 14.5, 15.5],
  s = ["a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p"],
  n = [100000, 200000, 300000, 400000, 500000, 70000, 80000, 90000, -70000, 1 << 30, 2 ** 31, 2 ** 53];
//// short circuit chains
var a = 1, b = 0, c = null, d;
var r = a && b && c, s = a || b || c, t = c ?? b ?? a, u = (a && b) || (c ?? d),
  v = a ? b ? c : d : a && d;
if (a && !b || c) r = 1;
while (a && b) { }
for (; a || b;) { break; }
//// compare and branch
var a = 1, b = 2, s = 0;
if (a < b) s++; if (a <= b) s++; if (a > b) s++; if (a >= b) s++;
if (a == b) s++; if (a != b) s++; if (a === b) s++; if (a !== b) s++;
while (a < b && b >= a) { a++; }
for (; a !== 9 && b != 9; a++, b++) { s += a; }
//// to primitive
var o = {valueOf() { return 1; }, toString() { return "s"; }, [Symbol.toPrimitive](h) { return h; }};
var r = [o + 1, o * 2, `${o}`, String(o), o == 1, o < 2, +o, -o, o + "", [] + [], {} + ""];
//// fused map and reduce
function mr(a) {
  return a.map(function (x) { return x * 2 + 1; }).reduce(function (acc, cur) { return acc + cur; }, 0);
}
function mr2(a) {
  var s = 0;
  for (var i = 0; i < 4; i++) { s += a.map(function (x, k) { return x - k; }).reduce(function (p, c, j) { return p + c * j; }, 1); }
  return s;
}
//// closure splice
function use() {
  function mk() { var c = 0; return function () { c = c + 1; return c; }; }
  var f = mk(), s = 0;
  for (var i = 0; i < 3; i++) { s += f(); }
  return s;
}
//// template length
var x = 5, y = "q";
var n = (`a${x}b${y}`).length, m = ("lit" + x + y).length;
//// super property access
class A { m() { return 1; } static s() { return 2; } }
class B extends A {
  m() { var k = "m"; super.x = 1; super[k] = 2; super[k]++; super.y += 3; return super[k]() + super.m(); }
  static s() { var k = "s"; return super[k]() + super.s(); }
  arrow() { return () => super.m(); }
  del() { delete super.x; }
  ctor() { }
}
var o = {__proto__: {p: 1}, m() { return super.p; }, n() { return super["p"]; }};
//// super call in arrow
class A { constructor(x) { this.x = x; } }
class B extends A { constructor() { var f = () => super(1); f(); } }
class C extends A { constructor() { (() => { super(...[1]); })(); } }
//// class members
class A {
  static set #ps(v) { } static get #pg() { return 1; } static #pm() { }
  set [Symbol.for("k")](v) { } static set ["s" + 1](v) { }
  #m() { } static #sm() { }
  test(o) { return #m in o; } static stest(o) { return #sm in o; }
}
var o = {set [Symbol.for("k")](v) { }, set ["x" + 1](v) { }};
//// decorators
function dec(v, ctx) { return v; }
@dec class A {
  @dec m() { } @dec static sm() { } @dec x = 1; @dec static y = 2;
}
//// call splice of apply and spread
function user(arr) {
  function g(a, b) { return a + b; }
  var r = g.apply(null, arr), s = g(1, ...arr);
  for (var i = 0; i < 3; i++) { r += g.apply(null, arr) + g(i, ...arr); }
  return r + s;
}
//// factory scalar replacement
function f(n) {
  function mk(a, b) { return {x: a, y: b}; }
  var keep, s = 0;
  for (var i = 0; i < n; i++) { var o = mk(i, i + 1); keep = o; s = s + o.x + o.y; }
  return s;
}
//// write-only locals
function f(n) {
  var keep, s = 0;
  for (var i = 0; i < n; i++) { var o = {x: i, y: i + 1}; keep = o; s = s + o.x + o.y; }
  return s;
}
function g(n) {
  function c(x) { return x + 1; }
  var sink, s = 0;
  sink = c;
  for (var i = 0; i < n; i++) { s += c(i); }
  return s;
}
//// scalar replaced object in an immediately invoked function
var r = (function () {
  var o = {x: 1, y: 2}, s = 0;
  for (var i = 0; i < 4; i++) { s += o.x + o.y + i; }
  return s;
})();
//// splice of a sloppy callee that makes a call
function f(n) {
  function g(x) { return Math.abs(x) + h(x); }
  function h(x) { return x; }
  var s = 0;
  for (var i = 0; i < n; i++) { s += g(i); }
  return s;
}
//// closure splice over lexical upvalues
function f() {
  function mk() { const k = 5; return function () { return k + 1; }; }
  function mk2() { let c = 0; return function () { c = c + 1; return c; }; }
  var g = mk(), h = mk2(), s = 0;
  for (var i = 0; i < 3; i++) { s += g() + h(); }
  return s;
}
//// capture by value
function f(n) {
  var fns = [];
  for (let i = 0; i < n; i++) { fns.push(() => i); }
  for (const x of [1, 2]) { fns.push(() => x); }
  const k = n * 2;
  fns.push(function () { return k; });
  return fns;
}
//// constant folding of float arithmetic
var f = [0.1 * 3 + 0.2, 1.1 * 1.1 + 0.3, 0.7 / 3 * 3 - 0.1, 1e308 * 10, -0.1 * 0.3 + 0.03, 3 * 0.1 - 0.3, 0.1 + 0.2 + 0.3];
function g(a) { for (var i = 0; i < 6; i = i + 1) { a[i] = i * 0.1 + 0.3 * i - 0.7 / 3; } return a; }
//// import phases
var s = import.source("m"), d = import.defer("n");
//// module: imports and exports
import d, { x as y, z } from "m";
import * as ns from "n";
import "side";
import json from "j.json" with { type: "json" };
export { y as w };
export * from "o";
export * as q from "p";
export default function () { return d + ns.a + z; }
export const k = 1;
export let l = 2, mm = 3;
export class K { }
export { r } from "s";
export var v = import.meta.url;
//// module: top level await
import { a } from "m";
var r = await a;
for await (const x of [1]) { }
export { r };
//// module: classes and closures
export class C { #p = 1; static s = 2; get p() { return this.#p; } }
export function f() { return () => C; }
export default class { m() { } }
//// eval: declarations and assignments
var ev = 1; function ef() { return ev; } { function bf() { } }
ev = 2; ev += 1; ev++; y = 3; delete ev; typeof zz; (function () { return ev + y; })();
eval("var inner = 1"); eval(...["1"]);
//// eval: reference captured before the right-hand side
var x = 1; function f() { var q = 1; q += (eval("var q = 2"), 4); x = (eval("var x = 3"), 5); }
x += (eval("var x = 2"), 4);
//// eval: block scopes
{ let c = 1; function g() { return c; } }
switch (1) { case 1: let d = 2; break; }
for (let i = 0; i < 2; i++) { setTimeout(() => i); }
try { throw 1; } catch (e) { let h = e; }
function f(a = 1, b = () => a) { var a; { let c = a; } return b(); }
//// eval: classes and private names
class A { #p = 1; static #s = 2; m() { return this.#p + A.#s; } }
var o = {f() { return eval("1"); }};
function g() { return class { #q = 1; m() { return eval("this.#q"); } }; }
//// repeat 33000: constants past those an operand reaches
a.push("s$i");
