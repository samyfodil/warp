const out = [];
const top = (e) => { const l = e.stack.split('\n')[1].trim().slice(3); const i = l.lastIndexOf(' ('); return i < 0 ? '@' : l.slice(0, i); };
const t = (label, f) => { try { f(); out.push(label + ' -> none'); } catch (e) { out.push(label + ' -> ' + top(e)); } };
const o = {};
const id = (x) => x;
let r;
o.b1 = (function () { return function () { throw new Error('x'); }; })(); o.b2 = 1;
t('iife-ret-leftover', () => o.b1());
o.c1 = (() => { return function () { throw new Error('x'); }; })(); o.c2 = 1;
t('arrow-iife-ret-leftover', () => o.c1());
function lz() { o.d1 = (function () { return function () { throw new Error('x'); }; })(); o.d2 = 1; }
lz();
t('lazy-iife-ret-leftover', () => o.d1());
const la = () => { o.e1 = (function () { return function () { throw new Error('x'); }; })(); o.e2 = 1; };
la();
t('arrow-iife-ret-leftover-in-arrow', () => o.e1());
const lc = () => (o.f1 = function () { throw new Error('x'); });
lc();
t('concise-arrow', () => o.f1());
o.g1 = (x) => { o.g2 = function () { throw new Error('x'); }; };
o.g1();
t('block-arrow-top', () => o.g2());
o.h1 = async () => { o.h2 = function () { throw new Error('x'); }; };
o.h1();
t('async-arrow', () => o.h2());
o.i1 = (async function () { o.i2 = function () { throw new Error('x'); }; })();
t('async-iife', () => o.i2());
r = new function () { o.j1 = function () { throw new Error('x'); }; }();
t('new-function-expr', () => o.j1());
id(() => { o.l1 = function () { throw new Error('x'); }; })();
t('arrow-in-call-args', () => o.l1());
(o.m1 = function () { throw new Error('x'); });
t('paren-assign', () => o.m1());
(function () {}, function () { o.p1 = function () { throw new Error('x'); }; })();
t('comma-pass-on', () => o.p1());
r = new Function('return function () { throw new Error("x"); };')();
t('new-function-ret', () => r());
r = eval('(function () { return function () { throw new Error("x"); }; })')();
t('eval-ret', () => r());
r = eval('o.ev3 = [function () { throw new Error("x"); }][0]');
t('eval-arr', () => o.ev3());
function Outer() {
  const inner = () => { o.q1 = function () { throw new Error('x'); }; };
  inner();
  o.q2 = (() => { o.q3 = function () { throw new Error('x'); }; })();
  return function () { o.q4 = function () { throw new Error('x'); }; };
}
Outer()();
t('upper-inner-arrow', () => o.q1());
t('upper-eager-arrow', () => o.q3());
t('upper-returned', () => o.q4());
class Kls {
  static St = function () { o.r1 = function () { throw new Error('x'); }; };
  Inst = function () { o.r2 = function () { throw new Error('x'); }; };
  Meth() { return () => { o.r3 = function () { throw new Error('x'); }; }; }
  static { o.r4 = function () { throw new Error('x'); }; }
}
Kls.St();
new Kls().Inst();
new Kls().Meth()();
t('static-field-upper', () => o.r1());
t('inst-field-upper', () => o.r2());
t('method-arrow', () => o.r3());
t('static-block', () => o.r4());
o.s1 = function () {
  o.s2 = (function () { o.s3 = function () { throw new Error('x'); }; })();
};
o.s1();
t('nested-pife', () => o.s3());
o.t1 = [1].map(function () { return function () { throw new Error('x'); }; })[0];
t('map-ret', () => o.t1());
o.u1 = { f: function () { o.u2 = function () { throw new Error('x'); }; } };
o.u1.f();
t('lit-method-inner', () => o.u2());
o.v1 = function () { return { g: function () { throw new Error('x'); } }; };
t('ret-lit', () => { const f = o.v1().g; f(); });
o.w1 = (function () { return { h: [function () { throw new Error('x'); }][0] }; })();
t('iife-ret-lit', () => { const f = o.w1.h; f(); });
function Cap() { return [function () { throw new Error('x'); }]; }
t('upper-ret-arr', () => Cap()[0]());
function Cap2() { const x = [function () { throw new Error('x'); }]; return x; }
t('upper-var-arr', () => Cap2()[0]());
function Cap3() { this.y = [function () { throw new Error('x'); }][0]; }
t('upper-this-arr', () => { const f = new Cap3().y; f(); });
const ex = { Up: function () { return function () { throw new Error('x'); }; } };
t('lit-upper-ret', () => ex.Up()());
const ex2 = { Up: () => [function () { throw new Error('x'); }][0] };
t('lit-upper-concise', () => ex2.Up()());
const ex3 = { Up: (() => () => [function () { throw new Error('x'); }][0])() };
t('lit-upper-iife-concise', () => ex3.Up()());
console.log(out.join('\n'));
