// Buffer.prototype methods: slice/subarray, copy, compare, equals, fill, indexOf/lastIndexOf/includes,
// swap16/32/64, toJSON, toLocaleString, inspect, and the shape of Buffer and its prototype.
const { format, inspect } = require('util');
const log = (...a) => print(format(...a));
const t = (f) => { try { const v = f(); return Buffer.isBuffer(v) ? `<${v.length}:${v.toString('hex')}>` : JSON.stringify(v); } catch (e) { return `${e.name} ${e.code} ${e.message}`; } };
const b = Buffer.from('abcdefgh');
log(t(() => b.slice(2, 5)), t(() => b.slice(-3)), t(() => b.slice(5, 2)), t(() => b.slice('1', '3')), t(() => b.slice(NaN, 3)), t(() => b.subarray(1, -1)), t(() => b.slice(-100, 100)));
const s = b.slice(1, 3); s[0] = 0x42; log(t(() => b), Buffer.isBuffer(s), s.buffer === b.buffer);
const c = Buffer.alloc(6);
log(t(() => b.copy(c)), t(() => c), t(() => b.copy(c, 2, 5)), t(() => c), t(() => b.copy(c, 0, 6, 7)), t(() => b.copy(c, 10)), t(() => b.copy(c, -1)), t(() => b.copy(c, 0, -1)), t(() => b.copy(c, 0, 9)), t(() => b.copy(c, 0, 2, 1)), t(() => b.copy('x')), t(() => b.copy(new Uint8Array(3), 1)), t(() => b.copy(c, '1', '2', '4')));
log(t(() => b.compare(Buffer.from('abd'))), t(() => b.compare(Buffer.from('abcdefgh'))), t(() => b.compare(Buffer.from('xbcd'), 1, 3, 1, 3)), t(() => b.compare(Buffer.from('a'), 0, 2)), t(() => b.compare(Buffer.from('a'), -1)), t(() => b.compare('a')), t(() => b.compare(Buffer.from('a'), 0, 1, 9)), t(() => b.compare(Buffer.from('a'), 0, 1, 0, 9)));
log(t(() => b.equals(Buffer.from(b))), t(() => b.equals(new Uint8Array(b))), t(() => b.equals(Buffer.from('x'))), t(() => b.equals('abc')));
const f = Buffer.alloc(8);
log(t(() => f.fill('ab')), t(() => f.fill(0x41, 2, 4)), t(() => f.fill('xyz', 1)), t(() => f.fill('6162', 'hex')), t(() => f.fill(Buffer.from('q'), 6)), t(() => f.fill(257)), t(() => f.fill(-1)), t(() => f.fill(1.9)), t(() => f.fill(true)), t(() => f.fill('')), t(() => f.fill('zz', 'hex')), t(() => f.fill('a', -1)), t(() => f.fill('a', 0, 9)), t(() => f.fill('a', 'nope')), t(() => f.fill('a', 4, 2)), t(() => f.fill({})), t(() => f.fill(null)));
const x = Buffer.from('this is a buffer is');
log(t(() => x.indexOf('is')), t(() => x.indexOf('is', 3)), t(() => x.indexOf('is', -4)), t(() => x.indexOf(Buffer.from('a b'))), t(() => x.indexOf(0x62)), t(() => x.indexOf(0x162)), t(() => x.indexOf('')), t(() => x.indexOf('', 50)), t(() => x.indexOf('is', '5')), t(() => x.indexOf('is', NaN)), t(() => x.indexOf('69', 'hex')), t(() => x.indexOf('aXM=', 'base64')), t(() => x.indexOf('is', 0, 'ucs2')), t(() => x.indexOf({})), t(() => x.indexOf('is', 0, 'nope')));
log(t(() => x.lastIndexOf('is')), t(() => x.lastIndexOf('is', 5)), t(() => x.lastIndexOf('is', -3)), t(() => x.lastIndexOf('is', -100)), t(() => x.lastIndexOf('')), t(() => x.lastIndexOf('', 3)), t(() => x.lastIndexOf(0x69, NaN)), t(() => x.lastIndexOf('is', undefined)), t(() => x.lastIndexOf('is', null)), t(() => x.lastIndexOf(Buffer.from('is'), 100)));
log(t(() => x.includes('buffer')), t(() => x.includes('buffer', 12)), t(() => x.includes(0x74)), t(() => Buffer.from([1, 2, 1, 2]).indexOf(new Uint8Array([2, 1]))));
const u16 = Buffer.from([1, 2, 3, 4, 5, 6, 7, 8]);
log(t(() => Buffer.from(u16).swap16()), t(() => Buffer.from(u16).swap32()), t(() => Buffer.from(u16).swap64()), t(() => Buffer.from([1, 2, 3]).swap16()), t(() => Buffer.from([1, 2, 3, 4, 5, 6]).swap32()), t(() => Buffer.from([1, 2]).swap64()));
log(t(() => b.toJSON()), t(() => Buffer.alloc(0).toJSON()), JSON.stringify(Buffer.from('hi')), t(() => b.toLocaleString === b.toString));
log(inspect(Buffer.from('hello')), inspect(Buffer.alloc(60)), inspect(Buffer.alloc(0)), inspect(Object.assign(Buffer.from('a'), { x: 1 })), String(Buffer.from('ab').inspect()));
log(Object.getOwnPropertyNames(Buffer).join(), '|', Object.getOwnPropertyNames(Buffer.prototype).join());
log(Object.getOwnPropertySymbols(Buffer.prototype).map(String).join(), typeof Buffer.prototype.parent, typeof Buffer.prototype.offset);
log(Buffer.from('abc').parent === Buffer.from('abc').buffer, Buffer.alloc(4).offset);
for (const k of ['from', 'alloc', 'concat', 'isBuffer', 'byteLength', 'compare', 'copyBytesFrom', 'of']) log(k, Buffer[k].name, Buffer[k].length);
for (const k of ['toString', 'write', 'slice', 'copy', 'fill', 'indexOf', 'equals', 'compare', 'toJSON', 'readUInt8', 'writeUInt8', 'readIntLE', 'swap16']) log(k, Buffer.prototype[k].name, Buffer.prototype[k].length);
