// Readable: flowing and paused modes, 'readable' and read(n), setEncoding across split
// characters, object mode, highWaterMark and push()'s backpressure signal, unshift, pause/resume,
// Readable.from over arrays, generators and async generators, async iteration, destroy and errors,
// and the order in which the events fire.
const { Readable } = require('stream');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('flowing', (done) => {
  const r = new Readable({ read() {} });
  const got = [];
  r.on('data', (c) => got.push(`${Buffer.isBuffer(c)}:${c}`));
  r.on('end', () => { print('flowing', got.join(' '), r.readableEnded, r.destroyed); });
  r.on('close', () => { print('close after end', r.readableEnded); done(); });
  r.push('a');
  r.push(Buffer.from('bc'));
  r.push(null);
  print('sync flowing', r.readableFlowing, got.length);
});

task('paused read(n)', (done) => {
  const r = new Readable({ read() {} });
  r.push('hello ');
  r.push('world');
  r.push(null);
  r.once('readable', () => {
    print('readableLength', r.readableLength);
    print('read(3)', String(r.read(3)));
    print('read()', String(r.read()));
    print('read() again', r.read());
  });
  r.on('end', () => { print('paused end'); done(); });
});

task('setEncoding splits', (done) => {
  const r = new Readable({ read() {} });
  r.setEncoding('utf8');
  const euro = Buffer.from('€uro ✓');
  const parts = [];
  r.on('data', (c) => parts.push(JSON.stringify(c)));
  r.on('end', () => { print('utf8 chunks', parts.join(',')); done(); });
  for (let i = 0; i < euro.length; i++) r.push(euro.subarray(i, i + 1));
  r.push(null);
});

task('hex and base64 encodings', (done) => {
  const r = new Readable({ read() {}, encoding: 'base64' });
  const parts = [];
  r.on('data', (c) => parts.push(c));
  r.on('end', () => { print('base64', parts.join('|'), r.readableEncoding); done(); });
  r.push(Buffer.from('ab'));
  r.push(Buffer.from('cde'));
  r.push(null);
});

task('object mode', (done) => {
  const r = new Readable({ objectMode: true, read() {} });
  const got = [];
  r.on('data', (c) => got.push(typeof c === 'object' ? JSON.stringify(c) : String(c)));
  r.on('end', () => { print('objects', got.join(' '), r.readableObjectMode, r.readableHighWaterMark); done(); });
  r.push({ a: 1 });
  r.push(42);
  r.push('s');
  r.push([1, 2]);
  r.push(null);
});

task('highWaterMark backpressure', (done) => {
  let reads = 0;
  const r = new Readable({
    highWaterMark: 4,
    read(n) { reads++; },
  });
  print('hwm', r.readableHighWaterMark);
  print('push 1', r.push('ab'), r.readableLength);
  print('push 2', r.push('cd'), r.readableLength);
  print('push 3', r.push('ef'), r.readableLength);
  setImmediate(() => {
    print('reads before consume', reads);
    r.read();
    setImmediate(() => {
      print('reads after consume', reads);
      r.push(null);
      r.resume();
      r.on('end', () => done());
    });
  });
});

task('pull-based read()', (done) => {
  let i = 0;
  const r = new Readable({
    highWaterMark: 2,
    objectMode: true,
    read() {
      i++;
      if (i > 5) this.push(null);
      else setTimeout(() => this.push(i), 1);
    },
  });
  const got = [];
  r.on('data', (c) => got.push(c));
  r.on('end', () => { print('pulled', got.join(',')); done(); });
});

task('unshift and pause/resume', (done) => {
  const r = new Readable({ read() {} });
  r.push('xyz');
  r.push(null);
  const first = r.read(1);
  r.unshift(Buffer.from('>'));
  r.unshift(first);
  r.pause();
  print('isPaused', r.isPaused());
  const got = [];
  r.on('data', (c) => got.push(String(c)));
  print('flowing after on(data) while paused', r.readableFlowing);
  r.resume();
  r.on('end', () => { print('unshifted', got.join('')); done(); });
});

task('from array/generator', async (done) => {
  const a = [];
  for await (const c of Readable.from(['x', 'y', 'z'])) a.push(c);
  print('from array', a.join(','));
  function* gen() { yield 1; yield 2; yield 3; }
  const b = [];
  for await (const c of Readable.from(gen())) b.push(c);
  print('from generator', b.join(','));
  async function* agen() { yield 'p'; await null; yield 'q'; }
  const c = [];
  for await (const x of Readable.from(agen())) c.push(x);
  print('from async generator', c.join(','));
  const s = Readable.from('whole string');
  const d = [];
  for await (const x of s) d.push(x);
  print('from string', JSON.stringify(d), s.readableObjectMode);
  const buf = Readable.from(Buffer.from('buf'));
  const e = [];
  for await (const x of buf) e.push(String(x));
  print('from buffer', JSON.stringify(e));
  try {
    Readable.from(42);
  } catch (err) {
    print('from number', err.code, err.message);
  }
  done();
});

task('async iteration breaks', async (done) => {
  const r = new Readable({ objectMode: true, read() {} });
  r.push(1); r.push(2); r.push(3);
  for await (const x of r) {
    print('iter', x);
    if (x === 2) break;
  }
  print('after break destroyed', r.destroyed);
  done();
});

task('async iteration error', async (done) => {
  const r = new Readable({
    read() { this.destroy(new Error('boom')); },
  });
  try {
    for await (const x of r) print('unexpected', x);
  } catch (err) {
    print('iter error', err.message);
  }
  done();
});

task('destroy', (done) => {
  const r = new Readable({ read() {} });
  const events = [];
  r.on('error', (e) => events.push('error:' + e.message));
  r.on('close', () => {
    events.push('close');
    print('destroy events', events.join(' '), r.destroyed, r.errored && r.errored.message);
    done();
  });
  r.destroy(new Error('bad'));
  print('destroyed sync', r.destroyed);
});

task('push after EOF', (done) => {
  const r = new Readable({ read() {} });
  r.on('error', (e) => { print('push after eof', e.code, e.message); done(); });
  r.push(null);
  r.push('late');
  r.resume();
});

task('invalid chunk', (done) => {
  const r = new Readable({ read() {} });
  r.on('error', (e) => { print('invalid chunk', e.code, e.name); done(); });
  r.push(42);
});

task('_read error via callback construct', (done) => {
  const r = new Readable({
    construct(cb) { print('construct'); setTimeout(cb, 1); },
    read() { print('read after construct'); this.push(null); },
  });
  r.on('end', () => { print('constructed end'); done(); });
  r.resume();
});

task('event order', (done) => {
  const r = new Readable({ read() {} });
  const order = [];
  for (const ev of ['pause', 'resume', 'data', 'end', 'close']) {
    r.on(ev, () => order.push(ev));
  }
  r.push('1');
  r.push(null);
  r.on('close', () => { print('order', order.join(',')); done(); });
});

task('readable properties', (done) => {
  const r = new Readable();
  print('defaults', r.readable, r.readableHighWaterMark, r.readableObjectMode, r.readableFlowing,
        r.readableLength, r.readableEncoding, r.readableAborted, r.readableDidRead, r.closed);
  r._read = function() { this.push(null); };
  r.on('end', () => { print('didRead', r.readableDidRead); done(); });
  r.resume();
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
