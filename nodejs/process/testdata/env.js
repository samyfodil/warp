// process.env is an instance of node's env proxy template: named handlers over the environment
// (symbols read undefined, stores convert to strings, index keys stay on the object, setters run
// only for the object itself as receiver, and the object cannot be made non-extensible).
const { format } = require('util');
const log = (...a) => print(format(...a));
const e = process.env;
const ctor = Object.getPrototypeOf(e).constructor;
log(Object.getPrototypeOf(Object.getPrototypeOf(e)) === Object.prototype, Object.getOwnPropertyNames(ctor), String(ctor));
log(require('util').types.isProxy(e), Object.prototype.toString.call(e));
e.ZZA = 1; e.ZZB = undefined; e.ZZC = { a: 1 };
log(typeof e.ZZA, e.ZZA, e.ZZB, e.ZZC);
log(Object.getOwnPropertyDescriptor(e, 'ZZA'), Object.getOwnPropertyDescriptor(e, 'ZZ_NOPE'));
const s = Symbol('s');
log(e[s], s in e, Object.getOwnPropertySymbols(e));
try { e[s] = 1; } catch (x) { log('set symbol:', x.constructor.name, x.message); }
log(delete e[s], delete e.ZZ_NOPE, delete e.ZZA, e.ZZA, 'ZZA' in e, 'ZZB' in e);
for (const d of [{ value: 2 }, { get() {} }, {}]) {
  try { Object.defineProperty(e, 'ZZD', d); } catch (x) { log(x.name, x.code, x.message); }
}
Object.defineProperty(e, 'ZZD', { value: 3, writable: true, enumerable: true, configurable: true });
log(e.ZZD, Object.isExtensible(e));
for (const f of ['preventExtensions', 'freeze', 'seal']) {
  try { Object[f](e); log(f, 'ok'); } catch (x) { log(f, x.message); }
}
log(Reflect.preventExtensions(e), Object.isFrozen(e), Object.isSealed(e));
log(Object.keys(e).filter((k) => k.startsWith('ZZ')));
e[5] = 'five';
log(e[5], Object.keys(e)[0], Object.getOwnPropertyDescriptor(e, '5'));
const out = require('child_process').execSync(process.platform === 'win32' ? 'set' : 'env').toString();
log('child sees index key:', /^5=/m.test(out), 'child sees ZZD:', /^ZZD=3$/m.test(out));
const o = Object.create(e);
log(o.ZZD, 'ZZD' in o);
o.ZZD = 'own';
log(e.ZZD, Object.hasOwn(o, 'ZZD'));
log(Reflect.set(e, 'ZZR', 'r', o), e.ZZR, o.ZZR);
const ks = [];
for (const k in e) if (k.startsWith('ZZ')) ks.push(k);
log(ks, JSON.stringify({ ...Object.fromEntries(Object.entries(e).filter(([k]) => k.startsWith('ZZ'))) }));
