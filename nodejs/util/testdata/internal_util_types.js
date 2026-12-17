// internal/util/types, node's lib/internal/util/types.js: its exports (the types binding's, then its
// own) and their shapes, the typed-array predicates over every kind of value, isKeyObject and
// isCryptoKey, and the frames of what is thrown through them. Under node it runs with
// --expose-internals; warp's test hands it the module. util/types is the same object.
const types = globalThis.internalTypes ?? require('internal/util/types');
const publicTypes = require('util/types');
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main) /.test(l)) break;
    out.push(l.includes('node:internal/util/types') ? l : (/^(?:async |new )?(\S+(?: \[as \S+\])?) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const str = (v) => (typeof v === 'string' ? JSON.stringify(v) : typeof v === 'symbol' ? v.toString() : String(v));
const show = (label, f) => {
  try {
    print(label, 'ok', str(f()));
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const v = (x) => (typeof x === 'function' ? 'fn:' + x.name : str(x));
  return Object.keys(d).map((x) => `${x}=${v(d[x])}`).join(',');
};
const isCtor = (f) => {
  try {
    Reflect.construct(String, [], f);
    return true;
  } catch {
    return false;
  }
};
const shape = (f) => {
  const p = Object.getOwnPropertyDescriptor(f, 'prototype');
  const proto = p ? ` proto:${desc(f, 'prototype').replace(/value=[^,]*,/, '')} ${Reflect.ownKeys(p.value).map(String).join('/')}` : '';
  return `${f.name} ${f.length} own:${Reflect.ownKeys(f).map(String).join('/')} ctor:${isCtor(f)}${proto}`;
};

const own = ['isArrayBufferView', 'isTypedArray', 'isUint8Array', 'isUint8ClampedArray', 'isUint16Array',
  'isUint32Array', 'isInt8Array', 'isInt16Array', 'isInt32Array', 'isFloat32Array', 'isFloat64Array',
  'isBigInt64Array', 'isBigUint64Array'];

function main() {
  print('same as util/types', types === publicTypes);
  print('keys', Reflect.ownKeys(types).map(String).join(','));
  print('proto', Object.getPrototypeOf(types) === Object.prototype, Object.isExtensible(types), Object.isFrozen(types));
  for (const k of [...own, 'isKeyObject', 'isCryptoKey']) print('export', k, desc(types, k), shape(types[k]));
  print('isArrayBufferView is ArrayBuffer.isView', types.isArrayBufferView === ArrayBuffer.isView);
  print('isDate', desc(types, 'isDate'), types.isDate === require('util').types.isDate);

  class Sub extends Uint8Array {}
  class Tagged extends Float32Array {
    get [Symbol.toStringTag]() {
      return 'Uint8Array';
    }
  }
  const ab = new ArrayBuffer(8);
  const values = [
    ['undefined', undefined], ['null', null], ['number', 1], ['string', 'Uint8Array'], ['symbol', Symbol('s')],
    ['bigint', 1n], ['object', {}], ['array', [1, 2]], ['fake tag', { [Symbol.toStringTag]: 'Uint8Array' }],
    ['ArrayBuffer', ab], ['SharedArrayBuffer', new SharedArrayBuffer(4)], ['DataView', new DataView(ab)],
    ['Uint8Array', new Uint8Array(2)], ['Uint8ClampedArray', new Uint8ClampedArray(2)],
    ['Uint16Array', new Uint16Array(2)], ['Uint32Array', new Uint32Array(2)], ['Int8Array', new Int8Array(2)],
    ['Int16Array', new Int16Array(2)], ['Int32Array', new Int32Array(2)], ['Float32Array', new Float32Array(2)],
    ['Float64Array', new Float64Array(2)], ['BigInt64Array', new BigInt64Array(2)],
    ['BigUint64Array', new BigUint64Array(2)], ['Buffer', Buffer.from('ab')], ['subclass', new Sub(1)],
    ['tag getter', new Tagged(1)], ['proxy of Uint8Array', new Proxy(new Uint8Array(1), {})],
    ['null proto u8', Object.setPrototypeOf(new Uint8Array(1), null)],
    ['u8 proto', Uint8Array.prototype], ['detached', (() => { const b = new ArrayBuffer(4); const u = new Int16Array(b); structuredClone(b, { transfer: [b] }); return u; })()],
    ['length-tracking', new Uint32Array(new ArrayBuffer(8, { maxByteLength: 16 }))],
    ['function', function f() {}], ['Uint8Array ctor', Uint8Array],
  ];
  for (const [label, v] of values) {
    print('is', label, own.map((k) => (types[k](v) ? 1 : 0)).join(''));
  }
  show('no args', () => own.map((k) => types[k]()).join(','));
  show('extra args', () => types.isUint8Array(new Uint8Array(1), 'x', 3));
  show('this', () => types.isInt8Array.call(null, new Int8Array(1)));
  show('detached call', () => { const f = types.isFloat64Array; return f(new Float64Array(1)); });
  show('new isUint8Array', () => {
    const o = new types.isUint8Array(new Uint8Array(1));
    return `${typeof o} ${Object.getPrototypeOf(o) === types.isUint8Array.prototype}`;
  });
  show('new isTypedArray', () => typeof new types.isTypedArray());
  show('new isArrayBufferView', () => new types.isArrayBufferView(1));
  show('prototype shared', () => types.isUint8Array.prototype === types.isUint16Array.prototype);
  const getter = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(Uint8Array.prototype), Symbol.toStringTag).get;
  show('tag getter itself', () => getter.call(new Uint8Array(1)));
  print('typeof process.versions.openssl', typeof process.versions.openssl);

  const { KeyObject, generateKeySync, webcrypto } = require('crypto');
  const secret = generateKeySync('hmac', { length: 64 });
  for (const [label, v] of [['undefined', undefined], ['null', null], ['object', {}], ['KeyObject', secret],
    ['KeyObject proto', KeyObject.prototype], ['string', 'k']]) {
    print('key', label, types.isKeyObject(v), types.isCryptoKey(v));
  }
  show('isKeyObject no args', () => types.isKeyObject());
  show('isCryptoKey this', () => types.isCryptoKey.call(undefined, {}));
  show('isKeyObject proxy throws', () => types.isKeyObject(new Proxy({}, { get() { throw new Error('trap'); } })));
  show('isCryptoKey proxy throws', () => types.isCryptoKey(new Proxy({}, { get() { throw new Error('trap'); } })));
  show('new isKeyObject', () => new types.isKeyObject({}));
  show('assign isKeyObject', () => {
    'use strict';
    types.isKeyObject = 1;
  });
  show('delete isCryptoKey', () => {
    'use strict';
    delete types.isCryptoKey;
  });
  show('redefine isKeyObject', () => Reflect.defineProperty(types, 'isKeyObject', { value: 1 }));
  return webcrypto.subtle.generateKey({ name: 'HMAC', hash: 'SHA-256' }, true, ['sign']).then((k) => {
    print('CryptoKey', types.isKeyObject(k), types.isCryptoKey(k));
    const saved = types.isUint8Array;
    types.isUint8Array = 5;
    print('writable own', types.isUint8Array === 5, publicTypes.isUint8Array === 5);
    types.isUint8Array = saved;
  });
}
main();
