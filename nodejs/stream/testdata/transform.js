// Duplex, Transform, PassThrough: transform and flush, object-mode transforms that split and
// join, Duplex with independent sides and allowHalfOpen, duplexPair, compose, pipe() with
// backpressure between a fast producer and a slow consumer, and unpipe.
const { Duplex, Transform, PassThrough, Readable, Writable, compose, duplexPair } = require('stream');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('upper transform', (done) => {
  const t = new Transform({
    transform(chunk, enc, cb) { cb(null, String(chunk).toUpperCase()); },
    flush(cb) { this.push('!'); cb(); },
  });
  let out = '';
  t.on('data', (c) => { out += c; });
  t.on('end', () => { print('upper', out); done(); });
  t.write('hello ');
  t.write('world');
  t.end();
});

task('line splitter', (done) => {
  let tail = '';
  const lines = new Transform({
    readableObjectMode: true,
    transform(chunk, enc, cb) {
      const parts = (tail + chunk).split('\n');
      tail = parts.pop();
      for (const p of parts) this.push(p);
      cb();
    },
    flush(cb) {
      if (tail) this.push(tail);
      cb();
    },
  });
  const got = [];
  lines.on('data', (l) => got.push(JSON.stringify(l)));
  lines.on('end', () => {
    print('lines', got.join(' '), lines.readableObjectMode, lines.writableObjectMode);
    done();
  });
  lines.write('one\ntw');
  lines.write('o\nthree\n\nfo');
  lines.end('ur');
});

task('transform error', (done) => {
  const t = new Transform({
    transform(chunk, enc, cb) { cb(new Error('cannot transform')); },
  });
  t.on('error', (e) => { print('transform error', e.message, t.destroyed); done(); });
  t.write('x');
});

task('passthrough', (done) => {
  const p = new PassThrough();
  const got = [];
  p.on('data', (c) => got.push(String(c)));
  p.on('end', () => { print('passthrough', got.join(','), p instanceof Transform, p instanceof Duplex); done(); });
  p.write('a');
  p.end('b');
});

task('duplex sides', (done) => {
  const written = [];
  const d = new Duplex({
    read() {},
    write(chunk, enc, cb) { written.push(String(chunk)); cb(); },
  });
  d.push('from read side');
  d.push(null);
  let read = '';
  d.on('data', (c) => { read += c; });
  let ended = false, finished = false;
  const check = () => {
    if (ended && finished) {
      print('duplex', JSON.stringify(read), written.join(','), d.allowHalfOpen);
      done();
    }
  };
  d.on('end', () => { ended = true; check(); });
  d.on('finish', () => { finished = true; check(); });
  d.write('w1');
  d.end('w2');
});

task('allowHalfOpen false', (done) => {
  const d = new Duplex({
    allowHalfOpen: false,
    read() {},
    write(chunk, enc, cb) { cb(); },
  });
  d.on('finish', () => { print('auto-ended writable side', d.writableEnded); done(); });
  d.on('end', () => print('readable ended'));
  d.resume();
  d.push(null);
});

task('duplexPair', (done) => {
  const [a, b] = duplexPair();
  b.on('data', (c) => {
    print('b got', String(c));
    b.write('pong');
  });
  a.on('data', (c) => {
    print('a got', String(c));
    a.end();
    b.end();
    done();
  });
  a.write('ping');
});

task('compose', async (done) => {
  const double = new Transform({
    objectMode: true,
    transform(n, enc, cb) { cb(null, n * 2); },
  });
  const plusOne = new Transform({
    objectMode: true,
    transform(n, enc, cb) { cb(null, n + 1); },
  });
  const composed = compose(double, plusOne, async function* (source) {
    for await (const n of source) yield `<${n}>`;
  });
  const out = [];
  Readable.from([1, 2, 3]).pipe(composed);
  for await (const x of composed) out.push(x);
  print('compose', out.join(''));
  done();
});

task('pipe backpressure', (done) => {
  let produced = 0;
  let maxBuffered = 0;
  const src = new Readable({
    highWaterMark: 8,
    read() {
      produced++;
      if (produced > 20) this.push(null);
      else this.push('xxxx');
    },
  });
  let pausedSeen = false;
  src.on('pause', () => { pausedSeen = true; });
  const sink = new Writable({
    highWaterMark: 8,
    write(chunk, enc, cb) {
      maxBuffered = Math.max(maxBuffered, sink.writableLength);
      setTimeout(cb, 1);
    },
  });
  sink.on('finish', () => {
    print('pipe done', produced, 'paused seen', pausedSeen, 'bounded', maxBuffered <= 12);
    done();
  });
  const ret = src.pipe(sink);
  print('pipe returns dest', ret === sink);
});

task('unpipe', (done) => {
  const src = new PassThrough();
  const dst = new PassThrough();
  dst.on('unpipe', (s) => print('unpipe event', s === src));
  dst.on('pipe', (s) => print('pipe event', s === src));
  src.pipe(dst);
  src.unpipe(dst);
  print('flowing after unpipe', src.readableFlowing);
  done();
});

task('multiple pipe destinations', (done) => {
  const src = new PassThrough();
  const a = [], b = [];
  let n = 0;
  const mk = (arr) => new Writable({ write(c, e, cb) { arr.push(String(c)); cb(); } });
  const wa = mk(a), wb = mk(b);
  const fin = () => { if (++n === 2) { print('fanout', a.join(''), b.join('')); done(); } };
  wa.on('finish', fin);
  wb.on('finish', fin);
  src.pipe(wa);
  src.pipe(wb);
  src.write('1');
  src.end('2');
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
