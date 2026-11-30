// Global variable reads inside vm contexts, repeated so that compiled code reads them from its cache:
// the sandbox's own properties, the context's builtins, and every change that alters what a name reads.
const vm = require('vm');
const log = (...a) => print(require('util').format(...a));
const N = 300;
const run = (ctx, src) => vm.runInContext(src, ctx);
const loop = (ctx, body) => run(ctx, `(function () { let out; for (let i = 0; i < ${N}; i++) out = ${body}; return out; })`);

const c1 = vm.createContext({ a: 1, fn() { return 'fn' + this.a; } });
const readA = loop(c1, 'a');
log('data', readA(), (c1.a = 2, readA()), (c1.a = 'x', readA()));
const readMap = loop(c1, 'Map.name + typeof Reflect.apply');
log('builtin', readMap());
c1.Map = { name: 'shadow' };
log('shadowed', readMap());
delete c1.Map;
log('unshadowed', readMap());
Object.defineProperty(c1, 'a', { get() { return 'getter:' + (this === c1); }, configurable: true });
log('to getter', readA());
Object.defineProperty(c1, 'a', { value: 'data again', writable: false, configurable: true });
log('to data', readA());
delete c1.a;
log('deleted', run(c1, `(function () { let r = []; for (let i = 0; i < 3; i++) { try { r.push(a) } catch (e) { r.push(e.name) } } return r.join() })`)());
const callFn = loop(c1, 'fn()');
c1.a = 5;
log('method', callFn());

const proto = { Set: 'protoSet' };
const c2 = vm.createContext(Object.create(proto));
const readSet = loop(c2, 'typeof Set === "string" ? Set : Set.name');
const readWeak = loop(c2, 'typeof WeakMap === "string" ? WeakMap : WeakMap.name');
log('proto', readSet(), readWeak());
proto.WeakMap = 'protoWeakMap';
log('proto append', readSet(), readWeak());
delete proto.Set;
log('proto delete', readSet(), readWeak());
Object.setPrototypeOf(c2, { Set: 'newProto' });
log('setPrototypeOf', readSet(), readWeak());
Object.setPrototypeOf(c2, Object.prototype);
const readSym = loop(c2, 'Symbol.name');
log('object proto', readSym());
Object.prototype.Symbol = 'fromObjectPrototype';
log('object proto append', readSym());
delete Object.prototype.Symbol;
log('object proto delete', readSym());

const c3 = vm.createContext({});
c3.self = c3;
const readSelf = loop(c3, 'self === globalThis && self === this');
const readGT = loop(c3, 'globalThis === this');
log('self', readSelf(), readGT());
c3.self = 1;
log('self changed', readSelf());
c3.other = 7;
const readOther = loop(c3, 'other');
log('other', readOther());
c3.other = c3;
log('other is sandbox', readOther() === run(c3, 'this'), readOther() === c3);

const c4 = vm.createContext({});
const readFoo = loop(c4, 'typeof Foo === "undefined" ? "none" : Foo');
log('absent', readFoo());
c4.Foo = 'later';
log('defined later', readFoo());
run(c4, 'let Foo2 = 1;');
const readLex = loop(c4, 'typeof Bar === "undefined" ? "none" : Bar');
c4.Bar = 'sandbox';
log('before let', readLex());
run(c4, 'let Bar = "lexical";');
log('after let', loop(c4, 'Bar')(), run(c4, 'Bar'));

const c5 = vm.createContext({});
const readNum = loop(c5, 'typeof Number');
log('global', readNum());
run(c5, 'delete globalThis.Number');
log('global deleted', readNum());
run(c5, 'Object.defineProperty(globalThis, "Number", { get() { return "acc" }, configurable: true })');
log('global accessor', readNum(), run(c5, 'Number'), c5.Number);
run(c5, 'var Number = 3');
log('var', readNum(), run(c5, 'Number'));

const many = {};
for (let i = 0; i < 40; i++) many['p' + i] = i;
const c6 = vm.createContext(many);
const read30 = loop(c6, 'p30 + p39 + p5');
log('many', read30());
for (let i = 0; i < 25; i++) if (i !== 5) delete many['p' + i];
log('many after deletes', read30());
many.p30 = 100;
log('many after write', read30());
for (let i = 40; i < 60; i++) many['p' + i] = i;
log('many after appends', read30());

const script = new vm.Script('(function () { let s = 0; for (let i = 0; i < 100; i++) s += k; return s })()');
const k1 = vm.createContext({ k: 1 }), k2 = vm.createContext({ k: 2 });
log('script', script.runInContext(k1), script.runInContext(k2), (k1.k = 3, script.runInContext(k1)));

const pc = vm.createContext({ z: 'pc' });
const cf = vm.compileFunction('let r; for (let i = 0; i < 200; i++) r = z + typeof Promise; return r', [], { parsingContext: pc });
log('compileFunction', cf(), (pc.z = 'changed', cf()), (delete pc.z, (() => { try { return cf() } catch (e) { return e.name } })()));

let calls = 0;
const c7 = vm.createContext({ get g() { calls++; return this; } });
const readG = loop(c7, 'g');
log('sandbox getter', readG() === c7, calls);

const c8 = vm.createContext(Object.create(null));
c8.v = 'nullproto';
const readV = loop(c8, 'v + typeof Array');
log('null proto', readV());
Object.freeze(c8);
log('frozen', readV());

const c9 = vm.createContext({ cnt: 0 });
const bump = run(c9, '(function () { for (let i = 0; i < 100; i++) cnt = cnt + 1; return cnt })');
log('write', bump(), bump(), c9.cnt);

const seen = [];
const pc2 = vm.createContext(new Proxy({ pv: 'proxied' }, {
  has(t, k) { if (typeof k === 'string' && k.startsWith('p')) seen.push('has ' + k); return k in t; },
  get(t, k, r) { if (typeof k === 'string' && k.startsWith('p')) seen.push('get ' + k); return t[k]; },
}));
const readPV = loop(pc2, 'pv');
log('proxy sandbox', readPV(), seen.includes('get pv'));

class Base { get inherited() { return 'getter:' + (this === inst); } }
Base.prototype.method = function () { return 'method'; };
const inst = new Base();
inst.own = 'own';
const c10 = vm.createContext(inst);
const readInst = loop(c10, 'own + inherited + method()');
log('class instance', readInst());
Base.prototype.method = function () { return 'replaced'; };
inst.own = 'own2';
log('class instance changed', readInst());

const holder = {};
const c11 = vm.createContext(Object.create(holder));
holder.me = c11;
const readMe = loop(c11, 'me === globalThis');
log('sandbox on its prototype', readMe());
holder.me = 0;
log('sandbox on its prototype changed', readMe());

const c12 = vm.createContext({ n: 0 });
const readN = loop(c12, 'n');
for (let i = 0; i < 5; i++) { c12['extra' + i] = i; c12.n = i; }
log('appends', readN(), Object.keys(c12).length);
Object.defineProperty(c12, 'n', { value: 'ro', writable: false, enumerable: false, configurable: false });
log('non-configurable', readN(), run(c12, 'n = 5; n'), run(c12, '"use strict"; try { n = 5 } catch (e) { e.name }'));
const c13 = vm.createContext({});
Object.defineProperty(c13, 'ro', { value: 1, writable: false, configurable: true });
const storeRO = run(c13, '(function () { "use strict"; let e = 0; for (let i = 0; i < 100; i++) try { ro = i } catch (x) { e++ } return e + ":" + ro; })');
log('read-only store', storeRO(), run(c13, 'ro = 2; ro'), run(c13, '"use strict"; try { ro = 2; "stored" } catch (e) { e.name }'));
delete c13.ro;
log('read-only store, deleted', run(c13, 'typeof ro'), Object.keys(c13).join());

const traps = [];
const trapH = {
  has(t, k) { traps.push('has ' + String(k)); return Reflect.has(t, k); },
  get(t, k, r) { traps.push('get ' + String(k)); return Reflect.get(t, k, r); },
};
const tr = (ctx, s) => { traps.length = 0; let v; try { v = String(run(ctx, s)); } catch (e) { v = e.name; } return v + ' [' + traps.join() + ']'; };
const pt = vm.createContext(new Proxy({ a: 1, get g() { return this === pt; } }, trapH));
log('get trap', tr(pt, 'a'), tr(pt, 'g'), tr(pt, 'typeof Array'), tr(pt, 'nope'));
const pchain = vm.createContext(Object.create(new Proxy({ b: 2 }, trapH)));
log('get trap on the chain', tr(pchain, 'b'), tr(pchain, 'typeof Map'), tr(pchain, 'nope'));
const phas = vm.createContext(new Proxy({ a: 1 }, { has: trapH.has }));
log('has trap only', tr(phas, 'a'), tr(phas, 'typeof Array'), tr(phas, 'nope'));
