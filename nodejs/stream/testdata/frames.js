// The node frames stack traces show under stream callbacks and listeners: a chunk pushed while
// flowing, read(), resume and flow, 'readable', 'end', _read from read() and from maybeReadMore,
// unshift, _write and the write callback, 'drain', _final, 'prefinish' and 'finish', destroy's
// callbacks and events, pipe, a Transform's _transform and _flush, and finished().
const { Readable, Writable, Transform, PassThrough, finished } = require('stream');

const frames = () => new Error().stack.split('\n').slice(1).map((l) => l.trim())
  .filter((l) => l.includes('node:')).map((l) => l.replace(/^at /, '')).join(' | ');
const tick = () => new Promise((r) => setImmediate(r));

(async () => {
  {
    const r = new Readable({ read() {} });
    r.on('data', (d) => print('push flowing', String(d), frames()));
    await tick();
    r.push('a');
    const o = new Readable({ objectMode: true, read() {} });
    o.on('data', (d) => print('push object', d.n, frames()));
    await tick();
    o.push({ n: 1 });
    r.unshift('u');
    await tick();
  }
  {
    const r = new Readable({ read() {} });
    r.push('x');
    r.on('data', (d) => print('resume data', String(d), frames()));
    r.on('resume', () => print('resume', frames()));
    r.on('pause', () => print('pause', frames()));
    await tick();
    r.pause();
    r.on('end', () => print('end', frames()));
    r.push(null);
    r.resume();
    await tick();
  }
  {
    const r = new Readable({ read() {} });
    r.on('readable', () => {
      print('readable', frames());
      let c;
      while ((c = r.read()) !== null) print('read', String(c));
    });
    r.push('y');
    await tick();
    r.on('data', (d) => print('read data', String(d), frames()));
    r.push('z');
    r.read();
    await tick();
  }
  {
    let n = 0;
    const r = new Readable({
      highWaterMark: 4,
      read() {
        print('_read', n, frames());
        if (n++ < 2) this.push('ab');
        else this.push(null);
      },
    });
    r.read(0);
    await tick();
    await tick();
    r.resume();
    await tick();
  }
  {
    const w = new Writable({
      highWaterMark: 2,
      write(chunk, enc, cb) {
        print('_write', String(chunk), frames());
        setImmediate(cb);
      },
      final(cb) {
        print('_final', frames());
        cb();
      },
    });
    w.on('drain', () => print('drain', frames()));
    w.on('prefinish', () => print('prefinish', frames()));
    w.on('finish', () => print('finish', frames()));
    w.on('close', () => print('close', frames()));
    w.write('abc', () => print('write cb', frames()));
    await tick();
    await tick();
    w.end('d');
    await tick();
    await tick();
  }
  {
    const w = new Writable({
      write(chunk, enc, cb) {
        print('_write sync', frames());
        cb();
      },
      writev(chunks, cb) {
        print('_writev', chunks.length, frames());
        cb();
      },
    });
    w.write('a', () => print('sync cb', frames()));
    w.cork();
    w.write('b');
    w.write('c');
    w.uncork();
    await tick();
    w.end();
    await tick();
  }
  {
    const r = new Readable({
      read() {},
      destroy(err, cb) {
        print('_destroy', err && err.message, frames());
        cb(err);
      },
    });
    r.on('error', (e) => print('error', e.message, frames()));
    r.on('close', () => print('destroyed close', frames()));
    r.destroy(new Error('boom'));
    await tick();
  }
  {
    const r = new Readable({ read() {} });
    const w = new Writable({
      write(chunk, enc, cb) {
        print('pipe write', String(chunk), frames());
        cb();
      },
    });
    w.on('pipe', () => print('pipe', frames()));
    w.on('unpipe', () => print('unpipe', frames()));
    r.pipe(w);
    r.push('p');
    await tick();
    r.push(null);
    await tick();
    await tick();
  }
  {
    const t = new Transform({
      transform(chunk, enc, cb) {
        print('_transform', String(chunk), frames());
        cb(null, chunk);
      },
      flush(cb) {
        print('_flush', frames());
        cb();
      },
    });
    t.on('data', (d) => print('transform data', String(d), frames()));
    t.write('t');
    t.end();
    await tick();
    await tick();
  }
  {
    const p = new PassThrough();
    finished(p, (err) => print('finished', err, frames()));
    p.resume();
    p.end('e');
    await tick();
    await tick();
  }
})();
