(async () => {
  const show = (label, e) => print(label, e.name, e.code, e.message);
  const rs1 = new ReadableStream();
  const r1 = rs1.getReader();
  r1.releaseLock();
  try { await r1.closed; } catch (e) { show('after release', e); }

  const rs2 = new ReadableStream({ start(c) { c.close(); } });
  const r2 = rs2.getReader();
  await r2.closed;
  r2.releaseLock();
  try { await r2.closed; } catch (e) { show('closed stream', e); }

  const rs3 = new ReadableStream();
  const r3 = rs3.getReader();
  const seen = r3.closed.then(() => print('fulfilled'), (e) => show('reaction', e));
  r3.releaseLock();
  await seen;

  const rs4 = new ReadableStream();
  const r4 = rs4.getReader();
  r4.releaseLock();
  print(r4.closed === r4.closed);

  const rs5 = new ReadableStream({ start(c) { c.error(new Error('x')); } });
  const r5 = rs5.getReader();
  r5.releaseLock();
  try { await r5.closed; } catch (e) { show('errored stream', e); }

  const rs6 = new ReadableStream();
  const r6 = rs6.getReader();
  const pending = r6.read().then(() => print('read'), (e) => show('pending read', e));
  r6.releaseLock();
  await pending;
  try { await r6.closed; } catch (e) { show('after pending', e); }

  const rs7 = new ReadableStream({ type: 'bytes' });
  const r7 = rs7.getReader({ mode: 'byob' });
  r7.releaseLock();
  try { await r7.closed; } catch (e) { show('byob', e); }

  const [a, b] = new ReadableStream({ start(c) { c.enqueue(1); c.close(); } }).tee();
  const ra = a.getReader();
  print((await ra.read()).value);
  ra.releaseLock();
  print((await b.getReader().read()).value);
  print(require('util').inspect(new ReadableStream().getReader(), { depth: 0 }).length > 0);
})();
