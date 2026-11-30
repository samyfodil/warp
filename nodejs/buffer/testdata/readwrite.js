// Reading and writing numbers: every read/write method, the range and offset checks node makes and
// their messages.
const { format } = require('util');
const log = (...a) => print(format(...a));
const t = (f) => { try { const v = f(); return typeof v === 'bigint' ? `${v}n` : Buffer.isBuffer(v) ? `<${v.toString('hex')}>` : JSON.stringify(v); } catch (e) { return `${e.name} ${e.code} ${e.message}`; } };
const b = Buffer.from([0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0xff, 0x80, 0x7f, 0x00]);
const reads = ['readUInt8', 'readUint8', 'readInt8', 'readUInt16LE', 'readUInt16BE', 'readInt16LE', 'readInt16BE', 'readUInt32LE', 'readUInt32BE', 'readInt32LE', 'readInt32BE', 'readFloatLE', 'readFloatBE', 'readDoubleLE', 'readDoubleBE', 'readBigUInt64LE', 'readBigUInt64BE', 'readBigInt64LE', 'readBigInt64BE', 'readBigUint64LE'];
for (const m of reads) log(m, t(() => b[m]()), t(() => b[m](3)), t(() => b[m](8)), t(() => b[m](11)), t(() => b[m](12)), t(() => b[m](-1)), t(() => b[m](1.5)), t(() => b[m]('1')), t(() => b[m](null)));
for (const m of ['readUIntLE', 'readUIntBE', 'readIntLE', 'readIntBE']) log(m, [1, 2, 3, 4, 5, 6].map((n) => t(() => b[m](6, n))).join(' '), t(() => b[m](0, 7)), t(() => b[m](0, 0)), t(() => b[m](10, 3)), t(() => b[m](0)), t(() => b[m](0, '2')));
const writes = [['writeUInt8', 255], ['writeUInt8', 256], ['writeInt8', -128], ['writeInt8', 128], ['writeUInt16LE', 65535], ['writeUInt16BE', 65536], ['writeInt16LE', -32768], ['writeInt16BE', 40000],
  ['writeUInt32LE', 4294967295], ['writeUInt32BE', -1], ['writeInt32LE', -2147483648], ['writeInt32BE', 2147483648], ['writeFloatLE', 1.5], ['writeFloatBE', 3.4e39], ['writeDoubleLE', Math.PI], ['writeDoubleBE', -0],
  ['writeBigUInt64LE', 2n ** 64n - 1n], ['writeBigUInt64BE', 2n ** 64n], ['writeBigInt64LE', -(2n ** 63n)], ['writeBigInt64BE', 2n ** 63n], ['writeBigInt64LE', 1], ['writeUInt8', '7'], ['writeUInt8', 1.7], ['writeUInt8', NaN], ['writeInt8', -1.5], ['writeUint16LE', 7]];
for (const [m, v] of writes) { const w = Buffer.alloc(8); log(m, v, t(() => w[m](v)), t(() => w), t(() => w[m](v, 7)), t(() => w[m](v, -1)), t(() => w[m](v, 2.5))); }
for (const m of ['writeUIntLE', 'writeUIntBE', 'writeIntLE', 'writeIntBE']) { const w = Buffer.alloc(8); log(m, [1, 2, 3, 4, 5, 6].map((n) => t(() => (w.fill(0), w[m](-5 * n, 0, n), w.toString('hex')))).join(' '), t(() => w[m](1, 0, 7)), t(() => w[m](2 ** 48, 0, 6)), t(() => w[m](1, 3, 6)), t(() => w[m](1, 0))); }
log(t(() => Buffer.alloc(4).writeFloatLE(NaN)), t(() => { const w = Buffer.alloc(4); w.writeFloatLE(-0); return w; }), t(() => { const w = Buffer.alloc(4); w.writeFloatBE(1e-50); return w; }), t(() => { const w = Buffer.alloc(4); w.writeFloatLE(Infinity); return w; }));
log(t(() => Buffer.alloc(2).readUInt16LE(undefined)), t(() => Buffer.alloc(0).readUInt8()), t(() => Buffer.alloc(1).writeUInt8()), t(() => Buffer.alloc(1).writeUInt8(1, undefined)));
