// The order of every stream step's events. With globalThis.withTicks, each is stamped with the
// microtask it runs in, a counter a chain of queueMicrotask callbacks advances, so one microtask more
// or less anywhere changes the output.
const out = [];
let tick = 0;
const log = (...a) => out.push((globalThis.withTicks ? tick + ' ' : '') + a.join(' '));
const ticks = (n) => {
  tick = 0;
  const step = () => { if (++tick < n) queueMicrotask(step); };
  queueMicrotask(step);
};
const settle = (name, p) => p.then((v) => log(name, 'ok', JSON.stringify(v)), (e) => log(name, 'err', String(e && e.message || e)));
const macro = () => new Promise((r) => setTimeout(r, 0));

const cases = {
  async readThenEnqueue() {
    let c;
    const rs = new ReadableStream({ start(x) { c = x; }, pull() { log('pull'); } });
    await macro();
    const r = rs.getReader();
    ticks(40);
    settle('read1', r.read());
    settle('read2', r.read());
    c.enqueue('a');
    log('enqueued a');
    c.enqueue('b');
    settle('read3', r.read());
    c.close();
    settle('closed', r.closed);
    settle('read4', r.read());
  },
  async enqueueThenRead() {
    const rs = new ReadableStream({
      start(c) { c.enqueue(1); c.enqueue(2); },
      pull(c) { log('pull', c.desiredSize); if (this.n === undefined) this.n = 3; if (this.n < 6) c.enqueue(this.n++); else c.close(); },
    }, { highWaterMark: 2 });
    await macro();
    const r = rs.getReader();
    ticks(60);
    for (let i = 0; i < 7; i++) settle('read' + i, r.read());
    settle('closed', r.closed);
  },
  async asyncPull() {
    let n = 0;
    const rs = new ReadableStream({
      async pull(c) { log('pull', n); await null; c.enqueue(n++); if (n === 4) c.close(); },
    });
    const r = rs.getReader();
    ticks(80);
    for (let i = 0; i < 5; i++) settle('read' + i, r.read());
  },
  async errorAndCancel() {
    let c;
    const rs = new ReadableStream({ start(x) { c = x; }, cancel(r) { log('cancel', r); return null; } });
    const r = rs.getReader();
    ticks(30);
    settle('read1', r.read());
    c.error(new Error('boom'));
    settle('read2', r.read());
    settle('closed', r.closed);
    const rs2 = new ReadableStream({ start(x) { x.enqueue('z'); }, cancel(why) { log('cancel2', why); } });
    const r2 = rs2.getReader();
    settle('cancel', r2.cancel('why'));
    settle('read3', r2.read());
  },
  async writeQueue() {
    const ws = new WritableStream({
      start() { log('start'); },
      write(chunk) { log('write', chunk); return chunk === 'slow' ? macro() : undefined; },
      close() { log('close'); },
    }, { highWaterMark: 2 });
    await macro();
    const w = ws.getWriter();
    ticks(60);
    log('desired', w.desiredSize);
    settle('w1', w.write('a'));
    settle('ready1', w.ready);
    settle('w2', w.write('slow'));
    settle('w3', w.write('c'));
    log('desired', w.desiredSize);
    settle('ready2', w.ready);
    settle('close', w.close());
    settle('closed', w.closed);
  },
  async closeEnds() {
    let done;
    const ws = new WritableStream({ close() { log('sink close'); return new Promise((r) => { done = r; }); } });
    await macro();
    const w = ws.getWriter();
    ticks(40);
    settle('close', w.close());
    settle('closed', w.closed);
    w.closed.then(() => log('closed again'));
    await macro();
    ticks(40);
    log('sink close ends');
    done();
    await macro();
    const ws2 = new WritableStream({ close() { log('sink2 close'); } });
    await macro();
    ticks(40);
    settle('close2', ws2.close());
    await macro();
    let c3;
    const ws3 = new WritableStream({ start(c) { c3 = c; }, close() { log('sink3 close'); c3.error(new Error('late')); } });
    await macro();
    const w3 = ws3.getWriter();
    ticks(40);
    settle('close3', w3.close());
    settle('closed3', w3.closed);
    settle('ready3', w3.ready);
  },
  async pipeBackpressure() {
    let i = 0;
    const rs = new ReadableStream({
      pull(c) { log('pull', i); if (i < 5) c.enqueue('c' + i++); else c.close(); },
    }, { highWaterMark: 0 });
    const ws = new WritableStream({
      write(chunk) { log('write', chunk); return chunk === 'c1' ? macro() : undefined; },
      close() { log('sink close'); },
    }, { highWaterMark: 1 });
    ticks(120);
    await settle('pipe', rs.pipeTo(ws));
  },
  async pipeError() {
    let c;
    const rs = new ReadableStream({ start(x) { c = x; x.enqueue('a'); } });
    const ws = new WritableStream({ write(chunk) { log('write', chunk); }, abort(r) { log('abort', r); } });
    ticks(60);
    const p = settle('pipe', rs.pipeTo(ws));
    queueMicrotask(() => { c.enqueue('b'); c.error('bad'); log('errored'); });
    await p;
  },
  async transform() {
    const ts = new TransformStream({
      start() { log('ts start'); },
      transform(chunk, c) { log('transform', chunk); c.enqueue(chunk + '!'); if (chunk === 'b') c.enqueue('b2'); },
      flush(c) { log('flush'); c.enqueue('end'); },
    });
    const w = ts.writable.getWriter(), r = ts.readable.getReader();
    ticks(80);
    settle('w1', w.write('a'));
    settle('w2', w.write('b'));
    for (let i = 0; i < 4; i++) settle('r' + i, r.read());
    settle('close', w.close());
    settle('r4', r.read());
    settle('r5', r.read());
  },
  async transformBackpressure() {
    const ts = new TransformStream({
      async transform(chunk, c) { log('transform', chunk); await null; c.enqueue(chunk); },
      flush() { log('flush'); },
    }, { highWaterMark: 1 }, { highWaterMark: 0 });
    const w = ts.writable.getWriter();
    ticks(80);
    settle('ready0', w.ready);
    settle('w1', w.write(1));
    settle('w2', w.write(2));
    settle('ready1', w.ready);
    const r = ts.readable.getReader();
    for (let i = 0; i < 3; i++) settle('r' + i, r.read());
    settle('close', w.close());
  },
  async pipeThroughChain() {
    const up = (s) => new TransformStream({ transform(c, ctl) { ctl.enqueue(c + s); } });
    let i = 0;
    const rs = new ReadableStream({ pull(c) { log('pull', i); if (i < 3) c.enqueue('x' + i++); else c.close(); } });
    const out2 = rs.pipeThrough(up('1')).pipeThrough(new TransformStream()).pipeThrough(up('2'));
    const r = out2.getReader();
    ticks(200);
    for (let k = 0; k < 5; k++) settle('r' + k, r.read());
  },
  async identityTransform() {
    const ts = new TransformStream();
    const w = ts.writable.getWriter(), r = ts.readable.getReader();
    ticks(60);
    settle('w1', w.write('a'));
    settle('r1', r.read());
    settle('w2', w.write('b'));
    settle('ready', w.ready);
    settle('r2', r.read());
    settle('close', w.close());
    settle('r3', r.read());
  },
  async readerLoop() {
    let i = 0;
    const rs = new ReadableStream({ pull(c) { if (i < 4) c.enqueue(i++); else c.close(); } });
    const r = rs.getReader();
    ticks(60);
    for (;;) {
      const { done, value } = await r.read();
      log('got', done, value);
      if (done) break;
    }
  },
};

(async () => {
  for (const [name, f] of Object.entries(cases)) {
    out.length = 0;
    await f();
    await macro();
    await macro();
    print(name + ':\n  ' + out.join('\n  '));
  }
})();
