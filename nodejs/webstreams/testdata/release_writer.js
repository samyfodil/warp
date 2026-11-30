(async () => {
  const show = (label, e) => print(label, e.name, e.code, e.message);
  const attempt = async (label, p) => { try { await p; print(label, 'fulfilled'); } catch (e) { show(label, e); } };

  const ws1 = new WritableStream();
  const w1 = ws1.getWriter();
  w1.releaseLock();
  await attempt('closed', w1.closed);
  await attempt('ready', w1.ready);
  print(w1.ready === w1.ready, w1.closed === w1.closed);
  print((await w1.ready.catch((e) => e)) === (await w1.closed.catch((e) => e)));

  const ws2 = new WritableStream();
  const w2 = ws2.getWriter();
  await w2.close();
  w2.releaseLock();
  await attempt('after close, ready', w2.ready);
  await attempt('after close, closed', w2.closed);

  const ws3 = new WritableStream();
  const w3 = ws3.getWriter();
  const seen = w3.closed.catch((e) => show('reaction', e));
  w3.releaseLock();
  await seen;
  await attempt('ready not asked before', w3.ready);

  const ws4 = new WritableStream({ start(c) { c.error(new Error('boom')); } });
  const w4 = ws4.getWriter();
  w4.releaseLock();
  await attempt('errored ready', w4.ready);
  await attempt('errored closed', w4.closed);

  const ws5 = new WritableStream({ write() {} }, { highWaterMark: 0 });
  const w5 = ws5.getWriter();
  const waiting = w5.ready.catch((e) => show('backpressure ready', e));
  w5.releaseLock();
  await waiting;

  const { readable, writable } = new TransformStream();
  const w6 = writable.getWriter();
  const r6 = readable.getReader();
  const wrote = w6.write('a');
  print((await r6.read()).value);
  await wrote;
  print(require('util').inspect(w6, { depth: 0 }).startsWith('WritableStreamDefaultWriter'));
  w6.releaseLock();
  r6.releaseLock();
  await new ReadableStream({ start(c) { c.enqueue('p'); c.close(); } }).pipeTo(new WritableStream({ write(x) { print('piped', x); } }));
})();
