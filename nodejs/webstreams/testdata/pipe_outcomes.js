// A pipe's outcome, and its source's and destination's after it: the destination erroring with and
// without preventCancel, the source erroring, preventClose, an abort signal, pipeThrough and an
// async iterator broken out of.
const log = (...a) => print(a.map((x) => typeof x === 'string' ? x : require('util').inspect(x)).join(' '));
const show = (p) => p.then((v) => 'ok ' + v, (e) => 'err ' + (e && (e.code || e.message || e)));
(async () => {
  // dest errors while the pipe waits for a read; source stays usable with preventCancel
  { let c; const rs = new ReadableStream({ start(cc) { c = cc; } });
    let wc; const ws = new WritableStream({ start(cc) { wc = cc; } });
    const p = rs.pipeTo(ws, { preventCancel: true }); await null; wc.error(new Error('dest'));
    log('1', await show(p), rs.locked); const r = rs.getReader(); c.enqueue('x'); log('1r', JSON.stringify(await r.read()));
    log('1closed', await show(Promise.race([r.closed, new Promise((res) => setTimeout(() => res('pending'), 0))]))); }
  // dest errors, cancel source
  { let reason; const rs = new ReadableStream({ cancel(r) { reason = r && r.message; } });
    const ws = new WritableStream({ start(c) { c.error(new Error('d2')); } });
    log('2', await show(rs.pipeTo(ws)), reason, rs.locked); }
  // source errors, abort dest
  { let ab; const rs = new ReadableStream({ start(c) { c.error(new Error('src')); } });
    const ws = new WritableStream({ abort(r) { ab = r.message; } });
    log('3', await show(rs.pipeTo(ws)), ab, ws.locked); const w = ws.getWriter(); log('3w', await show(w.closed)); }
  // source closes, preventClose: dest usable afterwards
  { const rs = new ReadableStream({ start(c) { c.enqueue(1); c.close(); } }); const got = [];
    const ws = new WritableStream({ write(x) { got.push(x); } });
    log('4', await show(rs.pipeTo(ws, { preventClose: true })), got, ws.locked);
    const w = ws.getWriter(); await w.write(2); log('4w', got, await show(Promise.race([w.closed, new Promise((res) => setTimeout(() => res('pending'), 0))]))); }
  // abort signal mid-pipe
  { const ac = new AbortController(); let n = 0; const rs = new ReadableStream({ pull(c) { c.enqueue(n++); } }, { highWaterMark: 0 });
    let ab; const ws = new WritableStream({ write() { if (n > 3) ac.abort(new Error('sig')); }, abort(r) { ab = r.message; } });
    log('5', await show(rs.pipeTo(ws, { signal: ac.signal })), ab, rs.locked, ws.locked); }
  // pipeThrough then reading after source close
  { const rs = new ReadableStream({ start(c) { c.enqueue('a'); c.close(); } });
    const out = rs.pipeThrough(new TransformStream()); const r = out.getReader();
    log('6', JSON.stringify(await r.read()), JSON.stringify(await r.read()), rs.locked); }
  // async iteration break releases
  { const rs = new ReadableStream({ start(c) { c.enqueue(1); c.enqueue(2); } }, { highWaterMark: 5 });
    for await (const x of rs.values({ preventCancel: true })) { log('7', x); break; }
    const r = rs.getReader(); log('7r', JSON.stringify(await r.read())); }
  process.on('unhandledRejection', (e) => log('UNHANDLED', e && e.message));
})();
