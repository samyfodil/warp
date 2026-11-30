// EventEmitter's shape, the static helpers on EventTargets, EventEmitterAsyncResource, events.on's
// watermarks, close events and signals, captureRejections, and the unhandled 'error' paths.
const EE = require('events');
const { once, on, getEventListeners, getMaxListeners, setMaxListeners, EventEmitterAsyncResource, addAbortListener } = EE;
const desc = (o, k) => { const d = Object.getOwnPropertyDescriptor(o, k); return d ? [typeof d.value, typeof d.get, typeof d.set, d.writable, d.enumerable, d.configurable].join() : 'none'; };
print(Object.keys(EE).join());
print(Reflect.ownKeys(EE).map(String).join());
for (const k of Reflect.ownKeys(EE)) print(' ', String(k), desc(EE, k));
print(Reflect.ownKeys(EE.prototype).map(String).join());
for (const k of Reflect.ownKeys(EE.prototype)) { const v = EE.prototype[k]; print(' ', String(k), desc(EE.prototype, k), typeof v === 'function' ? [v.name, v.length, 'prototype' in v].join() : String(v)); }
for (const [k, f] of [['EE', EE], ['once', once], ['on', on], ['getEventListeners', getEventListeners], ['getMaxListeners', getMaxListeners], ['setMaxListeners', setMaxListeners], ['init', EE.init], ['listenerCount', EE.listenerCount], ['addAbortListener', addAbortListener]]) {
  print(k, JSON.stringify(f.name), f.length, 'prototype' in f, Reflect.ownKeys(f).length, Object.prototype.toString.call(f));
}
print(addAbortListener === require('events').addAbortListener, EE.EventEmitter === EE, EE.captureRejectionSymbol === Symbol.for('nodejs.rejection'), typeof EE.errorMonitor);
const e = new EE();
print(Reflect.ownKeys(e).map(String).join(), JSON.stringify(e), Object.getPrototypeOf(e._events));
const w = () => {}; e.once('x', w);
const raw = e.rawListeners('x')[0];
print(raw.name, raw.length, raw.listener === w, 'prototype' in raw, e.listeners('x')[0] === w, e.listenerCount('x'), e.listenerCount('x', w), e.eventNames());
class Sub extends EE { constructor() { super({ captureRejections: true }); } }
const s = new Sub();
print(s instanceof EE, Object.getOwnPropertySymbols(s).map(String).join(), s[Object.getOwnPropertySymbols(s).find((x) => String(x) === 'Symbol(kCapture)')]);
function Old() { EE.call(this); }
Object.setPrototypeOf(Old.prototype, EE.prototype);
const o = new Old(); o.on('a', () => print('old style emitted')); o.emit('a');
try { EE.prototype.emit.call({}, 'error', new Error('bare')); } catch (err) { print('bare error:', err.message); }
try { new EE().emit('error', 'not an error'); } catch (err) { print(err.code, err.message, err.context); }
try { new EE().emit('error'); } catch (err) { print(err.code, err.message); }
try { new EE().emit('error', { custom: 1 }); } catch (err) { print(err.code, err.message); }
const er = new Error('boom');
try { new EE().emit('error', er); } catch (err) { print(err === er, Object.getOwnPropertySymbols(err).map(String).join()); }
const big = new EE(); big.setMaxListeners(1);
process.once('warning', (wr) => print('warning:', wr.name, wr.emitter === big, wr.type, wr.count, wr.message.split('. ')[0]));
big.on('z', () => {}); big.on('z', () => {});
const et = new EventTarget(); const l1 = () => {}; et.addEventListener('foo', l1);
print('getEventListeners ET', getEventListeners(et, 'foo').length, getEventListeners(et, 'foo')[0] === l1, getMaxListeners(et));
setMaxListeners(5, et); print('ET max', getMaxListeners(et));
for (const bad of [{}, 1, null]) { try { getEventListeners(bad, 'x'); } catch (err) { print(err.code, err.message.slice(0, 90)); } }
for (const bad of [{}, undefined]) { try { getMaxListeners(bad); } catch (err) { print(err.code, err.message.slice(0, 90)); } }
try { setMaxListeners(1, {}); } catch (err) { print(err.code, err.message.slice(0, 90)); }
for (const v of [-1, 'x', NaN]) { try { EE.defaultMaxListeners = v; } catch (err) { print(err.code, err.message); } }
print(EE.defaultMaxListeners);
try { EE.captureRejections = 'yes'; } catch (err) { print(err.code, err.message); }
(async () => {
  const cr = new EE({ captureRejections: true });
  cr.on('error', (err) => print('captured rejection:', err.message));
  cr.on('ev', async () => { throw new Error('async fail'); });
  cr.emit('ev');
  const cr2 = new EE({ captureRejections: true });
  cr2[Symbol.for('nodejs.rejection')] = (err, type, ...args) => print('kRejection', err.message, type, args.join());
  cr2.on('ev2', () => Promise.reject(new Error('r2')));
  cr2.emit('ev2', 1, 2);
  await new Promise((r) => setTimeout(r, 10));
  const ac = new AbortController();
  const p = once(new EE(), 'never', { signal: ac.signal });
  ac.abort('why');
  try { await p; } catch (err) { print('once abort', err.name, err.code, err.cause); }
  try { await once(new EE(), 'x', { signal: AbortSignal.abort('pre') }); } catch (err) { print('once preaborted', err.name, err.cause); }
  try { await once(new EE(), 'x', 5); } catch (err) { print(err.code, err.message); }
  const et2 = new EventTarget();
  setTimeout(() => et2.dispatchEvent(new Event('ping')), 1);
  const [ev] = await once(et2, 'ping'); print('once on ET', ev.type);
  const em = new EE();
  const it = on(em, 'data', { highWaterMark: 2, lowWaterMark: 1, close: ['end'] });
  em.pause = () => print('paused'); em.resume = () => print('resumed');
  const wm = it[Symbol.for('nodejs.watermarkData')];
  print('wm', wm.size, wm.low, wm.high, wm.isPaused, Object.keys(wm).join(), typeof Object.getOwnPropertyDescriptor(wm, 'size').get);
  em.emit('data', 1); em.emit('data', 2); em.emit('data', 3);
  print('wm after 3', wm.size, wm.isPaused);
  for await (const v of it) { print('got', v); if (v[0] === 3) setTimeout(() => em.emit('end'), 1); }
  print('done iterating', em.listenerCount('data'), em.listenerCount('end'), em.listenerCount('error'));
  print(Object.keys(it).join(), it.next.name, it.next.length, it.return.name, it.throw.length, Object.getPrototypeOf(Object.getPrototypeOf(it)) === Object.prototype);
  const it2 = on(new EE(), 'x');
  try { it2.throw('nope'); } catch (err) { print(err.code, err.message); }
  print(JSON.stringify(await it2.return()), JSON.stringify(await it2.next()));
  for (const opts of [{ highWaterMark: 0 }, { lowWaterMark: 1.5 }, 'x']) { try { on(new EE(), 'x', opts); } catch (err) { print(err.code, err.message); } }
  const ac2 = new AbortController(); const em3 = new EE();
  const it3 = on(em3, 'y', { signal: ac2.signal });
  setTimeout(() => ac2.abort(), 1);
  try { for await (const v of it3) print('never', v); } catch (err) { print('on abort', err.name); }
  const ear = new EventEmitterAsyncResource({ name: 'X' });
  print(ear instanceof EE, typeof ear.asyncId, typeof ear.triggerAsyncId, ear.asyncResource.eventEmitter === ear, ear.asyncResource.constructor.name, Object.getPrototypeOf(EventEmitterAsyncResource) === EE);
  ear.on('q', function (a) { print('ear emit', a, this === ear); }); ear.emit('q', 7);
  try { EventEmitterAsyncResource(); } catch (err) { print(err.constructor.name, err.message); }
  try { new EventEmitterAsyncResource(); } catch (err) { print(err.code, err.message); }
  class MyEAR extends EventEmitterAsyncResource {}
  print(new MyEAR().asyncResource.type, new EventEmitterAsyncResource('Named').asyncResource.type);
  print(EventEmitterAsyncResource.name, EventEmitterAsyncResource.length, Object.getOwnPropertyNames(EventEmitterAsyncResource.prototype).join(), desc(EventEmitterAsyncResource, 'prototype'));
  const ab = new AbortController(); let fired = 0;
  const d = addAbortListener(ab.signal, () => fired++); print(Object.getPrototypeOf(d), typeof d[Symbol.dispose], d[Symbol.dispose].name);
  d[Symbol.dispose](); ab.abort(); print('fired after dispose', fired);
  const d2 = addAbortListener(AbortSignal.abort(), () => print('aborted listener ran')); d2[Symbol.dispose]();
  try { addAbortListener(); } catch (err) { print(err.code, err.message); }
})();
