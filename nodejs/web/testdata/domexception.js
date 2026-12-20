'use strict';
// internal/per_context/domexception: the DOMException class: its shape and descriptors, the
// constructor's reads of its arguments in order (options' name getter, 'cause' in a proxy), its
// conversions and their errors, the getters' brand checks and the error they throw, code for each
// name, the constants, subclassing, and the frames of what throws. node runs per-context scripts
// with their own parameters, so no require loads this one: its export is the global; warp's test
// hands it the module.
const m = globalThis.domexceptionModule ?? { DOMException };
// The frames up to the first of this file's, with its path as <file>.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out.push(f);
    if (f.includes('<file>')) break;
  }
  return out.join(' | ');
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const str = (v) => typeof v === 'function' ? `fn ${JSON.stringify(v.name)} ${v.length}` :
    typeof v === 'object' && v !== null ? 'object' : String(v);
  return Object.entries(d).map(([n, v]) => `${n}:${str(v)}`).join(',');
};
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e?.name, e?.code, e?.message, '|', frames(e));
  }
};
const D = m.DOMException;
print('exports', Object.keys(m).join(), D === DOMException);
print('ctor', typeof D, JSON.stringify(D.name), D.length, Object.getPrototypeOf(D) === Function.prototype);
print('ctor keys', Reflect.ownKeys(D).map(String).join());
print('proto keys', Reflect.ownKeys(D.prototype).map(String).join());
for (const k of Reflect.ownKeys(D.prototype)) print('proto', String(k), desc(D.prototype, k));
for (const k of ['length', 'name', 'prototype', 'INDEX_SIZE_ERR', 'DATA_CLONE_ERR']) print('ctor desc', k, desc(D, k));
print('chain', Object.getPrototypeOf(D.prototype) === Error.prototype, Object.prototype.toString.call(D.prototype));

const e = new D('msg', 'NotFoundError');
print('basic', e.name, e.message, e.code, String(e), e instanceof Error, e instanceof D, Object.prototype.toString.call(e));
print('own keys', Reflect.ownKeys(e).map(String).join(), desc(e, 'stack').split(',').map((s) => s.split(':')[0]).join());
print('stack', frames(e), e.stack.split('\n')[0]);
print('defaults', new D().name, JSON.stringify(new D().message), new D().code, new D(undefined, undefined).name);
print('args', new D(1, 2).name, new D(null, null).message, new D(null, null).name, new D({}, 'x').message);
for (const name of ['IndexSizeError', 'DOMStringSizeError', 'NoDataAllowedError', 'ValidationError', 'SyntaxError',
  'AbortError', 'DataCloneError', 'OperationError', 'Error', 'constructor', '__proto__', 'toString']) {
  print('code', name, new D('', name).code, new D('', { name }).code);
}
print('options object', new D('m', { name: 'AbortError' }).name, new D('m', {}).name, new D('m', { name: undefined }).name);
const c = new D('m', { name: 'AbortError', cause: 'why' });
print('cause', c.cause, desc(c, 'cause'), 'cause' in new D('m', { name: 'x' }), Reflect.ownKeys(c).map(String).join());
print('cause undefined', Object.hasOwn(new D('m', { cause: undefined }), 'cause'));
const log = [];
const p = new Proxy({ name: 'TimeoutError', cause: 3 }, {
  get(t, k, r) { log.push(`get ${String(k)}`); return Reflect.get(t, k, r); },
  has(t, k) { log.push(`has ${String(k)}`); return Reflect.has(t, k); },
});
const pe = new D({ toString() { log.push('message toString'); return 'M'; } }, p);
print('proxy', log.join(';'), pe.name, pe.message, pe.cause);
const order = [];
new D({ toString() { order.push('message'); return ''; } }, { get name() { order.push('name'); return { toString() { order.push('name toString'); return 'n'; } }; } });
print('order', order.join());
print('function options', new D('m', () => {}).name.slice(0, 5), typeof new D('m', function f() {}).name);

t('symbol message', () => new D(Symbol('s')));
t('symbol name', () => new D('m', Symbol('s')));
t('symbol options name', () => new D('m', { name: Symbol('s') }));
t('throwing name getter', () => new D('m', { get name() { throw new RangeError('boom'); } }));
t('throwing message toString', () => new D({ toString() { throw new RangeError('boom2'); } }));
t('has trap throws', () => new D('m', new Proxy({}, { has() { throw new RangeError('hasboom'); } })));
// The constructor's frame where each read and conversion of its arguments throws.
const top2 = (e) => String(e.stack).split('\n').slice(1, 3).map((s) => s.trim().split(__filename).join('<file>')).join(' | ');
for (const [label, f] of [
  ['name getter frames', () => new D('m', { get name() { throw new RangeError('a'); } })],
  ['cause getter frames', () => new D('m', { name: 'x', get cause() { throw new RangeError('b'); } })],
  ['has trap frames', () => new D('m', new Proxy({}, { has() { throw new RangeError('c'); } }))],
  ['message toString frames', () => new D({ toString() { throw new RangeError('d'); } })],
  ['object message toString frames', () => new D({ toString() { throw new RangeError('e'); } }, {})],
  ['options name toString frames', () => new D('m', { name: { toString() { throw new RangeError('f'); } } })],
  ['options toString frames', () => new D('m', () => {}) && new D('m', 5n) && new D('m', Symbol.iterator)],
]) {
  try {
    f();
  } catch (e) {
    print(label, e.name, top2(e));
  }
}
const lone = new D({ toString() { return '\uD800'; } }, { name: { toString() { return 'a\uDC01'; } } });
print('lone surrogates', lone.message.charCodeAt(0).toString(16), lone.message.length, lone.name.charCodeAt(1).toString(16),
  new D('\uDBFF').message.charCodeAt(0).toString(16));
t('call', () => D('m'));
t('Reflect.apply', () => Reflect.apply(D, {}, []));

for (const g of ['name', 'message', 'code']) {
  const get = Object.getOwnPropertyDescriptor(D.prototype, g).get;
  t(`brand ${g}`, () => get.call({}));
  t(`brand proto ${g}`, () => D.prototype[g]);
  try {
    get.call(Object.create(D.prototype));
  } catch (err) {
    print('invalid this', g, err instanceof TypeError, Object.getPrototypeOf(err) === TypeError.prototype,
      Reflect.ownKeys(err).map(String).join(), desc(err, 'message'), desc(err, 'code'), String(err), err.toString.name,
      err.toString.length, err.stack.split('\n')[0], desc(err, 'toString').replace(/fn "value" 0/, 'fn'),
      Object.hasOwn(err.toString, 'prototype'));
  }
}
const invalid = () => {
  try {
    Object.getOwnPropertyDescriptor(D.prototype, 'code').get.call(1);
  } catch (err) {
    return err;
  }
};
const i1 = invalid(), i2 = invalid();
print('toString per error', i1.toString === i2.toString, i1.toString.call({ name: 'N', message: 'M' }),
  i1.toString.call({ name: { toString: () => 'n2' } }));
t('toString name throws', () => i1.toString.call({ get name() { throw new RangeError('tn'); } }));
t('toString on undefined', () => i1.toString.call(undefined));

class Sub extends D {
  constructor(...a) { super(...a); this.extra = 1; }
}
const s = new Sub('sm', 'InvalidStateError');
print('subclass', s.name, s.message, s.code, s.extra, s instanceof D, Object.prototype.toString.call(s), frames(s));
const r = Reflect.construct(D, ['rm', 'SecurityError'], Sub);
print('reflect construct', Object.getPrototypeOf(r) === Sub.prototype, r.name, r.code);
const other = Reflect.construct(D, ['om'], Object);
print('newTarget Object', Object.getPrototypeOf(other) === Object.prototype, desc(D.prototype, 'name').length > 0);
t('newTarget Object name', () => Object.getOwnPropertyDescriptor(D.prototype, 'name').get.call(other));

print('constants', D.INDEX_SIZE_ERR, D.prototype.DATA_CLONE_ERR, e.TIMEOUT_ERR, D.VALIDATION_ERR, Object.keys(D).length);
// V8 names the function by its source text, which a class made in Go has none of.
try {
  D.ABORT_ERR = 1;
} catch (err) {
  print('constant write', err.name, err.message.startsWith("Cannot assign to read only property 'ABORT_ERR' of function"));
}
print('structuredClone', (() => {
  try {
    const cl = structuredClone(new D('cm', 'DataCloneError'));
    return [cl instanceof D, cl.name, cl.message, cl.code].join();
  } catch (err) {
    return err.name + ' ' + err.message;
  }
})());
print('getRandomValues', (() => {
  try {
    crypto.getRandomValues(new Float32Array(1));
  } catch (err) {
    return [err instanceof D, err.name, err.code, err.message].join();
  }
})());
print('signal reason', AbortSignal.abort().reason instanceof D, AbortSignal.abort().reason.name);
