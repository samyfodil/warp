// perf_hooks, internal/perf/performance, internal/perf/usertiming and internal/perf/nodetiming,
// node's lib/perf_hooks.js and lib/internal/perf/{performance,usertiming,nodetiming}.js: the exports'
// shapes, the Performance object, marks and measures with what each throws and its node frames, the
// node timing entry, observers of user timing and the resource buffer's full event. Under node it runs
// with --expose-internals; warp's test hands it the modules.
const { usertiming, entries, observe } = globalThis.perfInternals ?? {
  usertiming: require('internal/perf/usertiming'),
  entries: require('internal/perf/performance_entry'),
  observe: require('internal/perf/observe'),
};
const perfHooks = require('perf_hooks');
const util = require('util');
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main|run|step\d) /.test(l) || /node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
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

function step1() {
  print('perf_hooks', Object.keys(perfHooks).join(','));
  for (const k of Object.keys(perfHooks)) if (k !== 'performance' && k !== 'constants') print(' ', k, shape(perfHooks[k]));
  print('constants', desc(perfHooks, 'constants'), Object.keys(perfHooks.constants).join(','));
  print('usertiming', Object.keys(usertiming).join(','));
  for (const k of Object.keys(usertiming)) print(' ', k, shape(usertiming[k]));
  print('same', perfHooks.PerformanceMark === usertiming.PerformanceMark, perfHooks.performance === globalThis.performance,
    perfHooks.Performance === globalThis.Performance, perfHooks.PerformanceEntry === entries.PerformanceEntry,
    perfHooks.PerformanceObserver === observe.PerformanceObserver);
}

function step2() {
  const { performance, Performance } = perfHooks;
  show('new Performance', () => new Performance());
  show('Performance()', () => Performance());
  print('perf own', own(performance));
  print('perf chain', Object.getPrototypeOf(performance) === Performance.prototype, performance instanceof EventTarget,
    Object.prototype.toString.call(performance));
  const a = performance.now();
  print('now', typeof a, a > 0, performance.now() >= a, performance.now.call(performance) >= a);
  print('timeOrigin', typeof performance.timeOrigin, performance.timeOrigin > 1.6e12);
  print('nodeTiming', performance.nodeTiming === performance.nodeTiming, performance.nodeTiming.constructor.name);
  print('json', Object.keys(performance.toJSON()).join(','), Object.keys(performance.toJSON().eventLoopUtilization).join(','));
  show('inspect', () => nums(util.inspect(performance)));
  show('inspect depth 0', () => nums(util.inspect(performance, { depth: 0 })));
  show('inspect nested', () => nums(util.inspect({ a: { b: performance } }, { depth: 1 })));
  for (const m of ['clearMarks', 'clearMeasures', 'clearResourceTimings', 'getEntries', 'getEntriesByName',
    'getEntriesByType', 'mark', 'measure', 'now', 'setResourceTimingBufferSize', 'toJSON']) {
    show(`${m} on {}`, () => Performance.prototype[m].call({}, 'x'));
  }
  show('timeOrigin on {}', () => Reflect.get(Performance.prototype, 'timeOrigin', {}));
  show('now on proto', () => Performance.prototype.now());
  show('now on undefined', () => Performance.prototype.now.call(undefined));
  show('getEntriesByName()', () => performance.getEntriesByName());
  show('getEntriesByType()', () => performance.getEntriesByType());
  show('mark()', () => performance.mark());
  show('measure()', () => performance.measure());
  show('setResourceTimingBufferSize()', () => performance.setResourceTimingBufferSize());
  show('setResourceTimingBufferSize sym', () => performance.setResourceTimingBufferSize(Symbol('s')));
  show('setResourceTimingBufferSize -1', () => performance.setResourceTimingBufferSize(-1));
  performance.setResourceTimingBufferSize(250);
  print('handler', desc(Performance.prototype, 'onresourcetimingbufferfull'), performance.onresourcetimingbufferfull);
}

function step3() {
  const { performance, PerformanceMark, PerformanceMeasure, PerformanceEntry } = perfHooks;
  const m1 = performance.mark('a', { startTime: 4 });
  print('mark a', m1 instanceof PerformanceMark, m1 instanceof PerformanceEntry, entry(m1));
  print('mark own', own(m1), Object.prototype.toString.call(m1));
  const m0 = performance.mark('now');
  print('mark now', num(m0.startTime), m0.duration, m0.detail);
  print('mark json', JSON.stringify(m1), Object.keys(m1.toJSON()).join(','));
  show('inspect mark', () => util.inspect(performance.mark('b', { startTime: 5, detail: { x: [1, 2] } })));
  show('inspect mark depth', () => util.inspect([[performance.mark('b2', { startTime: 5, detail: { x: [1] } })]], { depth: 1 }));
  const d = { z: 1 };
  const m3 = new PerformanceMark('d', { detail: d, startTime: 1 });
  print('new mark', m3.detail !== d, entry(m3), performance.getEntriesByName('d').length);
  show('mark detail null', () => entry(performance.mark('e', { detail: null, startTime: 2 })));
  show('mark detail map', () => util.inspect(performance.mark('e', { detail: new Map([[1, 2]]), startTime: 2 }).detail));
  show('mark detail fn', () => performance.mark('f', { detail: () => {} }));
  show('mark detail sym', () => performance.mark('f', { detail: Symbol('s') }));
  show('new PerformanceMark()', () => new PerformanceMark());
  show('PerformanceMark()', () => PerformanceMark('x'));
  show('mark nodeStart', () => performance.mark('nodeStart'));
  show('mark loopExit', () => new PerformanceMark('loopExit'));
  show('mark options num', () => performance.mark('g', 5));
  show('mark options str', () => performance.mark('g', 'str'));
  show('mark startTime str', () => performance.mark('g', { startTime: '5' }));
  show('mark startTime -1', () => performance.mark('g', { startTime: -1 }));
  show('mark startTime NaN', () => entry(performance.mark('g', { startTime: NaN })));
  show('mark name obj', () => entry(performance.mark({ toString() { return 'obj'; } }, { startTime: 1 })));
  show('mark name sym', () => performance.mark(Symbol('x')));
  show('mark name throws', () => performance.mark({ toString() { throw new Error('boom'); } }));
  show('mark startTime throws', () => performance.mark('h', { get startTime() { throw new Error('st'); } }));
  show('mark detail throws', () => performance.mark('h', { startTime: 1, get detail() { throw new Error('dt'); } }));
  show('mark options null', () => performance.mark('h', null).name);
  show('mark options undefined', () => performance.mark('h', undefined).name);
  show('mark options fn', () => performance.mark('h', () => {}));
  show('detail on {}', () => Reflect.get(PerformanceMark.prototype, 'detail', {}));
  show('detail on proto', () => PerformanceMark.prototype.detail);
  show('mark toJSON on {}', () => PerformanceMark.prototype.toJSON.call({}));
  show('mark toJSON inherited', () => PerformanceMark.prototype.toJSON.call(Object.create(m1)));
  class Sub extends PerformanceMark {
    constructor() {
      super('sub', { startTime: 3 });
    }
  }
  show('subclass', () => {
    const s = new Sub();
    return `${entry(s)} ${s instanceof PerformanceMark} ${Object.prototype.toString.call(s)}`;
  });
  show('new PerformanceMeasure', () => new PerformanceMeasure());
  show('new PerformanceMeasure sym', () => new PerformanceMeasure(Symbol('kSkipThrow')));
  show('PerformanceMeasure()', () => PerformanceMeasure());
  show('measure detail on {}', () => Reflect.get(PerformanceMeasure.prototype, 'detail', {}));
  show('measure toJSON on {}', () => PerformanceMeasure.prototype.toJSON.call({}));
}

function step4() {
  const { performance, PerformanceMeasure } = perfHooks;
  performance.clearMarks();
  performance.clearMeasures();
  performance.mark('s', { startTime: 10 });
  performance.mark('e', { startTime: 25 });
  const late = (m) => `${m.name} ${m.startTime} ${num(m.duration)} ${JSON.stringify(m.detail)}`;
  show('measure s e', () => entry(performance.measure('m1', 's', 'e')));
  show('measure s', () => late(performance.measure('m2', 's')));
  show('measure none', () => late(performance.measure('m3')));
  show('measure opts start end', () => entry(performance.measure('m4', { start: 's', end: 'e', detail: { k: 1 } })));
  show('measure opts start duration', () => entry(performance.measure('m5', { start: 5, duration: 7 })));
  show('measure opts end duration', () => entry(performance.measure('m6', { end: 'e', duration: 5 })));
  show('measure opts duration', () => late(performance.measure('m7', { duration: 5 })));
  show('measure opts start', () => late(performance.measure('m7b', { start: 's' })));
  show('measure opts end', () => entry(performance.measure('m7c', { end: 30 })));
  show('measure opts all', () => performance.measure('m8', { start: 1, end: 2, duration: 1 }));
  show('measure opts endMark', () => performance.measure('m9', { start: 1 }, 'e'));
  show('measure opts empty endMark', () => entry(performance.measure('m9b', {}, 'e')));
  show('measure missing mark', () => performance.measure('m10', 'nope'));
  show('measure missing end', () => performance.measure('m11', 's', 'nope'));
  show('measure num start', () => late(performance.measure('m12', -1)));
  show('measure end neg', () => performance.measure('m13', 's', -1));
  show('measure end num', () => entry(performance.measure('m14', 's', 40)));
  show('measure start neg', () => performance.measure('m14b', { start: -2, end: 3 }));
  show('measure duration neg', () => performance.measure('m14c', { start: 1, duration: -3 }));
  show('measure nodeStart', () => typeof performance.measure('m15', 'nodeStart', 'e').duration);
  performance.clearMeasures('m15');
  show('measure loopExit', () => entry(performance.measure('m15b', 'loopExit', 'e')));
  show('measure name num', () => performance.measure(5));
  show('measure start obj', () => entry(performance.measure('m16', { start: { toString() { return 's'; } }, end: 'e' })));
  show('measure detail fn', () => performance.measure('m17', { start: 's', detail: () => 1 }));
  show('measure str detail', () => late(performance.measure('m18', 's')));
  show('measure opts null', () => late(performance.measure('m19', null)));
  show('measure start throws', () => performance.measure('m20', { get start() { throw new Error('g'); } }));
  show('measure mark throws', () => performance.measure('m21', { start: { toString() { throw new Error('ts'); } }, end: 'e' }));
  show('measure detail throws', () => performance.measure('m21b', { start: 's', get detail() { throw new Error('dt'); } }));
  show('measure end str', () => entry(performance.measure('m21c', 'e', 's')));
  show('measure start bool', () => late(performance.measure('m21d', true)));
  print('entries', performance.getEntries().map((e) => `${e.entryType}:${e.name}`).join(','));
  print('byType', performance.getEntriesByType('measure').map((e) => e.name).join(','), performance.getEntriesByType('x').length);
  print('byName', performance.getEntriesByName('s').length, performance.getEntriesByName('s', 'measure').length,
    performance.getEntriesByName('m1', 'measure').length, performance.getEntriesByName('m1', { toString: () => 'measure' }).length);
  show('byName sym', () => performance.getEntriesByName(Symbol('n')));
  show('byName type sym', () => performance.getEntriesByName('s', Symbol('t')));
  show('byType sym', () => performance.getEntriesByType(Symbol('t')));
  show('clearMarks nodeStart', () => performance.clearMarks('nodeStart'));
  show('clearMarks sym', () => performance.clearMarks(Symbol('m')));
  show('clearMeasures sym', () => performance.clearMeasures(Symbol('m')));
  performance.clearMarks('s');
  show('measure after clear', () => performance.measure('m22', 's'));
  performance.clearMeasures('m1');
  print('measures', performance.getEntriesByType('measure').map((e) => e.name).join(','));
  performance.clearMeasures();
  performance.clearMarks();
  print('after clear', performance.getEntries().length);
  const mm = performance.measure('mm', { start: 1, end: 3, detail: [1] });
  print('measure own', own(mm), Object.prototype.toString.call(mm), mm instanceof PerformanceMeasure);
  show('inspect measure', () => util.inspect(mm));
  print('measure json', JSON.stringify(mm));
  performance.clearMeasures();

  show('ut.mark', () => entry(usertiming.mark('ut', { startTime: 1 })));
  show('ut.mark none', () => entry(usertiming.mark()).replace(/ \d[\d.]* /, ' N '));
  show('ut.measure', () => entry(usertiming.measure('utm', 'ut', 'ut')));
  show('ut.measure opts', () => usertiming.measure('utm2', 'ut', undefined).startTime);
  show('ut.clearMarkTimings', () => usertiming.clearMarkTimings('bootstrapComplete'));
  usertiming.clearMarkTimings('ut');
  show('ut.measure cleared', () => usertiming.measure('x', 'ut'));
  print('buffered', performance.getEntries().map((e) => `${e.entryType}:${e.name}`).join(','));
  usertiming.clearMarkTimings();
  performance.clearMarks();
  performance.clearMeasures();
}

async function step5() {
  const { performance, PerformanceObserver, PerformanceMark } = perfHooks;
  const seen = [];
  const obs = new PerformanceObserver((list) => seen.push(...list.getEntries().map((e) => `${e.entryType}:${e.name}`)));
  obs.observe({ entryTypes: ['mark', 'measure'] });
  performance.mark('o1', { startTime: 2 });
  performance.measure('o2', { start: 1, end: 2 });
  new PerformanceMark('o3', { startTime: 1 });
  await tick();
  print('observed', seen.join(','));
  obs.disconnect();
  const obs2 = new PerformanceObserver((list) => print('buffered', list.getEntries().map((e) => e.name).join(',')));
  obs2.observe({ type: 'mark', buffered: true });
  await tick();
  obs2.disconnect();
  const obs3 = new PerformanceObserver(() => {
    throw new Error('cb');
  });
  obs3.observe({ type: 'measure' });
  process.once('uncaughtException', (e) => print('uncaught', e.message, '|', frames(e)));
  performance.measure('o4', 'o1');
  await tick();
  await tick();
  obs3.disconnect();
  performance.clearMarks();
  performance.clearMeasures();
}

function step6() {
  const { performance, PerformanceEntry } = perfHooks;
  const nt = performance.nodeTiming;
  const proto = Object.getPrototypeOf(nt);
  print('nt own', Reflect.ownKeys(nt).map((k) => `${String(k)}{${desc(nt, k)}}`).join('/'));
  print('nt proto', Reflect.ownKeys(proto).map((k) => `${String(k)}{${desc(proto, k)}}`).join('/'));
  print('nt chain', Object.getPrototypeOf(proto) === PerformanceEntry.prototype, nt instanceof PerformanceEntry,
    Object.prototype.toString.call(nt));
  print('nt ctor', shape(nt.constructor));
  for (const k of ['name', 'entryType', 'startTime', 'duration', 'nodeStart', 'v8Start', 'environment', 'loopStart',
    'loopExit', 'bootstrapComplete', 'idleTime']) {
    print('nt', k, typeof nt[k] === 'string' ? nt[k] : num(nt[k]));
  }
  const uv = nt.uvMetricsInfo;
  print('nt uv', Object.keys(uv).join(','), Object.values(uv).map(num).join(','), nt.uvMetricsInfo !== uv);
  print('nt json', Object.keys(nt.toJSON()).join(','), JSON.stringify(nt.toJSON().name), nt.toJSON().startTime);
  show('nt inspect', () => nums(util.inspect(nt)));
  show('nt inspect depth', () => nums(util.inspect([nt], { depth: 0 })));
  show('nt getter on {}', () => num(Object.getOwnPropertyDescriptor(nt, 'nodeStart').get.call({})));
  show('nt name via entry', () => Reflect.get(PerformanceEntry.prototype, 'name', nt));
  show('nt toJSON on {}', () => proto.toJSON.call({}));
  show('nt toJSON on null', () => proto.toJSON.call(null));
  show('nt new', () => {
    const x = new nt.constructor();
    return `${own(x)} ${x.name} ${num(x.duration)}`;
  });
  show('nt call', () => nt.constructor());
}

async function step7() {
  const { performance } = perfHooks;
  const { createPerformanceEntry } = entries;
  const ev = [];
  performance.addEventListener('resourcetimingbufferfull', (e) => {
    ev.push(`${e.type} ${e.isTrusted} ${e.target === performance} ${e.constructor.name} ${e.cancelable} ${e.bubbles}`);
    performance.setResourceTimingBufferSize(3);
  });
  performance.onresourcetimingbufferfull = (e) => ev.push(`handler ${e.type}`);
  print('handler set', typeof performance.onresourcetimingbufferfull);
  performance.setResourceTimingBufferSize(1);
  for (let i = 1; i <= 4; i++) observe.bufferResourceTiming(createPerformanceEntry(`r${i}`, 'resource', i, 1));
  await tick();
  print('events', ev.join(' / '));
  print('resources', performance.getEntriesByType('resource').map((e) => e.name).join(','));
  performance.clearResourceTimings('r1');
  print('resources', performance.getEntriesByType('resource').map((e) => e.name).join(','));
  performance.clearResourceTimings();
  performance.onresourcetimingbufferfull = null;
  performance.setResourceTimingBufferSize(250);
  print('done');
}

async function main() {
  step1();
  step2();
  step3();
  step4();
  await step5();
  step6();
  await step7();
}
main();
