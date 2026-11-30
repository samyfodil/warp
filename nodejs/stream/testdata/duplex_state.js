// Duplex, Transform and PassThrough as JS sees them: the methods Duplex takes from Writable, the
// writable getters it shares, readable/writable false, allowHalfOpen, the destroyed accessor,
// construct, Transform's backpressure through _read, flush and a user _final, a zero readable
// high-water mark, and PassThrough.
const { Duplex, Transform, PassThrough, Writable, Readable } = require('stream');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('duplex shape', (done) => {
  const dp = Duplex.prototype, wp = Writable.prototype;
  print('chain', Object.getPrototypeOf(dp) === Readable.prototype, Object.getPrototypeOf(Duplex) === Readable,
    Duplex.length, Transform.length, PassThrough.length);
  print('copied', dp.write === wp.write, dp.end === wp.end, dp.cork === wp.cork, dp.destroy === wp.destroy,
    dp.pipe === Readable.prototype.pipe, dp._writev, dp._destroy === Readable.prototype._destroy);
  print('own', Object.keys(dp).join());
  for (const k of ['writable', 'writableLength', 'destroyed', 'writableNeedDrain']) {
    const d = Object.getOwnPropertyDescriptor(dp, k);
    print('desc', k, typeof d.get, typeof d.set, d.enumerable, d.configurable,
      k !== 'destroyed' && d.get === Object.getOwnPropertyDescriptor(wp, k).get);
  }
  const d = new Duplex();
  print('defaults', d.allowHalfOpen, d.readable, d.writable, d.destroyed, d.readableHighWaterMark,
    d.writableHighWaterMark, Object.keys(d._events).join());
  const o = Duplex({ allowHalfOpen: false, readableObjectMode: true, writableHighWaterMark: 5 });
  print('options', o instanceof Duplex, o.allowHalfOpen, o.readableObjectMode, o.writableObjectMode,
    o.writableHighWaterMark, o.readableHighWaterMark);
  done();
});

task('readable and writable false', (done) => {
  const r = new Duplex({ readable: false, write(c, e, cb) { cb(); } });
  print('readable false', r.readable, r.readableEnded, r._readableState.readable, r._readableState.endEmitted,
    r.writable);
  const w = new Duplex({ writable: false, read() {} });
  print('writable false', w.writable, w.writableEnded, w.writableFinished, w._writableState.writable,
    w._writableState.ending, w.readable);
  w.on('error', (e) => { print('write to unwritable', e.code); done(); });
  w.write('x');
});

task('destroyed accessor', (done) => {
  const d = new Duplex({ read() {}, write(c, e, cb) { cb(); } });
  d._readableState.destroyed = true;
  print('one side', d.destroyed);
  d.destroyed = true;
  print('both', d.destroyed, d._writableState.destroyed);
  d.destroyed = false;
  print('cleared', d.destroyed, d._readableState.destroyed);
  const bare = Object.create(Duplex.prototype);
  print('bare', bare.destroyed);
  bare.destroyed = true;
  print('bare set', bare.destroyed);
  done();
});

task('half open', (done) => {
  const order = [];
  const d = new Duplex({ allowHalfOpen: false, read() {}, write(c, e, cb) { cb(); } });
  d.on('finish', () => order.push('finish'));
  d.on('end', () => order.push('end'));
  d.on('close', () => { print('half open', order.join(' '), d.writableEnded); done(); });
  d.resume();
  d.push(null);
});

task('duplex construct', (done) => {
  const order = [];
  const d = new Duplex({
    construct(cb) { order.push('construct'); setTimeout(cb, 2); },
    read() { order.push('read'); this.push('r'); this.push(null); },
    write(c, e, cb) { order.push(`w:${c}`); cb(); },
  });
  d.write('x');
  d.on('data', (c) => order.push(`data:${c}`));
  d.end();
  d.on('close', () => { print('construct', order.join(' ')); done(); });
});

task('transform backpressure', (done) => {
  const order = [];
  const t = new Transform({
    highWaterMark: 2,
    transform(c, e, cb) { order.push(`t:${c}`); cb(null, c); },
  });
  print('sync', t._readableState.sync, t._writableState.sync);
  print('writes', t.write('aa'), t.write('bb'), t.write('cc'));
  print('lengths', t.readableLength, t.writableLength, order.join(' '));
  const syms = Object.getOwnPropertySymbols(t).map(String).join();
  print('symbols', syms);
  const got = [];
  t.on('data', (c) => got.push(String(c)));
  t.on('end', () => { print('transformed', got.join(), order.join(' ')); done(); });
  t.end();
});

task('transform flush', (done) => {
  const t = new Transform({
    transform(c, e, cb) { cb(null, String(c).toUpperCase()); },
    flush(cb) { cb(null, '!'); },
  });
  const got = [];
  t.on('data', (c) => got.push(String(c)));
  t.on('end', () => { print('flush', got.join('')); done(); });
  t.write('ab'); t.end('cd');
});

task('transform flush error', (done) => {
  const t = new Transform({ transform(c, e, cb) { cb(); }, flush(cb) { cb(new Error('flush failed')); } });
  t.on('error', (e) => { print('flush error', e.message); done(); });
  t.resume();
  t.end('x');
});

task('transform error', (done) => {
  const t = new Transform({ transform(c, e, cb) { cb(new Error('nope')); } });
  t.on('error', (e) => { print('transform error', e.message, t.destroyed); done(); });
  t.write('x');
});

task('user final', (done) => {
  const order = [];
  const t = new Transform({
    transform(c, e, cb) { cb(null, c); },
    final(cb) { order.push('final'); this.push('tail'); this.push(null); cb(); },
    flush(cb) { order.push('flush'); cb(); },
  });
  t.on('data', (c) => order.push(`d:${c}`));
  t.on('end', () => { print('user final', order.join(' ')); done(); });
  t.end('x');
});

task('no transform', (done) => {
  const t = new Transform();
  t.on('error', (e) => print('error', e.code));
  try { t.write('x'); } catch (e) { print('no _transform', e.code); }
  done();
});

task('zero readable hwm', (done) => {
  const t = new Transform({ readableHighWaterMark: 0, transform(c, e, cb) { cb(null, c); } });
  print('hwm', t.readableHighWaterMark, t.writableHighWaterMark);
  const t2 = new Transform({ readableHighWaterMark: 0, writableHighWaterMark: 7 });
  print('hwm2', t2.readableHighWaterMark, t2.writableHighWaterMark);
  try { new Transform({ readableHighWaterMark: -2 }); } catch (e) { print('bad hwm', e.code); }
  done();
});

task('passthrough', (done) => {
  const p = PassThrough();
  print('passthrough', p instanceof PassThrough, p instanceof Transform, p instanceof Duplex, p instanceof Writable,
    typeof PassThrough.prototype._transform, PassThrough.prototype._write === Transform.prototype._write);
  const got = [];
  p.on('data', (c) => got.push(String(c)));
  p.on('finish', () => print('finish'));
  p.on('end', () => { print('passed', got.join()); done(); });
  p.write('a'); p.write(Buffer.from('b')); p.end('c');
});

task('objectMode passthrough', (done) => {
  const p = new PassThrough({ objectMode: true });
  const got = [];
  p.on('data', (c) => got.push(JSON.stringify(c)));
  p.on('end', () => { print('objects', got.join(' ')); done(); });
  p.write({ a: 1 }); p.write([2]); p.end(3);
});

task('subclass', (done) => {
  class Upper extends Transform {
    _transform(c, e, cb) { cb(null, String(c).toUpperCase()); }
  }
  const u = new Upper();
  u.on('data', (c) => { print('subclass', String(c), u instanceof Upper, u instanceof Transform); done(); });
  u.write('hey');
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
