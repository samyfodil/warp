// The web stream adapters behind Readable.toWeb and fromWeb, Writable.toWeb and fromWeb, and
// Duplex.toWeb and fromWeb: data both ways against a chain of reactions, backpressure, ends,
// errors, premature closes, zlib failures, cancels and aborts, destroyed and one-sided streams,
// string encodings, writev, the signal option, the options' reads and the argument checks. A web
// sink's promise settles in fewer ticks in warp's web streams (the spec's count) than in node's, so
// no case counts ticks across one.
const { Readable, Writable, Duplex, PassThrough, getDefaultHighWaterMark } = require('stream');
const zlib = require('zlib');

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

function errStr(e) {
  if (e === undefined || e === null) return String(e);
  return `${e.name} ${e.code} ${e.message}` + (e.cause ? ` cause ${e.cause.code}` : '');
}

function codeOf(fn) {
  try {
    fn();
    return 'no throw';
  } catch (err) {
    return `${err.name} ${err.code} ${err.message}`;
  }
}

function bytes(c) {
  if (typeof c === 'string') return `string ${c}`;
  return `${c.constructor.name}[${Array.from(c).join(',')}]`;
}

function events(stream, label, done) {
  stream.on('data', (c) => print(label, 'data', typeof c === 'string' ? c : bytes(c)));
  stream.on('error', (e) => print(label, 'error', errStr(e)));
  stream.on('end', () => print(label, 'end'));
  stream.on('finish', () => print(label, 'finish'));
  stream.on('close', () => { print(label, 'close'); if (done) done(); });
}

function optionReads(fn) {
  const reads = [];
  const opts = new Proxy({}, { get(t, k) { reads.push(String(k)); return undefined; } });
  fn(opts);
  return reads.join(',');
}

task('statics', (done) => {
  for (const [C, n] of [[Readable, 'Readable'], [Writable, 'Writable'], [Duplex, 'Duplex']]) {
    for (const k of ['fromWeb', 'toWeb']) print(n, k, typeof C[k], C[k].length, JSON.stringify(C[k].name));
  }
  done();
});

// Readable.toWeb

task('readable toWeb objects', async (done) => {
  const r = Readable.from(['a', 'b', 'c']);
  const rs = Readable.toWeb(r);
  print('rto', rs.constructor.name, r.isPaused(), r.listenerCount('data'), r.listenerCount('error'));
  const reader = rs.getReader();
  ticks('rto', 8);
  for (;;) {
    const { value, done: d } = await reader.read();
    print('rto read', value, d);
    if (d) break;
  }
  await reader.closed;
  print('rto closed', r.destroyed, r.listenerCount('data'), r.listenerCount('error'));
  done();
});

task('readable toWeb bytes', async (done) => {
  const r = new Readable({ read() {} });
  const rs = Readable.toWeb(r);
  const buf = Buffer.from('hi');
  r.push(buf);
  r.push('yo');
  r.push(new Uint8Array([7, 8]));
  r.push(null);
  const reader = rs.getReader();
  for (;;) {
    const { value, done: d } = await reader.read();
    if (d) break;
    print('rtb', bytes(value), Buffer.isBuffer(value), value.buffer === buf.buffer);
  }
  done();
});

task('readable toWeb backpressure', async (done) => {
  let n = 0;
  const r = new Readable({
    highWaterMark: 2,
    read() {
      n++;
      print('rtp _read', n);
      this.push(n <= 3 ? 'abc' : null);
    },
  });
  const rs = Readable.toWeb(r);
  await after(6);
  print('rtp paused', r.isPaused(), n);
  const reader = rs.getReader();
  const a = await reader.read();
  print('rtp read', bytes(a.value));
  await after(6);
  print('rtp paused', r.isPaused(), n);
  for (;;) {
    const x = await reader.read();
    if (x.done) break;
    print('rtp rest', bytes(x.value));
  }
  done();
});

task('readable toWeb strategy', async (done) => {
  const r = new Readable({ objectMode: true, read() {} });
  Readable.toWeb(r, { strategy: { highWaterMark: 1 } });
  r.push(1);
  await after(3);
  print('rts one', r.isPaused());
  const r2 = new Readable({ objectMode: true, read() {} });
  Readable.toWeb(r2, null);
  r2.push(1);
  r2.push(2);
  await after(3);
  print('rts null options', r2.isPaused());
  const r3 = new Readable({ objectMode: true, highWaterMark: 2, read() {} });
  Readable.toWeb(r3);
  r3.push(1);
  await after(3);
  print('rts count 1', r3.isPaused());
  r3.push(2);
  await after(3);
  print('rts count 2', r3.isPaused());
  done();
});

task('readable toWeb error', async (done) => {
  const r = new Readable({ read() {} });
  const rs = Readable.toWeb(r);
  const reader = rs.getReader();
  reader.closed.catch((e) => print('rte closed', errStr(e)));
  ticks('rte', 6);
  r.destroy(new Error('boom'));
  try {
    await reader.read();
  } catch (e) {
    print('rte read', errStr(e));
  }
  print('rte listeners', r.listenerCount('error'));
  done();
});

task('readable toWeb premature close', async (done) => {
  const r = new Readable({ read() {} });
  const rs = Readable.toWeb(r);
  const reader = rs.getReader();
  r.destroy();
  try {
    await reader.read();
  } catch (e) {
    print('rtc', e.name, e.code, e.message, e.cause && e.cause.code);
  }
  done();
});

task('readable toWeb zlib failure', async (done) => {
  const g = zlib.createGunzip();
  const rs = Readable.toWeb(g);
  g.end(Buffer.from('not gzip data'));
  try {
    for await (const c of rs) print('rtz chunk', c.length);
  } catch (e) {
    print('rtz', e.name, e.code, JSON.stringify(e.message), e.cause && e.cause.code, e instanceof TypeError);
  }
  done();
});

task('readable toWeb cancel', async (done) => {
  const r = new Readable({
    read() {},
    destroy(err, cb) { print('rtx destroy', errStr(err)); cb(err); },
  });
  r.on('error', (e) => print('rtx error', errStr(e)));
  r.on('close', () => print('rtx close'));
  const rs = Readable.toWeb(r);
  r.push('x');
  const reader = rs.getReader();
  print('rtx read', bytes((await reader.read()).value));
  await reader.cancel(new Error('enough'));
  print('rtx cancelled');
  await after(4);
  const r2 = new Readable({ read() {} });
  r2.on('close', () => print('rtx2 close', r2.destroyed));
  const rs2 = Readable.toWeb(r2);
  await rs2.cancel();
  print('rtx2 cancelled');
  await after(4);
  done();
});

task('readable toWeb destroyed', async (done) => {
  const r = new Readable({ read() {} });
  r.destroy();
  const rs = Readable.toWeb(r);
  print('rtd', JSON.stringify(await rs.getReader().read()));
  const d = new Duplex({ readable: false, write(c, e, cb) { cb(); } });
  const rs2 = Readable.toWeb(d);
  print('rtd not readable', JSON.stringify(await rs2.getReader().read()));
  const ended = new Readable({ read() {} });
  ended.push(null);
  ended.resume();
  await after(4);
  print('rtd ended', ended.readableEnded);
  print('rtd ended web', JSON.stringify(await Readable.toWeb(ended).getReader().read()));
  done();
});

task('readable toWeb args', (done) => {
  print('{}', codeOf(() => Readable.toWeb({})));
  print('null', codeOf(() => Readable.toWeb(null)));
  print('number', codeOf(() => Readable.toWeb(5)));
  print('state null', codeOf(() => Readable.toWeb({ _readableState: null })));
  print('state object', codeOf(() => Readable.toWeb({ _readableState: {} })));
  done();
});

// Readable.fromWeb

task('readable fromWeb', (done) => {
  const rs = new ReadableStream({ start(c) { c.enqueue('a'); c.enqueue('b'); c.close(); } });
  const r = Readable.fromWeb(rs, { objectMode: true });
  print('rfw', r.readableObjectMode, r.readableHighWaterMark, r._read.name, r._read.length, r._destroy.name,
    r._destroy.length, rs.locked);
  events(r, 'rfw', done);
  ticks('rfw', 10);
});

task('readable fromWeb bytes', (done) => {
  const enc = new TextEncoder();
  const rs = new ReadableStream({
    start(c) {
      c.enqueue(enc.encode('hé'));
      c.enqueue(enc.encode('llo'));
      c.close();
    },
  });
  const r = Readable.fromWeb(rs, { encoding: 'utf8', highWaterMark: 3 });
  print('rfb', r.readableEncoding, r.readableHighWaterMark);
  events(r, 'rfb', done);
});

task('readable fromWeb buffers', (done) => {
  const rs = new ReadableStream({ start(c) { c.enqueue(new Uint8Array([1, 2])); c.enqueue('str'); c.close(); } });
  const r = Readable.fromWeb(rs);
  events(r, 'rfbuf', done);
});

task('readable fromWeb error', (done) => {
  let ctl;
  const rs = new ReadableStream({ start(c) { ctl = c; } });
  const r = Readable.fromWeb(rs, { objectMode: true });
  events(r, 'rfe', done);
  ctl.enqueue('x');
  after(3).then(() => ctl.error(new Error('web boom')));
});

task('readable fromWeb destroy', (done) => {
  let n = 0;
  const rs = new ReadableStream({
    pull(c) { c.enqueue('p' + ++n); },
    cancel(reason) { print('rfd cancel', errStr(reason)); },
  }, { highWaterMark: 0 });
  const r = Readable.fromWeb(rs, { objectMode: true });
  r.on('error', (e) => print('rfd error', errStr(e)));
  r.on('close', () => { print('rfd close'); done(); });
  r.once('data', (c) => {
    print('rfd data', c);
    r.destroy(new Error('stop'));
  });
});

task('readable fromWeb destroy plain', (done) => {
  const rs = new ReadableStream({ cancel(reason) { print('rfp cancel', reason); } });
  const r = Readable.fromWeb(rs);
  r.on('close', () => { print('rfp close'); done(); });
  r.destroy();
  ticks('rfp', 4);
});

task('readable fromWeb destroy closed', (done) => {
  const rs = new ReadableStream({ start(c) { c.close(); }, cancel() { print('rfc cancel'); } });
  const r = Readable.fromWeb(rs);
  after(3).then(() => {
    r.on('close', () => { print('rfc close'); done(); });
    r.destroy();
    ticks('rfc', 3);
  });
});

task('readable fromWeb signal', (done) => {
  const ac = new AbortController();
  const rs = new ReadableStream({ cancel(reason) { print('rfs cancel', reason.name); } });
  const r = Readable.fromWeb(rs, { signal: ac.signal });
  r.on('error', (e) => print('rfs error', e.name, e.code));
  r.on('close', () => { print('rfs close'); done(); });
  ac.abort();
});

task('readable fromWeb args', (done) => {
  print('not a stream', codeOf(() => Readable.fromWeb({})));
  print('options', codeOf(() => Readable.fromWeb(new ReadableStream(), 5)));
  print('options null', codeOf(() => Readable.fromWeb(new ReadableStream(), null)));
  print('encoding', codeOf(() => Readable.fromWeb(new ReadableStream(), { encoding: 'nope' })));
  print('objectMode', codeOf(() => Readable.fromWeb(new ReadableStream(), { objectMode: 1 })));
  const locked = new ReadableStream();
  locked.getReader();
  print('locked', codeOf(() => Readable.fromWeb(locked)));
  print('option reads', optionReads((o) => Readable.fromWeb(new ReadableStream(), o).destroy()));
  done();
});

// Writable.toWeb

task('writable toWeb', async (done) => {
  const w = new Writable({
    highWaterMark: 3,
    write(c, e, cb) {
      print('wtw write', String(c), w.writableNeedDrain);
      after(2).then(() => cb());
    },
  });
  w.on('drain', () => print('wtw drain'));
  w.on('finish', () => print('wtw finish'));
  w.on('close', () => print('wtw close'));
  const ws = Writable.toWeb(w);
  const writer = ws.getWriter();
  print('wtw desired', writer.desiredSize, w.listenerCount('drain'));
  const ps = ['ab', 'cd', 'ef'].map((s) => writer.write(Buffer.from(s)).then(() => print('wtw written', s)));
  print('wtw desired', writer.desiredSize);
  await Promise.all(ps);
  await writer.close();
  print('wtw closed', w.writableFinished, w.listenerCount('drain'), w.listenerCount('error'));
  done();
});

task('writable toWeb object mode', async (done) => {
  const w = new Writable({ objectMode: true, highWaterMark: 2, write(c, e, cb) { print('wto write', c); cb(); } });
  const writer = Writable.toWeb(w).getWriter();
  print('wto desired', writer.desiredSize);
  writer.write({ a: 1 });
  print('wto desired', writer.desiredSize);
  await writer.close();
  print('wto closed');
  done();
});

task('writable toWeb abort', async (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  w.on('error', (e) => print('wta error', errStr(e)));
  w.on('close', () => print('wta close'));
  const ws = Writable.toWeb(w);
  ticks('wta', 4);
  await ws.abort(new Error('nope'));
  print('wta aborted', w.destroyed);
  await after(4);
  done();
});

task('writable toWeb error', async (done) => {
  const w = new Writable({ write(c, e, cb) { cb(new Error('bad write')); } });
  w.on('error', (e) => print('wte error', errStr(e)));
  const ws = Writable.toWeb(w);
  const writer = ws.getWriter();
  writer.closed.catch((e) => print('wte closed', errStr(e)));
  try {
    await writer.write('x');
    print('wte written');
  } catch (e) {
    print('wte write', errStr(e));
  }
  await after(4);
  try {
    await writer.write('y');
  } catch (e) {
    print('wte write2', errStr(e));
  }
  done();
});

task('writable toWeb premature close', async (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  const writer = Writable.toWeb(w).getWriter();
  w.destroy();
  try {
    await writer.closed;
  } catch (e) {
    print('wtp', e.name, e.code, e.message, e.cause && e.cause.code);
  }
  done();
});

task('writable toWeb ended elsewhere', async (done) => {
  const w = new Writable({ write(c, e, cb) { cb(); } });
  const writer = Writable.toWeb(w).getWriter();
  w.end();
  try {
    await writer.closed;
  } catch (e) {
    print('wtx', e.name, e.code, e.message, e.cause);
  }
  done();
});

task('writable toWeb close error', async (done) => {
  const w = new Writable({
    write(c, e, cb) { cb(); },
    final(cb) { after(1).then(() => cb(new Error('final failed'))); },
  });
  w.on('error', (e) => print('wtc error', errStr(e)));
  const ws = Writable.toWeb(w);
  try {
    await ws.close();
  } catch (e) {
    print('wtc close', errStr(e));
  }
  done();
});

task('writable toWeb backpressure', async (done) => {
  const cbs = [];
  const w = new Writable({
    highWaterMark: 2,
    write(c, e, cb) {
      print('wtb write', String(c));
      cbs.push(cb);
    },
  });
  w.on('drain', () => print('wtb drain'));
  const writer = Writable.toWeb(w).getWriter();
  let all = false;
  const ps = ['aaa', 'b', 'c'].map((s) => writer.write(s).then(() => print('wtb written', s)));
  Promise.all(ps).then(() => {
    all = true;
    print('wtb all written');
    done();
  });
  await after(4);
  print('wtb need drain', w.writableNeedDrain, writer.desiredSize);
  const pump = () => {
    const cb = cbs.shift();
    if (cb) {
      print('wtb cb');
      cb();
    }
    if (!all) setImmediate(pump);
  };
  setImmediate(pump);
});

task('writable toWeb destroyed', async (done) => {
  const w = new Writable();
  w.destroy();
  const writer = Writable.toWeb(w).getWriter();
  try {
    await writer.write('x');
  } catch (e) {
    print('wtd write', e.name, e.code, e.message);
  }
  const d = new Duplex({ writable: false, read() {} });
  const writer2 = Writable.toWeb(d).getWriter();
  print('wtd not writable', await writer2.closed);
  done();
});

task('writable toWeb args', (done) => {
  print('{}', codeOf(() => Writable.toWeb({})));
  print('null', codeOf(() => Writable.toWeb(null)));
  print('write only', codeOf(() => Writable.toWeb({ write() {} })));
  print('fake', codeOf(() => Writable.toWeb({ write() {}, on() {} })));
  done();
});

// Writable.fromWeb

task('writable fromWeb', (done) => {
  const ws = new WritableStream({ write(c) { print('wfw sink', bytes(c)); } });
  const w = Writable.fromWeb(ws);
  print('wfw', w.writableObjectMode, w.writableHighWaterMark === getDefaultHighWaterMark(false), w._write.name, w._write.length, w._writev.name,
    w._writev.length, w._final.name, w._final.length, w._destroy.name, w._destroy.length, ws.locked);
  events(w, 'wfw', done);
  w.write('hé');
  w.write('6869', 'hex');
  w.write(Buffer.from('buf'));
  w.end('z', 'latin1');
});

task('writable fromWeb strings', (done) => {
  const ws = new WritableStream({ write(c) { print('wfs sink', bytes(c)); } });
  const w = Writable.fromWeb(ws);
  w._write('dé', 'utf8', (err) => print('wfs utf8 cb', err));
  w._write('aGk=', 'base64', (err) => print('wfs base64 cb', err));
  print('wfs buffer', codeOf(() => w._write('x', 'buffer', (err) => print('wfs buffer cb', err))));
  const w2 = Writable.fromWeb(new WritableStream({ write(c) { print('wfs2 sink', bytes(c)); } }), { decodeStrings: false });
  w2.write('raw');
  w2.end();
  const w3 = Writable.fromWeb(new WritableStream({ write(c) { print('wfs3 sink', bytes(c)); } }), { objectMode: true });
  w3.write('obj');
  w3.end();
  after(10).then(done);
});

task('writable fromWeb writev', (done) => {
  const ws = new WritableStream({ write(c) { print('wfv sink', String(c)); } });
  const w = Writable.fromWeb(ws, { objectMode: true });
  events(w, 'wfv', done);
  w.cork();
  w.write('a', () => print('wfv cb a'));
  w.write('b', () => print('wfv cb b'));
  w.write('c', () => print('wfv cb c'));
  process.nextTick(() => {
    w.uncork();
    ticks('wfv', 10);
    w.end();
  });
});

task('writable fromWeb ticks', (done) => {
  const ws = new WritableStream({ write(c) { print('wft sink', String(c)); }, close() { print('wft sink close'); } });
  const w = Writable.fromWeb(ws, { decodeStrings: false });
  events(w, 'wft', done);
  w.write('one', () => print('wft cb one'));
  w.end('two', () => print('wft end cb'));
  ticks('wft', 16);
});

task('writable fromWeb destroy error', (done) => {
  const ws = new WritableStream({ abort(r) { print('wfd sink abort', errStr(r)); } });
  const w = Writable.fromWeb(ws);
  events(w, 'wfd', done);
  w.destroy(new Error('kill'));
  ticks('wfd', 6);
});

task('writable fromWeb destroy', (done) => {
  const ws = new WritableStream({ close() { print('wfn sink close'); } });
  const w = Writable.fromWeb(ws);
  events(w, 'wfn', done);
  w.destroy();
  ticks('wfn', 6);
});

task('writable fromWeb destroy after finish', (done) => {
  const ws = new WritableStream({ close() { print('wff sink close'); } });
  const w = Writable.fromWeb(ws);
  events(w, 'wff', done);
  w.end();
});

task('writable fromWeb web error', (done) => {
  let ctl;
  const ws = new WritableStream({ start(c) { ctl = c; } });
  const w = Writable.fromWeb(ws);
  events(w, 'wfe', done);
  after(1).then(() => ctl.error(new Error('web broke')));
});

task('writable fromWeb write rejected', (done) => {
  const ws = new WritableStream({ write() { throw new Error('sink threw'); } });
  const w = Writable.fromWeb(ws);
  events(w, 'wfr', done);
  w.write('x', (err) => print('wfr cb', errStr(err)));
});

task('writable fromWeb backpressure', (done) => {
  const release = [];
  let finished = false;
  const ws = new WritableStream({
    write(c) {
      print('wfb sink', String(c));
      return new Promise((resolve) => release.push(resolve));
    },
  }, { highWaterMark: 1 });
  const w = Writable.fromWeb(ws, { objectMode: true, highWaterMark: 2 });
  events(w, 'wfb', done);
  w.on('finish', () => { finished = true; });
  print('wfb write', w.write('a'), w.write('b'), w.write('c'));
  const pump = () => {
    const resolve = release.shift();
    if (resolve) {
      print('wfb release');
      resolve();
    }
    if (!finished) setImmediate(pump);
  };
  setImmediate(pump);
  w.end();
});

task('writable fromWeb signal', (done) => {
  const ac = new AbortController();
  const ws = new WritableStream({ abort(r) { print('wfsig abort', r.name); } });
  const w = Writable.fromWeb(ws, { signal: ac.signal });
  w.on('error', (e) => print('wfsig error', e.name, e.code));
  w.on('close', () => { print('wfsig close'); done(); });
  ac.abort();
});

task('writable fromWeb args', (done) => {
  print('not a stream', codeOf(() => Writable.fromWeb({})));
  print('options null', codeOf(() => Writable.fromWeb(new WritableStream(), null)));
  print('objectMode', codeOf(() => Writable.fromWeb(new WritableStream(), { objectMode: 'yes' })));
  print('decodeStrings', codeOf(() => Writable.fromWeb(new WritableStream(), { decodeStrings: 0 })));
  const locked = new WritableStream();
  locked.getWriter();
  print('locked', codeOf(() => Writable.fromWeb(locked)));
  print('option reads', optionReads((o) => Writable.fromWeb(new WritableStream(), o).destroy()));
  done();
});

// Duplex.toWeb

task('duplex toWeb', async (done) => {
  const p = new PassThrough();
  const pair = Duplex.toWeb(p);
  print('dtw keys', Object.keys(pair).join(','), pair.readable.constructor.name, pair.writable.constructor.name,
    Object.getPrototypeOf(pair) === Object.prototype);
  const writer = pair.writable.getWriter();
  const reader = pair.readable.getReader();
  writer.write(Buffer.from('ping'));
  writer.write('pong');
  const closed = writer.close();
  const chunks = [];
  for (;;) {
    const r = await reader.read();
    if (r.done) break;
    chunks.push(bytes(r.value));
  }
  await closed;
  print('dtw read', chunks.join(' '));
  print('dtw done', p.destroyed);
  done();
});

task('duplex toWeb object mode', async (done) => {
  const p = new PassThrough({ objectMode: true });
  const pair = Duplex.toWeb(p);
  const writer = pair.writable.getWriter();
  print('dto desired', writer.desiredSize);
  writer.write({ n: 1 });
  writer.close();
  for await (const v of pair.readable) print('dto read', JSON.stringify(v));
  done();
});

task('duplex toWeb destroyed', async (done) => {
  const p = new PassThrough();
  p.destroy();
  const pair = Duplex.toWeb(p);
  print('dtd keys', Object.keys(pair).join(','));
  print('dtd read', JSON.stringify(await pair.readable.getReader().read()));
  print('dtd writable closed', await pair.writable.getWriter().closed);
  const nw = new Duplex({ writable: false, read() { this.push('r'); this.push(null); } });
  const pair2 = Duplex.toWeb(nw);
  print('dtd not writable', Object.keys(pair2).join(','), await pair2.writable.getWriter().closed);
  for await (const c of pair2.readable) print('dtd nw read', bytes(c));
  const nr = new Duplex({ readable: false, write(c, e, cb) { print('dtd nr write', String(c)); cb(); } });
  const pair3 = Duplex.toWeb(nr);
  print('dtd not readable', JSON.stringify(await pair3.readable.getReader().read()));
  await pair3.writable.getWriter().write(Buffer.from('w'));
  print('dtd nr written');
  done();
});

task('duplex toWeb args', (done) => {
  print('readable', codeOf(() => Duplex.toWeb(new Readable())));
  print('writable', codeOf(() => Duplex.toWeb(new Writable())));
  print('undefined', codeOf(() => Duplex.toWeb()));
  print('fake', codeOf(() => Duplex.toWeb({ _readableState: {}, _writableState: {} })));
  done();
});

// Duplex.fromWeb

task('duplex fromWeb', (done) => {
  const ts = new TransformStream({ transform(c, ctl) { ctl.enqueue(String(c).toUpperCase()); } });
  const d = Duplex.fromWeb(ts, { objectMode: true });
  print('dfw', d.constructor.name, d.allowHalfOpen, d.readableObjectMode, d.writableObjectMode, d._write.name,
    d._writev.name, d._final.name, d._read.name, d._destroy.name);
  events(d, 'dfw', done);
  d.write('a');
  d.write('b');
  d.end('c');
  ticks('dfw', 12);
});

task('duplex fromWeb bytes', (done) => {
  const ts = new TransformStream();
  const d = Duplex.fromWeb(ts, { encoding: 'utf8' });
  print('dfb', d.readableEncoding, d.writableObjectMode);
  events(d, 'dfb', done);
  d._write('hé', 'utf8', () => print('dfb direct cb'));
  d._write('aGk=', 'base64', () => print('dfb base64 cb'));
  d.end('!');
});

task('duplex fromWeb half open', (done) => {
  const rs = new ReadableStream({ start(c) { c.enqueue('only'); c.close(); } });
  const ws = new WritableStream({ write(c) { print('dfh sink', String(c)); } });
  const d = Duplex.fromWeb({ readable: rs, writable: ws }, { allowHalfOpen: true, objectMode: true });
  print('dfh', d.allowHalfOpen);
  events(d, 'dfh', done);
  d.on('end', () => after(3).then(() => d.end('late')));
});

task('duplex fromWeb writev', (done) => {
  const ws = new WritableStream({ write(c) { print('dfv sink', String(c)); } });
  const d = Duplex.fromWeb({ readable: new ReadableStream({ start(c) { c.close(); } }), writable: ws }, { objectMode: true });
  events(d, 'dfv', done);
  d.cork();
  d.write('x');
  d.write('y');
  process.nextTick(() => {
    d.uncork();
    d.end();
  });
  d.resume();
});

task('duplex fromWeb destroy', (done) => {
  const rs = new ReadableStream({ cancel(r) { print('dfd cancel', errStr(r)); } });
  const ws = new WritableStream({ abort(r) { print('dfd abort', errStr(r)); } });
  const d = Duplex.fromWeb({ readable: rs, writable: ws });
  events(d, 'dfd', done);
  d.destroy(new Error('zap'));
  ticks('dfd', 6);
});

task('duplex fromWeb destroy plain', (done) => {
  const rs = new ReadableStream({ cancel(r) { print('dfp cancel', r); } });
  const ws = new WritableStream({ abort(r) { print('dfp abort', r); } });
  const d = Duplex.fromWeb({ readable: rs, writable: ws });
  events(d, 'dfp', done);
  d.destroy();
});

task('duplex fromWeb readable error', (done) => {
  let ctl;
  const rs = new ReadableStream({ start(c) { ctl = c; } });
  const ws = new WritableStream({ abort(r) { print('dfe abort', errStr(r)); } });
  const d = Duplex.fromWeb({ readable: rs, writable: ws });
  events(d, 'dfe', done);
  d.resume();
  after(2).then(() => ctl.error(new Error('read side')));
});

task('duplex fromWeb writable error', (done) => {
  let ctl;
  const ws = new WritableStream({ start(c) { ctl = c; } });
  const rs = new ReadableStream({ cancel(r) { print('dfwe cancel', errStr(r)); } });
  const d = Duplex.fromWeb({ readable: rs, writable: ws });
  events(d, 'dfwe', done);
  after(2).then(() => ctl.error(new Error('write side')));
});

task('duplex fromWeb write rejected', (done) => {
  const ws = new WritableStream({ write() { throw new Error('nope'); } });
  const d = Duplex.fromWeb({ readable: new ReadableStream(), writable: ws });
  events(d, 'dfr', done);
  d.write('x', (err) => print('dfr cb', errStr(err)));
});

task('duplex fromWeb args', (done) => {
  print('none', codeOf(() => Duplex.fromWeb()));
  print('pair', codeOf(() => Duplex.fromWeb(5)));
  print('pair null', codeOf(() => Duplex.fromWeb(null)));
  print('readable', codeOf(() => Duplex.fromWeb({ readable: {}, writable: new WritableStream() })));
  print('writable', codeOf(() => Duplex.fromWeb({ readable: new ReadableStream(), writable: {} })));
  print('options', codeOf(() => Duplex.fromWeb(new TransformStream(), 'x')));
  print('encoding', codeOf(() => Duplex.fromWeb(new TransformStream(), { encoding: 'bad' })));
  print('objectMode', codeOf(() => Duplex.fromWeb(new TransformStream(), { objectMode: null })));
  const reads = [];
  const pair = new Proxy({ readable: new ReadableStream(), writable: new WritableStream() }, {
    get(t, k) { reads.push(String(k)); return t[k]; },
  });
  Duplex.fromWeb(pair).destroy();
  print('pair reads', reads.join(','));
  print('option reads', optionReads((o) => Duplex.fromWeb(new TransformStream(), o).destroy()));
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
