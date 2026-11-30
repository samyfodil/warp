let rc, wc, tc, bc;
const rs = new ReadableStream({ start(c) { rc = c; c.enqueue('a'); } });
const reader = rs.getReader();
const ws = new WritableStream({ start(c) { wc = c; } });
const writer = ws.getWriter();
const ts = new TransformStream({ start(c) { tc = c; } });
const bs = new ReadableStream({ type: 'bytes', start(c) { bc = c; c.enqueue(new Uint8Array([1, 2, 3])); } });
const breader = bs.getReader({ mode: 'byob' });
const parts = { rs, reader, bs, bc, breader, rc, ws, writer, wc, ts, tc, readable: ts.readable, writable: ts.writable };
for (const [name, v] of Object.entries(parts)) print(name, hasHostData(v));
(async () => {
  print((await reader.read()).value);
  await writer.write('x');
  print(rc.desiredSize, wc.signal instanceof AbortSignal);
  const r1 = await breader.read(new Uint8Array(2));
  const r2 = await breader.read(new Uint8Array(4));
  print(r1.value, r2.value, bc.desiredSize);
})();
