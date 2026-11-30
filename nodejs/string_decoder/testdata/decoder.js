// StringDecoder: every encoding, fed byte by byte and in odd splits, so that multi-byte UTF-8
// characters, surrogate pairs in UTF-16LE and base64 groups straddle chunks; invalid and truncated
// input at end(); lastChar / lastNeed / lastTotal; and argument validation.
const { StringDecoder } = require('string_decoder');

const show = (s) => JSON.stringify(s);

function feed(enc, bytes, step) {
  const d = new StringDecoder(enc);
  const out = [];
  for (let i = 0; i < bytes.length; i += step) out.push(d.write(bytes.subarray(i, i + step)));
  out.push('|' + d.end());
  return out.map(show).join(',');
}

const text = 'a€𝄞ü✓z';
const utf8 = Buffer.from(text, 'utf8');
for (const step of [1, 2, 3, 5]) print('utf8 step', step, feed('utf8', utf8, step));

const u16 = Buffer.from(text, 'utf16le');
for (const step of [1, 3]) print('utf16le step', step, feed('utf16le', u16, step));

const raw = Buffer.from('hello, world!');
for (const enc of ['base64', 'base64url', 'hex', 'latin1', 'ascii']) {
  print(enc, feed(enc, raw, 2), feed(enc, raw, 4));
}

// Invalid and truncated UTF-8.
print('lone continuation', feed('utf8', Buffer.from([0x80, 0x61]), 1));
print('truncated at end', feed('utf8', Buffer.from([0xe2, 0x82]), 1));
print('interrupted', feed('utf8', Buffer.from([0xe2, 0x61, 0x62]), 1));
print('overlong lead', feed('utf8', Buffer.from([0xf8, 0x80, 0x80]), 3));
print('lone high surrogate u16', feed('utf16le', Buffer.from([0x3d, 0xd8]), 1));

const d = new StringDecoder('utf8');
print('encoding', d.encoding, new StringDecoder().encoding, new StringDecoder('UCS2').encoding,
      new StringDecoder('binary').encoding);
d.write(Buffer.from([0xe2]));
print('lastNeed', d.lastNeed, 'lastTotal', d.lastTotal, 'lastChar', [...d.lastChar.subarray(0, 1)].join());
print('end with extra', show(d.end(Buffer.from([0x82, 0xac]))));
print('write string', show(d.write('already a string')));
print('write empty', show(d.write(Buffer.alloc(0))));
print('text()', show(new StringDecoder('utf8').text(Buffer.from('xyz'), 1)));

try {
  new StringDecoder('klingon');
} catch (e) {
  print('bad encoding', e.code, e.message);
}
try {
  new StringDecoder('utf8').write(42);
} catch (e) {
  print('bad write', e.code, e.message);
}
