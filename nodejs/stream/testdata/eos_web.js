// finished() on web streams: a readable closed after and before the call, errored after and before,
// a writable closed, errored, and aborted while its sink's abort is pending, a transform's sides,
// the callbacks' order against reader.closed and writer.closed, and the promise form.
const { finished } = require('stream');
const fsp = require('stream/promises');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

function ticks(label, n) {
  let p = Promise.resolve();
  for (let i = 1; i <= n; i++) {
    p = p.then(() => print(label, 't' + i));
  }
}

function after(n) {
  let p = Promise.resolve();
  for (let i = 0; i < n; i++) p = p.then();
  return p;
}

function cb(label, done) {
  return function (err) {
    print(label, 'finished', err === undefined ? 'ok' : `${err.name} ${err.message}`, this === undefined);
    if (done) done();
  };
}

task('readable closes later', (done) => {
  let ctl;
  const rs = new ReadableStream({ start(c) { ctl = c; } });
  const reader = rs.getReader();
  reader.closed.then(() => print('rl', 'reader closed'));
  finished(rs, cb('rl', done));
  ticks('rl', 4);
  after(1).then(() => { print('rl', 'close'); ctl.close(); });
});

task('readable closed before', (done) => {
  const rs = new ReadableStream({ start(c) { c.close(); } });
  after(2).then(() => {
    finished(rs, cb('rb', done));
    ticks('rb', 4);
  });
});

task('readable errors later', (done) => {
  let ctl;
  const rs = new ReadableStream({ start(c) { ctl = c; } });
  rs.getReader().closed.catch((e) => print('re', 'reader rejected', e.message));
  finished(rs, cb('re', done));
  ticks('re', 4);
  after(1).then(() => ctl.error(new Error('rerr')));
});

task('readable errored before', (done) => {
  const rs = new ReadableStream({ start(c) { c.error(new Error('early')); } });
  after(2).then(() => {
    finished(rs, cb('reb', done));
    ticks('reb', 4);
  });
});

task('writable closes', (done) => {
  const ws = new WritableStream({ write(c) { print('wc', 'write', c); } });
  const writer = ws.getWriter();
  writer.closed.then(() => print('wc', 'writer closed'));
  finished(ws, cb('wc', done));
  writer.write('a');
  writer.close();
  ticks('wc', 8);
});

task('writable errors', (done) => {
  const ws = new WritableStream({ write() { throw new Error('werr'); } });
  const writer = ws.getWriter();
  writer.closed.catch((e) => print('we', 'writer rejected', e.message));
  finished(ws, cb('we', done));
  writer.write('a').catch((e) => print('we', 'write rejected', e.message));
  ticks('we', 8);
});

task('writable abort pending', (done) => {
  let release;
  const ws = new WritableStream({
    abort(reason) {
      print('wa', 'sink abort', reason.message);
      return new Promise((resolve) => { release = resolve; });
    },
  });
  ws.abort(new Error('stop')).then(() => print('wa', 'abort done'));
  after(3).then(() => {
    finished(ws, cb('wa', done));
    after(2).then(() => { print('wa', 'release'); release(); });
  });
});

task('writable closed before', (done) => {
  const ws = new WritableStream();
  ws.close().then(() => {
    finished(ws, cb('wcb', done));
    ticks('wcb', 4);
  });
});

task('transform sides', (done) => {
  const ts = new TransformStream();
  let n = 2;
  const both = () => { if (--n === 0) done(); };
  finished(ts.readable, cb('tsr', both));
  finished(ts.writable, cb('tsw', both));
  const writer = ts.writable.getWriter();
  const reader = ts.readable.getReader();
  writer.write('x');
  writer.close();
  reader.read().then((r) => print('ts', 'read', r.value, r.done));
  reader.read().then((r) => print('ts', 'read', r.value, r.done));
});

task('promise form', (done) => {
  const rs = new ReadableStream({ start(c) { c.close(); } });
  fsp.finished(rs).then(() => {
    print('pf', 'resolved');
    const bad = new ReadableStream({ start(c) { c.error(new Error('pf err')); } });
    return fsp.finished(bad);
  }).catch((e) => print('pf', 'rejected', e.message)).then(done);
});

task('cleanup', (done) => {
  let ctl;
  const rs = new ReadableStream({ start(c) { ctl = c; } });
  const cleanup = finished(rs, cb('cu'));
  print('cu', typeof cleanup);
  cleanup();
  ctl.close();
  after(4).then(done);
});

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
