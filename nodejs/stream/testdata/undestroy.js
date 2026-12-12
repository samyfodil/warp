// _undestroy after a destroy, on each kind of stream: the state fields node resets, the ones it
// leaves alone, the readable: false and writable: false sides that stay ended, a stream that works
// again afterwards, and states that are plain objects.
const { Readable, Writable, Duplex } = require('stream');

const rKeys = ['constructed', 'closed', 'closeEmitted', 'destroyed', 'errored', 'errorEmitted', 'reading',
  'ended', 'endEmitted', 'objectMode', 'emitClose', 'autoDestroy', 'sync', 'length'];
const wKeys = ['constructed', 'destroyed', 'closed', 'closeEmitted', 'errored', 'errorEmitted', 'finalCalled',
  'prefinished', 'ended', 'ending', 'finished', 'writable', 'objectMode', 'emitClose', 'autoDestroy', 'length'];
const fmt = (v) => (v instanceof Error ? `Error(${v.message})` : String(v));
const show = (s, keys) => (s ? keys.map((k) => `${k}=${fmt(s[k])}`).join(' ') : String(s));
function dump(label, s) {
  print(label, 'r', show(s._readableState, rKeys));
  print(label, 'w', show(s._writableState, wKeys));
  print(label, 'stream', s.destroyed, s.readable, s.writable, s.readableEnded, s.writableEnded, s.writableFinished,
    s.closed, fmt(s.errored));
}

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('readable', (done) => {
  const r = new Readable({ read() {} });
  r.push('abc');
  r.read(1);
  r.on('error', (e) => print('readable error', e.message));
  r.once('close', () => {
    dump('readable destroyed', r);
    r._undestroy();
    dump('readable undestroyed', r);
    r.push('x');
    r.push(null);
    r.on('data', (c) => print('readable data', String(c)));
    r.on('end', () => { print('readable end'); done(); });
  });
  r.destroy(new Error('r boom'));
});

task('writable', (done) => {
  const chunks = [];
  const w = new Writable({ write(c, e, cb) { chunks.push(String(c)); cb(); } });
  w.write('a');
  w.end('b', () => {
    w.destroy();
    w.once('close', () => {
      dump('writable destroyed', w);
      w._undestroy();
      dump('writable undestroyed', w);
      w.write('c', () => {
        print('writable again', chunks.join());
        w.end(() => { dump('writable ended again', w); done(); });
      });
    });
  });
});

task('duplex sides', (done) => {
  const a = new Duplex({ readable: false, read() {}, write(c, e, cb) { cb(); } });
  const b = new Duplex({ writable: false, read() {}, write(c, e, cb) { cb(); } });
  a.destroy(new Error('a boom'));
  b.destroy();
  a.on('error', (e) => print('a error', e.message));
  b.once('close', () => {
    a._undestroy();
    b._undestroy();
    dump('readable false', a);
    dump('writable false', b);
    done();
  });
});

task('undestroy twice and before destroy', (done) => {
  const d = new Duplex({ read() {}, write(c, e, cb) { cb(); } });
  d._undestroy();
  dump('fresh', d);
  d.destroy();
  d._undestroy();
  d._undestroy();
  dump('twice', d);
  done();
});

task('plain states', (done) => {
  const fake = {
    _readableState: { readable: false, closed: true, extra: 1 },
    _writableState: { writable: false, destroyed: true },
  };
  Readable.prototype._undestroy.call(fake);
  print('plain', JSON.stringify(fake));
  const half = { _readableState: null, _writableState: { writable: true } };
  Writable.prototype._undestroy.call(half);
  print('half', JSON.stringify(half));
  print('same function', Readable.prototype._undestroy === Writable.prototype._undestroy,
    Duplex.prototype._undestroy === Readable.prototype._undestroy);
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
