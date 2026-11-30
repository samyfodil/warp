const log = (...a) => print(require('util').format(...a));
(async () => {
  const rs = new ReadableStream({
    start(c) { c.enqueue('a'); c.enqueue('b'); },
    pull(c) { if (!this.n) this.n = 0; if (++this.n > 2) c.close(); else c.enqueue('p' + this.n); },
  });
  log(rs.locked, typeof rs.getReader, Object.prototype.toString.call(rs));
  const out = [];
  for await (const x of rs) out.push(x);
  log(out.join(','));
  const [a, b] = new ReadableStream({ start(c) { c.enqueue(1); c.enqueue(2); c.close(); } }).tee();
  const ra = a.getReader(), rb = b.getReader();
  log(JSON.stringify(await ra.read()), JSON.stringify(await rb.read()), JSON.stringify(await ra.read()), JSON.stringify(await ra.read()));
  const chunks = [];
  const ws = new WritableStream({ write(c) { chunks.push(c); }, close() { chunks.push('closed'); } });
  await new ReadableStream({ start(c) { c.enqueue('x'); c.enqueue('y'); c.close(); } }).pipeTo(ws);
  log(chunks.join(','));
  const ts = new TransformStream({ transform(c, ctl) { ctl.enqueue(String(c).toUpperCase()); } });
  const res = ReadableStream.from(['q', 'r', 's']).pipeThrough(ts);
  const got = []; for await (const x of res) got.push(x);
  log(got.join(''));
  const bs = new ReadableStream({ type: 'bytes', start(c) { c.enqueue(new Uint8Array([1,2,3])); c.close(); } });
  const br = bs.getReader({ mode: 'byob' });
  const r1 = await br.read(new Uint8Array(8));
  log(r1.done, Array.from(r1.value), r1.value.byteLength);
  try { new ReadableStream().getReader().releaseLock(); log('ok release'); } catch (e) { log('E', e.message); }
  const pr = new ReadableStream().getReader(), pending = pr.read(), closed = pr.closed; pr.releaseLock();
  for (const [what, p] of [['read', pending], ['closed', closed]]) try { await p; log(what, 'resolved'); } catch (e) { log(what, e.name, e.code, e.message); }
  const rs2 = new ReadableStream(); rs2.getReader();
  try { rs2.getReader(); } catch (e) { log(e.name, e.code, e.message); }
  const ctl = []; const rs3 = new ReadableStream({ start(c) { ctl.push(c); } });
  log(ctl[0].desiredSize, Object.prototype.toString.call(ctl[0]));
  const w = new WritableStream({}, new CountQueuingStrategy({ highWaterMark: 2 })).getWriter();
  log(w.desiredSize); w.write(1); log(w.desiredSize);
  log(new ByteLengthQueuingStrategy({ highWaterMark: 16 }).size(new Uint8Array(5)));
  try { await new ReadableStream({ start(c) { c.error(new Error('boom')); } }).getReader().read(); } catch (e) { log('rejected', e.message); }
  const { ReadableStream: RS } = require('stream/web'); log(RS === ReadableStream);
  log(Object.getOwnPropertyNames(ReadableStream.prototype).sort().join());
})();
