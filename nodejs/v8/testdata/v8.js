// node's v8 module: V8's serializer byte for byte, the heap statistics' shapes, a heap snapshot in
// V8's format, queryObjects, the GC profiler's record, setFlagsFromString and the one-byte check.
const v8 = require('v8');
const fs = require('fs');
const path = require('path');

print('exports', Object.keys(v8).filter((k) => k !== 'takeCoverage' && k !== 'stopCoverage').join());

// ── the serializer ──
const hex = (v) => {
  try {
    return v8.serialize(v).toString('hex');
  } catch (e) {
    return `${e.name}: ${e.message}`;
  }
};
for (const v of [undefined, null, true, false, 0, 1, -1, 2 ** 31, -(2 ** 31), 1.5, -0, NaN, Infinity,
  '', 'a', 'é', '€', 'x'.repeat(200) + '€', 10n, -(2n ** 64n), 0n]) {
  print('value', typeof v, hex(v));
}
print('arrays', hex([1, 2]), hex([1.5, 2]), hex([1, 'a']), hex([1, , 3]), hex(new Array(2)), hex(Object.assign([1], { x: 1 })));
print('objects', hex({ a: 1, 2: 'b' }), hex(Object.create(null)), hex(new (class A { #p = 1; q = 2 })()));
print('builtins', hex(new Date(0)), hex(/a/gu), hex(new Map([[1, 2]])), hex(new Set([1])));
print('wrappers', hex(Object(1)), hex(Object('s')), hex(Object(true)), hex(Object(false)), hex(Object(1n)));
const err = new RangeError('m', { cause: 1 });
err.stack = 'S';
print('errors', hex(err), hex(Object.assign(new Error('plain'), { stack: 'T' })));
print('buffers', hex(new Uint8Array([1, 2])), hex(Buffer.from('ab')), hex(new ArrayBuffer(2)), hex(new Float64Array([0.5])),
  hex(new DataView(new ArrayBuffer(4), 1, 2)));
const cyc = { name: 'c' };
cyc.self = cyc;
print('references', hex(cyc), hex([cyc, cyc]));
for (const v of [() => 1, function foo(a) { return a; }, Symbol('x'), new WeakMap(), Promise.resolve(),
  new Proxy({}, {}), (function* () {})(), [][Symbol.iterator](), globalThis, new WeakRef({}), Object(Symbol('q'))]) {
  print('uncloneable', hex(v));
}

const round = v8.deserialize(v8.serialize({
  a: [1, { b: new Map([[1, new Set([2, 'x', 1.5, -3n])]]) }],
  d: new Date(5),
  r: /x/y,
  e: new TypeError('t', { cause: 'c' }),
  u8: new Uint8Array([3, 4]),
  buf: Buffer.from('hi'),
  f64: new Float64Array([1.25]),
  text: 'é€'.repeat(3),
  nested: [[], {}, null, undefined, true],
}));
const show = (v) => JSON.stringify(v, (k, x) => typeof x === 'bigint' ? `${x}n` :
  x instanceof Map || x instanceof Set ? [...x] : x);
print('round trip', show(round.a), round.d.getTime(), String(round.r), round.e.name, round.e.message, round.e.cause,
  typeof round.e.stack, round.u8.constructor.name, [...round.u8], round.buf.constructor.name, round.buf.toString(),
  round.f64[0], round.text, show(round.nested));
const pair = v8.deserialize(v8.serialize([cyc, cyc]));
print('round trip references', pair[0] === pair[1], pair[0].self === pair[0]);

const ser = new v8.Serializer();
ser.writeHeader();
ser.writeValue({ x: 1 });
ser.writeUint32(300);
ser.writeUint64(1, 2);
ser.writeDouble(0.5);
ser.writeRawBytes(new Uint8Array([9, 8]));
const bytes = ser.releaseBuffer();
print('serializer', bytes.toString('hex'), bytes.buffer.byteLength === bytes.length);
const des = new v8.Deserializer(bytes);
print('deserializer', des.getWireFormatVersion(), des.readHeader(), des.getWireFormatVersion(), show(des.readValue()),
  des.readUint32(), des.readUint64(), des.readDouble(), [...des.readRawBytes(2)]);
for (const [name, fn] of [
  ['no new', () => v8.Serializer()],
  ['bad buffer', () => new v8.Deserializer(1)],
  ['short read', () => des.readUint32()],
  ['bad version', () => v8.deserialize(Buffer.from('ff10', 'hex'))],
  ['truncated', () => v8.deserialize(Buffer.from('ff0f6f', 'hex'))],
  ['bad raw source', () => new v8.Serializer().writeRawBytes([1])],
]) {
  try {
    fn();
    print(name, 'no error');
  } catch (e) {
    print(name, e.name, e.code, e.message);
  }
}
print('utf8', show(v8.deserialize(Buffer.from('ff0f5308c3a9e282ac41ff42', 'hex'))));

// ── heap statistics ──
const hs = v8.getHeapStatistics();
print('heap statistics', Object.keys(hs).join(), Object.values(hs).every((n) => typeof n === 'number'),
  hs.used_heap_size > 0, hs.total_heap_size >= hs.used_heap_size, hs.heap_size_limit > hs.used_heap_size,
  hs.number_of_native_contexts >= 1, hs.does_zap_garbage);
const spaces = v8.getHeapSpaceStatistics();
print('heap spaces', spaces.length > 0, Object.keys(spaces[0]).join(),
  spaces.every((s) => typeof s.space_name === 'string' && s.space_used_size <= s.space_size));
print('code statistics', Object.keys(v8.getHeapCodeStatistics()).join(),
  Object.values(v8.getHeapCodeStatistics()).every((n) => typeof n === 'number'));
// The C++ heap's sizes are the build's: none on Linux, some on Windows.
const cpp = v8.getCppHeapStatistics('brief');
print('cpp heap', Object.keys(cpp).join(),
  ['committed_size_bytes', 'resident_size_bytes', 'used_size_bytes'].every((k) => Number.isInteger(cpp[k]) && cpp[k] >= 0),
  cpp.used_size_bytes <= cpp.committed_size_bytes, JSON.stringify(cpp.space_statistics), JSON.stringify(cpp.type_names), cpp.detail_level);
print('cached data tag', typeof v8.cachedDataVersionTag(), v8.cachedDataVersionTag() === v8.cachedDataVersionTag());
v8.setFlagsFromString('--expose_gc --no-lazy --max-old-space-size=100 --stack-size 900');
print('flags', typeof globalThis.gc);
print('one byte', v8.isStringOneByteRepresentation('abc'), v8.isStringOneByteRepresentation('é'), v8.isStringOneByteRepresentation('€'));

// ── snapshots ──
class Tracked { constructor(n) { this.n = n; this.tag = `tracked-${n}`; } }
globalThis.kept = [new Tracked(1), new Tracked(2), new Tracked(3)];
print('queryObjects', v8.queryObjects(Tracked), JSON.stringify(v8.queryObjects(Tracked, { format: 'summary' })));

function checkSnapshot(text) {
  const s = JSON.parse(text);
  const meta = s.snapshot.meta;
  const nodes = s.nodes.length / meta.node_fields.length;
  const edges = s.edges.length / meta.edge_fields.length;
  let edgeSum = 0;
  let tracked = 0;
  const names = new Set();
  for (let i = 0; i < s.nodes.length; i += 7) {
    edgeSum += s.nodes[i + 4];
    const type = meta.node_types[0][s.nodes[i]];
    const name = s.strings[s.nodes[i + 1]];
    names.add(`${type}:${name}`);
    if (type === 'object' && name === 'Tracked') tracked++;
  }
  return [meta.node_fields.join(), meta.edge_fields.join(), nodes === s.snapshot.node_count, edges === s.snapshot.edge_count,
    edgeSum === edges, s.strings[0], tracked, names.has('synthetic:(GC roots)'), names.has('string:tracked-2'),
    names.has('closure:Tracked')].join(' ');
}
const file = path.join(TMP, 'out.heapsnapshot');
print('writeHeapSnapshot', v8.writeHeapSnapshot(file) === file, checkSnapshot(fs.readFileSync(file, 'utf8')),
  (fs.statSync(file).mode & 0o777).toString(8));
const cwd = process.cwd();
process.chdir(TMP);
const auto = v8.writeHeapSnapshot();
print('default name', /^Heap\.\d{8}\.\d{6}\.\d+\.0\.\d{3}\.heapsnapshot$/.test(auto), fs.existsSync(path.join(TMP, auto)));
process.chdir(cwd);
try {
  v8.writeHeapSnapshot(path.join(TMP, 'missing', 'x.heapsnapshot'));
} catch (e) {
  print('write error', e.code, e.syscall, e.message.replace(TMP, '<tmp>'));
}
const stream = v8.getHeapSnapshot();
let text = '';
stream.setEncoding('utf8');
stream.on('data', (chunk) => { text += chunk; });
stream.on('end', () => {
  print('getHeapSnapshot', checkSnapshot(text));

  // ── the GC profiler ──
  const profiler = new v8.GCProfiler();
  profiler.start();
  let junk = [];
  for (let i = 0; i < 300000; i++) junk.push({ i, s: `x${i}` });
  junk = null;
  for (let i = 0; i < 300000; i++) ({ i });
  const record = profiler.stop();
  print('GCProfiler', Object.keys(record).join(), record.version, Array.isArray(record.statistics),
    record.statistics.length > 0, record.endTime >= record.startTime, profiler.stop());
  const st = record.statistics[0];
  print('GCProfiler entry', Object.keys(st).join(), typeof st.gcType, typeof st.cost,
    Object.keys(st.beforeGC).join(), Object.keys(st.beforeGC.heapStatistics).join(),
    Object.keys(st.afterGC.heapSpaceStatistics[0]).join());
});
