// pipeline and finished, callback and promise forms (stream and stream/promises): generators as
// sources, transforms and sinks, error propagation and the destruction of every stage, premature
// close, AbortSignal cancellation (pipeline's signal option and addAbortSignal), and
// util.promisify of both.
const stream = require('stream');
const { pipeline, finished, Readable, Writable, Transform, PassThrough, addAbortSignal } = stream;
const promises = require('stream/promises');
const util = require('util');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

function sink(out) {
  return new Writable({ write(c, e, cb) { out.push(String(c)); cb(); } });
}

task('callback pipeline', (done) => {
  const out = [];
  const up = new Transform({ transform(c, e, cb) { cb(null, String(c).toUpperCase()); } });
  pipeline(Readable.from(['a', 'b', 'c']), up, sink(out), (err) => {
    print('pipeline cb', err, out.join(''));
    done();
  });
});

task('pipeline error destroys stages', (done) => {
  const src = new Readable({ read() {} });
  const mid = new PassThrough();
  const dst = new Writable({ write(c, e, cb) { cb(); } });
  pipeline(src, mid, dst, (err) => {
    print('pipeline error', err.message, src.destroyed, mid.destroyed, dst.destroyed);
    done();
  });
  src.push('x');
  process.nextTick(() => mid.destroy(new Error('mid failed')));
});

task('premature close', (done) => {
  const src = new Readable({ read() {} });
  const dst = new Writable({ write(c, e, cb) { cb(); } });
  pipeline(src, dst, (err) => {
    print('premature', err.code, err.message);
    done();
  });
  src.push('x');
  setImmediate(() => src.destroy());
});

task('promise pipeline with generators', async (done) => {
  const out = [];
  await promises.pipeline(
    async function* () { yield 'q'; yield 'r'; },
    async function* (source) { for await (const c of source) yield `[${c}]`; },
    sink(out),
  );
  print('generators', out.join(''));
  const res = await promises.pipeline(
    Readable.from([1, 2, 3]),
    async function(source) {
      let sum = 0;
      for await (const n of source) sum += n;
      return sum;
    },
  );
  print('async sink result', res);
  done();
});

task('promise pipeline rejects', async (done) => {
  try {
    await promises.pipeline(
      Readable.from(['a']),
      new Transform({ transform(c, e, cb) { cb(new Error('nope')); } }),
      sink([]),
    );
  } catch (err) {
    print('rejected', err.message);
  }
  done();
});

task('pipeline abort signal', async (done) => {
  const ac = new AbortController();
  const src = new Readable({ read() {} });
  src.push('x');
  const p = promises.pipeline(src, sink([]), { signal: ac.signal });
  setImmediate(() => ac.abort());
  try {
    await p;
  } catch (err) {
    print('aborted', err.name, err.code, err.message, src.destroyed);
  }
  done();
});

task('finished', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  finished(w, (err) => {
    print('finished writable', err, w.writableFinished);
    const r = new Readable({ read() {} });
    finished(r, (err) => {
      print('finished readable error', err.message);
      done();
    });
    r.destroy(new Error('r failed'));
  });
  w.end('x');
});

task('finished premature', (done) => {
  const r = new Readable({ read() {} });
  const cleanup = finished(r, (err) => {
    print('finished premature', err.code, typeof cleanup);
    done();
  });
  r.destroy();
});

task('promises.finished', async (done) => {
  const r = Readable.from(['a']);
  r.resume();
  await promises.finished(r);
  print('promises.finished resolved', r.readableEnded);
  const w = new Writable({ write(c, e, cb) { cb(new Error('bad write')); } });
  w.write('x');
  w.on('error', () => {});
  try {
    await promises.finished(w);
  } catch (err) {
    print('promises.finished rejected', err.message);
  }
  done();
});

task('addAbortSignal', (done) => {
  const ac = new AbortController();
  const r = addAbortSignal(ac.signal, new Readable({ read() {} }));
  r.on('error', (err) => { print('addAbortSignal', err.name, err.code, r.destroyed); done(); });
  ac.abort();
});

task('promisify', async (done) => {
  const pl = util.promisify(pipeline);
  const out = [];
  await pl(Readable.from(['z']), sink(out));
  const fin = util.promisify(finished);
  const r = Readable.from(['y']);
  r.resume();
  await fin(r);
  print('promisified', out.join(''), pl === promises.pipeline, stream.promises === promises);
  done();
});

task('pipeline validation', (done) => {
  try {
    pipeline(Readable.from(['a']));
  } catch (err) {
    print('too few', err.code, err.message);
  }
  try {
    pipeline(Readable.from(['a']), sink([]));
  } catch (err) {
    print('no callback', err.code, err.name);
  }
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
