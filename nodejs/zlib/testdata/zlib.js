// node's zlib over deflate and inflate: byte output for every level and strategy, the sync, callback
// and stream forms, gzip members, unzip's detection, dictionaries, params, flushes, errors, crc32.
const zlib = require('zlib');

const text = Buffer.from('The quick brown fox jumps over the lazy dog. '.repeat(200) + 'tail é€');
const hex = (b) => require('crypto').createHash('sha256').update(b).digest('hex').slice(0, 16);

print('constants', Object.keys(zlib.constants).length, zlib.constants.Z_BEST_COMPRESSION, zlib.constants.Z_MAX_CHUNK);
for (let level = -1; level <= 9; level++) {
  print('deflate level', level, hex(zlib.deflateSync(text, { level })), zlib.deflateSync(text, { level }).length);
}
for (const strategy of [1, 2, 3, 4]) {
  print('strategy', strategy, hex(zlib.deflateSync(text, { strategy })));
}
for (const [windowBits, memLevel] of [[9, 1], [12, 5], [15, 9]]) {
  print('window', windowBits, memLevel, hex(zlib.deflateRawSync(text, { windowBits, memLevel })));
}
const gz = zlib.gzipSync(text);
print('gzip', gz.length, gz.subarray(0, 10).toString('hex'), hex(gz));
print('gunzip', zlib.gunzipSync(gz).equals(text), zlib.inflateSync(zlib.deflateSync(text)).equals(text),
  zlib.inflateRawSync(zlib.deflateRawSync(text)).equals(text));
print('unzip', zlib.unzipSync(gz).equals(text), zlib.unzipSync(zlib.deflateSync(text)).equals(text));
const two = Buffer.concat([zlib.gzipSync('one '), zlib.gzipSync('two')]);
print('members', zlib.gunzipSync(two).toString());
print('trailing zeros', zlib.gunzipSync(Buffer.concat([zlib.gzipSync('z'), Buffer.alloc(4)])).toString());
const dict = Buffer.from('quick brown fox lazy dog');
const withDict = zlib.deflateSync(text, { dictionary: dict });
print('dictionary', hex(withDict), zlib.inflateSync(withDict, { dictionary: dict }).equals(text));
for (const [name, fn] of [
  ['missing dictionary', () => zlib.inflateSync(withDict)],
  ['bad dictionary', () => zlib.inflateSync(withDict, { dictionary: Buffer.from('nope') })],
  ['corrupt', () => zlib.inflateSync(Buffer.from('78 9c ff ff ff'.replace(/ /g, ''), 'hex'))],
  ['truncated', () => zlib.gunzipSync(gz.subarray(0, gz.length - 8))],
  ['bad header', () => zlib.gunzipSync(Buffer.from('not gzip at all'))],
  ['raw window', () => zlib.inflateRawSync(zlib.deflateRawSync(text, { windowBits: 15 }), { windowBits: 9 })],
]) {
  try {
    fn();
    print(name, 'no error');
  } catch (e) {
    print(name, e.code, e.errno, e.message);
  }
}
print('crc32', zlib.crc32('hello'), zlib.crc32(Buffer.from('hello')), zlib.crc32('world', zlib.crc32('hello ')));
print('info', JSON.stringify(Object.keys(zlib.deflateSync(text, { info: true }))));
print('flush', zlib.deflateSync('abc', { finishFlush: zlib.constants.Z_SYNC_FLUSH }).toString('hex'));
print('chunks', hex(zlib.gzipSync(text, { chunkSize: 64 })) === hex(gz));

zlib.gzip(text, (err, out) => {
  print('gzip callback', err, out.equals(gz));
  zlib.inflate(zlib.deflateSync(text), (err2, back) => {
    print('inflate callback', err2, back.equals(text));
    zlib.inflate(Buffer.from('garbage'), (err3) => {
      print('callback error', err3.code, err3.errno, err3.message);
      streams();
    });
  });
});

function streams() {
  const d = zlib.createDeflate({ level: 1 });
  const parts = [];
  d.on('data', (c) => parts.push(c));
  d.on('end', () => {
    const out = Buffer.concat(parts);
    print('stream params', hex(out), zlib.inflateSync(out).toString().length);
    const g = zlib.createGunzip();
    let n = '';
    g.on('data', (c) => { n += c; });
    g.on('end', () => {
      print('gunzip stream', n === text.toString());
      zlib.brotliCompress ? print('brotli api', typeof zlib.brotliCompressSync) : 0;
    });
    for (let i = 0; i < gz.length; i += 100) g.write(gz.subarray(i, i + 100));
    g.end();
  });
  d.write(text.subarray(0, 4000));
  d.flush(zlib.constants.Z_SYNC_FLUSH, () => {
    d.params(9, zlib.constants.Z_FILTERED, (err) => {
      print('params cb', err);
      d.end(text.subarray(4000));
    });
  });
}
