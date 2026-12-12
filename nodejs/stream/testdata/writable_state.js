// Writable internals JS can see: WritableState's properties and descriptors, kState-backed flags
// through their setters, buffering under cork and during a write, writev batching, the sync
// afterWrite coalescing, drain, end with callbacks, _final, errors from _write, write after end,
// destroy with buffered writes, Symbol.hasInstance, the getters, asyncDispose, and inspect.
const { Writable, Duplex, PassThrough } = require('stream');
const util = require('util');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('state shape', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); }, highWaterMark: 7, defaultEncoding: 'latin1' });
  const s = w._writableState;
  print('ctor', s.constructor.name, s instanceof Writable.WritableState, typeof Writable.WritableState);
  for (const k of ['objectMode', 'highWaterMark', 'length', 'corked', 'writing', 'sync', 'ending', 'ended',
    'finished', 'destroyed', 'decodeStrings', 'defaultEncoding', 'writelen', 'bufferedIndex', 'pendingcb',
    'prefinished', 'errorEmitted', 'emitClose', 'autoDestroy', 'errored', 'closed', 'allBuffers', 'allNoop',
    'writable', 'afterWriteTickInfo', 'bufferedRequestCount', 'needDrain', 'constructed']) {
    print(k, JSON.stringify(s[k]));
  }
  print('onwrite', typeof s.onwrite, s.onwrite.name, s.onwrite.length, s.writecb.name);
  print('buffer', JSON.stringify(s.getBuffer()), JSON.stringify(s.buffered));
  s.defaultEncoding = 'utf-8'; print('defaultEncoding', s.defaultEncoding);
  s.writable = false; print('writable=false', s.writable, w.writable);
  s.writable = null; print('writable=null', s.writable, w.writable);
  s.needDrain = true; print('needDrain', s.needDrain, w.writableNeedDrain); s.needDrain = false;
  const proto = Object.getPrototypeOf(s);
  for (const k of ['ended', 'errored', 'buffered', 'bufferedRequestCount']) {
    const d = Object.getOwnPropertyDescriptor(proto, k);
    print('desc', k, typeof d.get, typeof d.set, d.enumerable, d.configurable);
  }
  const wp = Writable.prototype;
  for (const k of ['writable', 'writableLength', 'destroyed', 'errored', 'writableAborted']) {
    const d = Object.getOwnPropertyDescriptor(wp, k);
    print('wdesc', k, typeof d.get, typeof d.set, d.enumerable, d.configurable);
  }
  print('methods', ['write', 'end', 'cork', 'destroy'].map((k) => Object.getOwnPropertyDescriptor(wp, k).enumerable).join(),
    wp._writev, wp.setDefaultEncoding.name);
  const st2 = new Writable.WritableState({ objectMode: true }, w, false);
  print('direct state', st2.objectMode, st2.highWaterMark, st2.length);
  const dx = new Writable.WritableState({ writableObjectMode: true, writableHighWaterMark: 3 }, w, true);
  print('duplex state', dx.objectMode, dx.highWaterMark);
  try { new Writable({ highWaterMark: -1 }); } catch (e) { print('bad hwm', e.code); }
  try { new Writable({ defaultEncoding: 'nope' }); } catch (e) { print('bad enc', e.code); }
  done();
});

task('hasInstance', (done) => {
  const d = new Duplex({ read() {}, write(c, e, cb) { cb(); } });
  print('instanceof', d instanceof Writable, new PassThrough() instanceof Writable, {} instanceof Writable,
    Object.create(Writable.prototype) instanceof Writable, null instanceof Writable);
  class Sub extends Writable {}
  print('sub', new Sub() instanceof Sub, d instanceof Sub, Writable(), typeof Writable().write);
  done();
});

task('getters without state', (done) => {
  const o = Object.create(Writable.prototype);
  print('no state', o.closed, o.destroyed, o.writable, o.writableFinished, o.writableObjectMode, o.writableBuffer,
    o.writableEnded, o.writableNeedDrain, o.writableHighWaterMark, o.writableCorked, o.writableLength, o.errored);
  try { o.writableAborted; } catch (e) { print('aborted throws', e instanceof TypeError); }
  o.destroyed = true; o.writable = true;
  print('set ignored', o.destroyed, o.writable);
  done();
});

task('cork and writev', (done) => {
  const seen = [];
  const w = new Writable({
    writev(chunks, cb) {
      seen.push(`writev ${chunks.length} ${chunks.allBuffers} ${chunks.map((c) => `${c.encoding}:${c.chunk}`).join(',')}`);
      cb();
    },
    write(c, e, cb) { seen.push(`write ${e}:${c}`); cb(); },
    decodeStrings: false,
  });
  w.cork();
  w.write('a'); w.write(Buffer.from('b')); w.write('c', 'latin1', () => seen.push('cb c'));
  print('corked', w.writableCorked, w.writableLength, w._writableState.bufferedRequestCount, JSON.stringify(w.writableBuffer.map((e) => e.encoding)),
    w._writableState.allBuffers, w._writableState.allNoop);
  w.cork(); w.uncork();
  print('still corked', w.writableCorked);
  w.uncork();
  print('uncorked', w.writableCorked, w.writableLength, seen.join(' | '));
  process.nextTick(() => { print('after tick', seen.join(' | '), w._writableState.pendingcb); done(); });
});

task('buffer while writing', (done) => {
  const order = [];
  let pending;
  const w = new Writable({
    highWaterMark: 3,
    write(c, e, cb) { order.push(`w:${c}`); pending = cb; },
  });
  print('first', w.write('ab'), w.writableLength, w._writableState.writing);
  print('second', w.write('cd', () => order.push('cb2')), w.writableNeedDrain, w._writableState.bufferedRequestCount);
  w.on('drain', () => order.push('drain'));
  pending();
  print('after first cb', order.join(' '), w.writableLength);
  setTimeout(() => {
    pending();
    setTimeout(() => { print('drained', order.join(' '), w.writableLength, w.writableNeedDrain); done(); }, 2);
  }, 2);
});

task('sync afterWrite coalescing', (done) => {
  const order = [];
  const w = new Writable({ highWaterMark: 1, write(c, e, cb) { cb(); } });
  const cb = () => order.push('cb');
  w.on('drain', () => order.push('drain'));
  w.write('a', cb); w.write('b', cb); w.write('c', cb);
  print('info', JSON.stringify(w._writableState.afterWriteTickInfo && w._writableState.afterWriteTickInfo.count));
  const info = w._writableState.afterWriteTickInfo;
  print('info keys', Object.keys(info).join(' '), info.cb === cb, info.stream === w, info.state === w._writableState);
  w.write('d', () => order.push('other'));
  process.nextTick(() => {
    print('coalesced', order.join(' '), w._writableState.pendingcb);
    w.write('e'); w.write('f');
    process.nextTick(() => { print('nop writes', order.join(' '), w._writableState.pendingcb); done(); });
  });
});

task('end and final', (done) => {
  const order = [];
  const w = new Writable({
    write(c, e, cb) { order.push(`w:${c}`); cb(); },
    final(cb) { order.push('final'); setTimeout(cb, 1); },
  });
  w.on('prefinish', () => order.push('prefinish'));
  w.on('finish', () => order.push('finish'));
  w.on('close', () => { print('closed', order.join(' '), w.closed, w.destroyed); done(); });
  w.end('x', () => order.push('end cb'));
  print('ending', w.writableEnded, w.writableFinished, w._writableState.ending, w._writableState.finalCalled);
  w.end(() => order.push('end cb2'));
  w.write('late', (e) => order.push(`late ${e && e.code}`));
  w.on('error', (e) => order.push(`error ${e.code}`));
});

task('end after finish', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  w.end();
  w.on('finish', () => {
    w.end((e) => { print('end again', e && e.code); done(); });
  });
});

task('write errors', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(new Error('bad write')); } });
  const order = [];
  w.on('error', (e) => order.push(`error ${e.message}`));
  w.write('a', (e) => order.push(`cb ${e && e.message}`));
  print('errored now', w.errored && w.errored.message, w.writable, w.writableAborted);
  w.on('close', () => { print('error order', order.join(' | '), w.destroyed); done(); });
});

task('bad chunks', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  try { w.write(null); } catch (e) { print('null', e.code); }
  try { w.write(42); } catch (e) { print('number', e.code); }
  try { w.write('x', 'nope'); } catch (e) { print('encoding', e.code); }
  try { w.setDefaultEncoding('NOPE'); } catch (e) { print('setDefaultEncoding', e.code); }
  print('setDefaultEncoding ok', w.setDefaultEncoding('HEX') === w, w._writableState.defaultEncoding);
  const om = new Writable({ objectMode: true, write(c, e, cb) { print('object chunk', JSON.stringify(c), e); cb(); } });
  om.write({ a: 1 });
  const u8 = new Writable({ write(c, e, cb) { print('u8 chunk', Buffer.isBuffer(c), e, c.length); cb(); } });
  u8.write(new Uint8Array([1, 2, 3]));
  const ds = new Writable({ decodeStrings: false, write(c, e, cb) { print('string chunk', typeof c, e); cb(); } });
  ds.write('héllo', 'utf8');
  done();
});

task('multiple callback', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); cb(); } });
  w.on('error', (e) => { print('multiple', e.code); done(); });
  w.write('a');
});

task('destroy with buffered', (done) => {
  const order = [];
  const w = new Writable({ write(c, e, cb) { setTimeout(cb, 5); } });
  w.write('a', (e) => order.push(`a ${e && e.code}`));
  w.write('b', (e) => order.push(`b ${e && e.code}`));
  w.end((e) => order.push(`end ${e && e.code}`));
  w.destroy();
  print('destroyed', w.destroyed, w.writable, w.writableAborted);
  w.on('close', () => setTimeout(() => { print('order', order.join(' | ')); done(); }, 10));
});

task('pipe throws', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  w.on('error', (e) => { print('pipe', e.code); done(); });
  w.pipe();
});

task('no _write', (done) => {
  const w = new Writable();
  w.on('error', (e) => print('error', e.code));
  try { w.write('a'); } catch (e) { print('no _write', e.code); }
  const v = new Writable({ writev(chunks, cb) { print('writev only', chunks.length, chunks[0].encoding); cb(); } });
  v.write('a', () => { print('writev cb'); done(); });
});

task('construct', (done) => {
  const order = [];
  const w = new Writable({
    construct(cb) { order.push('construct'); setTimeout(cb, 2); },
    write(c, e, cb) { order.push(`w:${c}`); cb(); },
  });
  w.write('early');
  print('constructed', w._writableState.constructed, w.writableLength);
  w.end();
  w.on('finish', () => { print('construct order', order.join(' ')); done(); });
});

task('asyncDispose', async (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  w.on('error', () => {});
  const p = w[Symbol.asyncDispose]();
  print('dispose', p instanceof Promise, w.destroyed);
  try { print('resolved', await p); } catch (e) { print('rejected', e.name); }
  const w2 = new Writable({ write(c, e, cb) { cb(); } });
  w2.end();
  w2.on('finish', async () => { print('dispose finished', await w2[Symbol.asyncDispose]()); done(); });
});

task('duplex autoDestroy', (done) => {
  const d = new Duplex({ read() {}, write(c, e, cb) { cb(); } });
  d.end();
  d.on('finish', () => {
    setTimeout(() => {
      print('duplex not destroyed', d.destroyed);
      d.push(null); d.resume();
      d.on('close', () => { print('duplex closed', d.destroyed); done(); });
    }, 2);
  });
});

task('inspect', (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  print(util.inspect(w._writableState));
  w.write('x', () => {});
  print(util.inspect(w._writableState, { depth: 0 }));
  print(util.inspect({ s: w._writableState }, { depth: 0 }));
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
