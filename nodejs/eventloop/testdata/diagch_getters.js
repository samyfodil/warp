// Whether a trace method traces, with hasSubscribers redefined or shadowed, and on receivers of the
// tracing channel prototype whose channels are accessors, null, plain objects or proxies: a traced
// call leaves result (or error) on its context; the code a read of hasSubscribers runs runs as often
// as node runs it.
'use strict';
const dc = require('diagnostics_channel');
const log = (...a) => print(require('util').format(...a));
let calls = 0;
const counted = (v) => ({ get() { calls++; return v; }, configurable: true });
const f = (a) => a;
const keys = (c) => Object.keys(c).join('|');
async function probe(name, tc) {
  calls = 0;
  const out = [];
  const step = (label, run) => {
    const c = {};
    try {
      const v = run(c);
      out.push(label + ':' + keys(c));
      return v;
    } catch (e) {
      out.push(label + ':' + keys(c) + ':' + e.message);
    }
  };
  step('sync', (c) => tc.traceSync(f, c, null, 1));
  step('cb', (c) => tc.traceCallback((cb) => cb(null, 2), 0, c, null, () => {}));
  let c3;
  const p = step('promise', (c) => { c3 = c; return tc.tracePromise(async () => 3, c, null); });
  log(name, out.join(' '), calls);
  if (p) {
    await p.then(() => log(name, 'settled', keys(c3)), (e) => log(name, 'rejected', e.message));
  }
}
const tracingProto = Object.getPrototypeOf(dc.tracingChannel('g:proto'));
const channelProto = Object.getPrototypeOf(dc.channel('g:inactive'));
const saved = (o) => Object.getOwnPropertyDescriptor(o, 'hasSubscribers');
let made = 0;
// like is a receiver of the tracing channel prototype with new channels, some replaced.
function like(over) {
  const props = {};
  for (const n of ['start', 'end', 'asyncStart', 'asyncEnd', 'error']) {
    props[n] = n in over ? over[n] : { value: dc.channel('g:like' + made++ + ':' + n) };
  }
  return Object.create(tracingProto, props);
}
(async () => {
  await probe('plain', dc.tracingChannel('g:plain'));

  const tracingDesc = saved(tracingProto);
  Object.defineProperty(tracingProto, 'hasSubscribers', counted(true));
  await probe('tracing getter true', dc.tracingChannel('g:t1'));
  Object.defineProperty(tracingProto, 'hasSubscribers', counted(0));
  await probe('tracing getter 0', dc.tracingChannel('g:t2'));
  Object.defineProperty(tracingProto, 'hasSubscribers', tracingDesc);

  const channelDesc = saved(channelProto);
  Object.defineProperty(channelProto, 'hasSubscribers', counted(1));
  await probe('channel getter 1', dc.tracingChannel('g:c1'));
  Object.defineProperty(channelProto, 'hasSubscribers', counted(''));
  await probe('channel getter empty', dc.tracingChannel('g:c2'));
  Object.defineProperty(channelProto, 'hasSubscribers', channelDesc);

  const own = dc.tracingChannel('g:own');
  Object.defineProperty(own, 'hasSubscribers', { value: 0 });
  await probe('own data 0', own);
  const ownTrue = dc.tracingChannel('g:owntrue');
  Object.defineProperty(ownTrue, 'hasSubscribers', { value: true });
  await probe('own data true', ownTrue);

  const shadowed = dc.tracingChannel('g:shadowed');
  Object.defineProperty(shadowed.end, 'hasSubscribers', { value: 'yes' });
  await probe('channel own data', shadowed);

  await probe('like', like({}));
  await probe('channel accessor', like({ error: counted(dc.channel('g:acc')) }));
  await probe('null channels', like({ start: { value: null }, asyncEnd: { value: undefined } }));
  await probe('object channel', like({ end: { value: { hasSubscribers: true } } }));
  await probe('falsy object channel', like({ end: { value: { hasSubscribers: 0 } } }));
  const target = dc.channel('g:proxied');
  await probe('proxy channel', like({ start: { value: new Proxy(target, { get(t, k, r) { calls++; return Reflect.get(t, k, r); } }) } }));
  await probe('no channels', Object.create(tracingProto));

  const protoProxy = dc.tracingChannel('g:protoproxy');
  Object.setPrototypeOf(protoProxy, new Proxy(tracingProto, {}));
  await probe('proxy prototype', protoProxy);

  const sub = dc.tracingChannel('g:sub');
  const handlers = { start() {} };
  sub.subscribe(handlers);
  await probe('subscribed', sub);
  sub.unsubscribe(handlers);
  await probe('unsubscribed', sub);
})();
