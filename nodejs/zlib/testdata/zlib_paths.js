// zlib's classes and helpers on their less travelled paths: the options each constructor checks, the
// shape of an instance and of the exports, flush() in each of its forms, params(), reset(), close()
// and destroy(), legacy _processChunk, maxOutputLength, the info option, input conversion in the
// convenience functions, and early ends, errors and trailing data in streams.
const zlib = require('zlib');
const { Writable } = require('stream');

const text = Buffer.from('zlib paths, '.repeat(300));
const hex = (b) => require('crypto').createHash('sha256').update(b).digest('hex').slice(0, 12);
const C = zlib.constants;

function attempt(label, fn) {
  try {
    const v = fn();
    print(label, 'ok', v === undefined ? '' : typeof v);
  } catch (e) {
    print(label, e.name, e.code, e.message);
  }
}

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('options', (done) => {
  const opts = (o, ctor = 'createDeflate') => () => zlib[ctor](o);
  attempt('chunkSize string', opts({ chunkSize: 'x' }));
  attempt('chunkSize NaN', opts({ chunkSize: NaN }));
  attempt('chunkSize inf', opts({ chunkSize: Infinity }));
  attempt('chunkSize small', opts({ chunkSize: 63 }));
  attempt('chunkSize min', opts({ chunkSize: 64 }));
  attempt('chunkSize undefined', opts({ chunkSize: undefined }));
  attempt('chunkSize null', opts({ chunkSize: null }));
  attempt('flush range', opts({ flush: 6 }));
  attempt('flush type', opts({ flush: 'x' }));
  attempt('finishFlush range', opts({ finishFlush: -1 }));
  attempt('finishFlush ok', opts({ finishFlush: C.Z_SYNC_FLUSH }));
  attempt('maxOutputLength 0', opts({ maxOutputLength: 0 }));
  attempt('maxOutputLength big', opts({ maxOutputLength: 2 ** 60 }));
  attempt('maxOutputLength ok', opts({ maxOutputLength: 10 }));
  attempt('windowBits low', opts({ windowBits: 7 }));
  attempt('windowBits deflate 8', opts({ windowBits: 8 }));
  attempt('windowBits gzip 8', opts({ windowBits: 8 }, 'createGzip'));
  attempt('windowBits high', opts({ windowBits: 16 }));
  attempt('windowBits string', opts({ windowBits: 'x' }));
  attempt('windowBits inflate 0', opts({ windowBits: 0 }, 'createInflate'));
  attempt('windowBits deflate 0', opts({ windowBits: 0 }));
  attempt('windowBits gunzip null', opts({ windowBits: null }, 'createGunzip'));
  attempt('windowBits inflateRaw 0', opts({ windowBits: 0 }, 'createInflateRaw'));
  attempt('level', opts({ level: 10 }));
  attempt('level float', opts({ level: 1.5 }));
  attempt('memLevel', opts({ memLevel: 0 }));
  attempt('memLevel high', opts({ memLevel: 10 }));
  attempt('strategy', opts({ strategy: 5 }));
  attempt('strategy neg', opts({ strategy: -1 }));
  attempt('dictionary type', opts({ dictionary: 'abc' }));
  attempt('dictionary arraybuffer', opts({ dictionary: new ArrayBuffer(4) }));
  attempt('dictionary view', opts({ dictionary: new Uint16Array(4) }));
  attempt('dictionary dataview', opts({ dictionary: new DataView(new ArrayBuffer(4)) }));
  const raw = { windowBits: 8 };
  zlib.createDeflateRaw(raw);
  print('deflateRaw window mutated', raw.windowBits);
  const strange = zlib.createDeflate({ encoding: 'utf8', objectMode: true, writableObjectMode: true });
  print('encoding stripped', strange.readableObjectMode, strange.writableObjectMode, strange.readableEncoding);
  const hwm = zlib.createDeflate({ highWaterMark: 7 });
  print('highWaterMark', hwm.writableHighWaterMark, hwm.readableHighWaterMark);
  print('no new', zlib.Deflate() instanceof zlib.Deflate, zlib.Gunzip({}) instanceof zlib.Gunzip,
    zlib.BrotliCompress === undefined, typeof zlib.DeflateRaw());
  print('deflate opts null', zlib.createDeflate(null).constructor.name);
  attempt('opts number', opts(5));
  done();
});

task('brotli and zstd params', (done) => {
  const params = (p, ctor) => () => zlib[ctor]({ params: p });
  attempt('brotli bad key', params({ foo: 1 }, 'createBrotliCompress'));
  attempt('brotli neg key', params({ '-1': 1 }, 'createBrotliCompress'));
  attempt('brotli big key', params({ 100000: 1 }, 'createBrotliDecompress'));
  attempt('brotli bad value', params({ [C.BROTLI_PARAM_QUALITY]: 'x' }, 'createBrotliCompress'));
  attempt('brotli dup key', params({ 1: 1, '01': 2 }, 'createBrotliCompress'));
  attempt('zstd bad key', params({ foo: 1 }, 'createZstdCompress'));
  attempt('zstd bad value', params({ [C.ZSTD_c_compressionLevel]: {} }, 'createZstdCompress'));
  attempt('zstd dparam bad', params({ [C.ZSTD_c_compressionLevel + 1000]: 1 }, 'createZstdDecompress'));
  done();
});

task('shape', (done) => {
  print('exports', Object.keys(zlib).join());
  print('names', Object.getOwnPropertyNames(zlib).filter((n) => !/^Z_|^BROTLI|^ZSTD|^[A-Z]+$/.test(n)).join());
  print('legacy constants', Object.getOwnPropertyNames(zlib).filter((n) => /^Z_/.test(n)).length,
    Object.getOwnPropertyNames(zlib).some((n) => n.startsWith('BROTLI')));
  print('legacy desc', JSON.stringify(Object.getOwnPropertyDescriptor(zlib, 'Z_FINISH')));
  print('constants desc', JSON.stringify(Object.getOwnPropertyDescriptor(zlib, 'constants'), (k, v) => k === 'value' ? typeof v : v));
  print('codes', JSON.stringify(zlib.codes), Object.isFrozen(zlib.codes), JSON.stringify(Object.getOwnPropertyDescriptor(zlib, 'codes'), (k, v) => k === 'value' ? typeof v : v));
  for (const name of ['Deflate', 'Inflate', 'Gzip', 'Gunzip', 'DeflateRaw', 'InflateRaw', 'Unzip',
    'BrotliCompress', 'BrotliDecompress', 'ZstdCompress', 'ZstdDecompress']) {
    const c = zlib[name];
    print('class', name, c.name, c.length, typeof c, Object.getPrototypeOf(c).name, Object.getPrototypeOf(c.prototype).constructor.name,
      c.prototype.constructor === c, JSON.stringify(Object.getOwnPropertyNames(c.prototype)));
  }
  for (const name of Object.keys(zlib).filter((n) => /^(create|[a-z]+Sync$|[a-z]+$)/.test(n))) {
    const f = zlib[name];
    print('fn', name, f.name, f.length, JSON.stringify(Object.getOwnPropertyDescriptor(zlib, name) && {
      e: Object.getOwnPropertyDescriptor(zlib, name).enumerable,
      w: Object.getOwnPropertyDescriptor(zlib, name).writable,
      c: Object.getOwnPropertyDescriptor(zlib, name).configurable,
    }));
  }
  const base = Object.getPrototypeOf(Object.getPrototypeOf(zlib.Deflate.prototype));
  print('base proto', base.constructor.name, base.constructor.length, JSON.stringify(Object.getOwnPropertyNames(base)),
    Object.getPrototypeOf(base) === require('stream').Transform.prototype,
    Object.getPrototypeOf(base.constructor) === require('stream').Transform);
  const zp = Object.getPrototypeOf(zlib.Deflate.prototype);
  print('zlib proto', zp.constructor.name, zp.constructor.length, JSON.stringify(Object.getOwnPropertyNames(zp)));
  const desc = Object.getOwnPropertyDescriptor(base, '_closed');
  print('_closed desc', desc.enumerable, desc.configurable, typeof desc.get, desc.set, desc.get.name);
  for (const m of ['reset', '_flush', '_final', 'flush', 'close', '_destroy', '_transform', '_processChunk']) {
    print('base method', m, base[m].name, base[m].length, JSON.stringify(Object.getOwnPropertyDescriptor(base, m), (k, v) => k === 'value' ? typeof v : v));
  }
  print('params fn', zp.params.name, zp.params.length);
  const d = zlib.createDeflate();
  print('own keys', Object.keys(d).filter((k) => k[0] === '_' || k === 'bytesWritten').join());
  print('own symbols', Object.getOwnPropertySymbols(d).map((s) => s.description).join());
  print('own handle', typeof d._handle, d._handle.constructor.name, d._closed, d._writeState.constructor.name, d._writeState.length,
    d._chunkSize, d._outOffset, d._outBuffer.length, d._level, d._strategy, d._defaultFlushFlag, d._finishFlushFlag,
    d._defaultFullFlushFlag, d._info, d._maxOutputLength === require('buffer').kMaxLength, d.bytesWritten);
  print('handle keys', Object.keys(d._handle).join(), Object.getOwnPropertySymbols(d._handle).length,
    d._handle.onerror.name, d._handle.jsref === d);
  print('handle proto', JSON.stringify(Object.getOwnPropertyNames(Object.getPrototypeOf(d._handle)).filter((n) => n !== 'getAsyncId')));
  d.close();
  print('closed', d._handle, d._closed, d.destroyed);
  done();
});

task('stream handle after write', (done) => {
  const d = zlib.createGzip({ chunkSize: 128, info: true });
  d.on('data', () => {});
  d.write(text, () => {
    print('after write', d.bytesWritten, d._outOffset <= 128, Object.keys(d._handle).join(),
      d._handle.availInBefore, d._handle.flushFlag, d._handle.buffer);
    d.end(() => { print('after end', d.bytesWritten, d.writableFinished); done(); });
  });
});

task('flush forms', (done) => {
  const d = zlib.createDeflate();
  const chunks = [];
  d.on('data', (c) => chunks.push(c.length));
  d.write('abc');
  d.flush();
  d.flush(C.Z_FULL_FLUSH);
  d.flush(C.Z_FULL_FLUSH, () => {
    print('flush full+cb', chunks.join());
    d.flush(C.Z_SYNC_FLUSH, () => {
      print('flush kind+cb', chunks.join());
      d.flush(() => {
        print('flush cb only', chunks.length);
        attempt('flush bad kind', () => d.flush(99));
        d.end('tail');
        d.flush((err) => print('flush after end', err));
        d.on('end', () => {
          d.flush(() => {
            print('flush after finish');
            done();
          });
        });
        d.resume();
      });
    });
  });
});

task('flush kinds bytes', (done) => {
  const out = [];
  const d = zlib.createDeflate();
  d.on('data', (c) => out.push(c.toString('hex')));
  d.write('hello');
  d.flush(C.Z_PARTIAL_FLUSH, () => {
    d.flush(C.Z_BLOCK, () => {
      d.flush(C.Z_NO_FLUSH, () => {
        d.flush(C.Z_FINISH, () => {
          print('flush bytes', out.join('|'));
          done();
        });
      });
    });
  });
});

task('params', (done) => {
  const d = zlib.createDeflate({ level: 1, strategy: C.Z_DEFAULT_STRATEGY });
  const chunks = [];
  d.on('data', (c) => chunks.push(c));
  attempt('params level', () => d.params(10, 0));
  attempt('params strategy', () => d.params(1, 9));
  attempt('params level type', () => d.params('x', 0));
  attempt('params same no cb', () => d.params(1, 0));
  d.params(1, 0, () => {
    print('params same', d._level, d._strategy);
    d.params(9, C.Z_FILTERED, (err) => {
      print('params changed', err, d._level, d._strategy);
      d.write(text);
      d.params(0, C.Z_HUFFMAN_ONLY, () => {
        print('params level', d._level, d._strategy);
        d.end();
        d.on('end', () => {
          const out = Buffer.concat(chunks);
          print('params out', hex(out), zlib.inflateSync(out).equals(text));
          done();
        });
      });
    });
  });
});

task('reset', (done) => {
  const d = zlib.createDeflate();
  const parts = [];
  d.on('data', (c) => parts.push(c));
  d.write('first', () => {
    d.flush(() => {
      d.reset();
      parts.length = 0;
      d.end('second');
    });
  });
  d.on('end', () => {
    print('reset', hex(Buffer.concat(parts)), zlib.inflateSync(Buffer.concat(parts)).toString());
    attempt('reset after close', () => d.reset());
    done();
  });
});

task('close and destroy', (done) => {
  const a = zlib.createGzip();
  a.close(() => {
    print('close cb', a.destroyed, a._closed);
    const b = zlib.createGzip();
    b.on('close', () => print('close event', b._closed));
    b.destroy();
    b.destroy();
    const c = zlib.createGzip();
    c.on('data', () => {});
    c.write(text);
    c.close((err) => {
      print('close during write', err, c._handle);
      const e = zlib.createGzip();
      e.on('error', (er) => print('write after destroy', er.code));
      e.destroy();
      e.write('x', (er) => { print('write cb after destroy', er && er.code); done(); });
    });
  });
});

task('destroy mid write', (done) => {
  const d = zlib.createDeflate({ chunkSize: 64 });
  d.on('data', () => {});
  d.on('close', () => { print('closed mid write', d._handle); done(); });
  d.write(Buffer.alloc(100000, 'ab'));
  setImmediate(() => d.destroy());
});

task('sync error order', (done) => {
  const order = [];
  const d = zlib.createInflate();
  d.on('error', (e) => order.push('error event ' + e.code));
  try {
    d._processChunk(Buffer.from('garbage'), C.Z_FINISH);
  } catch (e) {
    order.push('caught ' + e.code + ' ' + (e === d._readableState.errored));
  }
  process.nextTick(() => order.push('tick'));
  order.push('after sync ' + d.destroyed);
  setImmediate(() => { print('sync error order', order.join(' | ')); done(); });
});

task('finishFlush async', (done) => {
  zlib.deflate('abc', { finishFlush: C.Z_SYNC_FLUSH }, (err, out) => {
    print('async sync-flush finish', err, out.toString('hex'));
    zlib.deflate('abc', { flush: C.Z_FULL_FLUSH }, (err2, out2) => {
      print('async full flush default', err2, out2.toString('hex'));
      done();
    });
  });
});

task('processChunk legacy', (done) => {
  const d = zlib.createDeflate();
  const sync = d._processChunk(Buffer.from('legacy'), C.Z_FINISH);
  print('processChunk sync', hex(sync), d._closed);
  const e = zlib.createDeflate();
  e.on('data', (c) => print('processChunk data', hex(c)));
  e._processChunk(Buffer.from('legacy'), C.Z_FINISH, () => { print('processChunk cb'); done(); });
});

task('processChunk closed', (done) => {
  const d = zlib.createDeflate();
  d.close();
  d._processChunk(Buffer.from('x'), C.Z_FINISH, () => { print('closed cb called'); done(); });
});

task('maxOutputLength', (done) => {
  const big = zlib.deflateSync(Buffer.alloc(100000, 'a'));
  attempt('sync over', () => zlib.inflateSync(big, { maxOutputLength: 1000 }));
  attempt('sync exact', () => zlib.inflateSync(big, { maxOutputLength: 100000 }).length);
  attempt('sync chunked', () => zlib.inflateSync(big, { maxOutputLength: 70000, chunkSize: 64 }));
  zlib.inflate(big, { maxOutputLength: 1000 }, (err, out) => {
    print('async over', err && err.code, err && err.message, out);
    zlib.inflate(big, { maxOutputLength: 100000, chunkSize: 1024 }, (err2, out2) => {
      print('async ok', err2, out2.length);
      done();
    });
  });
});

task('info option', (done) => {
  const r = zlib.deflateSync('info', { info: true });
  print('info sync', Object.keys(r).join(), r.engine.constructor.name, r.buffer.length, r.engine._closed);
  zlib.gzip('info', { info: true }, (err, res) => {
    print('info async', err, Object.keys(res).join(), res.engine.constructor.name, res.engine._closed);
    done();
  });
});

task('input conversion', (done) => {
  const src = Buffer.from('conversion ok');
  const ab = src.buffer.slice(src.byteOffset, src.byteOffset + src.length);
  const forms = {
    string: 'conversion ok', buffer: src, arraybuffer: ab, dataview: new DataView(ab),
    uint8: new Uint8Array(ab), uint16: new Uint16Array(ab.slice(0, 12)),
  };
  for (const [k, v] of Object.entries(forms)) attempt('sync ' + k, () => hex(zlib.deflateSync(v)));
  attempt('sync sab', () => zlib.deflateSync(new SharedArrayBuffer(4)));
  attempt('sync number', () => zlib.deflateSync(5));
  attempt('sync undefined', () => zlib.deflateSync());
  attempt('sync null', () => zlib.deflateSync(null));
  attempt('sync object', () => zlib.deflateSync({}));
  attempt('async no callback', () => zlib.deflate('x'));
  attempt('async bad callback', () => zlib.deflate('x', {}, 5));
  attempt('async bad callback 2', () => zlib.deflate('x', 5));
  attempt('async bad input', () => zlib.deflate(5, () => {}));
  const order = ['arraybuffer', 'dataview', 'uint16'];
  (function next(i) {
    if (i === order.length) return done();
    zlib.deflate(forms[order[i]], (err, out) => {
      print('async ' + order[i], err, hex(out));
      next(i + 1);
    });
  })(0);
});

task('callback shapes', (done) => {
  zlib.gzip('x', (err, out) => {
    print('this in cb', err, out.length, this === undefined);
    zlib.gunzip('nope', {}, (err2, out2) => {
      print('error cb', err2.code, err2.errno, err2.message, out2);
      zlib.unzip(Buffer.alloc(0), (err3, out3) => {
        print('empty unzip', err3 && err3.code, err3 && err3.message, out3);
        zlib.inflate(Buffer.alloc(0), (err4, out4) => {
          print('empty inflate', err4 && err4.code, err4 && err4.message, out4);
          zlib.deflate(Buffer.alloc(0), (err5, out5) => {
            print('empty deflate', err5, out5.toString('hex'));
            done();
          });
        });
      });
    });
  });
});

task('errors in streams', (done) => {
  const g = zlib.createGunzip();
  const seen = [];
  g.on('error', (e) => {
    seen.push(e.code + ' ' + e.errno + ' ' + e.message);
    print('gunzip errors', seen.join('; '), g.destroyed, g._handle);
  });
  g.on('close', () => { print('gunzip close'); done(); });
  g.write(Buffer.from('not gzip data at all'));
  g.write(Buffer.from('more'), (err) => print('write cb err', err && err.code));
});

task('inflate trailing data', (done) => {
  const d = zlib.createInflate();
  const out = [];
  d.on('data', (c) => out.push(c.toString()));
  d.on('end', () => {
    print('trailing end', out.join(), d.bytesWritten, d.writableEnded);
    done();
  });
  d.write(Buffer.concat([zlib.deflateSync('early'), Buffer.from('trailing garbage')]));
});

task('gunzip trailing', (done) => {
  attempt('gunzip garbage after member', () => zlib.gunzipSync(Buffer.concat([zlib.gzipSync('a'), Buffer.from('xyz')])).toString());
  attempt('gunzip zeros after member', () => zlib.gunzipSync(Buffer.concat([zlib.gzipSync('a'), Buffer.alloc(3)])).toString());
  attempt('inflate truncated', () => zlib.inflateSync(zlib.deflateSync(text).subarray(0, 10)));
  const trunc = zlib.inflateSync(zlib.deflateSync(text).subarray(0, 10), { finishFlush: C.Z_SYNC_FLUSH });
  print('truncated sync flush', trunc.length);
  const u = zlib.createUnzip();
  u.on('data', (c) => print('unzip data', c.toString()));
  u.on('end', () => { print('unzip end'); done(); });
  u.write(zlib.gzipSync('part one '));
  u.write(zlib.gzipSync('part two'));
  u.end();
});

task('backpressure', (done) => {
  const d = zlib.createDeflate({ chunkSize: 64, highWaterMark: 64 });
  let n = 0;
  d.on('readable', () => {});
  d.write(Buffer.alloc(20000, 'xyz'));
  d.end();
  const c = [];
  setTimeout(() => {
    let chunk;
    while ((chunk = d.read()) !== null) { n += chunk.length; c.push(chunk.length); }
    d.on('data', (ch) => { n += ch.length; });
    d.on('end', () => {
      print('backpressure total', n === zlib.deflateSync(Buffer.alloc(20000, 'xyz')).length);
      done();
    });
  }, 30);
});

task('pipe and writable', (done) => {
  const sink = [];
  const w = new Writable({ write(c, e, cb) { sink.push(c); cb(); } });
  const g = zlib.createGzip();
  const u = zlib.createGunzip();
  g.pipe(u).pipe(w);
  w.on('finish', () => {
    print('pipe roundtrip', Buffer.concat(sink).equals(text), g.writableLength, u.bytesWritten > 0);
    done();
  });
  g.end(text);
});

task('empty write and ends', (done) => {
  const d = zlib.createDeflate();
  const parts = [];
  d.on('data', (c) => parts.push(c));
  d.write(Buffer.alloc(0));
  d.write('');
  d.end(() => {
    print('empty writes', Buffer.concat(parts).toString('hex'));
    attempt('write after end', () => {
      d.on('error', (e) => print('write after end error', e.code));
      d.write('x');
    });
    setImmediate(done);
  });
});

task('crc32', (done) => {
  attempt('crc32 no arg', () => zlib.crc32());
  attempt('crc32 number', () => zlib.crc32(5));
  attempt('crc32 value type', () => zlib.crc32('a', 'x'));
  attempt('crc32 value neg', () => zlib.crc32('a', -1));
  attempt('crc32 value big', () => zlib.crc32('a', 2 ** 32));
  attempt('crc32 value float', () => zlib.crc32('a', 1.5));
  print('crc32 views', zlib.crc32(new Uint8Array([1, 2, 3])), zlib.crc32(new DataView(new ArrayBuffer(3))),
    zlib.crc32(new Uint16Array([1, 2])), zlib.crc32('é€'), zlib.crc32(''), zlib.crc32('a', undefined),
    zlib.crc32('a', 4294967295), zlib.crc32.name, zlib.crc32.length);
  done();
});

(function next(i) {
  if (i === tasks.length) return;
  const [name, fn] = tasks[i];
  print('--', name);
  let finished = false;
  fn(() => {
    if (finished) return;
    finished = true;
    setImmediate(() => next(i + 1));
  });
})(0);
