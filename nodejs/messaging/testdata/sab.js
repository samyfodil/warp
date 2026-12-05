// A SharedArrayBuffer clones to a new SharedArrayBuffer over the same bytes, once per message, and a
// growable one's clone grows with it; one cannot be transferred.
const { format } = require('util');
const log = (...a) => print(format(...a));
const s = new SharedArrayBuffer(4);
const c = structuredClone(s);
log(c === s, c instanceof SharedArrayBuffer, c.byteLength);
new Uint8Array(c)[0] = 3;
log(new Uint8Array(s)[0]);
const o = structuredClone({ a: s, b: s, v: new Int8Array(s, 1) });
log(o.a === o.b, o.a === s, o.v.buffer === o.a, o.v.byteOffset);
const g = new SharedArrayBuffer(4, { maxByteLength: 16 });
const gc = structuredClone(g);
g.grow(8);
log(gc.byteLength, gc.growable, gc.maxByteLength, gc === g);
log(Atomics.notify(new Int32Array(structuredClone(s)), 0), Atomics.wait(new Int32Array(s), 0, 1));
for (const list of [[s], [Object.freeze(new SharedArrayBuffer(1))]]) {
  try {
    structuredClone(s, { transfer: list });
  } catch (e) {
    log('transfer', e.name, e.code, e.message);
  }
}
const { port1, port2 } = new MessageChannel();
port2.once('message', (x) => {
  log('port', x === s, x.byteLength, new Uint8Array(x)[0]);
  port2.close();
});
port1.postMessage(s);
