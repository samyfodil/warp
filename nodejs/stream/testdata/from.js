// Readable.from: strings and buffers as one chunk, sync and async iterables, promises among sync
// values, null chunks, backpressure, the iterator's throw and return on destroy, and the order of
// its ticks against process.nextTick and promise jobs.
const { Readable } = require('stream');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

function collect(r, done, label) {
  const got = [];
  r.on('data', (c) => got.push(typeof c === 'object' && c !== null && !Buffer.isBuffer(c) ? JSON.stringify(c) : String(c)));
  r.on('end', () => { print(label, 'end', got.join(',')); });
  r.on('error', (e) => print(label, 'error', e.code || e.message));
  r.on('close', () => { print(label, 'close'); done(); });
}

task('string and buffer', (done) => {
  const a = Readable.from('hello');
  print('string options', a.readableObjectMode, a.readableHighWaterMark);
  collect(a, () => {
    const b = Readable.from(Buffer.from('bytes'), { objectMode: false });
    print('buffer options', b.readableObjectMode);
    collect(b, done, 'buffer');
  }, 'string');
});

task('sync iterable', (done) => {
  const r = Readable.from([1, 2, 3]);
  print('sync options', r.readableObjectMode, r.readableHighWaterMark, r._read.name === '', r._destroy.name === '');
  collect(r, done, 'sync');
});

task('generator', (done) => {
  function* g() { yield 'a'; yield 'b'; return 'c'; }
  collect(Readable.from(g()), done, 'gen');
});

task('async generator', (done) => {
  async function* g() { yield 1; await null; yield 2; yield Promise.resolve(3); }
  collect(Readable.from(g()), done, 'asyncgen');
});

task('promises in a sync iterable', (done) => {
  const r = Readable.from([Promise.resolve('x'), 'y', new Promise((res) => setTimeout(res, 3, 'z')), 'w']);
  collect(r, done, 'promises');
});

task('rejected promise', (done) => {
  collect(Readable.from([1, Promise.reject(new Error('boom')), 3]), done, 'rejected');
});

task('thenable', (done) => {
  collect(Readable.from([{ then(res) { res('t'); } }, 'u']), done, 'thenable');
});

task('null value', (done) => {
  collect(Readable.from([1, null, 3]), done, 'null sync');
});

task('null async value', (done) => {
  collect(Readable.from((async function* () { yield 1; yield null; })()), done, 'null async');
});

task('null promise value', (done) => {
  collect(Readable.from([Promise.resolve(null), 2]), done, 'null promise');
});

task('throwing iterator', (done) => {
  function* g() { yield 1; throw new Error('gen failed'); }
  collect(Readable.from(g()), done, 'throwing');
});

task('invalid', (done) => {
  for (const v of [undefined, null, 42, {}, true]) {
    try { Readable.from(v); } catch (e) { print('invalid', String(v), e.code, e.message); }
  }
  try { Readable.from({ [Symbol.iterator]: 1 }); } catch (e) { print('not callable', e.name); }
  done();
});

task('backpressure', (done) => {
  let pulled = 0;
  const r = Readable.from((function* () { for (let i = 0; i < 10; i++) { pulled++; yield i; } })(), { highWaterMark: 2 });
  r.once('readable', () => {
    print('pulled before read', pulled, r.readableLength);
    collect(r, () => { print('pulled total', pulled); done(); }, 'bp');
  });
});

task('destroy calls return', (done) => {
  const it = {
    i: 0,
    [Symbol.iterator]() { return this; },
    next() { return { value: this.i++, done: false }; },
    return() { print('return called'); return { value: undefined, done: true }; },
  };
  const r = Readable.from(it);
  r.once('data', (c) => {
    print('first', c);
    r.destroy();
  });
  r.on('close', () => { print('closed', r.destroyed); done(); });
});

task('destroy with error calls throw', (done) => {
  async function* g() {
    try { yield 1; yield 2; } catch (e) { print('caught in generator', e.message); yield 'recovered'; }
  }
  const r = Readable.from(g());
  r.on('error', (e) => print('stream error', e.message));
  r.once('data', (c) => {
    print('first', c);
    r.destroy(new Error('stop'));
  });
  r.on('close', () => { print('closed'); done(); });
});

task('destroy awaits return value', (done) => {
  const it = {
    [Symbol.asyncIterator]() { return this; },
    next() { return Promise.resolve({ value: 1, done: false }); },
    return() { print('return called'); return Promise.reject(new Error('return failed')); },
  };
  const r = Readable.from(it);
  r.on('error', (e) => print('stream error', e.message));
  r.once('data', () => r.destroy());
  r.on('close', () => { print('closed'); done(); });
});

task('tick order', (done) => {
  const order = [];
  const r = Readable.from(['a', 'b']);
  r.on('data', (c) => order.push('data ' + c));
  r.on('end', () => order.push('end'));
  r.on('close', () => { print('order', order.join(',')); done(); });
  process.nextTick(() => order.push('tick'));
  Promise.resolve().then(() => order.push('p1')).then(() => order.push('p2')).then(() => order.push('p3'));
  setImmediate(() => order.push('immediate'));
  order.push('sync');
});

task('async tick order', (done) => {
  const order = [];
  const r = Readable.from((async function* () { yield 1; yield 2; })());
  r.on('data', (c) => order.push('data ' + c));
  r.on('close', () => { print('async order', order.join(',')); done(); });
  Promise.resolve().then(() => order.push('p1')).then(() => order.push('p2')).then(() => order.push('p3')).then(() => order.push('p4'));
});

task('options', (done) => {
  const r = Readable.from(['é'], { encoding: 'utf8', highWaterMark: 3, objectMode: false });
  print('opts', r.readableObjectMode, r.readableHighWaterMark, r.readableEncoding);
  collect(r, done, 'options');
});

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
})();
