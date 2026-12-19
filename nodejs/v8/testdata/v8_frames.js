'use strict';
// v8's JS as scripts see it: the exports' shapes, each function's checks with node's frames, the
// order options are read in, Serializer's and Deserializer's JS methods and DefaultSerializer's and
// DefaultDeserializer's host objects on other receivers, GCProfiler, startupSnapshot outside a
// snapshot, and HeapSnapshotStream over a handle of the script's.
const v8 = require('v8');
const { Readable, getDefaultHighWaterMark } = require('stream');

const frames = (stack) => String(stack).split('\n').slice(1)
  .filter((l) => /node:(v8|internal\/heap_utils|internal\/v8\/startup_snapshot)/.test(l))
  .map((l) => l.trim()).join(' | ');
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e?.name, e?.code, e?.message, '|', frames(e?.stack));
  }
};
const fn = (v) => `${v.name}/${v.length}/${typeof v.prototype}`;
process.on('warning', (w) => print('warning', w.name, w.message));

for (const k of Object.keys(v8)) {
  if (k === 'takeCoverage' || k === 'stopCoverage') continue;
  const d = Object.getOwnPropertyDescriptor(v8, k);
  print('export', k, typeof d.value, typeof d.value === 'function' ? fn(d.value) : '', d.enumerable, d.writable);
}
print('startupSnapshot', Object.keys(v8.startupSnapshot).map((k) => fn(v8.startupSnapshot[k])).join(' '));
print('promiseHooks', Object.keys(v8.promiseHooks).join());
for (const C of [v8.DefaultSerializer, v8.DefaultDeserializer, v8.GCProfiler]) {
  print('class', fn(C), Object.getPrototypeOf(C).name, Reflect.ownKeys(C.prototype).map((k) => {
    const d = Object.getOwnPropertyDescriptor(C.prototype, k);
    return `${String(k)}:${typeof d.value === 'function' ? fn(d.value) : d.value}:${d.enumerable}`;
  }).join(' '));
}
print('serializer', v8.Serializer.prototype._getDataCloneError === Error,
  fn(v8.Deserializer.prototype.readRawBytes),
  Object.getOwnPropertyDescriptor(v8.Deserializer.prototype, 'readRawBytes').enumerable);

t('setFlagsFromString', () => v8.setFlagsFromString(1));
t('isStringOneByteRepresentation', () => v8.isStringOneByteRepresentation({}));
t('one byte', () => v8.isStringOneByteRepresentation('abc'));
for (const limit of ['x', -1, 1.5, 0, 2 ** 32]) {
  t(`setHeapSnapshotNearHeapLimit ${limit}`, () => v8.setHeapSnapshotNearHeapLimit(limit));
}
t('setHeapSnapshotNearHeapLimit 1', () => v8.setHeapSnapshotNearHeapLimit(1));
t('setHeapSnapshotNearHeapLimit again', () => v8.setHeapSnapshotNearHeapLimit('x'));
t('getCppHeapStatistics x', () => v8.getCppHeapStatistics('x'));
t('getCppHeapStatistics', () => v8.getCppHeapStatistics().detail_level);
t('getCppHeapStatistics brief', () => v8.getCppHeapStatistics('brief').detail_level);
t('writeHeapSnapshot 1', () => v8.writeHeapSnapshot(1));
t('writeHeapSnapshot options 1', () => v8.writeHeapSnapshot(undefined, 1));
t('writeHeapSnapshot exposeInternals', () => v8.writeHeapSnapshot(undefined, { exposeInternals: 1 }));
t('getHeapSnapshot null', () => v8.getHeapSnapshot(null));
t('getHeapSnapshot exposeNumericValues', () => v8.getHeapSnapshot({ exposeNumericValues: 'yes' }));
t('getHeapSnapshot reads', () => v8.getHeapSnapshot({
  get exposeInternals() {
    print('read exposeInternals');
    return false;
  },
  get exposeNumericValues() {
    throw new Error('numeric');
  },
}));
t('getHeapSnapshot inherited', () => v8.getHeapSnapshot(Object.create({ exposeInternals: 2 })));

t('queryObjects 1', () => v8.queryObjects(1));
t('queryObjects options 1', () => v8.queryObjects(Object, 1));
t('queryObjects format', () => v8.queryObjects(Object, { format: 'x' }));
t('queryObjects format throws', () => v8.queryObjects(Object, { get format() { throw new Error('format'); } }));
class Tracked {}
const kept = [new Tracked(), new Tracked()];
t('queryObjects count', () => v8.queryObjects(Tracked));
t('queryObjects summary', () => JSON.stringify(v8.queryObjects(Tracked, { format: 'summary' })));
t('queryObjects falsy format', () => v8.queryObjects(Tracked, { format: 0 }));
t('queryObjects proxy', () => v8.queryObjects(new Proxy(class Q {}, {
  get(target, k) {
    print('get', String(k));
    return target[k];
  },
})));
print('kept', kept.length);

const ss = v8.startupSnapshot;
t('isBuildingSnapshot', () => ss.isBuildingSnapshot());
t('addSerializeCallback', () => ss.addSerializeCallback(() => {}));
t('addDeserializeCallback', () => ss.addDeserializeCallback(1));
t('setDeserializeMainFunction', () => ss.setDeserializeMainFunction(() => {}));

const { readRawBytes } = v8.Deserializer.prototype;
t('readRawBytes', () => readRawBytes.call({
  _readRawBytes(n) {
    print('_readRawBytes', n);
    return 1;
  },
  buffer: Buffer.from('abcdef').subarray(1),
}, 3).toString());
t('readRawBytes no buffer', () => readRawBytes.call({ _readRawBytes() { return 0; } }, 1));
t('readRawBytes no method', () => readRawBytes.call({}, 1));

const log = [];
const fakeSer = (extra) => ({
  writeUint32(n) { log.push(`u32 ${n}`); },
  writeRawBytes(b) { log.push(`raw ${b.constructor.name} ${b.length} ${b[0]}`); },
  _getDataCloneError: Error,
  ...extra,
});
const write = v8.DefaultSerializer.prototype._writeHostObject;
const views = [Buffer.from('ab'), new Uint16Array([1, 2]), new DataView(new ArrayBuffer(3), 1),
  new BigInt64Array(1), new Float64Array([0.5]).subarray(0, 1), new Uint8ClampedArray(2)];
for (const v of views) {
  log.length = 0;
  t(`write ${v.constructor.name}`, () => write.call(fakeSer(), v));
  print(' ', log.join(', '));
}
log.length = 0;
t('write spy', () => write.call(fakeSer(), new Proxy(Buffer.from('abc'), {
  get(target, k) {
    if (typeof k === 'string') print('get', k);
    return Reflect.get(target, k, target);
  },
})));
print(' ', log.join(', '));
t('write plain', () => write.call(fakeSer(), { a: 1 }));
t('write custom error', () => {
  try {
    write.call(fakeSer({ _getDataCloneError: function E(m) { this.m = m; } }), [1]);
  } catch (e) {
    return `${e.constructor.name} ${e.m}`;
  }
});
t('write null', () => write.call(fakeSer(), null));
t('write no writeUint32', () => write.call({}, Buffer.from('a')));

const read = v8.DefaultDeserializer.prototype._readHostObject;
const fakeDes = (words, offset, buffer) => ({
  readUint32() {
    const w = words.shift();
    print('readUint32', w);
    return w;
  },
  _readRawBytes(n) {
    print('_readRawBytes', n);
    return offset;
  },
  buffer,
});
const backing = Buffer.from([1, 2, 3, 4, 5, 6, 7, 8, 9]);
const show = (v) => `${v.constructor.name} ${v.byteLength} ${v.buffer === backing.buffer} ${
  v instanceof DataView ? v.getUint8(0) : Array.from(v).join(',')}`;
t('read Uint8Array', () => show(read.call(fakeDes([1, 3], 1, backing))));
t('read aligned Int16Array', () => show(read.call(fakeDes([3, 4], 2, backing.subarray(0)))));
const allocUnsafe = Buffer.allocUnsafe;
Buffer.allocUnsafe = function(n) {
  print('allocUnsafe', n);
  return allocUnsafe.call(this, n);
};
t('read unaligned Int16Array', () => show(read.call(fakeDes([3, 4], 1, backing))));
Buffer.allocUnsafe = allocUnsafe;
t('read DataView', () => show(read.call(fakeDes([9, 2], 3, backing))));
t('read FastBuffer', () => show(read.call(fakeDes([10, 2], 0, backing))));
t('read unknown', () => read.call(fakeDes([99, 2], 0, backing)));
t('read Float16Array', () => read.call(fakeDes([13, 2], 0, backing)));
t('read no buffer', () => read.call(fakeDes([1, 2], 0, undefined)));

t('round trip', () => {
  const v = v8.deserialize(v8.serialize([Buffer.from('xy'), new Int16Array([-1, 2]), new DataView(new ArrayBuffer(2))]));
  return v.map((x) => `${x.constructor.name}:${x.byteLength}`).join(' ');
});
t('serialize symbol', () => v8.serialize(Symbol('s')));
t('serialize function', () => v8.serialize(() => {}));
t('deserialize 1', () => v8.deserialize(1));
t('deserialize empty', () => v8.deserialize(Buffer.alloc(0)));
t('Serializer call', () => v8.DefaultSerializer());

const p = new v8.GCProfiler();
t('GCProfiler stop first', () => p.stop());
p.start();
p.start();
t('GCProfiler stop', () => Object.keys(p.stop()).join());
t('GCProfiler stop again', () => p.stop());
t('GCProfiler start other', () => v8.GCProfiler.prototype.start.call({}));
t('GCProfiler call', () => v8.GCProfiler());

const HSS = v8.getHeapSnapshot().constructor;
print('HeapSnapshotStream', fn(HSS), Object.getPrototypeOf(HSS) === Readable, Reflect.ownKeys(HSS.prototype).map(String).join());
const handle = {
  readStart() { print('readStart'); return 0; },
};
const s = new HSS(handle);
print('stream', typeof handle.onread, Object.getOwnPropertySymbols(handle).map(String).join(),
  Object.getOwnPropertySymbols(s).some((k) => String(k) === 'Symbol(kHandle)'), s.readableHighWaterMark === getDefaultHighWaterMark(false));
s._read();
s.on('close', () => print('closed'));
s.destroy();
print('destroyed', s.destroyed, Object.getOwnPropertySymbols(handle).map((k) => `${String(k)}=${handle[k]}`).join());
s._read();
t('_destroy again', () => s._destroy());
t('_read other', () => HSS.prototype._read.call({}));
t('HeapSnapshotStream call', () => HSS(handle));
