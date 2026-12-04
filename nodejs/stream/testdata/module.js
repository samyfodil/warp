// The stream module's own surface: its keys in order, the operator methods put on
// Readable.prototype (names, lengths, descriptors, `new`), the promises getter and the
// util.promisify.custom getters, the legacy helpers, and stream/promises.
const stream = require('stream');
const promises = require('stream/promises');
const util = require('util');
const { Readable } = stream;

print('keys', Object.keys(stream).join(','));
print('promises same', stream.promises === promises, Object.keys(promises).join(','));
const pd = Object.getOwnPropertyDescriptor(stream, 'promises');
print('promises descriptor', typeof pd.get, pd.set, pd.enumerable, pd.configurable, pd.get.name);
print('pipeline', stream.pipeline.name, stream.pipeline.length, promises.pipeline.name, promises.pipeline.length);
print('finished', stream.finished.name, stream.finished.length, promises.finished === stream.finished.finished);
for (const f of [stream.pipeline, stream.finished]) {
  const d = Object.getOwnPropertyDescriptor(f, util.promisify.custom);
  print('custom', typeof d.get, d.get.name, d.enumerable, d.configurable, d.set);
}
print('promisify', util.promisify(stream.pipeline) === promises.pipeline, util.promisify(stream.finished) === promises.finished);

for (const key of ['map', 'filter', 'flatMap', 'take', 'drop', 'asIndexedPairs', 'toArray', 'reduce', 'forEach', 'some', 'every', 'find']) {
  const d = Object.getOwnPropertyDescriptor(Readable.prototype, key);
  if (!d) { print('operator', key, 'absent'); continue; }
  print('operator', key, d.value.name, d.value.length, d.enumerable, d.configurable, d.writable);
}
try {
  new Readable.prototype.map();
} catch (err) {
  print('new map', err.code, err.name, err.message);
}
try {
  new Readable.prototype.toArray();
} catch (err) {
  print('new toArray', err.code);
}
print('own prototype keys', Object.getOwnPropertyNames(Readable.prototype.map).join(','), typeof Readable.prototype.map.prototype);

print('helpers', typeof stream._isArrayBufferView, typeof stream._isUint8Array, stream.Stream === stream, stream._uint8ArrayToBuffer.name, stream._uint8ArrayToBuffer.length);
const u8 = new Uint8Array([104, 105, 33]);
const buf = stream._uint8ArrayToBuffer(u8.subarray(1));
print('toBuffer', Buffer.isBuffer(buf), buf.toString(), buf.buffer === u8.buffer);
print('is', stream._isArrayBufferView(u8), stream._isUint8Array(u8), stream._isUint8Array([]));
print('predicates', stream.isReadable(Readable.from([])), stream.isErrored(new Readable()), stream.isDestroyed(new Readable()), stream.isDisturbed(new Readable()));
print('hwm', [16384, 65536].includes(stream.getDefaultHighWaterMark(false)), stream.getDefaultHighWaterMark(true));
print('classes', stream.Duplex.name, stream.Transform.name, stream.PassThrough.name, typeof stream.duplexPair, typeof stream.compose, typeof stream.addAbortSignal, typeof stream.destroy);

(async () => {
  const out = [];
  await promises.pipeline(Readable.from(['a', 'b']), new stream.Writable({ write(c, e, cb) { out.push(String(c)); cb(); } }));
  print('pipeline resolved', out.join(','));
  try {
    await promises.pipeline(Readable.from(['a']), new stream.Transform({ transform(c, e, cb) { cb(new Error('bad')); } }), new stream.PassThrough());
  } catch (err) {
    print('pipeline rejected', err.message);
  }
  const ac = new AbortController();
  const p = promises.pipeline(new Readable({ read() {} }), new stream.PassThrough(), { signal: ac.signal });
  ac.abort();
  try { await p; } catch (err) { print('aborted', err.name, err.code); }
  const r = Readable.from([1, 2, 3]);
  print('mapped', (await r.map((x) => x * 2).toArray()).join(','));
  print('ctor of mapped', r.map((x) => x).constructor.name);
  const w = new stream.Writable({ write(c, e, cb) { cb(); } });
  w.end();
  await promises.finished(w);
  print('finished resolved');
})();
