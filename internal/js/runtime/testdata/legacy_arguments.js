// A sloppy function's legacy `arguments` property, against node 26: while the function runs, a fresh
// unmapped arguments object of the actual arguments, each formal parameter's current value unless V8
// keeps the parameter in a context (captured, a mapped arguments object, a sloppy eval, a non-simple
// parameter list), where it is the value passed; null while the function does not run.
var out = [];
const show = (A) => {
  if (A === null) return 'null';
  const vals = [];
  for (let i = 0; i < A.length; i++) {
    const v = A[i];
    vals.push(typeof v === 'object' && v !== null ? (Array.isArray(v) ? 'arr' : 'obj') : typeof v === 'function' ? 'fn' : String(v));
  }
  return A.length + '[' + vals.join(',') + ']';
};
const rec = (label, A) => out.push(label + ' ' + show(A));

function direct(a, b) { a = 9; return peekDirect(); }
function peekDirect() {
  const x = direct.arguments, y = direct.arguments;
  return [show(x), x === y, x.callee === direct, Object.prototype.toString.call(x), Object.getOwnPropertyNames(x).join(),
    Object.getPrototypeOf(x) === Object.prototype, JSON.stringify(Object.getOwnPropertyDescriptor(x, 'callee'))].join(' ');
}
out.push('direct ' + direct(1, 2, 3));
out.push('direct0 ' + direct());
out.push('direct1 ' + direct(5));

function fresh(a) { return freshPeek(); }
function freshPeek() { const A = fresh.arguments; A[0] = 42; A.length = 0; return show(fresh.arguments); }
rec('fresh', null); out.push('fresh ' + fresh(1, 2));

function mapped(a) { arguments[0] = 7; a = 8; return show(mapped.arguments) + ' ' + arguments[0]; }
out.push('mapped ' + mapped(1, 2));
function mappedAlias(a) { const A = mapped2(); A[0] = 3; return a; }
function mapped2() { return mappedAlias.arguments; }
out.push('mappedAlias ' + mappedAlias(1));

function captured(a) { const c = () => a; a = 5; return show(captured.arguments) + c(); }
out.push('captured ' + captured(1));
function capturedSet(a) { const s = (v) => { a = v; }; s(6); return show(capturedSet.arguments) + a; }
out.push('capturedSet ' + capturedSet(1));
function evalIn(a) { eval(''); a = 4; return show(evalIn.arguments); }
out.push('evalIn ' + evalIn(1, 2));
function defaults(a = 1, b) { a = 3; b = 4; return show(defaults.arguments); }
out.push('defaults ' + defaults(undefined, 2, 3));
function destr({ x }, b) { b = 4; return show(destr.arguments); }
out.push('destr ' + destr({ x: 1 }, 2));
function rest(a, ...r) { a = 2; return show(rest.arguments); }
out.push('rest ' + rest(1, 2, 3));
function dup(a, a) { a = 9; return show(dup.arguments); }
out.push('dup ' + dup(1, 2, 3));
function many(a, b, c, d) { d = 'd'; let t = 0; for (let i = 0; i < 10; i++) t += i; return show(many.arguments) + t; }
out.push('many ' + many(1, 2));

function viaCall(a) { a = 'c'; return show(viaCall.arguments); }
out.push('call ' + viaCall.call(null, 1, 2));
out.push('call0 ' + viaCall.call());
out.push('apply ' + viaCall.apply(null, [3, 4, 5]));
out.push('applyArgs ' + (function () { return viaCall.apply(null, arguments); })(6, 7));
out.push('applyNone ' + viaCall.apply(null));
out.push('reflect ' + Reflect.apply(viaCall, null, [8]));
const bound = viaCall.bind(null, 'b1', 'b2');
out.push('bound ' + bound('x'));
out.push('bound2 ' + bound.bind(null, 'b3')());
out.push('spread ' + viaCall(...[1, 2, 3]));
out.push('spreadMix ' + viaCall(0, ...[1, 2], 3));
function Ctor(a) { a = 'n'; this.s = show(Ctor.arguments); }
out.push('new ' + new Ctor(1, 2).s);
out.push('newSpread ' + new Ctor(...[3, 4, 5]).s);
out.push('construct ' + Reflect.construct(Ctor, [6]).s);
function Base(a) { this.s = show(Base.arguments); }
class Derived extends Base { constructor() { super(1, 2, 3); } }
out.push('super ' + new Derived().s);
class Derived2 extends Base { constructor(...a) { super(...a); } }
out.push('superSpread ' + new Derived2(4, 5).s);

function cb(x) { x = 'cb'; return show(cb.arguments); }
out.push('map ' + [10].map(cb)[0]);
out.push('forEach ' + (() => { let s; [11].forEach(function f(x) { s = show(f.arguments); }); return s; })());
out.push('sort ' + (() => { let s; [2, 1].sort(function f(a, b) { s = show(f.arguments); return a - b; }); return s; })());
out.push('from ' + Array.from([12], cb)[0]);
out.push('replace ' + 'ab'.replace('b', function f(m) { return show(f.arguments); }));
out.push('reviver ' + JSON.stringify(JSON.parse('[1]', function f(k, v) { return k === '0' ? show(f.arguments) : v; })));
const acc = {};
Object.defineProperty(acc, 'g', { get: function gg() { return show(gg.arguments); } });
Object.defineProperty(acc, 's', { set: function ss(v) { out.push('setter ' + show(ss.arguments)); } });
out.push('getter ' + acc.g);
acc.s = 1;
function ts() { return show(ts.arguments); }
out.push('toString ' + String({ toString: ts }));
function tp(h) { return show(tp.arguments); }
out.push('toPrimitive ' + `${{ [Symbol.toPrimitive]: tp }}`);
const prox = new Proxy({}, { get: function trap(t, k, r) { return show(trap.arguments); } });
out.push('proxy ' + prox.k);
const it = { [Symbol.iterator]() { return this; }, n: 0, next: function nx() { const s = show(nx.arguments); return this.n++ ? { done: true } : { done: false, value: s }; } };
for (const v of it) out.push('next ' + v);

function rec1(n) { if (n > 0) return rec1(n - 1); return show(rec1.arguments); }
out.push('recursive ' + rec1(2, 'x'));
function outer(a) { return inner(a + 1); }
function inner(b) { return show(outer.arguments) + show(inner.arguments); }
out.push('nested ' + outer(1, 'y'));
function make() { return function c(a) { return show(c.arguments); }; }
const c1 = make(), c2 = make();
out.push('closures ' + c1(1) + ' ' + (function () { return show(c2.arguments); })());
out.push('inactive ' + show(direct.arguments));
out.push('strict ' + (() => { 'use strict'; function s() {} try { return show(s.arguments); } catch (e) { return e.constructor.name; } })());
out.push('arrow ' + (() => { const a = () => 1; try { return show(a.arguments); } catch (e) { return e.constructor.name; } })());
out.push('gen ' + (() => { function* g() {} try { return show(g.arguments); } catch (e) { return e.constructor.name; } })());
out.push('method ' + (() => { const o = { m() { return 1; } }; try { return show(o.m.arguments); } catch (e) { return e.constructor.name; } })());

const ob = {};
Object.defineProperty(ob, 'x', { get: function () { return show(hot.arguments); } });
function hot(a, o) { a = 9; return o.x; }
let last;
for (let i = 0; i < 50; i++) last = hot(1, ob, i);
out.push('hot ' + last);
function hot2(a) { a = a + 1; return hot2peek(); }
function hot2peek() { return show(hot2.arguments); }
for (let i = 0; i < 50; i++) last = hot2(i, 'z');
out.push('hot2 ' + last);

if (typeof process === 'object') console.log(out.join('\n'));
