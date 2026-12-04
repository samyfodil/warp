// CompressionStream and DecompressionStream (internal/webstreams/compression): the interfaces'
// shape, the format enum, each format's bytes and round trip, piping, what bad and truncated input
// give, inspection, and the ends of the pair. A gzip header's OS byte is masked (it is the host's).
// No case orders its prints by when a web sink's promise settles: node adds ticks the streams spec
// does not have.
const util = require('util');
const zlib = require('zlib');
const web = require('stream/web');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

function codeOf(fn) {
  try {
    fn();
    return 'no throw';
  } catch (e) {
    return `${e.name} ${e.code} ${e.message}`;
  }
}

function errStr(e) {
  return e && `${e.name} ${e.code} ${e.errno} ${e.message}`;
}

async function readAll(rs) {
  const reader = rs.getReader();
  const chunks = [];
  for (;;) {
    const { value, done } = await reader.read();
    if (done) return chunks;
    chunks.push(value);
  }
}

function join(chunks) {
  return Buffer.concat(chunks.map((c) => Buffer.from(c.buffer, c.byteOffset, c.byteLength)));
}

function hex(format, buf) {
  const h = buf.toString('hex');
  return format === 'gzip' ? h.slice(0, 18) + '..' + h.slice(20) : h;
}

async function run(stream, inputs) {
  const writer = stream.writable.getWriter();
  const reading = readAll(stream.readable);
  for (const x of inputs) await writer.write(x);
  await writer.close();
  return reading;
}

const text = 'The quick brown fox jumps over the lazy dog. ';
const formats = ['deflate', 'deflate-raw', 'gzip'];
const inflaters = { 'deflate': zlib.inflateSync, 'deflate-raw': zlib.inflateRawSync, 'gzip': zlib.gunzipSync };
const deflaters = { 'deflate': zlib.deflateSync, 'deflate-raw': zlib.deflateRawSync, 'gzip': zlib.gzipSync };

task('shape', (done) => {
  for (const C of [CompressionStream, DecompressionStream]) {
    print(C.name, C.length, typeof C, Object.getOwnPropertyNames(C.prototype).join());
    for (const k of ['readable', 'writable']) {
      const d = Object.getOwnPropertyDescriptor(C.prototype, k);
      print(k, d.enumerable, d.configurable, typeof d.get, d.get.name, d.get.length, typeof d.set);
    }
    const tag = Object.getOwnPropertyDescriptor(C.prototype, Symbol.toStringTag);
    print('tag', tag.value, tag.writable, tag.enumerable, tag.configurable);
    const g = Object.getOwnPropertyDescriptor(globalThis, C.name);
    print('global', g.writable, g.enumerable, g.configurable, g.value === C, web[C.name] === C);
    const custom = Object.getOwnPropertyDescriptor(C.prototype, util.inspect.custom);
    print('inspect', typeof custom.value, custom.value.name, custom.value.length, custom.enumerable);
  }
  const c = new CompressionStream('gzip');
  print(Object.prototype.toString.call(c), Object.getOwnPropertyNames(c).length,
    c.readable instanceof ReadableStream, c.writable instanceof WritableStream, c.readable === c.readable);
  print(Object.keys(web).join());
  done();
});

task('formats', (done) => {
  for (const C of [CompressionStream, DecompressionStream]) {
    print(C.name, 'x', codeOf(() => new C('x')));
    print(C.name, 'case', codeOf(() => new C('GZIP')));
    print(C.name, 'none', codeOf(() => new C()));
    print(C.name, 'null', codeOf(() => new C(null)));
    print(C.name, 'symbol', codeOf(() => new C(Symbol('gzip'))));
    print(C.name, 'object', codeOf(() => new C({ toString() { return 'deflate'; } })));
    print(C.name, 'throws', codeOf(() => new C({ toString() { throw new RangeError('no string'); } })));
    print(C.name, 'call', codeOf(() => C('gzip')));
    for (const f of formats) print(C.name, f, codeOf(() => new C(f)));
  }
  done();
});

task('receivers', (done) => {
  const get = (C, k) => Object.getOwnPropertyDescriptor(C.prototype, k).get;
  print('plain', codeOf(() => get(CompressionStream, 'readable').call({})));
  print('other kind', codeOf(() => get(CompressionStream, 'writable').call(new DecompressionStream('gzip'))));
  print('proto', codeOf(() => CompressionStream.prototype.readable));
  print('inspect other', codeOf(() => CompressionStream.prototype[util.inspect.custom].call({}, 1, {}, util.inspect)));
  print('subclass', codeOf(() => {
    class Sub extends DecompressionStream {}
    const s = new Sub('deflate');
    print(s.constructor.name, s.readable instanceof ReadableStream, Object.prototype.toString.call(s));
  }));
  done();
});

task('compress', async (done) => {
  for (const f of formats) {
    const out = join(await run(new CompressionStream(f), [Buffer.from(text), new Uint8Array([65, 66, 67])]));
    print(f, out.length, hex(f, out), inflaters[f](out).toString());
  }
  for (const f of formats) {
    const out = join(await run(new CompressionStream(f), []));
    print(f, 'empty', out.length, hex(f, out));
  }
  done();
});

task('decompress', async (done) => {
  for (const f of formats) {
    const src = deflaters[f](Buffer.from(text.repeat(3)));
    const halves = [src.subarray(0, 7), src.subarray(7)];
    const chunks = await run(new DecompressionStream(f), halves);
    print(f, chunks.length, chunks.map((c) => c.constructor.name).join(), join(chunks).toString().length);
  }
  done();
});

task('strings and views', async (done) => {
  const views = [new Uint16Array([0x4241]), new DataView(new Uint8Array([67, 68]).buffer), 'ef'];
  const out = join(await run(new CompressionStream('deflate'), views));
  print('views', zlib.inflateSync(out).toString());
  const s = new CompressionStream('deflate');
  const writer = s.writable.getWriter();
  readAll(s.readable).catch((e) => print('number read', errStr(e)));
  await writer.write(5).catch((e) => print('number write', errStr(e)));
  await writer.closed.catch((e) => print('number closed', errStr(e)));
  done();
});

task('round trip', async (done) => {
  const big = Buffer.from(text.repeat(5000));
  for (const f of formats) {
    const source = new ReadableStream({
      start(c) {
        for (let i = 0; i < big.length; i += 30000) c.enqueue(big.subarray(i, i + 30000));
        c.close();
      },
    });
    const packed = join(await readAll(source.pipeThrough(new CompressionStream(f))));
    const back = join(await readAll(new Blob([packed]).stream().pipeThrough(new DecompressionStream(f))));
    print(f, big.length, packed.length, back.equals(big));
  }
  done();
});

task('bad input', async (done) => {
  for (const f of formats) {
    const s = new DecompressionStream(f);
    const writer = s.writable.getWriter();
    const reading = readAll(s.readable).then((c) => print(f, 'read', c.length), (e) => print(f, 'read', errStr(e)));
    await writer.write(new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8, 9, 10])).then(() => print(f, 'written'), (e) => print(f, 'write', errStr(e)));
    await reading;
    await writer.closed.then(() => print(f, 'closed'), (e) => print(f, 'closed', errStr(e)));
  }
  done();
});

task('truncated', async (done) => {
  for (const f of formats) {
    const src = deflaters[f](Buffer.from(text));
    const s = new DecompressionStream(f);
    const writer = s.writable.getWriter();
    const reading = readAll(s.readable).then((c) => join(c).toString(), errStr);
    await writer.write(src.subarray(0, src.length - 4)).then(() => print(f, 'written'), (e) => print(f, 'write', errStr(e)));
    print(f, 'close', await writer.close().then(() => 'closed', errStr));
    print(f, 'read', await reading);
  }
  done();
});

task('trailing data', async (done) => {
  for (const f of formats) {
    const src = deflaters[f](Buffer.from('abc'));
    const chunks = await run(new DecompressionStream(f), [Buffer.concat([src, src])]).catch((e) => errStr(e));
    print(f, typeof chunks === 'string' ? chunks : join(chunks).toString());
  }
  done();
});

task('cancel and abort', async (done) => {
  const a = new CompressionStream('gzip');
  await a.readable.cancel(new Error('enough'));
  const w = a.writable.getWriter();
  await w.write(new Uint8Array([1])).then(() => print('after cancel written'), (e) => print('after cancel write', errStr(e)));
  await w.closed.then(() => print('after cancel closed'), (e) => print('after cancel closed', errStr(e)));
  const b = new DecompressionStream('deflate');
  const reading = readAll(b.readable).then((c) => print('after abort read', c.length), (e) => print('after abort read', errStr(e)));
  await b.writable.abort(new TypeError('stop'));
  await reading;
  done();
});

task('inspect', (done) => {
  print(util.inspect(new CompressionStream('deflate')));
  print(util.inspect(new DecompressionStream('gzip'), { depth: 0 }));
  print(util.inspect({ inner: { s: new CompressionStream('gzip') } }, { depth: 1 }));
  print(util.inspect(new CompressionStream('gzip'), { depth: -1 }));
  print(util.inspect(CompressionStream.prototype));
  print(codeOf(() => util.inspect(Object.create(CompressionStream.prototype))));
  done();
});

task('globals order', (done) => {
  const names = new Set(['TextEncoder', 'TextDecoder', 'TransformStream', 'ReadableStream', 'CountQueuingStrategy',
    'TextEncoderStream', 'TextDecoderStream', 'CompressionStream', 'DecompressionStream', 'structuredClone', 'Blob']);
  print(Object.getOwnPropertyNames(globalThis).filter((k) => names.has(k)).join());
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
