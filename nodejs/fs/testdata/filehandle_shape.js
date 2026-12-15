// A FileHandle as node makes one: an EventEmitter with its own close, its state in symbol-keyed
// properties over the native handle, node's prototype (order, lengths, descriptors, symbol-keyed
// methods), a FILEHANDLE async resource, and its state after the close.
'use strict';
const fs = require('fs');
const util = require('util');
const ah = require('async_hooks');

const seen = [];
const hook = ah.createHook({
  init(id, type) { if (type === 'FILEHANDLE' || type === 'FILEHANDLECLOSEREQ') seen.push(type); },
}).enable();
const shape = (h) => util.inspect(h).replace(/kFd\)\]: -?\d+/, 'kFd)]: N');

(async () => {
  const h = await fs.promises.open(__filename, 'r');
  hook.disable();
  print(seen.join());
  print(shape(h));
  print(Object.getOwnPropertySymbols(h).map(String).join());
  const proto = Object.getPrototypeOf(h);
  print(Object.getOwnPropertySymbols(proto).map(String).join());
  print(typeof h.getAsyncId(), h.getAsyncId() > 0, h.close.length, util.inspect(h.close), util.inspect(proto.readFile));
  print(h instanceof require('events'), proto.constructor.name, proto.constructor.length);
  for (const k of Object.getOwnPropertyNames(proto)) {
    const d = Object.getOwnPropertyDescriptor(proto, k);
    print(k, d.get ? 'get' : typeof d.value, d.value?.length ?? '', d.enumerable, d.writable, d.configurable);
  }
  const d = Object.getOwnPropertyDescriptor(h, 'close');
  print('close own', d.enumerable, d.writable, d.configurable);
  const dispose = proto[Symbol.asyncDispose];
  print(typeof dispose, dispose.name, dispose.length);
  const native = h[Object.getOwnPropertySymbols(h).find((s) => String(s) === 'Symbol(kHandle)')];
  print(util.inspect(native), typeof native.fd, native.getProviderType() > 0, native.getAsyncId() === h.getAsyncId());
  print(Object.getOwnPropertyNames(Object.getPrototypeOf(native)).slice(0, 3).join(), 'getProviderType' in native);
  let closed = 0;
  h.on('close', () => closed++);
  const p1 = h.close();
  const p2 = h.close();
  print('same close promise', p1 === p2, closed);
  await p1;
  print(shape(h), closed, h.fd);
  print('after close', await h.close(), closed);
  const h2 = await fs.promises.open(__filename, 'r');
  await h2[Symbol.asyncDispose]();
  print('disposed', h2.fd);
})();
