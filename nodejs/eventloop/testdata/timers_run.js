// How timers and immediates run: arguments and this, a callback replaced or cleared before it fires,
// refresh, intervals cleared from their callback or rescheduled through _idleTimeout, lists of one
// duration and timers added to one while it runs, exceptions in callbacks (the rest still run, the
// ticks between), immediates cleared or queued while the queue runs, async_hooks' view of each
// (types, ids, triggers, the execution context in a callback, destroy), and the active resources.
const async_hooks = require('async_hooks');
const cases = [];
function next() {
  const c = cases.shift();
  if (c) setImmediate(c);
}
// spin lets the clock pass every timer a case set, so that they fire in one pass of the timers, in
// node as here, whether or not the millisecond turned while the case set them.
const spin = (ms) => { const end = Date.now() + ms; while (Date.now() < end); };

cases.push(() => {
  print('--- args');
  setTimeout(function(a, b) { print('timeout args', a, b, arguments.length, this.constructor.name, this._idleTimeout); }, 1, 'x', 'y');
  setTimeout(function() {
    print('timeout no args', arguments.length);
    setImmediate(function(a, b, c) { print('immediate args', a, b, c, arguments.length, this.constructor.name); }, 1, 2, 3);
    setImmediate(function() { print('immediate no args', arguments.length, this._onImmediate); });
  }, 1);
  setInterval(function(a) { print('interval args', a, this._repeat); clearInterval(this); }, 1, 'z');
  setTimeout(next, 10);
  spin(3);
});

cases.push(() => {
  print('--- replace');
  const a = setTimeout(() => print('a original'), 1);
  a._onTimeout = () => print('a replaced');
  const b = setTimeout(() => print('b original'), 1);
  b._onTimeout = null;
  const c = setTimeout(() => print('c original'), 1);
  c._timerArgs = ['c arg'];
  c._onTimeout = (x) => print('c with args', x);
  let dn = 0;
  // e is looked at from d's second run: a timer of its own could come due before that run when the
  // first pass of the timers is late, in node as here.
  const d = setTimeout(() => {
    print('d repeats', ++dn, d._destroyed, d._idleTimeout);
    if (dn === 2) {
      clearTimeout(d);
      setTimeout(() => { print('e', e._destroyed); next(); }, 1);
    }
  }, 1);
  d._repeat = 2;
  const e = setInterval(() => { print('e runs'); e._repeat = null; }, 1);
  spin(3);
});

cases.push(() => {
  print('--- refresh');
  let n = 0;
  // Far longer than the interval: a tick late by a clock quantum (15.6 ms on Windows) must not let
  // the timeout expire between two refreshes, in node as here.
  const t = setTimeout(() => { print('refreshed fired', n); next(); }, 200);
  const iv = setInterval(() => {
    n++;
    t.refresh();
    if (n === 3) clearInterval(iv);
  }, 5);
});

cases.push(() => {
  print('--- interval');
  let n = 0;
  const iv = setInterval(function() {
    n++;
    print('tick', n, this === iv);
    if (n === 2) this._idleTimeout = 1;
    if (n === 4) { clearInterval(iv); print('cleared', iv._destroyed, iv._idleTimeout); setTimeout(next, 5); }
  }, 3);
});

cases.push(() => {
  print('--- one list');
  const order = [];
  // The 1 ms list is made first: its expiry is then before the 2 ms list's whatever the clock.
  let cleared;
  setTimeout(() => clearTimeout(cleared), 1);
  for (let i = 0; i < 4; i++) setTimeout(() => order.push(i), 2);
  // The print is set with the timer the 3 ms list adds, so that it comes after it whatever the clock.
  setTimeout(() => {
    order.push('first of 3');
    setTimeout(() => order.push('added 3'), 3);
    setTimeout(() => { print('order', order.join(',')); next(); }, 20);
  }, 3);
  setTimeout(() => order.push('second of 3'), 3);
  cleared = setTimeout(() => order.push('cleared'), 2);
});

cases.push(() => {
  print('--- throw');
  process.once('uncaughtException', (e) => {
    print('uncaught', e.message);
    process.once('uncaughtException', (e2) => print('uncaught', e2.message));
  });
  setTimeout(() => {
    print('t1');
    process.nextTick(() => print('tick after t1'));
    throw new Error('from t1');
  }, 1);
  // The immediates are set from a timer, so that they run after the timers whatever the clock.
  setTimeout(() => {
    print('t2');
    Promise.resolve().then(() => print('promise after t2'));
    setImmediate(() => { print('i1'); throw new Error('from i1'); });
    setImmediate(() => { print('i2'); });
  }, 1);
  setTimeout(next, 10);
  spin(3);
});

cases.push(() => {
  print('--- immediates');
  const b = setImmediate(() => print('b never'));
  setImmediate(() => {
    print('a');
    clearImmediate(b);
    setImmediate(() => { print('queued from a'); setTimeout(next, 1); });
    process.nextTick(() => print('tick after a'));
  });
  setImmediate(() => print('c'));
  const d = setImmediate(() => print('d unref', d.hasRef()));
  d.unref();
});

cases.push(() => {
  print('--- hooks');
  const seen = new Map();
  const hook = async_hooks.createHook({
    init(id, type, trigger, resource) {
      if (type !== 'Timeout' && type !== 'Immediate') return;
      seen.set(id, type);
      print('init', type, trigger === async_hooks.executionAsyncId(), resource.constructor.name, typeof resource._onTimeout, typeof resource._onImmediate);
    },
    before(id) { if (seen.has(id)) print('before', seen.get(id), id === async_hooks.executionAsyncId()); },
    after(id) { if (seen.has(id)) print('after', seen.get(id)); },
    destroy(id) { if (seen.has(id)) print('destroy', seen.get(id)); },
  }).enable();
  const outer = async_hooks.executionAsyncId();
  const t = setTimeout(() => {
    print('in timeout', async_hooks.executionAsyncId() === t[Object.getOwnPropertySymbols(t).find((s) => s.description === 'asyncId')],
      async_hooks.triggerAsyncId() === outer, async_hooks.executionAsyncResource() === t);
    const i = setImmediate(() => {
      print('in immediate', async_hooks.executionAsyncResource() === i, async_hooks.triggerAsyncId() !== outer);
      const c = setTimeout(() => print('never'), 1);
      clearTimeout(c);
      const ci = setImmediate(() => print('never'));
      clearImmediate(ci);
      setTimeout(() => { hook.disable(); next(); }, 30);
    });
  }, 1);
});

cases.push(() => {
  print('--- resources');
  const count = () => process.getActiveResourcesInfo().filter((r) => r === 'Timeout' || r === 'Immediate').join(',');
  const a = setTimeout(() => {}, 100);
  const b = setTimeout(() => {}, 100);
  b.unref();
  const c = setImmediate(() => {});
  print('active', count());
  a.unref();
  b.ref();
  print('swapped', count());
  clearTimeout(a);
  clearTimeout(b);
  clearImmediate(c);
  print('none', count());
  const u = setTimeout(() => print('unref fired'), 1);
  u.unref();
  setTimeout(next, 10);
});

cases.push(() => {
  print('--- unref only');
  const t = setTimeout(() => print('never: unref keeps nothing alive'), 50);
  t.unref();
  const i = setImmediate(() => print('unref immediate still runs'));
  i.unref();
});

next();
