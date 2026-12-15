// timers/promises: setTimeout, setImmediate and setInterval with values, ref and signals (aborted
// before, during, after), their argument errors as rejections, the async iterator's next, return and
// break, scheduler.wait and yield, and the order they settle in against the callback forms.
const tp = require('timers/promises');
const { promisify } = require('util');

const err = (e) => `${e.name} ${e.code} ${e.message}${e.cause !== undefined ? ` cause=${String(e.cause)}` : ''}`;
const settle = (label, p) => p.then((v) => print(label, 'ok', v), (e) => print(label, 'rejected', err(e)));

async function main() {
  print('--- values');
  print('timeout', await tp.setTimeout(1, 'v1'), await tp.setTimeout(), await tp.setTimeout(undefined, 'u'));
  print('immediate', await tp.setImmediate('v2'), await tp.setImmediate());
  print('promisify', await promisify(setTimeout)(1, 'v3'), await promisify(setImmediate)('v4'));
  const keep = setTimeout(() => {}, 1000);
  print('ref false', await tp.setTimeout(1, 'unref', { ref: false }), await tp.setImmediate('unref', { ref: false }));
  clearTimeout(keep);

  print('--- order');
  // The 1 ms list is made before the 2 ms one, and the clock passes both before the loop goes on,
  // so the order is node's whether or not the millisecond turns meanwhile.
  const order = [];
  const all = [
    tp.setTimeout(1, 'p1').then((v) => order.push(v)),
    tp.setTimeout(2, 'p2').then((v) => order.push(v)),
    tp.setImmediate('pi').then((v) => order.push(v)),
  ];
  setTimeout(() => order.push('cb1'), 1);
  setImmediate(() => order.push('cbi'));
  process.nextTick(() => order.push('tick'));
  const end = Date.now() + 5;
  while (Date.now() < end);
  await Promise.all(all);
  print('order', order.join(','));

  print('--- errors');
  for (const [label, f] of [
    ['delay string', () => tp.setTimeout('1')], ['options null', () => tp.setTimeout(1, 0, null)],
    ['options number', () => tp.setImmediate(0, 1)], ['signal', () => tp.setTimeout(1, 0, { signal: {} })],
    ['ref', () => tp.setImmediate(0, { ref: 1 })], ['delay NaN', () => tp.setTimeout(NaN)],
  ]) {
    const p = f();
    print(label, p instanceof Promise);
    await settle(label, p);
  }
  for (const [label, args] of [['interval delay', ['x']], ['interval options', [1, 0, 'o']], ['interval ref', [1, 0, { ref: 'x' }]]]) {
    const it = tp.setInterval(...args);
    await settle(label, it.next());
  }

  print('--- abort');
  const ac = new AbortController();
  ac.abort('early');
  await settle('aborted before', tp.setTimeout(1, 'x', { signal: ac.signal }));
  await settle('aborted before immediate', tp.setImmediate('x', { signal: ac.signal }));
  await settle('aborted before interval', tp.setInterval(1, 'x', { signal: ac.signal }).next());
  const ac2 = new AbortController();
  const during = tp.setTimeout(50, 'x', { signal: ac2.signal });
  setTimeout(() => ac2.abort(new Error('mid')), 1);
  await settle('aborted during', during);
  const ac3 = new AbortController();
  const imm = tp.setImmediate('y', { signal: ac3.signal });
  ac3.abort();
  await settle('aborted immediate', imm);
  const ac4 = new AbortController();
  await settle('not aborted', tp.setTimeout(1, 'fine', { signal: ac4.signal }));
  ac4.abort();
  print('listeners after', require('events').getEventListeners(ac4.signal, 'abort').length);

  print('--- interval');
  let n = 0;
  for await (const v of tp.setInterval(2, 'iv')) {
    n++;
    print('yield', v, n);
    if (n === 3) break;
  }
  const it = tp.setInterval(1, 'manual');
  print('next', JSON.stringify(await it.next()), JSON.stringify(await it.next()));
  print('return', JSON.stringify(await it.return('done')), JSON.stringify(await it.next()));
  const ac5 = new AbortController();
  const it2 = tp.setInterval(1, 'a', { signal: ac5.signal });
  print('first', JSON.stringify(await it2.next()));
  const pending = it2.next();
  ac5.abort('stop');
  await settle('interval aborted', pending);
  print('after abort', JSON.stringify(await it2.next()));
  const it3 = tp.setInterval(1, 'b');
  await settle('interval throw', it3.throw(new Error('thrown in')));
  const ac6 = new AbortController();
  let m = 0;
  try {
    for await (const v of tp.setInterval(1, 'c', { signal: ac6.signal })) {
      if (++m === 2) ac6.abort('loop stop');
    }
  } catch (e) {
    print('loop aborted', err(e), m);
  }

  print('--- scheduler');
  print('wait', await tp.scheduler.wait(1), await tp.scheduler.yield());
  const ac7 = new AbortController();
  ac7.abort();
  await settle('wait aborted', tp.scheduler.wait(1, { signal: ac7.signal }));
  print('end');
}
main();
