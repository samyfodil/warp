// A shared WebAssembly.Memory: its buffer is a frozen SharedArrayBuffer of the bytes in use, made
// again when the memory grows and the old one left as it was; a clone is another Memory object over
// the same bytes (growth through either is the other's), its buffer the cloned SharedArrayBuffer;
// wasm sees the same bytes, and Atomics meet across every buffer of the memory.
const v8 = require('v8');
const { format } = require('util');
const log = (...a) => print(format(...a));
const t = (n, f) => {
  try {
    log(n, f());
  } catch (e) {
    log(n, 'throws', e.name, e.code, e.message);
  }
};
const mem = new WebAssembly.Memory({ initial: 1, maximum: 4, shared: true });
const b = mem.buffer;
log(b instanceof SharedArrayBuffer, b.byteLength, b.growable, b.maxByteLength, Object.isFrozen(b), mem.buffer === b);
t('add property', () => { b.x = 1; return [b.x, Object.keys(b)]; });
t('strict add property', () => { 'use strict'; b.x = 1; });
t('grow', () => [mem.grow(1), b.byteLength, mem.buffer.byteLength, mem.buffer === b, Object.isFrozen(mem.buffer)]);
new Uint8Array(mem.buffer)[70000] = 7;
const c = structuredClone(mem);
log('clone', c instanceof WebAssembly.Memory, c !== mem, c.buffer !== mem.buffer, c.buffer.byteLength,
  new Uint8Array(c.buffer)[70000], Object.isFrozen(c.buffer), c.buffer === c.buffer);
new Uint8Array(c.buffer)[5] = 9;
log('shared', new Uint8Array(mem.buffer)[5], new Uint8Array(b)[5]);
const stale = structuredClone(b);
log('stale', stale.byteLength, Object.isFrozen(stale), stale.growable, stale.maxByteLength, stale === b);

// (import "e" "m" (memory 1 4 shared)) (func (export "g") (result i32) (memory.grow (i32.const 1)))
// (export "m" (memory 0))
const bytes = new Uint8Array([0,97,115,109,1,0,0,0, 1,5,1,96,0,1,127, 2,9,1,1,101,1,109,2,3,1,4, 3,2,1,0,
  7,9,2,1,103,0,0,1,109,2,0, 10,8,1,6,0,65,1,64,0,11]);
const i = new WebAssembly.Instance(new WebAssembly.Module(bytes), { e: { m: c } });
log('import', i.exports.m === c, i.exports.m === mem, i.exports.g(), mem.buffer.byteLength, c.buffer.byteLength);
log('grow clone', c.grow(1), mem.buffer.byteLength, c.buffer.byteLength);
t('grow past maximum', () => mem.grow(1));
// (memory (export "m") 1 2 shared)
const own = new WebAssembly.Instance(new WebAssembly.Module(new Uint8Array([0,97,115,109,1,0,0,0,
  5,4,1,3,1,2, 7,5,1,1,109,2,0]))).exports.m;
log('own', own.buffer instanceof SharedArrayBuffer, Object.isFrozen(own.buffer), own.buffer.byteLength,
  structuredClone(own).buffer.byteLength);

const o = structuredClone({ a: mem, b: mem, s: mem.buffer, old: b });
log('object', o.a === o.b, o.a !== mem, o.s === o.a.buffer, o.s.byteLength, o.old.byteLength, o.old === o.s);
const z = new WebAssembly.Memory({ initial: 0, maximum: 2, shared: true });
const zc = structuredClone(z);
log('zero', z.buffer.byteLength, zc.buffer.byteLength, z.grow(1), zc.buffer.byteLength, new Uint8Array(zc.buffer).length);
new Uint8Array(z.buffer)[3] = 4;
log('zero shared', new Uint8Array(zc.buffer)[3]);

const ia = new Int32Array(mem.buffer);
log('atomics', Atomics.add(ia, 1, 5), Atomics.load(new Int32Array(c.buffer), 1), Atomics.notify(new Int32Array(o.s), 1),
  Atomics.wait(ia, 1, 4), Atomics.wait(new Int32Array(c.buffer), 1, 5, 0));
const waiting = Atomics.waitAsync(ia, 2, 0);
log('waitAsync', waiting.async, Atomics.notify(new Int32Array(o.a.buffer), 2), Atomics.notify(new Int32Array(stale), 2));
waiting.value.then((v) => log('woken', v));

t('v8 shared', () => v8.serialize(mem));
t('transfer', () => structuredClone(mem, { transfer: [mem] }));
t('transfer buffer', () => structuredClone(mem.buffer, { transfer: [mem.buffer] }));
t('unshared', () => structuredClone(new WebAssembly.Memory({ initial: 1 })));
const nm = new WebAssembly.Memory({ initial: 1 });
log('unshared buffer', nm.buffer instanceof SharedArrayBuffer, Object.isFrozen(nm.buffer));

const { port1, port2 } = new MessageChannel();
port2.once('message', (x) => {
  log('port', x.m instanceof WebAssembly.Memory, x.m !== mem, x.m.buffer.byteLength, new Uint8Array(x.m.buffer)[5], x.s === x.m.buffer);
  port2.close();
});
port1.postMessage({ m: mem, s: mem.buffer });
