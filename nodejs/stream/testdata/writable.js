// Writable: write/end/finish and their callbacks, backpressure and 'drain', cork/uncork with
// writev, decodeStrings and default encodings, object mode, final, construct, write after end,
// destroy, errors from _write, and the writable* properties.
const { Writable } = require('stream');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('basic', (done) => {
  const chunks = [];
  const w = new Writable({
    write(chunk, enc, cb) { chunks.push(`${enc}:${chunk}`); cb(); },
  });
  const order = [];
  w.on('finish', () => order.push('finish'));
  w.on('close', () => {
    order.push('close');
    print('basic', chunks.join(' '), order.join(','), w.writableFinished, w.writableEnded);
    done();
  });
  print('write returns', w.write('a'), w.write(Buffer.from('b')));
  w.write('c', () => order.push('cb c'));
  w.end('d', () => order.push('end cb'));
  print('ended sync', w.writableEnded, w.writableFinished);
});

task('decodeStrings false', (done) => {
  const seen = [];
  const w = new Writable({
    decodeStrings: false,
    defaultEncoding: 'latin1',
    write(chunk, enc, cb) { seen.push(`${typeof chunk}/${enc}`); cb(); },
  });
  w.write('x');
  w.write('y', 'hex');
  w.write(Buffer.from('z'));
  w.end(() => { print('decodeStrings false', seen.join(' ')); done(); });
});

task('backpressure and drain', (done) => {
  const w = new Writable({
    highWaterMark: 3,
    write(chunk, enc, cb) { setTimeout(cb, 1); },
  });
  const r1 = w.write('ab');
  const r2 = w.write('cd');
  print('backpressure', r1, r2, w.writableLength, w.writableNeedDrain);
  w.on('drain', () => {
    print('drain', w.writableLength, w.writableNeedDrain);
    w.end();
  });
  w.on('finish', () => done());
});

task('cork and writev', (done) => {
  const batches = [];
  const w = new Writable({
    writev(chunks, cb) {
      batches.push(chunks.map((c) => String(c.chunk)).join('+'));
      cb();
    },
    write(chunk, enc, cb) { batches.push('single:' + chunk); cb(); },
  });
  w.cork();
  w.write('1');
  w.write('2');
  w.write('3');
  print('corked', w.writableCorked, w.writableLength);
  process.nextTick(() => {
    w.uncork();
    w.write('4');
    w.end(() => { print('batches', batches.join(' | ')); done(); });
  });
});

task('object mode', (done) => {
  const got = [];
  const w = new Writable({
    objectMode: true,
    write(obj, enc, cb) { got.push(JSON.stringify(obj) + '/' + enc); cb(); },
  });
  w.write({ k: 1 });
  w.write(7);
  w.end([1], () => { print('objects', got.join(' '), w.writableObjectMode, w.writableHighWaterMark); done(); });
});

task('final and construct', (done) => {
  const log = [];
  const w = new Writable({
    construct(cb) { log.push('construct'); setTimeout(cb, 1); },
    write(chunk, enc, cb) { log.push('write ' + chunk); cb(); },
    final(cb) { log.push('final'); setTimeout(cb, 1); },
  });
  w.on('finish', () => log.push('finish'));
  w.on('close', () => { print('lifecycle', log.join(',')); done(); });
  w.write('x');
  w.end();
});

task('write after end', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  w.end();
  w.on('error', (e) => { print('error event', e.code, e.message); });
  w.write('late', (err) => {
    print('write cb', err.code);
    process.nextTick(done);
  });
});

task('end twice', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  w.end();
  w.end((err) => { print('second end cb', err && err.code); done(); });
});

task('_write error', (done) => {
  const w = new Writable({
    write(chunk, enc, cb) { cb(new Error('write failed')); },
  });
  const events = [];
  w.on('error', (e) => events.push('error ' + e.message));
  w.on('close', () => {
    events.push('close');
    print('write error', events.join(','), w.destroyed, w.writableErrored && w.writableErrored.message);
    done();
  });
  w.write('x', (err) => events.push('cb ' + (err && err.message)));
});

task('destroy mid-write', (done) => {
  const w = new Writable({ write(c, e, cb) { setTimeout(cb, 1000); } });
  w.write('a', (err) => print('pending write cb', err && err.code));
  w.on('close', () => { print('closed', w.destroyed, w.writableAborted); done(); });
  w.destroy();
});

task('invalid chunk', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  try {
    w.write(42);
  } catch (e) {
    print('invalid chunk', e.code, e.message);
  }
  try {
    w.write(null);
  } catch (e) {
    print('null chunk', e.code, e.message);
  }
  done();
});

task('not implemented', (done) => {
  const w = new Writable();
  try {
    w.write('x');
  } catch (e) {
    print('no _write', e.code, e.message);
  }
  done();
});

task('setDefaultEncoding', (done) => {
  const w = new Writable({ decodeStrings: false, write(c, enc, cb) { print('enc', enc); cb(); } });
  w.setDefaultEncoding('ucs2');
  w.write('q');
  try {
    w.setDefaultEncoding('nope');
  } catch (e) {
    print('bad encoding', e.code, e.message);
  }
  w.end(done);
});

task('properties', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  print('props', w.writable, w.writableHighWaterMark, w.writableLength, w.writableObjectMode,
        w.writableCorked, w.writableEnded, w.writableFinished, w.writableNeedDrain, w.closed,
        w.destroyed, w.writableErrored);
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
