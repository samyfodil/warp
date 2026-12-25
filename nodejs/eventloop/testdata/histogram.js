// perf_hooks histograms: createHistogram's RecordableHistogram and monitorEventLoopDelay's
// ELDHistogram, their handles (internalBinding('performance')), and their clones.
const { createHistogram, monitorEventLoopDelay } = require('perf_hooks');
const ah = require('async_hooks');
const { format, inspect } = require('util');
const log = (...a) => console.log(format(...a));
const t = (n, f) => { try { log(n, f()); } catch (e) { log(n, 'throws', e.name, e.code, e.message); } };
const stats = (h) => [h.min, h.max, h.mean, h.stddev, h.count, h.exceeds, [...h.percentiles]];
const handleOf = (o) => Object.getOwnPropertySymbols(o).map((s) => o[s]).find((v) => v && typeof v === 'object' && typeof v.reset === 'function');
const resources = () => process.getActiveResourcesInfo().filter((n) => n === 'IntervalHistogram');

t('create', () => { const h = createHistogram(); return [h.min, h.max, h.mean, h.count, h.exceeds, h.stddev]; });
t('create bad', () => createHistogram({ lowest: 0 }));
t('create bad highest', () => createHistogram({ lowest: 10, highest: 15 }));
t('create bad figures', () => createHistogram({ figures: 6 }));
const h = createHistogram({ lowest: 1, highest: 1000, figures: 3 });
for (const v of [1, 5, 5, 10, 100, 999]) h.record(v);
t('stats', () => [...stats(h), h.percentile(50), h.percentile(99), h.minBigInt, h.countBigInt]);
t('record bad', () => h.record(0));
t('record big', () => { h.record(5000); return [h.max, h.count, h.exceeds, h.exceedsBigInt]; });
t('record bigint', () => { h.record(7n); return h.count; });
t('record bigint 0', () => h.record(0n));
t('record bigint -1', () => h.record(-1n));
t('record bigint 2^64', () => h.record(2n ** 64n));
t('record bigint 2^63', () => h.record(2n ** 63n));
t('record float', () => h.record(1.5));
t('percentile bad', () => h.percentile(0));
t('percentile big', () => h.percentile(101));
t('inspect', () => inspect(h));
t('json', () => JSON.stringify(h.toJSON()));

const c = structuredClone(h);
t('clone', () => [c.constructor.name, c.count, c.min, c.max, typeof c.record, c.percentile(50)]);
h.record(3);
t('clone shared', () => [c.count, h.count]);
t('add', () => { const a = createHistogram(); a.record(2); a.add(h); return [a.count, a.min, a.max, a.exceeds]; });
t('add self', () => { const a = createHistogram(); a.record(2); a.record(9); a.add(a); return [a.count, [...a.percentiles]]; });
t('add bad', () => { const a = createHistogram(); a.add({}); });
t('add narrow', () => {
  const a = createHistogram({ lowest: 1, highest: 100, figures: 1 });
  a.add(h);
  return [a.count, a.exceeds, a.max, [...a.percentiles]];
});
t('reset', () => { const a = createHistogram(); a.record(2); a.reset(); return [a.count, a.min, a.max]; });
t('delta', () => { const a = createHistogram(); a.recordDelta(); return a.count; });
t('delta 2', () => { const a = createHistogram(); a.recordDelta(); a.recordDelta(); return [a.count, a.min > 0]; });

t('coarse', () => {
  const a = createHistogram({ lowest: 1000, highest: 1e9, figures: 2 });
  for (const v of [1000, 1234, 5678, 99999, 123456, 7654321, 987654321, 5e8]) a.record(v);
  return [...stats(a), a.percentile(10), a.percentile(50), a.percentile(90), a.percentile(100), a.percentileBigInt(50), [...a.percentilesBigInt]];
});
t('bigint bounds', () => {
  const a = createHistogram({ lowest: 1n, highest: 1000n, figures: 3 });
  a.record(500); a.record(2000n);
  return [a.count, a.exceeds, a.max, a.maxBigInt];
});
t('big values', () => {
  const a = createHistogram();
  for (const v of [1, 2 ** 40, 2 ** 52, Number.MAX_SAFE_INTEGER]) a.record(v);
  return [...stats(a), a.maxBigInt, a.percentileBigInt(100)];
});
t('many', () => {
  const a = createHistogram({ figures: 2 });
  for (let i = 1; i <= 2000; i++) a.record(i * i);
  return [...stats(a), a.percentile(99.9)];
});
t('empty', () => {
  const a = createHistogram();
  return [a.percentile(50), [...a.percentiles], [...a.percentilesBigInt], a.minBigInt, a.maxBigInt, a.exceedsBigInt, a.countBigInt];
});

const rh = handleOf(createHistogram());
t('handle', () => [rh.constructor.name, Object.keys(rh), Object.getOwnPropertyNames(Object.getPrototypeOf(rh)).sort()]);

const types = [];
const hk = ah.createHook({ init(id, type) { if (type === 'ELDHISTOGRAM') types.push(type); } }).enable();
const m = monitorEventLoopDelay({ resolution: 5 });
hk.disable();
t('eld init', () => types);
t('eld bad', () => monitorEventLoopDelay({ resolution: 0 }));
t('eld res0', resources);
const hs = handleOf(m);
t('eld handle', () => {
  const p = Object.getPrototypeOf(hs);
  const pp = Object.getPrototypeOf(p);
  return [hs.constructor.name, Object.keys(hs), Object.getOwnPropertyNames(p).sort(), Object.getOwnPropertyNames(pp).sort(), hs.hasRef()];
});
t('eld', () => [m.constructor.name, typeof m.enable, m.enable(), m.enable(), m.disable(), m.count]);
t('eld clone', () => { const mc = structuredClone(m); return [mc.constructor.name, typeof mc.enable, mc.count]; });
m.enable();
t('eld res1', () => [resources(), hs.hasRef()]);

const { port1, port2 } = new MessageChannel();
port2.once('message', (x) => { log('port', x.constructor.name, x.count); port2.close(); });
port1.postMessage(h);

setTimeout(() => {
  const s = Date.now(); while (Date.now() - s < 60);
  // The monitor's timer ticks at the clock's quantum (15.6 ms on Windows), late on a loaded machine:
  // its samples are waited for, not a fixed time.
  setTimeout(function check() {
    if (m.count <= 3 && Date.now() - s < 5000) return setTimeout(check, 10);
    m.disable();
    const n = m.count;
    log('eld ran', n > 3, m.min > 1e6, m.max >= 50e6, m.max >= m.min, m.mean > 0, m.percentile(50) >= m.min, m.exceeds);
    const mc = structuredClone(m);
    log('eld clone shared', mc.count === n, mc.max === m.max);
    setTimeout(() => {
      log('eld stopped', m.count === n);
      m.reset();
      log('eld reset', m.count, m.min, m.max);
      hs.ref();
      log('eld ref', hs.hasRef(), resources());
      hs.unref();
      hs.close(() => log('eld closed', hs.hasRef(), resources()));
      log('eld closing', hs.hasRef(), m.enable(), m.count);
    }, 30);
  }, 30);
}, 30);
