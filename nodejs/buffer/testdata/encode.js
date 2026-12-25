// Encodings: toString, write, byteLength and the hidden slice/write methods, over each encoding,
// with lone surrogates, invalid sequences and partial input; atob, btoa and fill with strings.
const { format } = require('util');
const log = (...a) => print(format(...a));
const t = (f) => { try { const v = f(); return Buffer.isBuffer(v) ? `<${v.length}:${v.toString('hex')}>` : JSON.stringify(v); } catch (e) { return `${e.name} ${e.code} ${e.message}`; } };
const encs = ['utf8', 'utf-8', 'ucs2', 'ucs-2', 'utf16le', 'utf-16le', 'latin1', 'binary', 'ascii', 'base64', 'base64url', 'hex', 'UTF8', 'Hex'];
const samples = ['', 'abc', 'héllo wörld', '日本語', '\u{1F600}x', '\uD800', 'a\uDC00b', 'ÿĀ', 'aGVsbG8gd29ybGQ=', 'aGVsbG8gd29ybGQ', '_-+/=', 'abcxyz', 'a b\nc', '0123456789abcdef', 'zz', 'abc'.repeat(30)];
for (const e of encs) {
  log(e, samples.map((s) => t(() => Buffer.from(s, e))).join(' '));
  log(e, samples.map((s) => t(() => Buffer.byteLength(s, e))).join(' '));
}
const bytes = Buffer.from([0x68, 0xc3, 0xa9, 0xff, 0xfe, 0x00, 0x80, 0xe2, 0x82, 0xf0, 0x9f, 0x98, 0x80, 0xed, 0xa0, 0x80, 0x41]);
for (const e of encs) log(e, t(() => bytes.toString(e)), t(() => bytes.toString(e, 1)), t(() => bytes.toString(e, 2, 9)), t(() => bytes.toString(e, -5, 100)), t(() => bytes.toString(e, 5, 2)));
log(t(() => bytes.toString('nope')), t(() => bytes.toString(undefined, 1)), t(() => bytes.toString(null)), t(() => bytes.toString(1)), t(() => bytes.toString('utf8', '2', '4')), t(() => bytes.toString('utf8', NaN, Infinity)));
const w = Buffer.alloc(10);
log(t(() => w.write('héllo')), t(() => w), t(() => w.write('ab', 8)), t(() => w.write('abcdef', 7)), t(() => w.write('xyz', 1, 2)), t(() => w.write('6869', 0, 'hex')), t(() => w.write('6869', 2, 1, 'hex')), t(() => w));
log(t(() => w.write('日本', 8)), t(() => w.write('\u{1F600}', 7)), t(() => w.write('a', 10)), t(() => w.write('a', 11)), t(() => w.write('a', -1)), t(() => w.write(1)), t(() => w.write('a', 0, 2, 'nope')), t(() => w.write('a', 'utf8')), t(() => w.write('ab', 0, -1)));
const h = Buffer.from('héllo');
for (const m of ['utf8Slice', 'latin1Slice', 'asciiSlice', 'hexSlice', 'base64Slice', 'base64urlSlice', 'ucs2Slice']) log(m, t(() => h[m]()), t(() => h[m](1, 3)), t(() => h[m](4, 2)), t(() => h[m](0, 100)));
for (const m of ['utf8Write', 'latin1Write', 'asciiWrite', 'hexWrite', 'base64Write', 'base64urlWrite', 'ucs2Write']) { const b = Buffer.alloc(6); log(m, t(() => b[m]('aGk=')), t(() => b), t(() => b[m]('aGk=', 4)), t(() => b[m]('aGk=', 1, 1))); }
log(t(() => Buffer.from('𐀀', 'utf8')), t(() => Buffer.from('\uDC00\uD800', 'utf8')), t(() => Buffer.from([0xd8, 0x00]).toString('ucs2')), t(() => Buffer.from([0x41]).toString('ucs2')), t(() => Buffer.from([0x41, 0, 0x42]).toString('ucs2')));
log(t(() => Buffer.from('YQ', 'base64')), t(() => Buffer.from('Y', 'base64')), t(() => Buffer.from('Y Q = =', 'base64')), t(() => Buffer.from('Y$Q', 'base64')), t(() => Buffer.from('YQ==YQ==', 'base64')), t(() => Buffer.from('-_', 'base64')), t(() => Buffer.from('+/', 'base64url')));
log(t(() => Buffer.from('abc', 'hex')), t(() => Buffer.from('a', 'hex')), t(() => Buffer.from('0g12', 'hex')), t(() => Buffer.from('12 34', 'hex')), t(() => Buffer.from('ABCDEF', 'hex')));
// characters outside ASCII amid each encoding's, whole groups and the end of the room for them
const long = Buffer.from('hello world, hello base64!').toString('base64');
// (nbytes reads a two-byte string's units by their low bytes: U+0141 as 'A', U+1C432 as '1' '2')
for (const s of ['aGVsébG8=', '\u{1F600}aGk=', 'aG\uD800k=', 'aGVsbG8g d29ybGQh', 'aGk=aGk=', 'aG=k', long, long + 'é', 'é' + long, long.slice(0, 9) + '€' + long.slice(9),
  'ŁŁŁŁ', '\u{1C432}' + long, 'aG\u{1C432}' + long, long + '\u{10441}']) {
  const b = Buffer.alloc(7);
  log(JSON.stringify(s), t(() => Buffer.from(s, 'base64')), t(() => Buffer.from(s, 'base64url')), t(() => Buffer.byteLength(s, 'base64')), t(() => b.base64Write(s, 1, 5)), t(() => b));
}
for (const s of ['=', '==', 'a===', 'é=', 'aGké==', 'é', 'aGé=']) log(JSON.stringify(s), Buffer.byteLength(s, 'base64'), Buffer.byteLength(s, 'base64url'), t(() => Buffer.from(s, 'base64')));
for (const s of ['abé1', 'abé', 'é', 'a\uD800b', 'abcé', '0a\u{1F600}0b', 'ıĲ', '1Ĳab', '\u{1C432}ab', 'ab\u{1C432}', 'a\u{1C432}b']) log(JSON.stringify(s), t(() => Buffer.from(s, 'hex')), Buffer.byteLength(s, 'hex'));
for (const s of ['héllo', '€', '\u{1F600}x', 'ab\uD800', 'plain']) {
  log(JSON.stringify(s), t(() => Buffer.from(s, 'latin1')), t(() => Buffer.from(s, 'ascii')), t(() => Buffer.from(s, 'ucs2')),
    t(() => Buffer.alloc(2).latin1Write(s)), t(() => Buffer.alloc(3).ucs2Write(s)), t(() => Buffer.alloc(4).ucs2Write(s, 1)));
}
for (const s of ['aGk=', 'aG k=', 'aé==', 'a', ' aGk = ', 'aGk', 'aGk==', '€', '']) log('atob', JSON.stringify(s), t(() => atob(s)));
for (const s of ['héllo', '€', 'abc', '', 'ÿþ']) log('btoa', JSON.stringify(s), t(() => btoa(s)));
for (const [v, e] of [['é', 'latin1'], ['é', 'utf8'], ['a', 'utf8'], ['ab', 'latin1'], ['\u{1F600}', 'ucs2'], ['', 'utf8'], ['Ā', 'latin1']]) log('fill', JSON.stringify(v), e, t(() => Buffer.alloc(5).fill(v, e)));
