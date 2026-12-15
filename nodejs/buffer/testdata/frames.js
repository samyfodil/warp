// The node frames of what Buffer's functions throw: its statics, its prototype's methods, the
// reads and writes of node:internal/buffer, and the buffer module's other exports.
const buffer = require('buffer');
const { Buffer } = buffer;

const lib = (l) => l.includes('node:') && !l.includes('node:internal/modules/');
// The V8 of node 23 names a method call on a function "Function" (at Function.from); V8 14, whose
// stack traces warp's engine has, names it by the function's name (at Buffer.from).
const v8Name = (l) => l.replace(/^Function\.(?=\S+ \(node:buffer:)/, 'Buffer.');
const frames = (e) => {
  const lines = String(e && e.stack).split('\n').slice(1).map((l) => l.trim());
  let i = 0;
  while (i < lines.length && !lines[i].includes('node:')) i++;
  const out = [];
  for (; i < lines.length && lib(lines[i]); i++) out.push(v8Name(lines[i].replace(/^at /, '')));
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const show = (label, f) => {
  try {
    f();
    print(label, 'no throw');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};

const buf = Buffer.from('hello');
const odd = Buffer.from('abc');
const throwing = { valueOf() { throw new Error('valueOf'); } };

show('from number', () => Buffer.from(1));
show('from null', () => Buffer.from(null));
show('from symbol', () => Buffer.from(Symbol('s')));
show('from encoding', () => Buffer.from('x', 'bogus'));
show('from arraybuffer offset', () => Buffer.from(new ArrayBuffer(2), 3));
show('from arraybuffer length', () => Buffer.from(new ArrayBuffer(2), 0, 3));
show('from valueOf', () => Buffer.from({ valueOf() { return 1; } }));
show('from toPrimitive', () => Buffer.from({ [Symbol.toPrimitive]() { return 1; } }));
show('from array-like getter', () => Buffer.from({ length: 1, get 0() { throw new Error('index'); } }));
show('copyBytesFrom type', () => Buffer.copyBytesFrom(1));
show('copyBytesFrom offset', () => Buffer.copyBytesFrom(new Uint8Array(2), -1));
show('copyBytesFrom length', () => Buffer.copyBytesFrom(new Uint8Array(2), 0, -1));
show('alloc size', () => Buffer.alloc(-1));
show('alloc type', () => Buffer.alloc('1'));
show('alloc fill encoding', () => Buffer.alloc(2, 'x', 'bogus'));
show('alloc fill invalid', () => Buffer.alloc(2, 'zz', 'hex'));
show('allocUnsafe size', () => Buffer.allocUnsafe(-1));
show('allocUnsafeSlow size', () => Buffer.allocUnsafeSlow('1'));
show('compare type', () => Buffer.compare(1, buf));
show('compare type 2', () => Buffer.compare(buf, 1));
show('concat null', () => Buffer.concat(null));
show('concat item', () => Buffer.concat([1]));
show('concat item null', () => Buffer.concat([null]));
show('concat length', () => Buffer.concat([buf], -1));
show('byteLength type', () => Buffer.byteLength(1));
show('byteLength encoding', () => Buffer.byteLength('x', 'bogus'));

show('toString encoding', () => buf.toString('bogus'));
show('toString start', () => buf.toString('utf8', throwing));
show('write type', () => buf.write(1));
show('write encoding', () => buf.write('x', 'bogus'));
show('write offset', () => buf.write('x', -1));
show('write length', () => buf.write('x', 0, -1));
show('fill encoding', () => buf.fill('x', 0, 5, 'bogus'));
show('fill offset', () => buf.fill('x', -1));
show('fill end', () => buf.fill('x', 0, 100));
show('fill invalid hex', () => buf.fill('zz', 'hex'));
show('fill encoding type', () => buf.fill('x', 0, 5, 1));
show('indexOf type', () => buf.indexOf({}));
show('indexOf encoding', () => buf.indexOf('x', 0, 'bogus'));
show('lastIndexOf type', () => buf.lastIndexOf({}));
show('includes type', () => buf.includes({}));
show('equals type', () => buf.equals(1));
show('compare target', () => buf.compare(1));
show('compare start', () => buf.compare(buf, -1));
show('compare end', () => buf.compare(buf, 0, 100));
show('copy target', () => buf.copy(1));
show('copy targetStart', () => buf.copy(buf, -1));
show('copy sourceStart', () => buf.copy(buf, 0, -1));
show('copy valueOf', () => buf.copy(buf, throwing));
show('swap16', () => odd.swap16());
show('swap32', () => odd.swap32());
show('swap64', () => odd.swap64());
show('toJSON', () => buf.toJSON.call(null));

show('readUInt8 offset', () => buf.readUInt8(10));
show('readUInt8 type', () => buf.readUInt8('x'));
show('readUint16LE offset', () => buf.readUint16LE(4));
show('readInt32BE offset', () => buf.readInt32BE(-1));
show('readBigInt64LE offset', () => buf.readBigInt64LE(0));
show('readBigUInt64BE type', () => buf.readBigUInt64BE('0'));
show('readFloatLE offset', () => buf.readFloatLE(2));
show('readDoubleBE offset', () => buf.readDoubleBE(0));
show('readUIntLE byteLength', () => buf.readUIntLE(0, 7));
show('readIntBE offset', () => buf.readIntBE(3, 3));
show('readUIntBE byteLength type', () => buf.readUIntBE(0));
show('writeUInt8 value', () => buf.writeUInt8(300));
show('writeUInt8 offset', () => buf.writeUInt8(1, 10));
show('writeInt16LE value', () => buf.writeInt16LE(40000));
show('writeUInt32BE offset', () => buf.writeUInt32BE(1, 3));
show('writeBigInt64LE type', () => buf.writeBigInt64LE(1));
show('writeBigUInt64BE offset', () => buf.writeBigUInt64BE(1n, 0));
show('writeFloatLE offset', () => buf.writeFloatLE(1, 4));
show('writeDoubleBE offset', () => buf.writeDoubleBE(1, 0));
show('writeUIntLE byteLength', () => buf.writeUIntLE(1, 0, 7));
show('writeIntBE value', () => buf.writeIntBE(1 << 20, 0, 2));
show('writeUIntBE offset', () => buf.writeUIntBE(1, 4, 2));
show('latin1Write offset', () => buf.latin1Write('x', 10));
show('utf8Write type', () => buf.utf8Write(1));
show('hexSlice range', () => buf.hexSlice(0, 10));

show('transcode type', () => buffer.transcode(1, 'utf8', 'latin1'));
show('transcode encoding', () => buffer.transcode(buf, 'bogus', 'latin1'));
show('atob', () => buffer.atob('***'));
show('atob arity', () => buffer.atob());
show('btoa', () => buffer.btoa('Ā'));
show('btoa arity', () => buffer.btoa());
show('isUtf8 type', () => buffer.isUtf8(1));
show('isAscii type', () => buffer.isAscii(1));
show('SlowBuffer size', () => buffer.SlowBuffer(-1));

// Where node runs the program's code: valueOf, Symbol.toPrimitive, getters and toString.
const boom = (what) => ({ valueOf() { throw new Error(what); }, toString() { throw new Error(what); } });
const big = Buffer.alloc(16);
show('from valueOf throws', () => Buffer.from({ valueOf() { throw new Error('valueOf'); } }));
show('from toPrimitive throws', () => Buffer.from({ [Symbol.toPrimitive]() { throw new Error('prim'); } }));
show('from length getter', () => Buffer.from({ get length() { throw new Error('length'); } }));
show('from arraybuffer offset valueOf', () => Buffer.from(new ArrayBuffer(2), boom('offset')));
show('from arraybuffer length valueOf', () => Buffer.from(new ArrayBuffer(2), 0, boom('length')));
show('concat list length getter', () => Buffer.concat({ get length() { throw new Error('length'); } }));
show('concat item getter', () => Buffer.concat([{ get length() { throw new Error('item'); } }]));
show('toString end valueOf', () => buf.toString('utf8', 0, boom('end')));
show('toString start trunc', () => buf.toString('utf8', { valueOf() { return 1; }, [Symbol.toPrimitive]: undefined, toString: undefined }, boom('end')));
show('indexOf byteOffset valueOf', () => buf.indexOf('l', boom('byteOffset')));
show('lastIndexOf byteOffset valueOf', () => buf.lastIndexOf(1, boom('byteOffset')));
show('slice start valueOf', () => buf.slice(boom('start')));
show('slice end valueOf', () => buf.slice(0, boom('end')));
show('copy sourceEnd valueOf', () => buf.copy(big, 0, 0, boom('sourceEnd')));
show('atob toString', () => buffer.atob(boom('input')));
show('btoa toString', () => buffer.btoa(boom('input')));
show('fill end type', () => buf.fill(1, 0, '5'));
show('fill offset type', () => buf.fill(1, {}));
const nth = (k, what, v = 1) => { let n = 0; return { valueOf() { if (++n >= k) throw new Error(what); return v; } }; };
show('from valueOf getter', () => Buffer.from({ get valueOf() { throw new Error('valueOf getter'); } }));
show('from buffer getter', () => Buffer.from({ get buffer() { throw new Error('buffer'); } }));
show('from type getter', () => Buffer.from({ get type() { throw new Error('type'); } }));
show('from data getter', () => Buffer.from({ type: 'Buffer', get data() { throw new Error('data'); } }));
show('from data item getter', () => Buffer.from({ type: 'Buffer', data: Object.defineProperty([0], 0, { get() { throw new Error('data item'); } }) }));
show('from toPrimitive getter', () => Buffer.from({ get [Symbol.toPrimitive]() { throw new Error('prim getter'); } }));
show('from valueOf string', () => Buffer.from({ valueOf() { return 'x'; } }, 'bogus'));
show('from valueOf object', () => Buffer.from({ valueOf() { return { get length() { throw new Error('inner length'); } }; } }));
show('from toPrimitive string', () => Buffer.from({ [Symbol.toPrimitive]() { return 'x'; } }, 'bogus'));
show('from big array-like getter', () => Buffer.from({ length: 5000, get 0() { throw new Error('big index'); } }));
show('concat index getter', () => Buffer.concat(Object.defineProperty([0], 0, { get() { throw new Error('index'); } })));
show('concat second length', () => { let n = 0; return Buffer.concat([{ get length() { if (n++) throw new Error('second'); return 1; } }]); });
show('concat string length', () => Buffer.concat([{ length: '3' }]));
show('concat length valueOf', () => Buffer.concat([{ length: boom('length') }]));
show('concat length string sum', () => Buffer.concat([{ length: 2 }, { length: 'x' }]));
show('concat length bigint', () => Buffer.concat([{ length: 1n }]));
show('concat buf length getter', () => { const u = new Uint8Array(1); Object.defineProperty(u, 'length', { get() { throw new Error('buf length'); } }); return Buffer.concat([u], 1); });
show('toString encoding toString', () => buf.toString(boom('encoding')));
show('toString start second', () => buf.toString('utf8', nth(2, 'second')));
show('toString start third', () => buf.toString('utf8', nth(3, 'third')));
show('toString end second', () => buf.toString('utf8', 0, nth(2, 'second')));
show('write encoding toString', () => buf.write('x', 0, 1, boom('encoding')));
show('indexOf encoding toString', () => buf.indexOf('x', 0, boom('encoding')));
show('indexOf byteOffset second', () => buf.indexOf('l', nth(2, 'second')));
show('indexOf byteOffset third', () => buf.indexOf('l', nth(3, 'third')));
show('fill encoding toString', () => buf.fill('x', 0, 5, boom('encoding')));
show('fill value valueOf', () => buf.fill(boom('value')));
show('byteLength encoding toString', () => Buffer.byteLength('x', boom('encoding')));
show('copy targetStart valueOf', () => buf.copy(big, boom('targetStart')));
show('copy sourceStart valueOf', () => buf.copy(big, 0, boom('sourceStart')));
show('asciiWrite offset valueOf', () => buf.asciiWrite('x', boom('offset')));
show('asciiWrite offset second', () => buf.asciiWrite('x', nth(2, 'second', 0)));
show('asciiWrite length valueOf', () => buf.asciiWrite('x', 0, boom('length')));
show('asciiWrite length second', () => buf.asciiWrite('x', 0, nth(2, 'second')));
show('latin1Write offset valueOf', () => buf.latin1Write('x', boom('offset')));
show('utf8Write length valueOf', () => buf.utf8Write('x', 0, boom('length')));
show('hexWrite offset valueOf', () => buf.hexWrite('x', boom('offset')));
show('transcode from toString', () => buffer.transcode(buf, boom('from'), 'latin1'));
show('alloc fill valueOf', () => Buffer.alloc(2, boom('fill')));
show('alloc fill encoding toString', () => Buffer.alloc(2, 'x', boom('enc')));
show('of item valueOf', () => Buffer.of(boom('item')));
show('write hex type', () => buf.write(1, 0, 'hex'));
show('write latin1 type', () => buf.write(1, 0, 'latin1'));
show('write ascii type', () => buf.write(1, 0, 'ascii'));
show('write utf8 type', () => buf.write(1, 0, 1));
show('includes byteOffset valueOf', () => buf.includes('l', boom('byteOffset')));
show('subarray start valueOf', () => buf.subarray(boom('start')));
show('compare offsets', () => buf.compare(buf, 0, 1, 10));
show('toJSON undefined', () => buf.toJSON.call(undefined));
show('utf8Write receiver length', () => buf.utf8Write.call({ byteLength: 4 }, 'x'));
show('asciiWrite string valueOf', () => buf.asciiWrite(boom('string')));
show('isAscii detached', () => { const ab = new ArrayBuffer(1); structuredClone(ab, { transfer: [ab] }); return buffer.isAscii(ab); });
show('isUtf8 detached', () => { const ab = new ArrayBuffer(1); structuredClone(ab, { transfer: [ab] }); return buffer.isUtf8(ab); });

// The numeric reads and writes, each method's checks.
const reads = ['readUInt8', 'readUInt16LE', 'readUInt16BE', 'readUInt32LE', 'readUInt32BE', 'readInt8',
  'readInt16LE', 'readInt16BE', 'readInt32LE', 'readInt32BE', 'readFloatLE', 'readFloatBE', 'readDoubleLE',
  'readDoubleBE', 'readBigUInt64LE', 'readBigUInt64BE', 'readBigInt64LE', 'readBigInt64BE'];
for (const m of reads) {
  show(`${m} type`, () => big[m]('0'));
  show(`${m} range`, () => big[m](16));
  show(`${m} fraction`, () => big[m](1.5));
  show(`${m} short`, () => odd[m](0));
}
for (const m of ['readUIntLE', 'readUIntBE', 'readIntLE', 'readIntBE']) {
  show(`${m} no offset`, () => big[m]());
  show(`${m} byteLength fraction`, () => big[m](0, 1.5));
  show(`${m} byteLength range`, () => big[m](0, 0));
  show(`${m} byteLength valueOf`, () => big[m](0, boom('byteLength')));
  show(`${m} byteLength symbol`, () => big[m](0, Symbol('byteLength')));
  for (let n = 1; n <= 6; n++) {
    show(`${m} ${n} type`, () => big[m]('0', n));
    show(`${m} ${n} range`, () => big[m](16, n));
  }
}
const writes = ['writeUInt8', 'writeUInt16LE', 'writeUInt16BE', 'writeUInt32LE', 'writeUInt32BE', 'writeInt8',
  'writeInt16LE', 'writeInt16BE', 'writeInt32LE', 'writeInt32BE'];
for (const m of writes) {
  show(`${m} value`, () => big[m](1e10, 0));
  show(`${m} value valueOf`, () => big[m](boom('value'), 0));
  show(`${m} type`, () => big[m](1, '0'));
  show(`${m} range`, () => big[m](1, 16));
}
for (const m of ['writeFloatLE', 'writeFloatBE', 'writeDoubleLE', 'writeDoubleBE']) {
  show(`${m} value valueOf`, () => big[m](boom('value'), 0));
  show(`${m} type`, () => big[m](1, '0'));
  show(`${m} range`, () => big[m](1, 16));
}
for (const m of ['writeBigUInt64LE', 'writeBigUInt64BE', 'writeBigInt64LE', 'writeBigInt64BE']) {
  show(`${m} value`, () => big[m](2n ** 65n, 0));
  show(`${m} value valueOf`, () => big[m](boom('value'), 0));
  show(`${m} type`, () => big[m](1n, '0'));
  show(`${m} range`, () => big[m](1n, 16));
  show(`${m} number`, () => big[m](1, 0));
}
for (const m of ['writeUIntLE', 'writeUIntBE', 'writeIntLE', 'writeIntBE']) {
  show(`${m} byteLength fraction`, () => big[m](1, 0, 1.5));
  show(`${m} byteLength range`, () => big[m](1, 0, 0));
  show(`${m} byteLength valueOf`, () => big[m](1, 0, boom('byteLength')));
  for (let n = 1; n <= 6; n++) {
    show(`${m} ${n} value`, () => big[m](2 ** 50, 0, n));
    show(`${m} ${n} type`, () => big[m](1, '0', n));
    show(`${m} ${n} range`, () => big[m](1, 16, n));
  }
}
for (const m of ['asciiSlice', 'base64Slice', 'base64urlSlice', 'latin1Slice', 'hexSlice', 'ucs2Slice',
  'utf8Slice', 'asciiWrite', 'base64Write', 'base64urlWrite', 'latin1Write', 'hexWrite', 'ucs2Write',
  'utf8Write']) {
  show(`${m} range`, () => m.endsWith('Write') ? buf[m]('x', 10) : buf[m](0, 10));
  show(`${m} receiver`, () => buf[m].call({}, m.endsWith('Write') ? 'x' : 0));
}
