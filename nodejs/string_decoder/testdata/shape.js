// StringDecoder's shape and the edges of its JS layer: the constructor and methods as node defines
// them, what an instance owns, the accessors, encodings by every spelling, and how it behaves when
// called without new, detached, or overridden.
const { StringDecoder } = require('string_decoder');
const desc = (o, k) => { const d = Object.getOwnPropertyDescriptor(o, k); return d && [typeof d.value, typeof d.get, d.writable, d.enumerable, d.configurable].join(); };
print(Object.keys(require('string_decoder')).join(), StringDecoder.name, StringDecoder.length, Object.getOwnPropertyNames(StringDecoder).join());
print(Object.getOwnPropertyNames(StringDecoder.prototype).join(), desc(StringDecoder, 'prototype'), desc(StringDecoder.prototype, 'constructor'));
for (const k of ['write', 'end', 'text']) {
  const f = StringDecoder.prototype[k];
  print(k, f.name, f.length, Object.getOwnPropertyNames(f).join(), desc(StringDecoder.prototype, k), 'prototype' in f, f.prototype.constructor === f);
}
for (const k of ['lastChar', 'lastNeed', 'lastTotal']) {
  const d = Object.getOwnPropertyDescriptor(StringDecoder.prototype, k);
  print(k, desc(StringDecoder.prototype, k), d.get.name, d.get.length, 'prototype' in d.get, d.set);
}
const d = new StringDecoder('utf8');
print(Object.keys(d).join(), Object.getOwnPropertySymbols(d).map(String).join(), d.encoding, JSON.stringify(d), require('util').inspect(d));
const native = d[Object.getOwnPropertySymbols(d)[0]];
print(native.constructor.name, native.length, [...native].join());
d.write(Buffer.from([0xe2, 0x82]));
print(d.lastNeed, d.lastTotal, d.lastChar.constructor.name, [...d.lastChar].join(), [...native].join());
const lc = d.lastChar; lc[0] = 0x41; print('lastChar aliases the state', native[0]);
for (const e of [undefined, null, '', 'utf8', 'UTF-8', 'Utf8', 'ucs2', 'UCS-2', 'utf-16le', 'UTF16LE', 'latin1', 'BINARY', 'Base64', 'base64URL', 'HEX', 'ascii', { length: 4, toString() { return 'UTF8'; } }, ['u', 't', 'f', '8']]) {
  try { print(JSON.stringify(e), new StringDecoder(e).encoding); } catch (err) { print(JSON.stringify(e), err.code, err.message); }
}
for (const e of ['buffer', 'utf9', 5, true, {}, Symbol('s')]) {
  try { new StringDecoder(e); } catch (err) { print(err.name, err.code, err.message); }
}
try { StringDecoder('utf8'); } catch (e) { print('no new:', e.constructor.name, e.message); }
const o = {}; StringDecoder.call(o, 'hex'); print('call on object', o.encoding, Object.getOwnPropertySymbols(o).length);
try { StringDecoder.call(5, 'hex'); } catch (e) { print('call on 5:', e.message); }
const w = d.write;
try { w(Buffer.from('x')); } catch (e) { print('detached write:', e.message); }
try { w.call({}, Buffer.from('x')); } catch (e) { print(e.code, e.message); }
for (const b of [1, null, [1], new ArrayBuffer(2), 'str', new DataView(new ArrayBuffer(1)), new Uint16Array([0x41])]) {
  try { print('write', JSON.stringify(new StringDecoder().write(b))); } catch (e) { print(e.code, e.message); }
}
const o2 = new StringDecoder('utf8'); o2.write = (b) => `<${b}>`; print('end uses this.write', o2.end('z'));
const o3 = new StringDecoder('utf8'); print('text', JSON.stringify(o3.text(Buffer.from('hello'), 2)), JSON.stringify(o3.end()));
try { StringDecoder.prototype.lastNeed; } catch (e) { print('proto lastNeed:', e.message); }
class Sub extends StringDecoder { constructor() { super('base64'); } }
const s = new Sub(); print('subclass', s instanceof StringDecoder, s.encoding, s.write(Buffer.from('ab')), s.end());
