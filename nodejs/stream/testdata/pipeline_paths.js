// pipeline's other paths: an array of streams, iterables and functions at each position, a
// destination function's promise and its value, async iterables pumped into a writable with
// backpressure, { end: false }, a signal aborted before the call, the stream pipeline returns,
// the listeners it leaves on a readable last stream, errors after it finished, web streams at
// either end, and the argument and return value errors.
const { pipeline, Readable, Writable, Transform, PassThrough } = require('stream');
const promises = require('stream/promises');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

function sink(out, opts) {
  return new Writable({ ...opts, write(c, e, cb) { out.push(String(c)); cb(); } });
}

function codeOf(fn) {
  try {
    fn();
    return 'no throw';
  } catch (err) {
    return `${err.name} ${err.code} ${err.message}`;
  }
}

task('array of streams', (done) => {
  const out = [];
  const ret = pipeline([Readable.from(['a', 'b']), new PassThrough(), sink(out)], (err, val) => {
    print('array', err, val, out.join(''));
    done();
  });
  print('array returns writable', ret instanceof Writable);
});

task('iterable source into writable', (done) => {
  const out = [];
  pipeline(['x', 'y', 'z'], sink(out), (err) => {
    print('iterable source', err, out.join(','));
    done();
  });
});

task('generator source function', (done) => {
  const out = [];
  let sig;
  pipeline(function* (opts) { sig = opts.signal; yield 'g1'; yield 'g2'; }, sink(out), (err) => {
    print('source fn', err, out.join(','), typeof sig, sig.aborted);
    done();
  });
});

task('backpressure into writable', (done) => {
  const seen = [];
  const slow = new Writable({
    highWaterMark: 1,
    objectMode: true,
    write(c, e, cb) { seen.push(c); setImmediate(cb); },
  });
  pipeline(async function* () { for (let i = 0; i < 5; i++) yield i; }, slow, (err) => {
    print('backpressure', err, seen.join(''), slow.writableFinished);
    done();
  });
});

task('destination promise value', (done) => {
  const ret = pipeline(Readable.from(['1', '2']), async (source) => {
    let s = '';
    for await (const c of source) s += c;
    return s + '!';
  }, (err, val) => {
    print('dest promise', err, val, ret instanceof PassThrough, ret.readableObjectMode);
    done();
  });
  const got = [];
  ret.on('data', (c) => got.push(c));
  ret.on('end', () => print('passthrough got', got.join('|')));
});

task('destination promise null', (done) => {
  const ret = pipeline(Readable.from(['1']), async (source) => {
    for await (const c of source);
    return null;
  }, (err, val) => {
    print('dest null', err, val, ret.readableLength);
    done();
  });
});

task('destination promise rejects', (done) => {
  const ret = pipeline(Readable.from(['1']), async (source) => {
    for await (const c of source);
    throw new Error('sink broke');
  }, (err, val) => {
    print('dest rejects', err.message, val, ret.destroyed);
    done();
  });
  ret.on('error', () => {});
});

task('destination async iterable', (done) => {
  const ret = pipeline(Readable.from(['m', 'n']), async function* (source) {
    for await (const c of source) yield c + c;
  }, (err, val) => {
    print('dest iterable', err, val);
    done();
  });
  const got = [];
  ret.on('data', (c) => got.push(String(c)));
  ret.on('end', () => print('dest iterable data', got.join(',')));
});

task('thenable read once', (done) => {
  let reads = 0;
  const thenable = {
    get then() {
      if (++reads > 1) throw new Error('then read twice');
      return (ok) => ok('thenable value');
    },
  };
  const src = Readable.from(['t']);
  pipeline(src, () => thenable, (err, val) => {
    print('then once', err, val, reads, src.destroyed);
    done();
  });
});

task('end false', async (done) => {
  const out = [];
  const w = sink(out);
  await promises.pipeline(Readable.from(['e1', 'e2']), w, { end: false });
  print('end false', out.join(''), w.writableEnded, w.writable);
  w.end('e3');
  w.on('finish', () => {
    print('end false later', out.join(''));
    done();
  });
});

task('signal aborted before', async (done) => {
  const ac = new AbortController();
  ac.abort('early');
  const src = new Readable({ read() {} });
  try {
    await promises.pipeline(src, sink([]), { signal: ac.signal });
  } catch (err) {
    print('pre-aborted', err.name, err.code, err.cause, src.destroyed);
  }
  done();
});

task('invalid signal', (done) => {
  print('bad signal', codeOf(() => promises.pipeline(Readable.from(['a']), sink([]), { signal: 1 }).catch(() => {})));
  promises.pipeline(Readable.from(['a']), sink([]), { signal: 'x' }).then(
    () => print('bad signal resolved'),
    (err) => { print('bad signal rejected', err.code); done(); },
  );
});

task('readable last stream cleanup', (done) => {
  const last = new PassThrough();
  const before = last.listenerCount('error');
  pipeline(Readable.from(['r']), last, (err) => {
    print('readable last', err, before, last.listenerCount('error'), last.listenerCount('end'), last.listenerCount('close'));
    done();
  });
  last.resume();
});

task('error after finish', (done) => {
  const last = new PassThrough();
  let calls = 0;
  pipeline(Readable.from(['q']), last, (err) => {
    calls++;
    print('after finish cb', calls, err);
    setImmediate(() => {
      last.on('error', (e) => print('late error seen', e.message, calls));
      last.emit('error', new Error('late'));
      setImmediate(done);
    });
  });
  last.resume();
});

task('error listener during run', (done) => {
  const mid = new PassThrough();
  const dst = new Writable({ write(c, e, cb) { cb(); } });
  pipeline(new Readable({ read() {} }), mid, dst, (err) => {
    print('mid error', err.message, mid.destroyed, dst.destroyed);
    done();
  });
  mid.emit('error', new Error('mid emits'));
});

task('abort error ignored by onError', (done) => {
  const src = new Readable({ read() {} });
  const dst = new Writable({ write(c, e, cb) { cb(); } });
  pipeline(src, dst, (err) => {
    print('abort error', err.name, err.code);
    done();
  });
  const e = new Error('aborted');
  e.name = 'AbortError';
  src.destroy(e);
});

task('unable to pipe', (done) => {
  const dst = new Writable({ write(c, e, cb) { cb(); } });
  dst.destroy();
  print('unable', codeOf(() => pipeline(Readable.from(['a']), dst, () => {})));
  const closed = new PassThrough();
  closed.destroy();
  closed.on('close', () => {
    print('unable closed', codeOf(() => pipeline(Readable.from(['a']), closed, sink([]), () => {})));
    done();
  });
});

task('argument errors', (done) => {
  print('missing', codeOf(() => pipeline([Readable.from(['a'])], () => {})));
  print('only cb', codeOf(() => pipeline(() => {})));
  print('cb not fn', codeOf(() => pipeline(Readable.from(['a']), sink([]), 5)));
  print('source returns', codeOf(() => pipeline(() => 5, sink([]), () => {})));
  print('transform returns', codeOf(() => pipeline(Readable.from(['a']), () => 5, sink([]), () => {})));
  print('dest returns', codeOf(() => pipeline(Readable.from(['a']), () => 5, () => {})));
  print('bad middle', codeOf(() => pipeline(Readable.from(['a']), 7, sink([]), () => {})));
  print('object source', codeOf(() => pipeline({}, sink([]), () => {})));
  done();
});

task('premature close after ended', (done) => {
  const src = new Readable({ read() {} });
  const dst = new Writable({ write(c, e, cb) { cb(); } });
  pipeline(src, dst, (err) => {
    print('close before end', err, dst.writableFinished);
    done();
  });
  src.push('a');
  src.push(null);
  src.on('end', () => {});
  process.nextTick(() => src.emit('close'));
});

task('dst closes first', (done) => {
  const src = new Readable({ read() {} });
  const dst = new Writable({ write(c, e, cb) { cb(); } });
  pipeline(src, dst, (err) => {
    print('dst closed', err.code, src.destroyed);
    done();
  });
  src.push('a');
  setImmediate(() => dst.destroy());
});

task('readable finished before pipe', (done) => {
  const src = Readable.from(['late']);
  const out = [];
  src.on('data', (c) => out.push(c));
  src.on('end', () => {
    const w = sink([]);
    pipeline(src, w, (err) => {
      print('pre-finished', err, out.join(''), w.writableFinished);
      done();
    });
  });
});

task('transform function chain', async (done) => {
  const out = [];
  await promises.pipeline(
    Readable.from(['a', 'b']),
    async function* (src) { for await (const c of src) yield String(c).toUpperCase(); },
    async function* (src) { for await (const c of src) yield c + '.'; },
    new Transform({ transform(c, e, cb) { cb(null, '<' + c + '>'); } }),
    sink(out),
  );
  print('chain', out.join(''));
  done();
});

task('transform throws', (done) => {
  pipeline(
    Readable.from(['a']),
    async function* (src) { for await (const c of src) throw new Error('gen threw ' + c); },
    sink([]),
    (err) => { print('gen throws', err.message); done(); },
  );
});

task('web streams', async (done) => {
  if (typeof ReadableStream !== 'function') {
    print('no web streams');
    done();
    return;
  }
  const rs = new ReadableStream({
    start(c) { c.enqueue('w1'); c.enqueue('w2'); c.close(); },
  });
  const out = [];
  await promises.pipeline(rs, sink(out));
  print('web source', out.join(','));
  const got = [];
  const ws = new WritableStream({ write(c) { got.push(String(c)); } });
  await promises.pipeline(Readable.from(['n1', 'n2']), ws);
  print('web sink', got.join(','));
  const ts = new TransformStream({ transform(c, ctl) { ctl.enqueue(String(c) + '~'); } });
  const got2 = [];
  await promises.pipeline(Readable.from(['t1']), ts, new WritableStream({ write(c) { got2.push(c); } }));
  print('web transform', got2.join(','));
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
