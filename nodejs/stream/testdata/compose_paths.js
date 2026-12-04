// compose's and Duplex.from's paths: compose's argument checks, two transforms against a chain of
// reactions, backpressure on the head, a readable-only, a writable-only and a closed compose,
// destroy before the end with and without an error, an error inside, function stages, web streams
// at either end; Duplex.from of every kind of body (streams, async generator functions, async
// functions, a blob, web streams, iterables, pairs of node and of web streams, promises and
// thenables), how often it reads a pair's properties, and the Duplexify class.
const { Readable, Writable, Duplex, Transform, PassThrough, Stream, compose } = require('stream');
const EventEmitter = require('events');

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

function codeOf(fn) {
  try {
    fn();
    return 'no throw';
  } catch (err) {
    return `${err.name} ${err.code}`;
  }
}

function events(stream, label, done) {
  const got = [];
  stream.on('data', (c) => { got.push(String(c)); print(label, 'data', String(c)); });
  stream.on('error', (e) => print(label, 'error', e.name, e.code, e.message));
  stream.on('end', () => print(label, 'end', got.join(',')));
  stream.on('finish', () => print(label, 'finish'));
  stream.on('close', () => { print(label, 'close'); if (done) done(); });
}

function upper() {
  return new Transform({ transform(c, e, cb) { cb(null, String(c).toUpperCase()); } });
}

function sink(label) {
  return new Writable({ write(c, e, cb) { print(label, 'write', String(c)); cb(); } });
}

task('compose args', (done) => {
  print('none', codeOf(() => compose()));
  print('writable first', codeOf(() => compose(sink('x'), new PassThrough())));
  print('readable last', codeOf(() => compose(new PassThrough(), new Readable({ read() {} }))));
  print('not a stream', codeOf(() => compose(new PassThrough(), 5, new PassThrough())));
  const p = new PassThrough();
  print('one duplex', compose(p) === p);
  const one = compose(new Readable({ read() {} }));
  print('one readable', one.constructor.name, one.readable, one.writable);
  done();
});

task('compose transforms', (done) => {
  const d = compose(upper(), new Transform({ transform(c, e, cb) { cb(null, c + '!'); } }));
  print('flags', d.readable, d.writable, d.readableObjectMode, d.writableObjectMode, d.constructor.name);
  events(d, 'tt', done);
  d.write('a');
  d.write('b');
  d.end('c');
  ticks('tt', 12);
});

task('compose object mode', (done) => {
  const d = compose(new PassThrough({ objectMode: true }), new PassThrough({ readableObjectMode: true }));
  print('modes', d.readableObjectMode, d.writableObjectMode);
  events(d, 'om', done);
  d.end('z');
});

task('compose drain', (done) => {
  const slow = new Transform({
    highWaterMark: 1,
    transform(c, e, cb) { after(3).then(() => cb(null, c)); },
  });
  const d = compose(slow, new PassThrough({ highWaterMark: 1 }));
  events(d, 'drain', done);
  for (const x of ['1', '2', '3', '4']) print('drain write', x, d.write(x));
  d.on('drain', () => print('drain', 'drain'));
  d.end();
  ticks('drain', 10);
});

task('compose readable only', (done) => {
  const d = compose(Readable.from(['x', 'y']), new PassThrough());
  print('ro flags', d.readable, d.writable);
  events(d, 'ro', done);
  ticks('ro', 8);
});

task('compose writable only', (done) => {
  const d = compose(new PassThrough(), sink('wo'));
  print('wo flags', d.readable, d.writable);
  events(d, 'wo', done);
  d.write('q');
  d.end('r');
  ticks('wo', 10);
});

task('compose closed', (done) => {
  const d = compose(Readable.from(['z']), sink('cl'));
  print('cl flags', d.readable, d.writable);
  events(d, 'cl', done);
  ticks('cl', 8);
});

task('compose destroy', (done) => {
  const a = new PassThrough();
  const b = new PassThrough();
  const d = compose(a, b);
  events(d, 'cd', () => {
    print('cd inner', a.destroyed, b.destroyed);
    done();
  });
  d.write('w');
  d.destroy();
  ticks('cd', 6);
});

task('compose destroy error', (done) => {
  const d = compose(new PassThrough(), new PassThrough());
  events(d, 'ce', done);
  d.destroy(new Error('boom'));
});

task('compose destroy after finish', (done) => {
  const d = compose(new PassThrough(), sink('cf'));
  events(d, 'cf', done);
  d.end('last');
});

task('compose inner error', (done) => {
  const bad = new Transform({ transform(c, e, cb) { cb(new Error('bad')); } });
  const d = compose(new PassThrough(), bad);
  events(d, 'ci', done);
  d.write('e');
  ticks('ci', 6);
});

task('compose functions', (done) => {
  const d = compose(
    async function* (source) { for await (const c of source) yield String(c) + '1'; },
    async function* (source) { for await (const c of source) yield c + '2'; },
  );
  print('fn flags', d.readable, d.writable, d.readableObjectMode, d.writableObjectMode);
  events(d, 'fn', done);
  d.write('a');
  d.write('b');
  d.end();
  ticks('fn', 16);
});

task('compose function sink', (done) => {
  const d = compose(new PassThrough(), async function (source) {
    for await (const c of source) print('fs got', String(c));
  });
  print('fs flags', d.readable, d.writable);
  events(d, 'fs', done);
  d.write('m');
  d.end('n');
});

task('compose web head', (done) => {
  const ts = new TransformStream({ transform(c, ctl) { ctl.enqueue(String(c).toUpperCase()); } });
  const d = compose(ts, new PassThrough());
  print('wh flags', d.readable, d.writable);
  events(d, 'wh', done);
  d.write('h');
  d.end('i');
});

task('compose web tail', (done) => {
  const ts = new TransformStream({ transform(c, ctl) { ctl.enqueue(String(c) + '?'); } });
  const d = compose(new PassThrough(), ts);
  print('wt flags', d.readable, d.writable);
  events(d, 'wt', done);
  d.write('j');
  d.end('k');
});

task('compose web readable', (done) => {
  const rs = new ReadableStream({ start(c) { c.enqueue('r1'); c.enqueue('r2'); c.close(); } });
  const d = compose(rs, new PassThrough());
  print('wr flags', d.readable, d.writable);
  events(d, 'wr', done);
});

task('compose web writable', (done) => {
  const ws = new WritableStream({ write(c) { print('ww sink', String(c)); } });
  const d = compose(new PassThrough(), ws);
  print('ww flags', d.readable, d.writable);
  events(d, 'ww', done);
  d.write('s');
  d.end('t');
});

task('from streams', (done) => {
  const dup = new PassThrough();
  print('duplex same', Duplex.from(dup) === dup);
  const r = Duplex.from(Readable.from(['f1', 'f2']));
  print('readable', r.constructor.name, r.readable, r.writable, r.readableObjectMode);
  events(r, 'fr', () => {
    const w = Duplex.from(sink('fw'));
    print('writable', w.readable, w.writable);
    events(w, 'fw', () => {
      const s = Duplex.from(new Stream());
      print('stream', s.readable, s.writable);
      done();
    });
    w.end('fw1');
  });
});

task('from generator function', (done) => {
  const d = Duplex.from(async function* (source, opts) {
    print('gen opts', typeof opts.signal, opts.signal.aborted);
    for await (const c of source) {
      print('gen got', String(c));
      yield String(c) + '+';
    }
    print('gen end');
  });
  events(d, 'gf', done);
  d.write('w1', () => print('gf', 'w1 cb'));
  d.write('w2', () => print('gf', 'w2 cb'));
  d.end();
  ticks('gf', 14);
});

task('from function returning a stream', (done) => {
  const inner = new PassThrough();
  print('fn stream', Duplex.from(() => inner) === inner);
  print('fn number', codeOf(() => Duplex.from(() => 5)));
  try {
    Duplex.from(() => 5);
  } catch (err) {
    print('fn number message', err.message);
  }
  done();
});

task('from async function', (done) => {
  const d = Duplex.from(async (source) => {
    for await (const c of source) print('af got', String(c));
  });
  print('af flags', d.readable, d.writable, d.writableObjectMode);
  events(d, 'af', done);
  d.write('a1');
  d.end('a2');
  ticks('af', 12);
});

task('from async function value', (done) => {
  const d = Duplex.from(async (source) => {
    for await (const c of source) print('av got', String(c));
    return 'x';
  });
  events(d, 'av', done);
  d.end('v');
});

task('from async function throws', (done) => {
  const d = Duplex.from(async () => { throw new Error('fn fail'); });
  events(d, 'at', done);
});

task('from async function aborted', (done) => {
  const d = Duplex.from(async (source, { signal }) => {
    signal.addEventListener('abort', () => print('ab', 'abort event', signal.reason?.name));
    try {
      for await (const c of source) print('ab got', String(c));
    } catch (err) {
      print('ab caught', err.name, err.code, err.cause?.name);
    }
  });
  events(d, 'ab', () => after(4).then(done));
  d.write('1');
  d.destroy();
});

task('from blob', (done) => {
  const d = Duplex.from(new Blob(['blob data']));
  print('blob flags', d.readable, d.writable);
  d.on('data', (c) => print('blob data', c.constructor.name, Buffer.from(c).toString()));
  d.on('end', () => print('blob end'));
  d.on('close', done);
});

task('from web streams', (done) => {
  const r = Duplex.from(new ReadableStream({ start(c) { c.enqueue('wr1'); c.close(); } }));
  print('web readable', r.readable, r.writable);
  events(r, 'fwr', () => {
    const w = Duplex.from(new WritableStream({ write(c) { print('fww sink', String(c)); } }));
    print('web writable', w.readable, w.writable);
    events(w, 'fww', done);
    w.end('fww1');
  });
});

task('from iterables', (done) => {
  const a = Duplex.from(['i1', 'i2']);
  print('array flags', a.readable, a.writable, a.readableObjectMode);
  events(a, 'arr', () => {
    events(Duplex.from('str'), 'str', done);
  });
});

task('from pairs', (done) => {
  const r = Readable.from(['n1']);
  const node = Duplex.from({ readable: r, writable: sink('pn') });
  print('node pair', node.readable, node.writable);
  events(node, 'pn', () => {
    const gen = Duplex.from({ readable: (async function* () { yield 'g1'; })() });
    print('gen pair', gen.readable, gen.writable);
    events(gen, 'pg', () => {
      const empty = Duplex.from({ readable: null });
      print('null pair', empty.readable, empty.writable);
      done();
    });
  });
  node.end('pn1');
});

task('from pair reads', (done) => {
  const n = { r: 0, w: 0 };
  const r = new Readable({ read() {} });
  const w = sink('pr');
  const made = [];
  made.push(Duplex.from({ get readable() { n.r++; return r; }, get writable() { n.w++; return w; } }));
  print('node pair reads', n.r, n.w);
  const m = { r: 0, w: 0 };
  made.push(Duplex.from({ get readable() { m.r++; return ['x']; }, get writable() { m.w++; return undefined; } }));
  print('iterable pair reads', m.r, m.w);
  let open = made.length;
  for (const d of made) {
    d.on('error', (e) => print('pair reads error', e.code));
    d.on('close', () => { if (--open === 0) done(); });
    d.destroy();
  }
});

task('from web pair', (done) => {
  const web = Duplex.from({
    readable: new ReadableStream({ start(c) { c.enqueue('p1'); c.close(); } }),
    writable: new WritableStream({ write(c) { print('pw sink', String(c)); } }),
  });
  print('web pair', web.constructor.name, web.readable, web.writable);
  events(web, 'pw', done);
  web.end('pw1');
});

task('web pair reads', (done) => {
  const k = { r: 0, w: 0 };
  const rs = new ReadableStream();
  const ws = new WritableStream();
  const d = Duplex.from({ get readable() { k.r++; return rs; }, get writable() { k.w++; return ws; } });
  print('web pair reads', k.r, k.w);
  d.on('error', (e) => print('web pair reads error', e.code));
  d.on('close', done);
  d.destroy();
});

task('from promises', (done) => {
  const a = Duplex.from(Promise.resolve('pv'));
  print('promise flags', a.readable, a.writable, a.readableObjectMode);
  events(a, 'pa', () => {
    events(Duplex.from(Promise.resolve(null)), 'pnull', () => {
      events(Duplex.from(Promise.reject(new Error('pr'))), 'prej', done);
    });
  });
  ticks('pa', 6);
});

task('from thenables', (done) => {
  try {
    Duplex.from({ then(ok) { ok('sync'); } });
  } catch (err) {
    print('sync thenable', err.name, err.message);
  }
  const d = Duplex.from({ then(ok, fail) { after(2).then(() => fail(new Error('late'))); } });
  events(d, 'th', done);
});

task('from invalid', (done) => {
  print('number', codeOf(() => Duplex.from(5)));
  try {
    Duplex.from(5);
  } catch (err) {
    print('number message', err.message);
  }
  print('null', codeOf(() => Duplex.from(null)));
  done();
});

task('from legacy stream', (done) => {
  const old = new EventEmitter();
  old.pipe = function () {};
  old.pause = function () {};
  old.resume = function () {};
  const d = Duplex.from(old);
  print('legacy flags', d.readable, d.writable);
  events(d, 'lg', done);
  old.emit('data', 'od');
  old.emit('end');
});

task('Duplexify', (done) => {
  const d = Duplex.from(['x']);
  const C = d.constructor;
  print('class', C.name, C.length, Object.getPrototypeOf(C) === Duplex, d instanceof Duplex);
  print('own', Object.getOwnPropertyNames(C).sort().join());
  const desc = Object.getOwnPropertyDescriptor(C, 'prototype');
  print('prototype', desc.writable, desc.enumerable, desc.configurable);
  print('proto', Object.getPrototypeOf(C.prototype) === Duplex.prototype, C.prototype.constructor === C);
  print('fromWeb', C.fromWeb === Duplex.fromWeb);
  print('call', codeOf(() => C()));
  const x = new C({ readable: false, writable: false });
  print('closed', x.readable, x.writable, x.readableEnded, x.writableFinished);
  class Sub extends C {}
  const s = new Sub();
  print('sub', s instanceof C, s.readable, s.writable);
  d.destroy();
  x.destroy();
  s.destroy();
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
