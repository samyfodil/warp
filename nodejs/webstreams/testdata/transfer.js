// Transferring web streams: structuredClone and postMessage refuse a stream outside the transfer
// list and a locked one, and move the rest; the receiving side's stream reads, writes, errors and
// cancels through the stream left behind, which is piped over a MessagePort; a chunk or reason that
// does not clone fails as node's CloneableDOMException, which itself does not deserialize; a port is
// ref'd only once a transferred stream is used.
const { format, inspect } = require('util');
const log = (...a) => console.log(format(...a));
const t = (n, f) => { try { log(n, f()); } catch (e) { log(n, 'throws', e.name, e.code, e.message); } };
const at = async (n, f) => { try { log(n, await f()); } catch (e) { log(n, 'rejects', e?.name, e?.code, e?.message ?? e); } };
const read = async (rs) => { const out = []; for await (const c of rs) out.push(c); return out; };

t('clone rs', () => structuredClone(new ReadableStream()));
t('clone ws', () => structuredClone(new WritableStream()));
t('clone ts', () => structuredClone(new TransformStream()));
t('clone in obj', () => structuredClone({ a: new ReadableStream() }));
t('locked rs', () => { const rs = new ReadableStream(); rs.getReader(); return structuredClone(rs, { transfer: [rs] }); });
t('locked ws', () => { const ws = new WritableStream(); ws.getWriter(); return structuredClone(ws, { transfer: [ws] }); });
t('locked ts r', () => { const ts = new TransformStream(); ts.readable.getReader(); return structuredClone(ts, { transfer: [ts] }); });
t('locked ts w', () => { const ts = new TransformStream(); ts.writable.getWriter(); return structuredClone(ts, { transfer: [ts] }); });
t('twice', () => { const rs = new ReadableStream(); return structuredClone(rs, { transfer: [rs, rs] }); });
t('locked after', () => { const rs = new ReadableStream(); structuredClone(rs, { transfer: [rs] }); return [rs.locked, inspect(rs)]; });
t('again', () => { const rs = new ReadableStream(); structuredClone(rs, { transfer: [rs] }); return structuredClone(rs, { transfer: [rs] }); });
t('shape', () => {
  const rs = new ReadableStream();
  const r2 = structuredClone(rs, { transfer: [rs] });
  return [r2 instanceof ReadableStream, r2.constructor === ReadableStream, Object.keys(r2), Object.getOwnPropertyNames(r2),
    Object.getPrototypeOf(r2) === ReadableStream.prototype, r2.locked, inspect(r2), Object.prototype.toString.call(r2)];
});
t('ws shape', () => {
  const ws = new WritableStream();
  const w2 = structuredClone(ws, { transfer: [ws] });
  return [w2 instanceof WritableStream, Object.keys(w2), inspect(w2), ws.locked, inspect(ws)];
});
t('ts shape', () => {
  const ts = new TransformStream();
  const t2 = structuredClone(ts, { transfer: [ts] });
  return [t2 instanceof TransformStream, Object.keys(t2), inspect(t2), ts.readable.locked, ts.writable.locked,
    t2.readable instanceof ReadableStream, t2.writable instanceof WritableStream];
});
t('nested', () => {
  const rs = new ReadableStream();
  const o = structuredClone({ x: [rs], y: rs }, { transfer: [rs] });
  return [o.x[0] === o.y, o.y instanceof ReadableStream];
});
t('uncloneable', () => {
  const rs = new ReadableStream();
  require('worker_threads').markAsUncloneable(rs);
  return [structuredClone(rs, { transfer: [rs] }) instanceof ReadableStream, rs.locked];
});
t('untransferable', () => {
  const ws = new WritableStream();
  require('worker_threads').markAsUntransferable(ws);
  return structuredClone(ws, { transfer: [ws] });
});
t('untransferable nested', () => {
  const ts = new TransformStream();
  require('worker_threads').markAsUntransferable(ts.readable);
  return structuredClone(ts, { transfer: [ts] });
});

(async () => {
  await at('chunks', async () => {
    const rs = new ReadableStream({ start(c) { c.enqueue('a'); c.enqueue({ b: 1 }); c.enqueue(new Uint8Array([1, 2])); c.enqueue(7n); c.close(); } });
    return read(structuredClone(rs, { transfer: [rs] }));
  });
  await at('pulls', async () => {
    let n = 0;
    const pulls = [];
    const rs = new ReadableStream({ pull(c) { pulls.push(n); if (n++ < 3) c.enqueue(n); else c.close(); } }, { highWaterMark: 0 });
    const out = await read(structuredClone(rs, { transfer: [rs] }));
    return [out, pulls];
  });
  await at('error', async () => {
    const rs = new ReadableStream({ start(c) { c.enqueue(1); c.error(new TypeError('boom')); } });
    const r2 = structuredClone(rs, { transfer: [rs] });
    const rd = r2.getReader();
    const a = await rd.read();
    try { await rd.read(); } catch (e) { return [a, e.constructor.name, e.message, e instanceof TypeError]; }
  });
  await at('error dom', async () => {
    const rs = new ReadableStream({ start(c) { c.error(new DOMException('dm', 'AbortError')); } });
    const r2 = structuredClone(rs, { transfer: [rs] });
    try { await r2.getReader().read(); } catch (e) { return [e.constructor.name, e.name, e.message, e.code, e instanceof DOMException]; }
  });
  await at('error fn', async () => {
    const rs = new ReadableStream({ start(c) { c.error(() => 1); } });
    const r2 = structuredClone(rs, { transfer: [rs] });
    try { await r2.getReader().read(); } catch (e) { return [e.constructor.name, e.name, e.message, e.code]; }
  });
  await at('exc shape', async () => {
    const rs = new ReadableStream({ start(c) { c.error(() => 1); } });
    const r2 = structuredClone(rs, { transfer: [rs] });
    try { await r2.getReader().read(); } catch (e) {
      const d = Object.getOwnPropertyDescriptor(e, 'message');
      const C = e.constructor;
      let again;
      try { again = structuredClone(e); } catch (x) { again = [x.name, x.message]; }
      return [Object.keys(e), Object.getOwnPropertyNames(e), typeof d.get, d.get.name, d.get.length, d.enumerable, d.configurable, d.set,
        e instanceof DOMException, Object.getPrototypeOf(C) === DOMException, Object.getPrototypeOf(C.prototype) === DOMException.prototype,
        C.name, C.length, Object.getOwnPropertyNames(C.prototype), e.stack.split('\n')[0], String(e), Object.prototype.toString.call(e), again];
    }
  });
  await at('bad chunk', async () => {
    let cancelled;
    const rs = new ReadableStream({ start(c) { c.enqueue(() => 1); }, cancel(r) { cancelled = r; } });
    const r2 = structuredClone(rs, { transfer: [rs] });
    try { await r2.getReader().read(); } catch (e) {
      return [e.constructor.name, e.name, e.message, e.code, cancelled?.constructor.name, cancelled?.name, cancelled?.message];
    }
  });
  await at('cancel', async () => {
    const { promise, resolve } = Promise.withResolvers();
    const rs = new ReadableStream({ pull(c) { c.enqueue(1); }, cancel: resolve });
    const r2 = structuredClone(rs, { transfer: [rs] });
    const rd = r2.getReader();
    const a = await rd.read();
    await rd.cancel('why');
    return [a, await promise];
  });
  await at('cancel obj', async () => {
    const { promise, resolve } = Promise.withResolvers();
    const rs = new ReadableStream({ pull(c) { c.enqueue(1); }, cancel: resolve });
    const r2 = structuredClone(rs, { transfer: [rs] });
    await r2.cancel({ x: [1] });
    return promise;
  });
  await at('cancel fn', async () => {
    let reason;
    const rs = new ReadableStream({ pull(c) { c.enqueue(1); }, cancel(r) { reason = r; } });
    const r2 = structuredClone(rs, { transfer: [rs] });
    try { await r2.cancel(() => 1); } catch (e) { log('cancel fn threw', e.constructor.name, e.name, e.message); }
    await new Promise((r) => setTimeout(r, 20));
    return [reason?.constructor.name, reason?.name, reason?.message, reason?.code];
  });
  await at('bytes', async () => {
    const rs = new ReadableStream({ type: 'bytes', start(c) { c.enqueue(new Uint8Array([1, 2, 3])); c.close(); } });
    const r2 = structuredClone(rs, { transfer: [rs] });
    let byob;
    try { r2.getReader({ mode: 'byob' }); byob = 'ok'; } catch (e) { byob = e.code; }
    return [inspect(r2), byob, await read(r2)];
  });
  await at('ws', async () => {
    const got = [];
    const { promise, resolve } = Promise.withResolvers();
    const ws = new WritableStream({ write(c) { got.push(c); }, close() { resolve(true); } });
    const w2 = structuredClone(ws, { transfer: [ws] });
    const w = w2.getWriter();
    await w.write('x');
    await w.write({ y: 2 });
    await w.close();
    return [got, await promise, w.desiredSize];
  });
  await at('ws abort', async () => {
    const { promise, resolve } = Promise.withResolvers();
    const ws = new WritableStream({ abort: resolve });
    const w2 = structuredClone(ws, { transfer: [ws] });
    await w2.abort('stop');
    return promise;
  });
  await at('ws sink error', async () => {
    const ws = new WritableStream({ write() { throw new RangeError('nope'); } });
    const w2 = structuredClone(ws, { transfer: [ws] });
    const w = w2.getWriter();
    await w.write(1);
    await w.closed.catch(() => {});
    try { await w.write(2); } catch (e) { return [e.constructor.name, e.message]; }
  });
  await at('ws bad chunk', async () => {
    const { promise, resolve } = Promise.withResolvers();
    const ws = new WritableStream({ abort: resolve });
    const w2 = structuredClone(ws, { transfer: [ws] });
    const w = w2.getWriter();
    try { await w.write(Symbol('s')); } catch (e) { log('ws bad chunk threw', e.constructor.name, e.name, e.message); }
    const reason = await promise;
    return [reason.constructor.name, reason.name, reason.message, w.desiredSize];
  });
  await at('ws desired', async () => {
    const ws = new WritableStream({}, { highWaterMark: 5 });
    const w2 = structuredClone(ws, { transfer: [ws] });
    const w = w2.getWriter();
    const d0 = w.desiredSize;
    w.write(1); w.write(2);
    const d1 = w.desiredSize;
    await w.ready;
    const ports = process.getActiveResourcesInfo().filter((n) => n === 'MessagePort').length;
    await w.close();
    return [d0, d1, w.desiredSize, ports];
  });
  await at('ts', async () => {
    const ts = new TransformStream({ transform(c, ctl) { ctl.enqueue(String(c).toUpperCase()); } });
    const t2 = structuredClone(ts, { transfer: [ts] });
    const w = t2.writable.getWriter();
    w.write('a'); w.write('b'); w.close();
    return read(t2.readable);
  });
  await at('port', async () => {
    const { port1, port2 } = new MessageChannel();
    try {
      const rs = new ReadableStream({ start(c) { c.enqueue('p'); c.close(); } });
      const got = new Promise((res) => port2.once('message', (m) => res(m)));
      port1.postMessage({ s: rs }, [rs]);
      const m = await got;
      return [m.s instanceof ReadableStream, await read(m.s)];
    } finally {
      port1.close();
    }
  });
  await at('port no transfer', async () => {
    const { port1, port2 } = new MessageChannel();
    try { port1.postMessage(new ReadableStream()); } finally { port1.close(); }
  });
  await at('transfer twice', async () => {
    const rs = new ReadableStream({ start(c) { c.enqueue('tt'); c.close(); } });
    const r2 = structuredClone(rs, { transfer: [rs] });
    const r3 = structuredClone(r2, { transfer: [r2] });
    return [r2.locked, await read(r3)];
  });
  await at('pipeTo after', async () => {
    const rs = new ReadableStream();
    structuredClone(rs, { transfer: [rs] });
    try { await rs.pipeTo(new WritableStream()); } catch (e) { return [e.constructor.name, e.code, e.message]; }
  });
  await new Promise((r) => setTimeout(r, 50));
  log('done', process.getActiveResourcesInfo().filter((n) => n === 'MessagePort').length);
})();
