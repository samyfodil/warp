// internal/histogram, internal/perf/event_loop_delay, timerify, event_loop_utilization and
// resource_timing: the exports' shapes, what each throws and its node frames, histograms and their
// clones, the delay monitor, timerified functions and their entries, event loop utilization and
// resource timing entries. Under node it runs with --expose-internals; warp's test hands it the modules.
const { histogram, eld, timerify, elu, resource } = globalThis.perfInternals ?? {
  histogram: require('internal/histogram'),
  eld: require('internal/perf/event_loop_delay'),
  timerify: require('internal/perf/timerify'),
  elu: require('internal/perf/event_loop_utilization'),
  resource: require('internal/perf/resource_timing'),
};
const perfHooks = require('perf_hooks');
const util = require('util');
const eluAtStart = perfHooks.performance.eventLoopUtilization();
const eluAtStartUtil = perfHooks.performance.eventLoopUtilization({ idle: 1, active: 2 }, { idle: 0, active: 1 });
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main|run|step\d) /.test(l) || /node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
    // A user frame's receiver type is left out: node 23 names a function receiver "Function", V8 14 by its name.
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(?:[^\s.]+\.)?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const show = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', typeof v === 'function' ? `[function ${v.name}]` : typeof v === 'string' ? v : util.inspect(v));
  } catch (e) {
    print(label, head(e), '|', e && e.code, '|', e && e.name, '|', frames(e));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const v = (x) => (typeof x === 'function' ? 'fn:' + x.name : x !== null && typeof x === 'object' ? 'object' : String(x));
  return Object.keys(d).map((x) => `${x}=${v(d[x])}`).join(',');
};
const isCtor = (f) => {
  try {
    Reflect.construct(String, [], f);
    return true;
  } catch {
    return false;
  }
};
const shape = (f) => {
  if (typeof f !== 'function') return `${typeof f} ${typeof f === 'symbol' ? String(f) : util.inspect(f)}`;
  let s = `${typeof f} ${f.name} ${f.length} own:${Reflect.ownKeys(f).map(String).join('/')} ctor:${isCtor(f)}`;
  if (f.prototype) {
    s += ` proto:${Reflect.ownKeys(f.prototype).map((k) => `${String(k)}{${desc(f.prototype, k)}}`).join('/')}`;
    s += ` parent:${Object.getPrototypeOf(f.prototype)?.constructor?.name}`;
  }
  return s;
};
const tick = () => new Promise((resolve) => setImmediate(resolve));
const num = (x) => (typeof x !== 'number' ? typeof x : x === -1 || x !== x ? String(x) : x >= 0 ? 'n>=0' : 'n<0');
const nums = (s) => s.replace(/-?\d+(\.\d+)?(e[+-]?\d+)?/g, 'N');
const own = (o) => Reflect.ownKeys(o).map(String).join(',');
const entry = (m) => `${m.constructor.name} ${m.name} ${m.entryType} ${m.startTime} ${m.duration} ${JSON.stringify(m.detail)}`;
const symbolsOf = (o) => Reflect.ownKeys(o).map((k) => (typeof k === 'symbol' ? k.description : k)).join(',');
const stats = (h) => [h.min, h.max, h.mean, h.stddev, h.count, h.exceeds, [...h.percentiles]];
const getter = (o, k) => Object.getOwnPropertyDescriptor(o, k).get;
const trap = new Proxy({}, { get(o, k) { throw new Error(`trap ${String(k)}`); } });
const { Histogram, RecordableHistogram, ClonedHistogram, ClonedRecordableHistogram, isHistogram, kHandle, kMap } = histogram;

function step1() {
  print('histogram', Object.keys(histogram).join(','));
  for (const k of Object.keys(histogram)) print(' ', k, shape(histogram[k]));
  print('eld', shape(eld));
  print('timerify', shape(timerify));
  print('elu', Object.keys(elu).join(','));
  for (const k of Object.keys(elu)) print(' ', k, shape(elu[k]));
  print('resource', Object.keys(resource).join(','));
  for (const k of Object.keys(resource)) print(' ', k, shape(resource[k]));
  const { performance } = perfHooks;
  print('same', perfHooks.createHistogram === histogram.createHistogram, perfHooks.monitorEventLoopDelay === eld,
    performance.timerify === timerify, performance.eventLoopUtilization === elu.eventLoopUtilization,
    performance.markResourceTiming === resource.markResourceTiming,
    perfHooks.PerformanceResourceTiming === resource.PerformanceResourceTiming);
  print('perf proto', ['eventLoopUtilization', 'nodeTiming', 'markResourceTiming', 'timerify']
    .map((k) => `${k}{${desc(Object.getPrototypeOf(performance), k)}}`).join(' '));
}

function step2() {
  const { createHistogram } = perfHooks;
  show('new Histogram', () => new Histogram());
  show('Histogram()', () => Histogram());
  show('new RecordableHistogram', () => new RecordableHistogram());
  show('RecordableHistogram()', () => RecordableHistogram());
  for (const k of ['count', 'min', 'maxBigInt', 'percentiles']) {
    show(`${k} on {}`, () => getter(Histogram.prototype, k).call({}));
    show(`${k} on undefined`, () => getter(Histogram.prototype, k).call(undefined));
  }
  show('count on trap', () => getter(Histogram.prototype, 'count').call(trap));
  show('reset on 1', () => Histogram.prototype.reset.call(1));
  show('percentile on {}', () => Histogram.prototype.percentile.call({}, 50));
  show('isHistogram', () => [isHistogram({}), isHistogram(null), isHistogram(createHistogram()), isHistogram({ [kHandle]: 0 })]);
  const h = createHistogram();
  for (const v of [1, 2, 3, 50, 999]) h.record(v);
  print('stats', ...stats(h).map(String));
  show('own', () => symbolsOf(h));
  show('ctor own', () => [desc(h, 'constructor'), Object.keys(h).join(',')]);
  show('percentile x', () => h.percentile('x'));
  show('percentile NaN', () => h.percentile(NaN));
  show('percentile 0', () => h.percentile(0));
  show('percentileBigInt 101', () => h.percentileBigInt(101));
  show('percentile 50', () => [h.percentile(50), h.percentileBigInt(100)]);
  show('record on {}', () => RecordableHistogram.prototype.record.call({}, 1));
  show('record on undefined', () => RecordableHistogram.prototype.record.call(undefined, 1));
  show('record x', () => h.record('x'));
  show('record 0', () => h.record(0));
  show('record 1.5', () => h.record(1.5));
  show('record 2**53', () => h.record(2 ** 53));
  show('record -1n', () => h.record(-1n));
  show('record 5n', () => { h.record(5n); return h.count; });
  show('recordDelta on {}', () => RecordableHistogram.prototype.recordDelta.call({}));
  show('add on {}', () => RecordableHistogram.prototype.add.call({}, h));
  show('add {}', () => h.add({}));
  show('add undefined', () => h.add(undefined));
  show('add', () => { const a = createHistogram(); a.record(7); a.add(h); return [a.count, a.min, a.max]; });
  show('json', () => JSON.stringify(h));
  show('toJSON on {}', () => Histogram.prototype.toJSON.call({}));
  show('toJSON on map', () => Histogram.prototype.toJSON.call({ count: 1, percentiles: new Map([[1, 2]]) }));
  show('inspect', () => util.inspect(h));
  show('inspect nested', () => util.inspect({ a: h }, { depth: 0 }));
  show('inspect deep', () => util.inspect({ a: { b: h } }, { depth: 1 }));
  show('inspect direct', () => h[util.inspect.custom](1, {}));
  show('inspect direct -1', () => h[util.inspect.custom](-1, {}) === h);
  show('inspect direct no options', () => h[util.inspect.custom](1));
  show('reset', () => { const a = createHistogram(); a.record(3); a.reset(); return [a.count, a.min, a.max]; });

  show('create null', () => createHistogram(null));
  show('create lowest 0', () => createHistogram({ lowest: 0 }));
  show('create lowest 1.5', () => createHistogram({ lowest: 1.5 }));
  show('create lowest x', () => createHistogram({ lowest: '1' }));
  show('create lowest 2**53', () => createHistogram({ lowest: 2 ** 53 }));
  show('create highest', () => createHistogram({ lowest: 10, highest: 15 }));
  show('create lowest 10n highest 15', () => createHistogram({ lowest: 10n, highest: 15 }));
  show('create lowest 10 highest 15n', () => createHistogram({ lowest: 10, highest: 15n }));
  show('create lowest 10n highest 15n', () => createHistogram({ lowest: 10n, highest: 15n }));
  show('create lowest 10n highest 25n', () => { const a = createHistogram({ lowest: 10n, highest: 25n }); a.record(12); return [a.count, a.min]; });
  show('create figures 0', () => createHistogram({ figures: 0 }));
  show('create figures 6', () => createHistogram({ figures: 6 }));
  show('create getter', () => createHistogram({ get lowest() { throw new Error('lowest getter'); } }));
  show('create highest getter', () => createHistogram({ get highest() { throw new Error('highest getter'); } }));
  show('create figures getter', () => createHistogram({ get figures() { throw new Error('figures getter'); } }));
  const reads = [];
  createHistogram(new Proxy({}, { get(o, k) { reads.push(String(k)); return undefined; } }));
  print('create reads', reads.join(','));

  const handle = h[kHandle];
  show('cloned', () => { const c = new ClonedHistogram(); return [Object.getPrototypeOf(c) === Histogram.prototype, symbolsOf(c), c.count]; });
  show('cloned call', () => { const c = ClonedHistogram(handle); return [c.count === h.count, symbolsOf(c), c instanceof Histogram, typeof c.record]; });
  show('cloned recordable', () => {
    const c = new ClonedRecordableHistogram(handle);
    return [c.count === h.count, symbolsOf(c), desc(c, 'constructor'), Object.getPrototypeOf(c) === RecordableHistogram.prototype];
  });
  show('cloned proto', () => [symbolsOf(ClonedHistogram.prototype), symbolsOf(ClonedRecordableHistogram.prototype)]);
  show('cloned deserialize', () => {
    const k = Reflect.ownKeys(ClonedHistogram.prototype).find((x) => typeof x === 'symbol');
    const f = ClonedHistogram.prototype[k];
    return [f.name, f.length, f(), desc(ClonedHistogram.prototype, k)];
  });
  show('clone', () => { const c = structuredClone(h); return [c.constructor.name, c.count === h.count, symbolsOf(c)]; });
  show('deserialize', () => {
    const k = Reflect.ownKeys(Histogram.prototype).filter((x) => typeof x === 'symbol');
    const o = Object.create(Histogram.prototype);
    o[k[2]]({ handle });
    return [k.map((s) => s.description).join(','), o.count === h.count];
  });
  show('deserialize undefined', () => {
    const k = Reflect.ownKeys(Histogram.prototype).filter((x) => typeof x === 'symbol');
    return Histogram.prototype[k[2]].call({});
  });
  show('deserialize null', () => {
    const k = Reflect.ownKeys(RecordableHistogram.prototype).filter((x) => typeof x === 'symbol');
    return RecordableHistogram.prototype[k[1]].call({}, null);
  });
  show('kClone', () => {
    const k = Reflect.ownKeys(Histogram.prototype).filter((x) => typeof x === 'symbol');
    const d = h[k[1]]();
    const rk = Reflect.ownKeys(RecordableHistogram.prototype).filter((x) => typeof x === 'symbol');
    const rd = RecordableHistogram.prototype[rk[0]].call(h);
    return [Object.keys(d).join(','), d.deserializeInfo, d.data.handle === handle, rd.deserializeInfo, Object.keys(rd.data).join(',')];
  });
}

function step3() {
  const { monitorEventLoopDelay } = perfHooks;
  const m = monitorEventLoopDelay();
  const ELDHistogram = Object.getPrototypeOf(m).constructor;
  print('ELDHistogram', shape(ELDHistogram));
  show('new ELDHistogram', () => new ELDHistogram());
  show('ELDHistogram()', () => ELDHistogram());
  show('monitor null', () => monitorEventLoopDelay(null));
  show('monitor 0', () => monitorEventLoopDelay({ resolution: 0 }));
  show('monitor x', () => monitorEventLoopDelay({ resolution: 'x' }));
  show('monitor 1.5', () => monitorEventLoopDelay({ resolution: 1.5 }));
  show('monitor getter', () => monitorEventLoopDelay({ get resolution() { throw new Error('resolution getter'); } }));
  show('own', () => symbolsOf(m));
  show('enable on {}', () => ELDHistogram.prototype.enable.call({}));
  show('enable on undefined', () => ELDHistogram.prototype.enable.call(undefined));
  show('disable on {}', () => ELDHistogram.prototype.disable.call({}));
  show('disable on null', () => ELDHistogram.prototype.disable.call(null));
  show('toggle', () => [m.disable(), m.enable(), m.enable(), m.disable(), m.disable()]);
  show('record', () => typeof m.record);
  show('stats', () => [m.count, m.min, m.max, String(m.mean), m.exceeds]);
  show('inspect', () => util.inspect(m));
  show('clone', () => { const c = structuredClone(m); return [c.constructor.name, symbolsOf(c), typeof c.enable]; });
}

async function step4() {
  const { performance, PerformanceObserver, createHistogram, monitorEventLoopDelay } = perfHooks;
  show('timerify()', () => timerify());
  show('timerify 1', () => timerify(1));
  show('timerify null options', () => timerify(() => {}, null));
  show('timerify bad histogram', () => timerify(() => {}, { histogram: {} }));
  show('timerify eld histogram', () => timerify(() => {}, { histogram: monitorEventLoopDelay() }));
  show('timerify histogram getter', () => timerify(() => {}, { get histogram() { throw new Error('histogram getter'); } }));
  show('timerify name getter', () => {
    const f = function g() {};
    Object.defineProperty(f, 'name', { get() { throw new Error('name getter'); } });
    return timerify(f);
  });
  show('timerify symbol name', () => {
    const f = function g() {};
    Object.defineProperty(f, 'name', { value: Symbol('s') });
    return timerify(f);
  });
  show('timerify length getter', () => {
    const f = function g() {};
    Object.defineProperty(f, 'length', { get() { throw new Error('length getter'); } });
    return timerify(f);
  });
  show('timerify record trap', () => timerify(() => {}, { histogram: { [kHandle]: 1, get record() { throw new Error('record getter'); } } }));
  function add(a, b) { return a + b + (this?.base ?? 0); }
  const t = timerify(add);
  print('timerified', shape(t), desc(t, 'name'), desc(t, 'length'));
  print('anonymous', JSON.stringify(timerify(() => {}).name), timerify(timerify(add)).name);
  print('same twice', timerify(add) === t);

  const seen = [];
  const obs = new PerformanceObserver((list) => {
    for (const e of list.getEntries()) {
      seen.push(`${e.constructor.name} ${e.name} ${e.entryType} ${num(e.startTime)} ${num(e.duration)} ${util.inspect(e.detail)} ${own(e)} ${e[0]},${e[1]}`);
    }
  });
  obs.observe({ type: 'function' });
  print('call', t(1, 2), t.call({ base: 10 }, 1, 2));
  class K { constructor(x) { this.x = x; } }
  const tk = timerify(K);
  show('construct', () => { const k = new tk(5); return [k.x, k instanceof K, Object.getPrototypeOf(k) === K.prototype]; });
  show('call class', () => tk(5));
  show('construct throws', () => new (timerify(class Bad { constructor() { throw new Error('ctor'); } }))());
  show('construct fn throws', () => new (timerify(function Bad2() { throw new Error('ctor2'); }))());
  show('construct arrow', () => new (timerify(() => {}))());
  show('construct this', () => { const T = timerify(function Pt(x) { this.x = x; }); const p = new T(3); return [p.x, p instanceof T, p.constructor.name]; });
  show('throws', () => timerify(function boom() { throw new Error('boom'); })());
  show('throws method', () => { const o = { m: timerify(function boom() { throw new Error('boom'); }) }; return o.m(); });
  const h = createHistogram();
  const th = timerify(add, { histogram: h });
  th(1, 1);
  th(2, 2);
  print('histogram', h.count, h.min > 0);
  const tp = timerify(async function later(x) { await tick(); return x * 2; });
  const p = tp(21);
  print('async', p instanceof Promise, await p);
  const finals = [];
  const tf = timerify(function thenable() {
    return { finally(cb) { finals.push(`${cb.name} ${cb.length} ${Object.getOwnPropertyNames(cb).join(',')}`); cb(); return 'fin'; } };
  });
  print('finally', tf(1), finals.join(' / '));
  show('finally throws', () => timerify(() => ({ finally() { throw new Error('finally'); } }))());
  show('finally getter', () => timerify(() => ({ get finally() { throw new Error('finally getter'); } }))());
  show('finally not fn', () => timerify(() => ({ finally: 1 }))());
  const bad = createHistogram();
  bad.record = () => { throw new Error('record'); };
  show('record throws', () => timerify(add, { histogram: bad })(1, 2));
  await tick();
  obs.disconnect();
  print('entries', seen.length);
  for (const s of seen) print(' ', s);
}

async function step5() {
  const { performance } = perfHooks;
  const { eventLoopUtilization } = performance;
  const { internalEventLoopUtilization } = elu;
  print('at start', JSON.stringify(eluAtStart), JSON.stringify(eluAtStartUtil));
  show('after start', () => Object.entries(performance.eventLoopUtilization()).map(([k, v]) => `${k}=${num(v)}`).join(' '));
  show('after start util', () => performance.eventLoopUtilization({ idle: 1, active: 2 }, { idle: 0, active: 1 }));
  show('internal 0', () => internalEventLoopUtilization(0, 5));
  show('internal -1', () => internalEventLoopUtilization(-1, 5, { idle: 1, active: 1 }));
  show('internal two', () => internalEventLoopUtilization(10, 5, { idle: 3, active: 4 }, { idle: 1, active: 1 }));
  show('internal bigint', () => internalEventLoopUtilization(10, 5, { idle: 3n, active: 4n }, { idle: 1n, active: 1n }));
  show('internal bigint zero', () => internalEventLoopUtilization(10, 5, { idle: 1n, active: 1n }, { idle: 1n, active: 1n }));
  show('internal mixed', () => internalEventLoopUtilization(10, 5, { idle: 3n, active: 4 }, { idle: 1, active: 1 }));
  show('internal no util1', () => internalEventLoopUtilization(10, 5, undefined, {}));
  show('internal getter', () => internalEventLoopUtilization(10, 5, { get idle() { throw new Error('idle getter'); } }, {}));
  show('internal strings', () => internalEventLoopUtilization(10, 5, { idle: '3', active: '4' }, { idle: '1', active: 1 }));
  await tick();
  show('in loop', () => Object.entries(eventLoopUtilization()).map(([k, v]) => `${k}=${num(v)}`).join(' '));
  show('in loop two', () => eventLoopUtilization({ idle: 5, active: 7 }, { idle: 1, active: 2 }));
  show('in loop one', () => {
    const a = eventLoopUtilization();
    const b = eventLoopUtilization(a);
    return Object.keys(b).join(',') + ' ' + num(b.idle) + ' ' + num(b.utilization);
  });
  show('in loop util1 getter', () => eventLoopUtilization({ get idle() { throw new Error('util1 getter'); } }));
  show('in loop this', () => eventLoopUtilization.call(null).idle >= 0);
  const hrtime = process.hrtime;
  let calls = 0;
  process.hrtime = function () { calls++; return hrtime(); };
  eventLoopUtilization();
  print('hrtime calls', calls);
  process.hrtime = () => { throw new Error('hrtime'); };
  show('hrtime throws', () => eventLoopUtilization());
  process.hrtime = () => [1n, 2n];
  show('hrtime bigint', () => eventLoopUtilization());
  process.hrtime = hrtime;
  show('toJSON keys', () => Object.keys(performance.toJSON()).join(',') + ' ' + Object.keys(performance.toJSON().eventLoopUtilization).join(','));
}

function step6() {
  const { performance, PerformanceObserver, PerformanceResourceTiming, PerformanceEntry } = perfHooks;
  show('new PRT', () => new PerformanceResourceTiming());
  show('PRT()', () => PerformanceResourceTiming());
  const timing = {
    startTime: 10, endTime: 25, finalServiceWorkerStartTime: 1, redirectStartTime: 2, redirectEndTime: 3,
    postRedirectStartTime: 11, finalNetworkRequestStartTime: 14, finalNetworkResponseStartTime: 18,
    encodedBodySize: 100, decodedBodySize: 200,
    finalConnectionTimingInfo: {
      domainLookupStartTime: 12, domainLookupEndTime: 12.5, connectionStartTime: 13, connectionEndTime: 13.5,
      secureConnectionStartTime: 13.2, ALPNNegotiatedProtocol: 'http/1.1',
    },
  };
  const seen = [];
  const obs = new PerformanceObserver((list) => {
    for (const e of list.getEntries()) seen.push(`${e.name} ${e.entryType} ${e.initiatorType}`);
  });
  obs.observe({ type: 'resource' });
  const r = performance.markResourceTiming(timing, 'https://example.com/a', 'fetch', globalThis, '', {}, 200, 'cache');
  print('entry', r.constructor.name, r instanceof PerformanceEntry, own(r));
  print('getters', ['name', 'entryType', 'startTime', 'duration', 'initiatorType', 'workerStart', 'redirectStart', 'redirectEnd',
    'fetchStart', 'domainLookupStart', 'domainLookupEnd', 'connectStart', 'connectEnd', 'secureConnectionStart', 'nextHopProtocol',
    'requestStart', 'responseStart', 'responseEnd', 'encodedBodySize', 'decodedBodySize', 'transferSize', 'deliveryType',
    'responseStatus'].map((k) => `${k}=${r[k]}`).join(' '));
  show('toJSON', () => JSON.stringify(r));
  show('inspect', () => util.inspect(r));
  show('local', () => performance.markResourceTiming({ startTime: 1, endTime: 2, encodedBodySize: 5 }, 'u2', 'other', globalThis, 'local').transferSize);
  show('no connection', () => {
    const x = performance.markResourceTiming({ startTime: 1, endTime: 2, encodedBodySize: 5 }, 'u3', 'other', globalThis, '');
    return [x.domainLookupStart, x.nextHopProtocol, x.transferSize, x.deliveryType, x.responseStatus];
  });
  show('bad cache', () => performance.markResourceTiming(timing, 'u4', 'fetch', globalThis, 'validated'));
  show('timing getter', () => {
    const x = performance.markResourceTiming({ get startTime() { throw new Error('startTime getter'); } }, 'u5', 'fetch', globalThis, '');
    return x.startTime;
  });
  show('timing undefined', () => performance.markResourceTiming(undefined, 'u6', 'fetch', globalThis, '').duration);
  performance.clearResourceTimings('u5');
  performance.clearResourceTimings('u6');
  const proto = PerformanceResourceTiming.prototype;
  for (const k of ['name', 'startTime', 'duration', 'initiatorType', 'transferSize', 'responseStatus']) {
    show(`${k} on {}`, () => getter(proto, k).call({}));
  }
  show('toJSON on {}', () => proto.toJSON.call({}));
  show('toJSON on entry', () => proto.toJSON.call(new PerformanceObserver(() => {}).constructor));
  print('by type', performance.getEntriesByType('resource').map((e) => e.name).join(','));
  print('observed', obs.takeRecords().map((e) => e.name).join(','), seen.length);
  obs.disconnect();
  performance.clearResourceTimings();
}

async function main() {
  step1();
  step2();
  step3();
  await step4();
  await step5();
  step6();
}
main();
