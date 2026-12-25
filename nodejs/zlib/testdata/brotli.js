// Brotli: what the encoder makes decodes to its input (sync, callback and stream, every quality,
// the parameters), node's own compressed bytes decode, flushes and metadata blocks, trailing data,
// cut and corrupt input, parameters the decoder does not take, a reset, and the handle classes.
const zlib = require('zlib');
const { constants: c } = zlib;

function text(n, seed) {
  const words = ['brotli', 'stream', 'window', 'block', 'node', 'quality', 'huffman', 'context', 'the', 'a'];
  let s = seed;
  const out = [];
  let len = 0;
  while (len < n) {
    s = (s * 1103515245 + 12345) >>> 0;
    const w = words[s % words.length] + ((s >>> 8) % 7 === 0 ? '\n' : ' ');
    out.push(w);
    len += w.length;
  }
  return Buffer.from(out.join('').slice(0, n));
}

function noise(n, seed) {
  const b = Buffer.alloc(n);
  let s = seed;
  for (let i = 0; i < n; i++) {
    s = (s * 1664525 + 1013904223) >>> 0;
    b[i] = s >>> 24;
  }
  return b;
}

const err = (e) => `${e.name} ${e.code} ${e.errno} ${e.message}`;
const t = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'threw', err(e));
  }
};

const small = Buffer.from('hello world');
const page = text(200000, 7);
const rand = noise(70000, 3);
for (const [name, input] of [['empty', Buffer.alloc(0)], ['small', small], ['page', page], ['noise', rand]]) {
  const out = zlib.brotliCompressSync(input);
  print('round trip', name, zlib.brotliDecompressSync(out).equals(input), out.length < input.length + 8);
}
for (let q = 0; q <= 11; q++) {
  const out = zlib.brotliCompressSync(page, { params: { [c.BROTLI_PARAM_QUALITY]: q } });
  print('quality', q, zlib.brotliDecompressSync(out).equals(page), out.length < page.length / 3);
}
const paramSets = [
  { [c.BROTLI_PARAM_MODE]: c.BROTLI_MODE_TEXT },
  { [c.BROTLI_PARAM_MODE]: c.BROTLI_MODE_FONT, [c.BROTLI_PARAM_QUALITY]: 9 },
  { [c.BROTLI_PARAM_LGWIN]: 10, [c.BROTLI_PARAM_QUALITY]: 5 },
  { [c.BROTLI_PARAM_LGWIN]: 24 },
  { [c.BROTLI_PARAM_LGWIN]: 0, [c.BROTLI_PARAM_QUALITY]: 1 },
  { [c.BROTLI_PARAM_LGWIN]: 99 },
  { [c.BROTLI_PARAM_LGBLOCK]: 16, [c.BROTLI_PARAM_QUALITY]: 6 },
  { [c.BROTLI_PARAM_LGBLOCK]: 30, [c.BROTLI_PARAM_QUALITY]: 7 },
  { [c.BROTLI_PARAM_DISABLE_LITERAL_CONTEXT_MODELING]: true, [c.BROTLI_PARAM_QUALITY]: 8 },
  { [c.BROTLI_PARAM_SIZE_HINT]: page.length, [c.BROTLI_PARAM_QUALITY]: 4 },
  { [c.BROTLI_PARAM_NPOSTFIX]: 2, [c.BROTLI_PARAM_NDIRECT]: 8, [c.BROTLI_PARAM_QUALITY]: 10 },
  { [c.BROTLI_PARAM_NPOSTFIX]: 3, [c.BROTLI_PARAM_NDIRECT]: 5 },
  { [c.BROTLI_PARAM_QUALITY]: -1 },
  { [c.BROTLI_PARAM_QUALITY]: 4294967295, [c.BROTLI_PARAM_LGWIN]: -5 },
];
for (const params of paramSets) {
  t(`params ${JSON.stringify(params)}`, () => {
    const out = zlib.brotliCompressSync(page, { params });
    return zlib.brotliDecompressSync(out).equals(page);
  });
}
t('literal context modeling 2', () => zlib.brotliCompressSync(page, { params: { [c.BROTLI_PARAM_DISABLE_LITERAL_CONTEXT_MODELING]: 2 } }));
t('decoder param 5', () => zlib.createBrotliDecompress({ params: { 5: 1 } }));
t('param 99', () => zlib.createBrotliCompress({ params: { 99: 1 } }));
t('param string', () => zlib.createBrotliCompress({ params: { 1: '4' } }));
t('decoder ring buffer param', () => zlib.brotliDecompressSync(zlib.brotliCompressSync(page),
  { params: { [c.BROTLI_DECODER_PARAM_DISABLE_RING_BUFFER_REALLOCATION]: 1 } }).equals(page));

const large = zlib.brotliCompressSync(page, { params: { [c.BROTLI_PARAM_LARGE_WINDOW]: 1, [c.BROTLI_PARAM_LGWIN]: 26 } });
t('large window, plain decoder', () => zlib.brotliDecompressSync(large).length);
t('large window, large decoder', () => zlib.brotliDecompressSync(large,
  { params: { [c.BROTLI_DECODER_PARAM_LARGE_WINDOW]: 1 } }).equals(page));
t('large window at quality 2', () => zlib.brotliDecompressSync(zlib.brotliCompressSync(small,
  { params: { [c.BROTLI_PARAM_LARGE_WINDOW]: 1, [c.BROTLI_PARAM_QUALITY]: 2 } })).toString());

// node's (the C library's) bytes: hello world, nothing, and fox at the default quality, quality 1,
// quality 5 with a 1K window in text mode, and NPOSTFIX 2 with NDIRECT 8.
const fox = 'The quick brown fox jumps over the lazy dog. '.repeat(40) + 'brotli window block quality huffman context '.repeat(30);
const fromNode = [
  '0b058068656c6c6f20776f726c6403',
  '3b',
  '1b2f0c008c94abe56c41a57a5e6f8f6be73fa126194b2081631c385c83ee0f3c810e8c8387ac08dd4cbb205690092c32e3a28716524ea5aeff214715182acdd8de701d5b9a18d576c8aee372b75b04',
  '8b17060080aaaaaaeaff74e5c3c96e273b5c7435155351155335515355830db8c1315c0003a36063cc33c476ee9902da209761bbcc8a280bf728cf0bf94287a60036ff8697ebc0a049316d1765c2a4ea65c2b2b88c360c936ea4116331154eaa86a56fb966e907',
  'a178610020f09fdb527d21d992a1c0e444077c7782a21e70f1674c8ad62f267d894ce0212b4237ed13d19a13995da2eb6d9826e7a8d78d9ee41f184fa525fc1f9bf6058345572f4721219800c7037998d5d036c2ee96d905',
  '1b2f0c008c94abed6841a5734bf521113b1b5cdc5082baa94e39606e6d814649073e811e180fceb12e5d11db1e3ee1e824169575b1c30b2d4fa5a9ffc1aa0902b06567c775ded2c2a81d871c3a5feeee1601',
];
for (const hex of fromNode) {
  t(`node bytes ${hex.slice(0, 12)}`, () => {
    const s = zlib.brotliDecompressSync(Buffer.from(hex, 'hex')).toString();
    return s.length > 100 ? `${s.length} ${s === fox}` : JSON.stringify(s);
  });
}
// node decodes these, which this engine's encoder made of fox: quality 0, 1, 4 in font mode, a
// large window of 2^28, and quality 9 with NPOSTFIX 1 and NDIRECT 4.
const fromEngine = [
  '8b17060080aaaaaaeaff74e5c3c96e273b5c74113555d3454cd5444c55edffaefaf7dc5bdd33aacbdb18ee8a170b0b0b1b1bab7a99511d7cf8f06330188ce34c56d56030180c068339d419918ad2281c16da49f69ee0bb3d23a16b721976f06c08bc706b7d5ef047031209c5fc1b9eaf03017e9bd47d9776b09484999ae7095bd865743525c946d410aa6970dc8496f8ffad1637',
  '8b17060080aaaaaaeaff74e5c3c96f273f5c54d5445dc54d4cd84d5dc4d5cc61036e700c17c0c028d818f30cb19dfb1c8233b5eda893cbd179e19dc7e70bfe642286c0caffc6c6d7038326c5ac93618aa5be71a11adb8e338b69dc18d9fb511c8d1e72c55bae59fa01',
  '1b2f0cc844c163a403bad141221a36e0c42cc0d5b74170a7017170c8c909136c1eb4825a850c7c17bc9793a1cb855fa90e94adfafbe2a934b2ff208b21101def654687394e018f4504d709b04bebc47257ef6eb913',
  '115cbc30003052ae96b30595ea79bd3dae9dff849a642c81048e71e0700dba3ff0043a300e1eb2227433ed82584126b0c88c8b1e5a483995bafe871c5560a834637bc3756c696254db21bb8ecbdd6e11',
  '1b2f0c4804fe735baa2f245b3214989ce880ef4e50d4032efe8c49d1fac5a42f91091c72927012583b605b5a7322d925bade8669728e7adde849fec0782a2de1ffd8b42f18165dbd1c5c27350579027998d5d0f67a77cbec02',
];
for (const hex of fromEngine) {
  t(`engine bytes ${hex.slice(0, 12)}`, () => {
    const s = zlib.brotliDecompressSync(Buffer.from(hex, 'hex'), { params: { [c.BROTLI_DECODER_PARAM_LARGE_WINDOW]: 1 } }).toString();
    return `${s.length} ${s === fox}`;
  });
}
print('engine fox', [
  zlib.brotliCompressSync(fox),
  zlib.brotliCompressSync(fox, { params: { [c.BROTLI_PARAM_QUALITY]: 0 } }),
  zlib.brotliCompressSync(fox, { params: { [c.BROTLI_PARAM_QUALITY]: 1 } }),
  zlib.brotliCompressSync(fox, { params: { [c.BROTLI_PARAM_QUALITY]: 4, [c.BROTLI_PARAM_MODE]: c.BROTLI_MODE_FONT } }),
  zlib.brotliCompressSync(fox, { params: { [c.BROTLI_PARAM_LARGE_WINDOW]: 1, [c.BROTLI_PARAM_LGWIN]: 28 } }),
].map((b) => zlib.brotliDecompressSync(b, { params: { [c.BROTLI_DECODER_PARAM_LARGE_WINDOW]: 1 } }).toString() === fox).join(' '));

const cut = zlib.brotliCompressSync(page);
t('cut', () => zlib.brotliDecompressSync(cut.subarray(0, cut.length - 10)));
t('cut header', () => zlib.brotliDecompressSync(cut.subarray(0, 1)));
t('not brotli', () => zlib.brotliDecompressSync(Buffer.from('not brotli at all')));
t('noise', () => zlib.brotliDecompressSync(rand.subarray(0, 4000)));
const bad = Buffer.from(cut);
bad[40] ^= 0x55;
t('corrupt', () => zlib.brotliDecompressSync(bad).equals(page));
t('trailing', () => zlib.brotliDecompressSync(Buffer.concat([zlib.brotliCompressSync(small), Buffer.from('garbage!')])).toString());
t('max output', () => zlib.brotliDecompressSync(cut, { maxOutputLength: 1000 }));
t('info', () => {
  const { buffer, engine } = zlib.brotliCompressSync(small, { info: true });
  return `${zlib.brotliDecompressSync(buffer)} ${engine.constructor.name} ${engine.bytesWritten}`;
});

const steps = [];
const log = (s) => steps.push(s);
function streamCase(label, make, input, opts) {
  return new Promise((resolve) => {
    const s = make(opts);
    const chunks = [];
    s.on('data', (d) => chunks.push(d));
    s.on('error', (e) => {
      log(`${label} error ${err(e)}`);
      resolve();
    });
    s.on('end', () => {
      log(`${label} end ${Buffer.concat(chunks).length} ${s.bytesWritten}`);
      resolve(Buffer.concat(chunks));
    });
    for (let i = 0; i < input.length; i += 7000) s.write(input.subarray(i, i + 7000));
    s.end();
  });
}

(async () => {
  const comp = await streamCase('compress stream', zlib.createBrotliCompress, page);
  const back = await streamCase('decompress stream', zlib.createBrotliDecompress, comp);
  log(`stream round trip ${back.equals(page)}`);
  await streamCase('small chunks', (o) => zlib.createBrotliCompress(o), rand, { chunkSize: 64 })
    .then((b) => log(`small chunks round trip ${zlib.brotliDecompressSync(b).equals(rand)}`));
  await streamCase('decompress small chunks', zlib.createBrotliDecompress, comp, { chunkSize: 100 })
    .then((b) => log(`decompress small chunks ${b.equals(page)}`));
  await streamCase('trailing stream', zlib.createBrotliDecompress,
    Buffer.concat([zlib.brotliCompressSync(small), Buffer.from('garbage!')]));
  await streamCase('cut stream', zlib.createBrotliDecompress, cut.subarray(0, cut.length - 3));
  await streamCase('bad stream', zlib.createBrotliDecompress, bad);
  await streamCase('finish flush', zlib.createBrotliDecompress, cut.subarray(0, 100),
    { finishFlush: c.BROTLI_OPERATION_FLUSH });

  await new Promise((resolve) => zlib.brotliCompress(page, (e, out) => {
    log(`callback ${e} ${zlib.brotliDecompressSync(out).equals(page)}`);
    zlib.brotliDecompress(out, (e2, back2) => {
      log(`callback back ${e2} ${back2.equals(page)}`);
      zlib.brotliDecompress(Buffer.from('nope'), (e3) => {
        log(`callback error ${err(e3)}`);
        resolve();
      });
    });
  }));

  // A flush makes what was written decodable before the stream ends; a metadata block flushes too,
  // and decodes to nothing.
  await new Promise((resolve) => {
    const enc = zlib.createBrotliCompress();
    const chunks = [];
    const sofar = () => JSON.stringify(zlib.brotliDecompressSync(Buffer.concat(chunks),
      { finishFlush: c.BROTLI_OPERATION_FLUSH }).toString());
    enc.on('data', (d) => chunks.push(d));
    enc.on('end', () => {
      log(`flushed stream ${JSON.stringify(zlib.brotliDecompressSync(Buffer.concat(chunks)).toString())}`);
      resolve();
    });
    enc.write('first part, ');
    enc.flush(c.BROTLI_OPERATION_FLUSH, () => {
      log(`after flush ${sofar()}`);
      enc.write('second part');
      enc.flush(c.BROTLI_OPERATION_EMIT_METADATA, () => {
        log(`after metadata ${sofar()}`);
        enc.flush(c.BROTLI_OPERATION_FLUSH, () => enc.end());
      });
    });
  });

  // A reset starts a new stream: the rest of the first is not wanted.
  await new Promise((resolve) => {
    const d = zlib.createBrotliDecompress();
    let got = '';
    d.on('data', (x) => { got += x; });
    d.on('end', () => {
      log(`after reset ${JSON.stringify(got.slice(-11))} ${got.length < page.length}`);
      resolve();
    });
    d.on('error', (e) => {
      log(`reset error ${err(e)}`);
      resolve();
    });
    d.write(cut.subarray(0, 50), () => {
      d.reset();
      d.end(zlib.brotliCompressSync(small));
    });
  });

  const b = zlib.createBrotliCompress();
  const handle = b._handle;
  log(`handle ${handle.constructor.name} ${Object.getPrototypeOf(handle.constructor.prototype).constructor.name} ` +
    `${Object.getOwnPropertyNames(handle.constructor.prototype).join(',')} ${typeof handle.params} ${handle.params()}`);
  log(`decoder handle ${zlib.createBrotliDecompress()._handle.constructor.name}`);
  b.close();

  print('steps', steps.join('\n  '));
})();
