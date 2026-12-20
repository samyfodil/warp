'use strict';
// internal/error_serdes: serializeError's encodings (a serialized error, a serialized object, an
// inspected error, an inspected symbol, a custom-inspected object), which properties of an error it
// keeps and how (getters called on the error, functions and symbols dropped, a cause serialized in
// turn), what it does when each step throws, and deserializeError's rebuilt values; the frames a
// getter it calls sees. Under node it runs with --expose-internals; warp's test hands it the module.
const { serializeError, deserializeError } = globalThis.errorSerdesModule ?? require('internal/error_serdes');
const util = require('util');
// The frames up to the first of this file's, with its path as <file>.
const frames = (stack) => {
  const out = [];
  for (const l of String(stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out.push(f);
    if (f.includes('<file>')) break;
  }
  return out.join(' | ');
};
const describe = (v) => {
  if (typeof v === 'symbol') return `symbol ${String(v)} ${Symbol.keyFor(v) !== undefined}`;
  if (typeof v !== 'object' || v === null) return `${typeof v} ${String(v)}`;
  const proto = Object.getPrototypeOf(v);
  const keys = Reflect.ownKeys(v).map((k) => {
    const d = Object.getOwnPropertyDescriptor(v, k);
    const val = typeof d.value === 'object' && d.value !== null ? `{${describe(d.value)}}` :
      typeof d.value === 'function' ? `fn ${JSON.stringify(d.value.name)} ${d.value.length}` : String(d.value);
    return `${String(k)}=${k === 'stack' ? '<stack>' : val}:${d.writable ? 'w' : ''}${d.enumerable ? 'e' : ''}${d.configurable ? 'c' : ''}`;
  });
  const ctor = proto === null ? 'null' : proto.constructor?.name;
  return `${ctor} ${Object.prototype.toString.call(v)} [${keys.join(' ')}]`;
};
const show = (label, v) => {
  let buf;
  try {
    buf = serializeError(v);
  } catch (e) {
    print(label, 'serialize threw', e.name, e.message);
    return;
  }
  print(label, 'tag', buf[0], Buffer.isBuffer(buf), buf.length,
    buf[0] === 2 || buf[0] === 3 || buf[0] === 4 ? JSON.stringify(buf.subarray(1).toString()) : buf.subarray(1).toString('hex'));
  try {
    print(label, 'back', describe(deserializeError(buf)));
  } catch (e) {
    print(label, 'deserialize threw', e.name, e.message);
  }
};

const plain = new TypeError('plain');
plain.stack = 'TypeError: plain\n    at somewhere';
show('TypeError', plain);
const withCode = new RangeError('coded');
withCode.stack = 'stack';
withCode.code = 'ERR_X';
withCode.extra = { a: [1, 2] };
withCode.fn = () => {};
withCode.sym = Symbol('s');
show('RangeError props', withCode);
for (const C of [Error, URIError, SyntaxError, ReferenceError, EvalError]) {
  const e = new C('m');
  e.stack = 's';
  show(C.name, e);
}
class Mine extends SyntaxError {}
const mine = new Mine('mine');
mine.stack = 's';
show('subclass', mine);
const cause = new Error('outer', { cause: new TypeError('inner') });
cause.stack = 's';
cause.cause.stack = 's2';
show('cause', cause);
const causeStr = new Error('outer2', { cause: 'just text' });
causeStr.stack = 's';
show('cause string', causeStr);
const causeSym = new Error('outer3', { cause: Symbol('why') });
causeSym.stack = 's';
show('cause symbol', causeSym);

class Getters extends Error {
  get viaProto() { return `proto ${this.message}`; }
  get throws() { throw new Error('nope'); }
  get gives() { return () => 1; }
  // The frames between this getter and the test's call of serializeError.
  get seen() {
    return new Error().stack.split('\n').slice(2).map((s) => s.trim()).filter((s) => s.startsWith('at '))
      .map((s) => s.split(__filename).join('<file>')).filter((s, i, a) => !a.slice(0, i).some((p) => p.includes('<file>')))
      .join(' | ');
  }
}
const g = new Getters('gm');
g.stack = 's';
Object.defineProperty(g, 'own', { get() { return 'own getter'; }, enumerable: false, configurable: true });
show('getters', g);

const noProtoName = new Error('n');
noProtoName.stack = 's';
Object.defineProperty(noProtoName, '__proto__', { value: 5, enumerable: true });
show('own __proto__', noProtoName);

const unserializable = new Error('u');
unserializable.stack = 's';
unserializable.bad = { f() {} };
show('unserializable prop', unserializable);

show('object', { a: 1, b: 'two' });
show('array', [1, 'x', null]);
show('null', null);
show('undefined', undefined);
show('number', 42);
show('string', 'str');
show('symbol', Symbol('desc'));
show('symbol empty', Symbol());
show('function', function named() {});
show('custom inspect', { [util.inspect.custom]() { return 'CUSTOM'; } });
show('custom inspect throws', { [util.inspect.custom]() { throw new Error('ci'); } });
show('fake error tag', { [Symbol.toStringTag]: 'Error', message: 'fake' });
const npe = new Error('np');
npe.stack = 's';
show('null proto error', Object.setPrototypeOf(npe, null));
show('proxy', new Proxy({}, { getPrototypeOf() { throw new Error('gp'); } }));
const pe = new Error('pe');
pe.stack = 'Error: pe';
show('proxy error', new Proxy(pe, {}));
show('map', new Map([[1, 2]]));
const weird = new Error('w');
weird.stack = 's';
Object.defineProperty(weird, 'constructor', { value: { name: 'TypeError' } });
show('constructor own', weird);

// A proxy that says it is an Error: the traps each step of serializeError runs, and their frames.
const trapped = [];
const trap = (name) => (...a) => {
  const where = new Error().stack.split('\n').slice(2, 4).map((s) => s.trim().split(__filename).join('<file>')).join(' | ');
  trapped.push(`${name} ${typeof a[1] === 'symbol' ? String(a[1]) : a[1] ?? ''} @ ${where}`);
  return Reflect[name](...a);
};
const target = new RangeError('trapped');
target.stack = 's';
target.extra = 1;
const handler = {};
for (const name of ['getPrototypeOf', 'getOwnPropertyDescriptor', 'ownKeys', 'has']) handler[name] = trap(name);
handler.get = (t, k, r) => {
  trapped.push(`get ${String(k)}`);
  return k === Symbol.toStringTag ? 'Error' : Reflect.get(t, k, r);
};
show('proxy says Error', new Proxy(target, handler));
for (const t of trapped) print('  trap', t);

// What a custom inspection sees when serializeError inspects.
show('custom inspect frames', {
  [util.inspect.custom]() {
    return new Error().stack.split('\n').slice(2, 4).map((s) => s.trim()).join(' | ');
  },
});

// deserializeError's failures.
const v8 = require('v8');
const bad = (label, buf) => {
  try {
    print(label, 'ok', describe(deserializeError(buf)));
  } catch (e) {
    print(label, e.name, e.message, '|', frames(e.stack));
  }
};
bad('bad bytes', Buffer.from([0, 0xff, 0x0f, 0x99]));
bad('undefined', undefined);
bad('empty object tag', Buffer.from([1]));
const enc = (o) => Buffer.concat([Buffer.from([0]), v8.serialize(o)]);
bad('primitive cause', enc({ constructor: 'Error', properties: { cause: 5 } }));
bad('unknown constructor', enc({ constructor: 'Nope', properties: {} }));
bad('inherited constructor', enc({ constructor: 'toString', properties: {} }));
bad('no properties', enc({ constructor: 'Error' }));
bad('nested cause', enc({ constructor: 'Error', properties: { cause: { value: Buffer.from('\x02inner') } } }));

for (const tag of [5, 255]) {
  try {
    deserializeError(Buffer.from([tag, 1, 2]));
  } catch (e) {
    print('deserialize tag', tag, e.name, e.code, e.message, '|', frames(e.stack));
  }
}
print('inspected error back', JSON.stringify(deserializeError(Buffer.from('\x02hello'))));
print('inspected symbol back', String(deserializeError(Buffer.from('\x03Symbol(abc)'))));
const custom = deserializeError(Buffer.from('\x04XYZ'));
print('custom back', Object.getPrototypeOf(custom), util.inspect(custom), typeof custom[util.inspect.custom],
  custom[util.inspect.custom].name, custom[util.inspect.custom].length);
const sub = Buffer.from('xx\x02sub');
print('subarray input', JSON.stringify(deserializeError(sub.subarray(2))));
