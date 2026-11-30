// Readable internals JS can see: ReadableState's properties and their descriptors, kState-backed
// flags through their setters, the async iterator's protocol (next/return/throw, queued calls,
// destroyOnReturn), wrap and Readable.wrap, pipe backpressure and unpipe, unshift with encodings,
// setEncoding over buffered bytes, asyncDispose, the Readable.prototype getters, and inspect.
const { Readable, Writable, PassThrough } = require('stream');
const { EventEmitter } = require('events');
const util = require('util');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('state shape', (done) => {
  const r = new Readable({ read() {}, highWaterMark: 5, encoding: 'hex' });
  const s = r._readableState;
  print('ctor', s.constructor.name, s instanceof Readable.ReadableState, typeof Readable.ReadableState);
  for (const k of ['objectMode', 'ended', 'flowing', 'paused', 'highWaterMark', 'length', 'pipesCount',
    'encoding', 'defaultEncoding', 'errored', 'awaitDrainWriters', 'sync', 'constructed', 'emitClose']) {
    print(k, JSON.stringify(s[k]));
  }
  print('decoder', s.decoder && s.decoder.encoding);
  s.flowing = false; print('flowing=false', s.flowing, r.readableFlowing, r.isPaused());
  s.flowing = null; print('flowing=null', s.flowing, r.isPaused());
  s.paused = true; print('paused', s.paused, r.isPaused());
  s.ended = true; print('ended', s.ended); s.ended = false;
  s.defaultEncoding = 'latin1'; print('defaultEncoding', s.defaultEncoding);
  s.errored = null; print('errored', s.errored);
  const proto = Object.getPrototypeOf(s);
  for (const k of ['ended', 'flowing', 'pipesCount', 'paused']) {
    const d = Object.getOwnPropertyDescriptor(proto, k);
    print('desc', k, typeof d.get, typeof d.set, d.enumerable, d.configurable);
  }
  const rp = Readable.prototype;
  for (const k of ['readable', 'readableLength', 'destroyed', 'closed']) {
    const d = Object.getOwnPropertyDescriptor(rp, k);
    print('rdesc', k, typeof d.get, typeof d.set, d.enumerable, d.configurable);
  }
  print('methods', ['push', 'on', 'pipe', 'read'].map((k) => Object.getOwnPropertyDescriptor(rp, k).enumerable).join());
  print('aliases', rp.on === rp.addListener, rp.off === rp.removeListener);
  const st2 = new Readable.ReadableState({ objectMode: true }, r, false);
  print('direct state', st2.objectMode, st2.highWaterMark, st2.length);
  const dx = new Readable.ReadableState({ readableObjectMode: true, readableHighWaterMark: 3 }, r, true);
  print('duplex state', dx.objectMode, dx.highWaterMark);
  try { new Readable({ highWaterMark: -1 }); } catch (e) { print('bad hwm', e.code); }
  try { new Readable({ defaultEncoding: 'nope' }); } catch (e) { print('bad enc', e.code); }
  done();
});

task('getters without state', (done) => {
  const o = Object.create(Readable.prototype);
  print('no state', o.readableObjectMode, o.readableEncoding, o.errored, o.closed, o.destroyed, o.readableEnded,
    o.readable, o.readableBuffer);
  try { o.readableLength; } catch (e) { print('length throws', e instanceof TypeError); }
  o.destroyed = true;
  print('set ignored', o.destroyed);
  done();
});

task('iterator next/return', async (done) => {
  const r = new Readable({ objectMode: true, read() {} });
  r.push(1); r.push(2); r.push(3);
  const it = r[Symbol.asyncIterator]();
  print('tag', Object.prototype.toString.call(it), it.stream === r, it[Symbol.asyncIterator]() === it);
  const ps = [it.next(), it.next()];
  const got = await Promise.all(ps);
  print('two', JSON.stringify(got));
  const ret = await it.return('x');
  print('return', JSON.stringify(ret), r.destroyed);
  print('after', JSON.stringify(await it.next()));
  done();
});

task('iterator throw', async (done) => {
  const r = new Readable({ objectMode: true, read() {} });
  r.push('a');
  const it = r.iterator();
  print('first', JSON.stringify(await it.next()));
  try { await it.throw(new Error('boom')); } catch (e) { print('thrown', e.message, r.destroyed); }
  print('after', JSON.stringify(await it.next()));
  done();
});

task('iterator start return/throw', async (done) => {
  const r = new Readable({ read() {} });
  const it = r.iterator();
  print('return at start', JSON.stringify(await it.return(7)), r.destroyed, r.listenerCount('readable'));
  const it2 = new Readable({ read() {} }).iterator();
  try { await it2.throw(new Error('early')); } catch (e) { print('throw at start', e.message); }
  done();
});

task('iterator destroyOnReturn false', async (done) => {
  const r = new Readable({ objectMode: true, read() {} });
  r.push('a'); r.push('b');
  for await (const c of r.iterator({ destroyOnReturn: false })) { print('chunk', c); break; }
  print('kept', r.destroyed, r.listenerCount('readable'), r.read());
  try { r.iterator(5); } catch (e) { print('bad options', e.code); }
  done();
});

task('iterator waits and errors', async (done) => {
  const r = new Readable({ read() {} });
  setTimeout(() => r.push('late'), 5);
  setTimeout(() => r.destroy(new Error('kaput')), 10);
  const got = [];
  try {
    for await (const c of r) got.push(String(c));
  } catch (e) { print('iter error', e.message, got.join()); }
  done();
});

task('iterator ends', async (done) => {
  const r = new Readable({ read() {} });
  setTimeout(() => { r.push('x'); r.push(null); }, 2);
  const got = [];
  for await (const c of r) got.push(String(c));
  print('ended', got.join(), r.destroyed);
  done();
});

task('wrap', (done) => {
  const old = new EventEmitter();
  old.pause = () => print('old paused');
  old.resume = () => print('old resumed');
  old.custom = function() { return this === old; };
  old.first = () => 'skipped';
  const r = new Readable({ highWaterMark: 2 }).wrap(old);
  print('proxy', typeof r.custom, r.custom && r.custom());
  const got = [];
  r.on('data', (c) => got.push(String(c)));
  r.on('end', () => { print('wrap end', got.join()); done(); });
  old.emit('data', Buffer.from('abc'));
  old.emit('data', Buffer.from('d'));
  old.emit('end');
});

task('Readable.wrap', (done) => {
  const old = new EventEmitter();
  const r = Readable.wrap(old, { highWaterMark: 1 });
  print('wrap opts', r.readableObjectMode, r.readableHighWaterMark);
  r.on('data', (c) => print('wrapped data', JSON.stringify(c)));
  r.on('close', () => { print('wrapped close'); done(); });
  old.emit('data', { a: 1 });
  old.emit('end');
});

task('pipe backpressure', (done) => {
  const r = new Readable({ read() {} });
  const writes = [];
  const w = new Writable({
    highWaterMark: 2,
    write(chunk, enc, cb) { writes.push(String(chunk)); setTimeout(cb, 1); },
  });
  r.pipe(w);
  print('pipes', r._readableState.pipes.length, r._readableState.pipesCount, r.readableFlowing);
  r.push('aaa'); r.push('bbb'); r.push('ccc'); r.push(null);
  w.on('finish', () => { print('finish', writes.join(), r._readableState.awaitDrainWriters); done(); });
});

task('pipe two dests and unpipe', (done) => {
  const r = new Readable({ read() {} });
  const a = new PassThrough(), b = new PassThrough();
  const seen = [];
  a.on('unpipe', (src, info) => seen.push(`a unpipe ${src === r} ${JSON.stringify(info)}`));
  b.on('unpipe', (src) => seen.push(`b unpipe ${src === r}`));
  r.pipe(a); r.pipe(b);
  print('multi', r._readableState.multiAwaitDrain, r._readableState.awaitDrainWriters instanceof Set);
  r.unpipe(a);
  print('after one', r._readableState.pipes.length, r.readableFlowing);
  r.unpipe(a);
  r.unpipe();
  print('after all', r._readableState.pipes.length, r.isPaused(), seen.join(' | '));
  done();
});

task('unshift encodings', (done) => {
  const r = new Readable({ read() {} });
  r.setEncoding('utf8');
  r.push('world');
  r.unshift('hello ', 'utf8');
  r.unshift(Buffer.from('> '));
  print('unshift', JSON.stringify(r.read()));
  r.push(null);
  r.on('end', () => {
    try { r.unshift('x'); } catch (e) { print('unshift throws', e.code); }
    r.on('error', (e) => { print('unshift after end', e.code); done(); });
    r.unshift('x');
  });
  r.read();
});

task('setEncoding over buffered bytes', (done) => {
  const r = new Readable({ read() {} });
  r.push(Buffer.from([0xe2, 0x82]));
  r.push(Buffer.from([0xac, 0x41]));
  r.setEncoding('utf8');
  print('decoded', JSON.stringify(r.read()), r.readableEncoding, r._readableState.length);
  r.setEncoding('hex');
  r.push(Buffer.from([1, 2]));
  print('hex', r.read());
  done();
});

task('read(n) edge cases', (done) => {
  const r = new Readable({ read() {}, highWaterMark: 4 });
  r.push('abcdefgh');
  print('read 3.7', String(r.read(3.7)), 'read "2"', String(r.read('2')));
  print('big read', r.read(100), r._readableState.highWaterMark);
  r.push(null);
  print('rest', String(r.read(100)));
  try { r.read(2 ** 31); } catch (e) { print('too big', e.code); }
  print('fromList', String(Readable._fromList(0, { length: 0, buffer: [], bufferIndex: 0 })));
  done();
});

task('push errors', (done) => {
  const r = new Readable({ read() {} });
  r.on('error', (e) => { print('push error', e.code); done(); });
  r.push(42);
});

task('asyncDispose', async (done) => {
  const r = new Readable({ read() {} });
  r.on('error', () => {});
  const p = r[Symbol.asyncDispose]();
  print('dispose', p instanceof Promise, r.destroyed);
  try { await p; print('resolved'); } catch (e) { print('rejected', e.name); }
  const r2 = new Readable({ read() {} });
  r2.push(null); r2.resume();
  r2.on('end', async () => { print('dispose ended', await r2[Symbol.asyncDispose]()); done(); });
});

task('readable getters', (done) => {
  const r = new Readable({ read() {} });
  print('fresh', r.readable, r.readableDidRead, r.readableAborted, r.readableHighWaterMark, r.readableLength,
    r.readableObjectMode, r.readableEncoding, r.errored, r.closed, r.destroyed, r.readableEnded);
  r.readable = false;
  print('readable=false', r.readable, r._readableState.readable);
  r.readable = true;
  r.on('error', () => {});
  r.destroy(new Error('e'));
  print('destroyed', r.readable, r.readableAborted, r.errored && r.errored.message, r.destroyed);
  r.on('close', () => { print('closed', r.closed); done(); });
});

task('readable listener cycles', (done) => {
  const r = new Readable({ read() {} });
  const order = [];
  r.on('resume', () => order.push('resume'));
  r.on('pause', () => order.push('pause'));
  const onr = () => { let c; while ((c = r.read()) !== null) order.push(`r:${c}`); };
  r.on('readable', onr);
  r.push('a');
  process.nextTick(() => {
    r.removeListener('readable', onr);
    r.on('data', (c) => order.push(`d:${c}`));
    r.push('b');
    setTimeout(() => {
      r.removeAllListeners('data');
      r.pause();
      print('order', order.join(' '), r.readableFlowing, r._readableState.readableListening);
      done();
    }, 5);
  });
});

task('inspect', (done) => {
  const r = new Readable({ read() {} });
  print(util.inspect(r._readableState));
  const d = new Readable({ read() {}, encoding: 'utf8' });
  d.push('héllo');
  d._readableState.readable = false;
  print(util.inspect(d._readableState, { depth: 0 }));
  print(util.inspect({ s: r._readableState }, { depth: 0 }));
  print(util.inspect(Readable.ReadableState.prototype).length > 0);
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
