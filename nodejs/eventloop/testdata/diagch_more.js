// diagnostics_channel: the module's shape, its classes and their prototypes, argument errors, the
// channel's switch between its inactive and active prototypes, store transforms, and the trace*
// variants' edges.
const util = require('util');
const dc = require('diagnostics_channel');
const { AsyncLocalStorage } = require('async_hooks');
const err = (e) => `${e.name} ${e.code} ${e.message}`;
const tryit = (label, fn) => {
  try { print(label, util.inspect(fn())); } catch (e) { print(label, 'throws', err(e)); }
};

print(Object.keys(dc).join());
for (const k of Object.keys(dc)) print(k, dc[k].name, dc[k].length);
const describe = (o) => {
  for (const k of Reflect.ownKeys(o)) {
    const d = Object.getOwnPropertyDescriptor(o, k);
    const f = d.value || d.get;
    print(' ', String(k), typeof d.value, typeof d.get, d.enumerable, d.configurable, d.writable,
      typeof f === 'function' ? `${f.name}/${f.length}` : '');
  }
};
describe(dc.Channel);
describe(dc.Channel.prototype);
const c = dc.channel('x');
print(util.inspect(c), c instanceof dc.Channel, Object.getPrototypeOf(c) === dc.Channel.prototype);
const fn1 = () => print('fn1');
c.subscribe(fn1);
const active = Object.getPrototypeOf(c);
print(util.inspect(c), c instanceof dc.Channel, active === dc.Channel.prototype, active.constructor.name, active.constructor.length);
describe(active);
print(dc.channel('x') === c, dc.hasSubscribers('x'), dc.hasSubscribers('nope'), c.hasSubscribers);
c.publish(1);
print(c.unsubscribe(() => {}), c.unsubscribe(fn1), util.inspect(c), Object.getPrototypeOf(c) === dc.Channel.prototype);
print(c.unsubscribe(fn1), c.unbindStore({}), c.publish(), c.runStores(1, function (a, b) { return [this, a, b]; }, 't', 2, 3));

tryit('Channel()', () => dc.Channel('y'));
tryit('new Channel', () => { const n = new dc.Channel('z'); return [n, dc.channel('z') === n]; });
tryit('channel(1)', () => dc.channel(1));
tryit('channel({})', () => dc.channel({}));
tryit('channel(sym)', () => { const s = Symbol('s'); return [dc.channel(s), dc.channel(s) === dc.channel(s)]; });
tryit('subscribe bad', () => dc.subscribe('q', 5));
tryit('subscribe bad active', () => { const q = dc.channel('q2'); q.subscribe(() => {}); q.subscribe('nope'); });
tryit('unsubscribe unknown', () => dc.unsubscribe('never', () => {}));
tryit('hasInstance', () => [dc.Channel[Symbol.hasInstance]({}), dc.Channel[Symbol.hasInstance](Object.create(dc.Channel.prototype)), ({}) instanceof dc.Channel]);

const als = new AsyncLocalStorage();
const s = dc.channel('stores');
s.bindStore(als);
print(s._stores.size, util.inspect(s._subscribers), Object.getPrototypeOf(s).constructor.name, s.hasSubscribers);
s.runStores('data', () => print('store', als.getStore()));
s.bindStore(als, (d) => ({ wrapped: d }));
s.runStores('data', () => print('store2', util.inspect(als.getStore())));
process.on('uncaughtException', (e) => print('uncaught', e.message));
s.bindStore(als, () => { throw new Error('transform'); });
s.runStores('data', () => print('store3', als.getStore()));
print(s.unbindStore(als), s.unbindStore(als), Object.getPrototypeOf(s) === dc.Channel.prototype);
const als2 = new AsyncLocalStorage();
const s2 = dc.channel('stores2');
s2.bindStore(als, (d) => 'a:' + d);
s2.bindStore(als2, (d) => 'b:' + d);
s2.subscribe((m) => print('sub', m, als.getStore(), als2.getStore()));
print(s2.runStores('m', function (x) { return [als.getStore(), als2.getStore(), x, this]; }, 'self', 'arg'));

describe(dc.tracingChannel('t1'));
describe(Object.getPrototypeOf(dc.tracingChannel('t1')));
const t = dc.tracingChannel('t');
print(util.inspect(t), t.start === dc.channel('tracing:t:start'), t.hasSubscribers);
tryit('tracing(5)', () => dc.tracingChannel(5));
tryit('tracing(null)', () => dc.tracingChannel(null));
tryit('tracing({})', () => dc.tracingChannel({}));
tryit('tracing(chs)', () => {
  const chs = { start: dc.channel('a1'), end: dc.channel('a2'), asyncStart: dc.channel('a3'), asyncEnd: dc.channel('a4'), error: dc.channel('a5') };
  const tc = dc.tracingChannel(chs);
  return [tc.start === chs.start, tc.error === chs.error];
});
tryit('tracing(bad member)', () => dc.tracingChannel({ start: dc.channel('b1'), end: {} }));
tryit('traceSync none', () => t.traceSync(function (a) { return [this, a]; }, undefined, 'th', 1));
tryit('traceSync bad fn', () => t.traceSync(5));
const log = [];
const fmt = (m) => JSON.stringify(m, (k, v) => (v instanceof Error ? 'Error:' + v.message : v === undefined ? '<undefined>' : v));
const handlers = {
  start: (m) => log.push('start ' + fmt(m)),
  end: (m) => log.push('end ' + fmt(m)),
  asyncStart: (m) => log.push('asyncStart ' + fmt(m)),
  asyncEnd: (m) => log.push('asyncEnd ' + fmt(m)),
  error: (m) => log.push('error ' + m.error),
};
t.subscribe(handlers);
print(t.hasSubscribers);
tryit('traceSync', () => t.traceSync(() => 'r'));
tryit('traceSync ctx', () => t.traceSync((x) => x, { k: 1 }, null, 'v'));
tryit('traceSync throw', () => t.traceSync(() => { throw 'oops'; }, { k: 2 }));
tryit('traceSync bad fn sub', () => t.traceSync(5, { k: 3 }));
tryit('traceCallback bad cb', () => t.traceCallback((cb) => cb(), 0, {}, null, 5));
tryit('traceCallback default pos', () => t.traceCallback(function (a, cb) { cb.call('cbthis', null, a + 1); return 'ret'; }, undefined, { k: 4 }, null, 1, function (e, r) { log.push('cb ' + e + ' ' + r + ' ' + this); }));
tryit('traceCallback pos 1', () => t.traceCallback((a, cb, b) => cb(new Error('cberr'), b), 1, { k: 5 }, null, 1, (e, r) => log.push('cb2 ' + e.message + ' ' + r), 3));
print(log.splice(0).join('\n'));
(async () => {
  const p1 = t.tracePromise(async (x) => x * 2, { k: 6 }, null, 21);
  print('p1 is promise', p1 instanceof Promise);
  print('p1', await p1);
  const p2 = t.tracePromise(() => ({ then(res) { res('thenable'); } }), { k: 7 });
  print('p2', await p2);
  const p3 = t.tracePromise(() => 'plain', { k: 8 });
  print('p3', await p3);
  try { await t.tracePromise(async () => { throw new Error('rej'); }, { k: 9 }); } catch (e) { print('p4', e.message); }
  try { t.tracePromise(() => { throw new Error('sync'); }, { k: 10 }); } catch (e) { print('p5', e.message); }
  print(log.splice(0).join('\n'));
  print(t.unsubscribe(handlers), t.unsubscribe(handlers), t.hasSubscribers, t.unsubscribe({}), t.subscribe({}));
  print(util.inspect(t.start), Object.getPrototypeOf(t.start) === dc.Channel.prototype);
})();
