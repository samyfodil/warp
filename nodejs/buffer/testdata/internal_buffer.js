'use strict';
// internal/buffer: its exports; FastBuffer and the read methods are the buffer module's;
// addBufferPrototypeMethods on other objects, and the frames of an assignment it cannot make;
// marking objects untransferable; createUnsafeBuffer. Under node it runs with --expose-internals;
// warp's test hands it the module.
const ib = globalThis.internalBuffer ?? require('internal/buffer');
// The frames above fail's, with this file's path as <file>.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (l.startsWith('at fail ')) break;
    if (l.startsWith('at ')) out.push(l.slice(3).split(__filename).join('<file>'));
  }
  return out.join(' | ');
};
const shape = (f) => typeof f === 'function' ?
  [typeof f, JSON.stringify(f.name), f.length, Object.hasOwn(f, 'prototype')].join(' ') : typeof f;
const fail = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message, '|', frames(e));
  }
};
for (const k of Reflect.ownKeys(ib)) print('export', k, shape(ib[k]));

const { FastBuffer } = ib;
const b = Buffer.alloc(4);
print('fast', Object.getPrototypeOf(b) === FastBuffer.prototype, FastBuffer.prototype === Buffer.prototype,
  Object.getPrototypeOf(FastBuffer) === Uint8Array, b.constructor === Buffer);
print('fast new', new FastBuffer(3).length, new FastBuffer(new ArrayBuffer(8), 2, 3).byteOffset,
  new FastBuffer(2) instanceof Buffer);
fail('fast call', () => FastBuffer(1));
print('reads', ib.readUInt16BE === Buffer.prototype.readUInt16BE, ib.readUInt32BE === Buffer.prototype.readUInt32BE,
  ib.readUInt16BE.call(Buffer.from([1, 2]), 0));

const o = {};
print('add', ib.addBufferPrototypeMethods(o));
const keys = Object.keys(o);
print('add keys', keys.length, keys.join(','));
const other = keys.filter((k) => o[k] !== Buffer.prototype[k]);
print('add other', other.join(','), other.map((k) => shape(o[k])).join('; '));
const o2 = {};
ib.addBufferPrototypeMethods(o2);
print('add again', Object.keys(o2).filter((k) => o2[k] !== o[k]).join(','));
print('add writes', Buffer.alloc(4).fill(0).asciiWrite === Buffer.prototype.asciiWrite,
  (() => { const x = Buffer.alloc(3); o.utf8Write.call(x, 'abc'); return x.toString(); })());
fail('add undefined', () => ib.addBufferPrototypeMethods());
fail('add frozen', () => ib.addBufferPrototypeMethods(Object.freeze({})));
for (const name of ['readBigInt64BE', 'readUIntLE', 'writeInt16BE', 'readFloatLE', 'asciiSlice', 'asciiWrite',
  'base64Write', 'latin1Write', 'ucs2Write', 'utf8Write']) {
  fail(`add setter ${name}`, () => ib.addBufferPrototypeMethods({ set [name](v) { throw new Error(name); } }));
}

const marked = (label, v) => print(label, ib.isMarkedAsUntransferable(v));
for (const v of [1, 'x', true, Symbol('s'), 1n, undefined, null]) {
  print('mark primitive', typeof v, ib.markAsUntransferable(v), ib.isMarkedAsUntransferable(v));
}
const obj = {};
marked('obj before', obj);
print('mark obj', ib.markAsUntransferable(obj), Reflect.ownKeys(obj).length, Object.getOwnPropertySymbols(obj).length);
marked('obj after', obj);
marked('inherits', Object.create(obj));
const fn = function f() {};
ib.markAsUntransferable(fn);
marked('function', fn);
const frozen = Object.freeze({});
fail('mark frozen', () => ib.markAsUntransferable(frozen));
marked('frozen', frozen);
const sealed = Object.preventExtensions({});
fail('mark non-extensible', () => ib.markAsUntransferable(sealed));
marked('non-extensible', sealed);
const trapped = [];
const proxy = new Proxy({}, {
  set(t, k, v) { trapped.push('set'); return Reflect.set(t, k, v); },
  defineProperty(t, k, d) { trapped.push('define'); return Reflect.defineProperty(t, k, d); },
  get(t, k) { trapped.push('get'); return Reflect.get(t, k); },
  has(t, k) { trapped.push('has'); return Reflect.has(t, k); },
});
fail('mark proxy', () => ib.markAsUntransferable(proxy));
marked('proxy', proxy);
print('proxy traps', trapped.join(','));
marked('number', 5);
marked('buffer pool', Buffer.from('a').buffer);
marked('alloc', Buffer.alloc(1).buffer);

const u = ib.createUnsafeBuffer(4);
print('unsafe', u.length, u instanceof Buffer, Object.getPrototypeOf(u) === FastBuffer.prototype, u.byteOffset);
fail('unsafe negative', () => ib.createUnsafeBuffer(-1));
fail('unsafe huge', () => ib.createUnsafeBuffer(2 ** 53));
print('unsafe string', ib.createUnsafeBuffer('3').length, ib.createUnsafeBuffer().length);
print('reconnect', ib.reconnectZeroFillToggle());
