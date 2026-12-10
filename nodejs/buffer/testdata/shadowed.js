// Buffer methods read their receiver's length, buffer and byteOffset as node's code does, through
// [[Get]]: an own property, a prototype's, or a replaced %TypedArray%.prototype getter answers.
const { format } = require('util');
const log = (...a) => print(format(...a));
const t = (f) => { try { const v = f(); return Buffer.isBuffer(v) ? `<${v.length}:${v.toString('hex')}>` : JSON.stringify(v); } catch (e) { return `${e.name} ${e.code} ${e.message}`; } };
// Its own 8-byte ArrayBuffer at offset 0, not a slice of the pool.
const mk = () => { const b = Buffer.alloc(8); b.write('abcdefgh'); return b; };

const plain = mk();
log(t(() => plain.subarray(1, 3)), t(() => plain.toString()), t(() => plain.slice(-2)));

const len = mk();
Object.defineProperty(len, 'length', { value: 4 });
log(t(() => len.subarray(1)), t(() => len.toString()), t(() => len.slice(-2)));

const off = mk();
Object.defineProperty(off, 'byteOffset', { value: 2 });
log(t(() => off.subarray(0, 2)), t(() => off.slice(1, 3)));

const other = new Uint8Array([0x78, 0x79, 0x7a, 0x77]).buffer;
const buf = mk();
Object.defineProperty(buf, 'buffer', { get() { return other; } });
log(t(() => buf.subarray(1, 3)), t(() => buf.slice(0, 2)));

const proto = Object.create(Buffer.prototype);
Object.defineProperty(proto, 'length', { get() { return 3; } });
const viaProto = mk();
Object.setPrototypeOf(viaProto, proto);
log(t(() => viaProto.subarray(0)), t(() => viaProto.toString()));

const TA = Object.getPrototypeOf(Uint8Array.prototype);
const saved = Object.getOwnPropertyDescriptor(TA, 'length');
Object.defineProperty(TA, 'length', { get() { return 2; }, configurable: true });
const global = mk();
log(t(() => global.subarray(0)), t(() => global.toString()));
Object.defineProperty(TA, 'length', saved);
log(t(() => global.subarray(0)), t(() => global.toString()));

const u8 = mk();
Object.defineProperty(Buffer.prototype, 'byteOffset', { get() { return 4; }, configurable: true });
log(t(() => u8.subarray(0, 2)));
delete Buffer.prototype.byteOffset;
log(t(() => u8.subarray(0, 2)));

// Every method lib/buffer.js writes over this.length or a view's byteLength reads the replaced
// getter: write, copy, compare, fill, alloc's fill, toJSON, swap and the read/write bounds errors.
for (const prop of ['length', 'byteLength']) {
  const saved = Object.getOwnPropertyDescriptor(TA, prop);
  const a = mk(), b = mk(), c = Buffer.alloc(8), d = mk();
  let reads = 0;
  Object.defineProperty(TA, prop, { get() { reads++; return 3; }, configurable: true });
  const out = [
    t(() => a.copy(c)), t(() => a.copy(c, 0, 5)), t(() => a.copy(c, 6)), t(() => a.copy(c, 0, 1, 7)),
    t(() => b.compare(a, 0, 5)), t(() => b.compare(a)), t(() => b.compare(mk().fill(0x61), 4)), t(() => b.compare(a, 0, undefined, 0, 8)),
    t(() => mk().fill('z')), t(() => mk().fill('z', 1)), t(() => mk().fill(0x7a, 1, 7)), t(() => mk().fill('z', 'utf8')),
    t(() => Buffer.alloc(6, 'xy')), t(() => a.equals(b)), t(() => a.indexOf('h')), t(() => a.includes('g')),
    t(() => a.toJSON()), t(() => a.readUInt8(7)), t(() => a.readUInt8(9)), t(() => a.readUInt16LE(7)), t(() => a.writeUInt32BE(1, 6)),
    t(() => a.swap16()), t(() => d.swap32()), t(() => mk().swap64()),
    t(() => a.toString('hex')), t(() => a.toString('utf8', 1)), t(() => a.write('XY', 6)), t(() => a.write('XY', 1, 'latin1')),
    t(() => Buffer.concat([a, b]).toString('hex')), t(() => Buffer.byteLength(a)),
  ];
  Object.defineProperty(TA, prop, saved);
  log(prop, reads, out.join(' '));
  log(t(() => a), t(() => b), t(() => c), t(() => d));
}

// A replaced length past the bytes: toJSON and a short swap walk to it, reading undefined there,
// which writes as 0 and takes no write.
{
  const saved = Object.getOwnPropertyDescriptor(TA, 'length');
  const a = mk(), seven = Buffer.from('abcdefg');
  let reads = 0;
  Object.defineProperty(TA, 'length', { get() { return reads++ < 2 ? 9 : 12; }, configurable: true });
  const out = [t(() => a.toJSON()), reads];
  Object.defineProperty(TA, 'length', { get() { return 8; }, configurable: true });
  out.push(t(() => seven.swap16()), t(() => seven.swap64()));
  Object.defineProperty(TA, 'length', saved);
  log(out.join(' '), t(() => a), t(() => seven));
}

// Buffer.concat reads list.length on every step, and list[i] and its length, as lib/buffer.js does.
{
  const a = mk(), b = mk();
  let idx = 0, lens = 0;
  const list = [a, b];
  Object.defineProperty(list, 1, { get() { idx++; return b; }, enumerable: true, configurable: true });
  const out = [t(() => Buffer.concat(list)), idx];
  const p = new Proxy([a, 0, b], { get(o, k) { if (k === 'length') lens++; return Reflect.get(o, k); } });
  out.push(t(() => Buffer.concat(p)), lens, t(() => Buffer.concat([a, undefined])), t(() => Buffer.concat([a, 'x'])));
  out.push(t(() => Buffer.concat([a, b], 20)), t(() => Buffer.concat([a], 3)), t(() => Buffer.concat([])));
  log(out.join(' '));
}

// toJSON's new Array(this.length): a fractional length throws, a string one is the array's element.
{
  const saved = Object.getOwnPropertyDescriptor(TA, 'length');
  const a = mk();
  const out = [];
  for (const len of [2.5, '2', '0x2', 'x', -1]) {
    Object.defineProperty(TA, 'length', { get() { return len; }, configurable: true });
    out.push(t(() => a.toJSON()));
  }
  Object.defineProperty(TA, 'length', saved);
  log(out.join(' '));
}
