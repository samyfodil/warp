const out = [];
const top = (e) => { const l = e.stack.split('\n')[1].trim().slice(3); const i = l.lastIndexOf(' ('); return i < 0 ? '@' : l.slice(0, i); };
const t = (label, f) => { try { f(); out.push(label + ' -> none'); } catch (e) { out.push(label + ' -> ' + top(e)); } };
const o = { a: {} };
const Foo = function () { o.a.b = function () { throw new Error('x'); }; };
Foo();
t('named-eval-upper', () => o.a.b());
const foo = function () { o.a.c = function () { throw new Error('x'); }; };
foo();
t('named-eval-lower', () => o.a.c());
function Decl() { o.a.d = function () { throw new Error('x'); }; }
Decl();
t('decl-upper', () => o.a.d());
class Cls { constructor() { o.a.e = function () { throw new Error('x'); }; } M() { o.a.f = function () { throw new Error('x'); }; } }
new Cls().M();
t('class-ctor', () => o.a.e());
t('class-upper-method', () => o.a.f());
const obj = { Meth() { o.a.g = function () { throw new Error('x'); }; } };
obj.Meth();
t('obj-upper-method', () => o.a.g());
o.Assigned = function () { o.a.h = function () { throw new Error('x'); }; };
o.Assigned();
t('member-assigned-upper', () => o.a.h());
const Arrow = () => { o.a.i = function () { throw new Error('x'); }; };
Arrow();
t('arrow-upper-cjs', () => o.a.i());
class Fld { x = [function () { throw new Error('x'); }][0]; static y = [function () { throw new Error('x'); }][0]; }
t('field', () => { const f = new Fld().x; f(); });
t('static-field', () => { const f = Fld.y; f(); });
o.q = class { constructor() {} };
t('new-leftover', () => 0);
new Promise(function () {});
o.later = 1;
console.log(out.join('\n'));
