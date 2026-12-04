// The StreamBase adapters of internal/webstreams/adapters over a scripted handle: the module's
// exports, a writable's sync, async and failed writes and its shutdown, a readable's
// reads, empty reads, backpressure, end, ondone's throws and cancel, and the argument checks.
// Under node it runs with --expose-internals; warp's test hands it the module and bindings.
const internal = (id) => require(id);
const adapters = globalThis.adapters ?? internal('internal/webstreams/adapters');
const binding = globalThis.streamWrap ?? internal('internal/test/binding').internalBinding('stream_wrap');
const uv = globalThis.uv ?? internal('internal/test/binding').internalBinding('uv');
const { UV_EOF } = uv;
const { streamBaseState: state, kReadBytesOrError, kLastWriteWasAsync } = binding;
const { newWritableStreamFromStreamBase, newReadableStreamFromStreamBase } = adapters;

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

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
    return `${err.name} ${err.code} ${err.message}`;
  }
}

function errStr(e) {
  return e && `${e.name} ${e.code} ${e.errno === uv[`UV_${e.code}`]} ${e.syscall} ${e.message}`;
}

function bytes(c) {
  return `${c.constructor.name}[${Array.from(new Uint8Array(c.buffer ?? c)).join(',')}]`;
}

function handle(label, plan) {
  const h = {
    pending: [],
    writeBuffer(req, chunk) {
      const step = plan.shift() ?? {};
      print(label, 'writeBuffer', bytes(chunk), req.constructor.name, req.handle === h, req.async, req.bytes,
        req.buffer, req.oncomplete.name, typeof req.promise);
      state[kLastWriteWasAsync] = step.async ? 1 : 0;
      if (step.async) h.pending.push(req);
      return step.ret ?? 0;
    },
    shutdown(req) {
      print(label, 'shutdown', req.constructor.name);
      if (h.shutdownRet === 1) return 1;
      after(2).then(() => req.oncomplete(0));
      return 0;
    },
    readStart() { print(label, 'readStart'); },
    readStop() { print(label, 'readStop'); },
  };
  return h;
}

function feed(h, nread, buf) {
  state[kReadBytesOrError] = nread;
  h.onread(buf);
}

task('exports', (done) => {
  print('keys', Object.keys(adapters).join());
  for (const k of Object.keys(adapters)) print(k, adapters[k].name, adapters[k].length);
  done();
});

task('writable', async (done) => {
  const h = handle('w', [{}, { async: true }, { async: true }]);
  const ws = newWritableStreamFromStreamBase(h, undefined);
  const writer = ws.getWriter();
  const ps = [1, 2, 3].map((n) => writer.write(new Uint8Array([n])).then(() => print('w written', n)));
  await after(6);
  print('w pending', h.pending.length, h.pending[0] && h.pending[0].async, h.pending[0] && bytes(h.pending[0].buffer));
  h.pending.shift().oncomplete(0);
  await after(6);
  print('w pending', h.pending.length);
  h.pending.shift().oncomplete(0);
  await Promise.all(ps);
  await writer.close();
  print('w closed');
  done();
});

task('writable shutdown at once', async (done) => {
  const h = handle('ws', []);
  h.shutdownRet = 1;
  await newWritableStreamFromStreamBase(h).close();
  print('ws closed');
  done();
});

task('writable failure', async (done) => {
  const h = handle('wf', [{ async: true }]);
  const writer = newWritableStreamFromStreamBase(h, { highWaterMark: 4 }).getWriter();
  writer.closed.catch((e) => print('wf closed', errStr(e)));
  const p = writer.write(new Uint8Array([9])).catch((e) => print('wf write', errStr(e)));
  await after(4);
  const req = h.pending.shift();
  req.error = 'detail';
  req.oncomplete(uv.UV_EPIPE);
  await p;
  await after(4);
  done();
});

task('writable error code', async (done) => {
  const h = handle('we', [{ ret: uv.UV_EBADF }, {}]);
  const writer = newWritableStreamFromStreamBase(h).getWriter();
  await writer.write(new Uint8Array([1])).catch((e) => print('we write', errStr(e)));
  await writer.write(new Uint8Array([2])).catch((e) => print('we write2', errStr(e)));
  await writer.closed.catch((e) => print('we closed', errStr(e)));
  done();
});

task('readable', async (done) => {
  const h = handle('r', []);
  let ondone = 0;
  const rs = newReadableStreamFromStreamBase(h, undefined, { ondone() { ondone++; print('r ondone'); } });
  print('r onread', typeof h.onread, h.onread.name, h.onread.length);
  const reader = rs.getReader();
  const first = reader.read();
  await after(2);
  feed(h, 0, undefined);
  feed(h, 3, new Uint8Array([1, 2, 3]).buffer);
  const a = await first;
  print('r read', bytes(a.value), a.done);
  feed(h, 2, new Uint8Array([4, 5]).buffer);
  feed(h, UV_EOF, undefined);
  for (;;) {
    const x = await reader.read();
    if (x.done) break;
    print('r read', bytes(x.value));
  }
  print('r ended', ondone);
  done();
});

task('readable backpressure', async (done) => {
  const h = handle('rb', []);
  const rs = newReadableStreamFromStreamBase(h, { highWaterMark: 1 });
  await after(2);
  feed(h, 1, new Uint8Array([1]).buffer);
  feed(h, 1, new Uint8Array([2]).buffer);
  const reader = rs.getReader();
  print('rb read', bytes((await reader.read()).value));
  await after(2);
  print('rb read', bytes((await reader.read()).value));
  done();
});

task('readable ondone throws at the end', async (done) => {
  const h = handle('rt', []);
  const rs = newReadableStreamFromStreamBase(h, undefined, { ondone() { throw new Error('ondone failed'); } });
  await after(2);
  feed(h, 1, new Uint8Array([7]).buffer);
  feed(h, UV_EOF, undefined);
  const reader = rs.getReader();
  try {
    print('rt read', JSON.stringify(await reader.read()));
  } catch (e) {
    print('rt read', e.message);
  }
  done();
});

task('readable enqueue after close', async (done) => {
  const h = handle('rc', []);
  const rs = newReadableStreamFromStreamBase(h);
  await after(2);
  feed(h, UV_EOF, undefined);
  feed(h, 1, new Uint8Array([1]).buffer);
  print('rc read', JSON.stringify(await rs.getReader().read()));
  done();
});

task('readable cancel', async (done) => {
  const h = handle('rx', []);
  const rs = newReadableStreamFromStreamBase(h, undefined, { ondone() { print('rx ondone'); } });
  await rs.cancel('why');
  print('rx canceled');
  const h2 = handle('rx2', []);
  const rs2 = newReadableStreamFromStreamBase(h2, undefined, { ondone() { throw new Error('no'); } });
  await rs2.cancel().catch((e) => print('rx2 cancel', e.message));
  done();
});

task('arguments', (done) => {
  print('writable handle', codeOf(() => newWritableStreamFromStreamBase(5)));
  print('readable handle', codeOf(() => newReadableStreamFromStreamBase(null)));
  print('options', codeOf(() => newReadableStreamFromStreamBase({}, undefined, 'x')));
  print('consumer', codeOf(() => newReadableStreamFromStreamBase({ onread() {} })));
  print('ondone', codeOf(() => newReadableStreamFromStreamBase({}, undefined, { ondone: 1 })));
  const order = [];
  const h = new Proxy({}, { get(t, k) { order.push(String(k)); return undefined; }, set(t, k, v) { order.push('set ' + String(k)); t[k] = v; return true; } });
  const opts = new Proxy({}, { get(t, k) { order.push('options.' + String(k)); return undefined; } });
  newReadableStreamFromStreamBase(h, undefined, opts);
  print('reads', order.join());
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
