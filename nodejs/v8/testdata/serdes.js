// V8's ValueSerializer and ValueDeserializer through node's v8 module: the bytes of each kind of
// value, what they read back as, the errors, and the delegate's raw reads and writes.
const { format } = require('util');
const v8 = require('v8');
const log = (...a) => print(format(...a));
const ser = (v) => { const s = new v8.Serializer(); s.writeHeader(); s.writeValue(v); return s.releaseBuffer().toString('hex'); };
const des = (h) => { const d = new v8.Deserializer(Buffer.from(h, 'hex')); d.readHeader(); return d.readValue(); };
const rab = () => new ArrayBuffer(4, { maxByteLength: 8 });
const vals = {
  prims: [undefined, null, true, false, 0, -0, 1, -1, 2 ** 31, -(2 ** 31), 2 ** 31 - 1, 1.5, NaN, Infinity, 0n, 1n, -1n, 2n ** 64n, -(2n ** 70n), '', 'ab', 'é', '€', 'a€', '\ud800'],
  objs: [{}, { a: 1, b: 'x' }, { 1: 2, a: 3, 0: 1 }, [1, 2, 3], [1.5, 2], ['a', 1], [, 1], new Array(3).fill(1), Object.assign([1], { x: 2 }), [[]], new Date(5), new Date(NaN), /a\/b/gimsuy, /x/dv, new Map([[1, 'a'], ['b', {}]]), new Set([1, 'x']), Object(1), Object('s'), Object(true), Object(false), Object(5n)],
  bufs: [new ArrayBuffer(3), rab(), new Uint8Array([1, 2, 3]), new Uint8Array(rab()), new Uint8Array(rab(), 0, 2), new DataView(rab(), 1), new DataView(new ArrayBuffer(4), 1, 2), new Uint16Array(new ArrayBuffer(4), 2), new Float64Array(2), new BigInt64Array(1)],
  errs: [new Error('m'), new RangeError('r'), Object.assign(new TypeError('t'), { cause: 5 }), (() => { const e = new Error('x'); e.name = 'EvalError'; return e; })(), (() => { const e = new Error(); delete e.stack; return e; })()],
};
for (const [k, list] of Object.entries(vals)) {
  for (const v of list) {
    let h;
    try { h = ser(v); } catch (e) { log(k, 'ser!', e.constructor.name, e.message); continue; }
    const st = (k === 'errs') ? h.replace(/73[0-9a-f]{2}(?:[0-9a-f]{2})*?(?=63|2e)/, 'S') : h;
    log(k, k === 'errs' ? '' : h);
    try { const r = des(h); log('  ->', k === 'errs' ? [r.constructor.name, r.message, r.cause, Object.getOwnPropertyNames(r)] : typeof r === 'string' ? JSON.stringify(r) : r); } catch (e) { log('  des!', e.message); }
  }
}
const cyc = { a: 1 }; cyc.self = cyc; log(ser(cyc)); const c2 = des(ser(cyc)); log(c2.self === c2);
const shared = { x: 1 }; log(ser([shared, shared]));
for (const bad of [() => 1, Symbol('q'), new WeakMap(), Promise.resolve(), new Proxy({}, {}), globalThis, (function () { return arguments; })()]) {
  try { ser(bad); log('no throw'); } catch (e) { log(e.constructor.name, e.message); }
}
const ab = new ArrayBuffer(2); const s = new v8.Serializer(); s.writeHeader(); s.transferArrayBuffer(3, ab); s.writeValue([ab, new Uint8Array(ab)]); log(s.releaseBuffer().toString('hex'));
const s2 = new v8.Serializer(); s2.writeUint32(300); s2.writeUint64(1, 2); s2.writeDouble(1.25); s2.writeRawBytes(Buffer.from([9, 8])); const b2 = s2.releaseBuffer(); log(b2.toString('hex'));
const d2 = new v8.Deserializer(b2); log(d2.readUint32(), d2.readUint64(), d2.readDouble(), d2._readRawBytes(2), d2.readRawBytes ? 'rr' : '');
for (const h of ['ff0f', 'ff10', 'ff0f5c', 'ff0f6f017b01', 'ff0f4103492249244900', 'ff0f53037a7a7a', 'ff0f5304e282ac80', 'ff0f633003', 'ff0f520178ff7f', 'ff0f4202', 'ff0d4201015642000100']) {
  try { log(h, des(h)); } catch (e) { log(h, e.constructor.name, e.message); }
}
log(v8.deserialize(v8.serialize({ a: [1, 'x', new Uint8Array([5])], m: new Map([[1, 2]]) })));
log(v8.serialize(Buffer.from('hi')).toString('hex'), v8.serialize(new Float32Array([1])).toString('hex'));
log(structuredClone({ d: new Date(0), b: new Uint8Array([1]) }));
