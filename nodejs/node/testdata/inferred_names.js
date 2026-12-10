const out = [];
const top = (e) => { const l = e.stack.split('\n')[1].trim().slice(3); const i = l.lastIndexOf(' ('); return i < 0 ? '@' : l.slice(0, i); };
const t = (label, f) => { try { f(); out.push(label + ' -> none'); } catch (e) { out.push(label + ' -> ' + top(e)); } };
exports.f = function () { throw new Error('x'); };
t('exports', () => exports.f());
function Foo() { this.cb = function () { throw new Error('x'); }; }
t('ctor-this', () => new Foo().cb());
Foo.prototype.bar = function () { throw new Error('x'); };
t('proto', () => new Foo().bar());
const app = { init: function () { this.h = function () { throw new Error('x'); }; } };
app.init();
t('lazy-method', () => app.h());
function Bar(cb) { this.cb = cb; }
new Bar(function () { throw new Error('x'); });
const holder = {};
holder.x = 1;
const leaked = new Bar(function () { throw new Error('x'); });
t('new-stmt', () => { const b = new Bar(() => 0); b.cb(); });
const o = {};
o.p = (function () { o.m = function () { throw new Error('x'); }; return 1; })();
t('pife', () => o.m());
o.q = (function () { o.n = function () { throw new Error('x'); }; return 1; }).call(null);
t('pife-call', () => o.n());
o.r = !function () { o.k = function () { throw new Error('x'); }; }();
t('bang', () => o.k());
function outer() { o.s = (() => { o.j = function () { throw new Error('x'); }; return 1; })(); }
outer();
t('arrow-iife-in-fn', () => o.j());
function outer2() { const g = () => { o.i = function () { throw new Error('x'); }; }; g(); }
outer2();
t('arrow-in-fn', () => o.i());
const arr = [function () { throw new Error('x'); }];
t('array-elem', () => arr[0]());
o['two words'] = function () { throw new Error('x'); };
t('str-key', () => o['two words']());
o[7] = function () { throw new Error('x'); };
t('num-key', () => o[7]());
o.x = { y: { z: function () { throw new Error('x'); } } };
t('nested-lit', () => { const z = o.x.y.z; z(); });
let lazyAssign;
lazyAssign = [function () { throw new Error('x'); }][0];
t('assign-elem', () => lazyAssign());
o.cls = class { m() { throw new Error('x'); } };
t('anon-class', () => new o.cls().m());
o.Ctor = class { constructor() { throw new Error('x'); } };
t('anon-class-ctor', () => new o.Ctor());
class K { static make() { return function () { throw new Error('x'); }; } }
t('static-ret', () => K.make()());
class M { constructor() { this.fn = function () { throw new Error('x'); }; } }
t('class-ctor-this', () => new M().fn());
const cbs = []; cbs.push(function () { throw new Error('x'); });
t('push-arg', () => cbs[0]());
o.async1 = async function () {};
o.gen = function* () { throw new Error('x'); };
t('gen', () => o.gen().next());
o.u ||= function () { throw new Error('x'); };
t('or-assign', () => (0, o.u)());
o.v = o.w = function () { throw new Error('x'); };
t('chain', () => (0, o.v)());
var vv = function () { return function () { throw new Error('x'); }; }();
t('var-iife-ret', () => vv());
console.log(out.join('\n'));
