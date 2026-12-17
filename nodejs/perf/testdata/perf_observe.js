// internal/perf/utils, internal/perf/performance_entry and internal/perf/observe, node's
// lib/internal/perf/{utils,performance_entry,observe}.js: every export's shape, the entry classes,
// PerformanceObserver and its entry list, the timeline buffers, enqueue and the observer counts,
// startPerf and stopPerf, with the node frames of what each throws. Under node it runs with
// --expose-internals; warp's test hands it the modules.
const { utils, entries, observe } = globalThis.perfInternals ?? {
  utils: require('internal/perf/utils'),
  entries: require('internal/perf/performance_entry'),
  observe: require('internal/perf/observe'),
};
const util = require('util');
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main|run|step) /.test(l) || /node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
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
    print(label, head(e), '|', e && e.code, '|', frames(e));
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
process.on('warning', (w) => print('warning', w.name, w.code, w.entryType, w.count, w.message.replace(/\d{7,}/, 'N'), '|', frames(w)));

function step1() {
  for (const [name, m] of [['utils', utils], ['entries', entries], ['observe', observe]]) {
    print(name, Object.keys(m).join(','));
    for (const k of Object.keys(m)) print(' ', k, shape(m[k]));
  }
  const a = utils.now();
  const b = utils.now();
  print('now', typeof a, a > 0, b >= a, a < 1e7);
  print('origin', utils.getTimeOriginTimestamp() > 1.6e12, utils.getTimeOriginTimestamp() < 3e12);
  // Milestone 0 is the time origin in epoch microseconds, made relative to the monotonic clock's origin:
  // its sign is the machine's uptime's.
  print('milestone', 0, typeof utils.getMilestoneTimestamp(0));
  for (let i = 1; i < 8; i++) print('milestone', i, num(utils.getMilestoneTimestamp(i)));
  show('milestone str', () => num(utils.getMilestoneTimestamp('2')));
  show('milestone none', () => num(utils.getMilestoneTimestamp(99)));
}

function step2() {
  const { PerformanceEntry, PerformanceNodeEntry, createPerformanceEntry, createPerformanceNodeEntry, isPerformanceEntry, kSkipThrow } = entries;
  print('kSkipThrow', String(kSkipThrow), kSkipThrow === entries.kSkipThrow);
  show('new PerformanceEntry', () => new PerformanceEntry());
  show('new PerformanceEntry sym', () => new PerformanceEntry(Symbol('kSkipThrow')));
  show('PerformanceEntry()', () => PerformanceEntry());
  const e = createPerformanceEntry('n', 'mark', 1.5, 2);
  print('entry', Object.getPrototypeOf(e) === PerformanceEntry.prototype, Reflect.ownKeys(e).map(String).join('/'));
  print('entry', e.name, e.entryType, e.startTime, e.duration, JSON.stringify(e), JSON.stringify(e.toJSON()));
  show('inspect', () => util.inspect(e));
  show('inspect depth', () => util.inspect({ a: { b: e } }, { depth: 1 }));
  show('inspect -1', () => util.inspect([[e]], { depth: 0 }));
  const raw = new PerformanceEntry(kSkipThrow);
  print('raw', raw.name, raw.entryType, raw.startTime, raw.duration, Reflect.ownKeys(raw).length, isPerformanceEntry(raw));
  for (const k of ['name', 'entryType', 'startTime', 'duration']) {
    const get = Object.getOwnPropertyDescriptor(PerformanceEntry.prototype, k).get;
    print('getter', k, get.name, get.length);
    show(`get ${k} {}`, () => get.call({}));
    show(`get ${k} undefined`, () => get.call(undefined));
  }
  show('toJSON {}', () => PerformanceEntry.prototype.toJSON.call({}));
  show('toJSON null', () => PerformanceEntry.prototype.toJSON.call(null));
  for (const [i, v] of [undefined, null, 0, 'x', {}, e, { [Reflect.ownKeys(e)[0]]: 1 }, Object.create(e)].entries()) {
    print('isPerformanceEntry', i, isPerformanceEntry(v));
  }
  const ne = createPerformanceNodeEntry('nn', 'function', 3, 4, { x: 1 });
  print('node entry', Object.getPrototypeOf(ne) === PerformanceNodeEntry.prototype, Reflect.ownKeys(ne).map(String).join('/'));
  print('node entry', ne.name, ne.entryType, JSON.stringify(ne.detail), JSON.stringify(ne));
  show('node inspect', () => util.inspect(ne));
  show('node detail {}', () => Object.getOwnPropertyDescriptor(PerformanceNodeEntry.prototype, 'detail').get.call(e));
  show('node toJSON {}', () => PerformanceNodeEntry.prototype.toJSON.call({}));
  show('new PerformanceNodeEntry', () => new PerformanceNodeEntry());
  class Sub extends PerformanceEntry {}
  show('new Sub', () => new Sub());
  const sub = new Sub(kSkipThrow, 's', 't', 1, 2);
  print('sub', sub.name, Object.getPrototypeOf(sub) === Sub.prototype);
  show('sub inspect', () => util.inspect(sub));
  const odd = createPerformanceEntry({ toString() { return 'obj'; } }, 7, '1', null);
  print('odd', typeof odd.name, odd.entryType, odd.startTime, odd.duration);
  show('odd inspect', () => util.inspect(odd));
  const noName = createPerformanceEntry(undefined, 'mark', 0, 0);
  print('noName', isPerformanceEntry(noName));
  show('noName name', () => noName.name);
  show('noName toJSON', () => noName.toJSON());
}

async function step3() {
  const { PerformanceObserver, PerformanceObserverEntryList, enqueue, hasObserver, startPerf, stopPerf } = observe;
  const { createPerformanceEntry, createPerformanceNodeEntry } = entries;
  show('supportedEntryTypes', () => PerformanceObserver.supportedEntryTypes);
  print('frozen', Object.isFrozen(PerformanceObserver.supportedEntryTypes),
    PerformanceObserver.supportedEntryTypes === PerformanceObserver.supportedEntryTypes);
  print('static', desc(PerformanceObserver, 'supportedEntryTypes'));
  show('new PO()', () => new PerformanceObserver());
  show('new PO(1)', () => new PerformanceObserver(1));
  show('PO()', () => PerformanceObserver(() => {}));
  show('new POEL', () => new PerformanceObserverEntryList());
  const calls = [];
  const obs = new PerformanceObserver((list, o) => {
    calls.push(list);
    print('callback', o === obs, list instanceof PerformanceObserverEntryList,
      list.getEntries().map((x) => `${x.entryType}:${x.name}:${x.startTime}`).join(','));
  });
  show('inspect obs', () => util.inspect(obs));
  show('observe()', () => obs.observe());
  show('observe(1)', () => obs.observe(1));
  show('observe null', () => obs.observe(null));
  show('observe {}', () => obs.observe({}));
  show('observe both', () => obs.observe({ entryTypes: ['mark'], type: 'mark' }));
  show('observe entryTypes str', () => obs.observe({ entryTypes: 'mark' }));
  show('observe both null', () => obs.observe({ entryTypes: null, type: null }));
  print('has', ['gc', 'http', 'http2', 'net', 'dns', 'mark', 'x'].map((t) => `${t}=${hasObserver(t)}`).join(','));
  show('observe mark,http', () => obs.observe({ entryTypes: ['mark', 'http', 'nope', 'net', 'mark'] }));
  print('has', ['gc', 'http', 'net', 'mark'].map((t) => `${t}=${hasObserver(t)}`).join(','));
  show('inspect obs', () => util.inspect(obs));
  show('observe type', () => obs.observe({ type: 'mark' }));
  show('observe entryTypes again', () => obs.observe({ entryTypes: ['net'] }));
  print('has', ['http', 'net'].map((t) => `${t}=${hasObserver(t)}`).join(','));
  enqueue(createPerformanceEntry('m2', 'mark', 5, 0));
  enqueue(createPerformanceEntry('n1', 'net', 3, 1));
  enqueue(createPerformanceEntry('n0', 'net', 1, 1));
  show('takeRecords', () => obs.takeRecords().map((x) => x.name).join(','));
  enqueue(createPerformanceEntry('n2', 'net', 9, 1));
  enqueue(createPerformanceEntry('n3', 'net', 2, 1));
  show('enqueue 1', () => enqueue(1));
  show('enqueue {}', () => enqueue({}));
  show('enqueue undefined', () => enqueue());
  show('enqueue inherited', () => enqueue(Object.create(createPerformanceEntry('i', 'net', 0, 0))));
  await tick();
  print('calls', calls.length);
  const list = calls[0];
  show('getEntries', () => list.getEntries().map((x) => x.name));
  print('getEntries copy', list.getEntries() !== list.getEntries());
  show('getEntriesByType', () => list.getEntriesByType('net').map((x) => x.name));
  show('getEntriesByType()', () => list.getEntriesByType());
  show('getEntriesByType obj', () => list.getEntriesByType({ toString() { return 'net'; } }).length);
  show('getEntriesByName', () => list.getEntriesByName('n2').map((x) => x.name));
  show('getEntriesByName type', () => list.getEntriesByName('n2', 'net').length);
  show('getEntriesByName other type', () => list.getEntriesByName('n2', 'mark').length);
  show('getEntriesByName null', () => list.getEntriesByName('n2', null).length);
  show('getEntriesByName()', () => list.getEntriesByName());
  show('list inspect', () => util.inspect(list));
  show('list inspect depth', () => util.inspect({ a: list }, { depth: 0 }));
  show('getEntries {}', () => PerformanceObserverEntryList.prototype.getEntries.call({}));
  show('getEntriesByType {}', () => PerformanceObserverEntryList.prototype.getEntriesByType.call({}, 'x'));
  show('getEntriesByName {}', () => PerformanceObserverEntryList.prototype.getEntriesByName.call({}, 'x'));
  show('list keys', () => Reflect.ownKeys(list).map(String));
  show('obs keys', () => Reflect.ownKeys(obs).map(String));
  show('takeRecords other', () => PerformanceObserver.prototype.takeRecords.call({}));
  show('observe other', () => PerformanceObserver.prototype.observe.call({}, { type: 'mark' }));
  show('disconnect other', () => PerformanceObserver.prototype.disconnect.call({}));
  obs.disconnect();
  print('has', ['http', 'net'].map((t) => `${t}=${hasObserver(t)}`).join(','));
  show('inspect obs', () => util.inspect(obs));
  enqueue(createPerformanceEntry('after', 'net', 1, 1));
  await tick();
  print('calls', calls.length);
  obs.disconnect();
  print('has', ['http', 'net'].map((t) => `${t}=${hasObserver(t)}`).join(','));

  const single = new PerformanceObserver((l) => print('single', l.getEntries().map((x) => x.name).join(',')));
  show('observe type unsupported', () => single.observe({ type: 'nope' }));
  show('inspect single', () => util.inspect(single));
  single.observe({ type: 'dns' });
  single.observe({ type: 'http' });
  print('has', ['dns', 'http'].map((t) => `${t}=${hasObserver(t)}`).join(','));
  show('observe entryTypes on single', () => single.observe({ entryTypes: ['dns'] }));
  enqueue(createPerformanceEntry('d1', 'dns', 1, 1));
  enqueue(createPerformanceEntry('h1', 'http', 0, 1));
  const ctx = {};
  startPerf(ctx, 'k', { type: 'http', name: 'req', detail: { a: 1 } });
  print('startPerf', Reflect.ownKeys(ctx.k).join(','), num(ctx.k.startTime), JSON.stringify(ctx.k.detail));
  stopPerf(ctx, 'k', { detail: { b: 2 } });
  stopPerf({}, 'none');
  show('stopPerf null', () => stopPerf(null, 'k'));
  show('startPerf null', () => startPerf(null, 'k'));
  const ctx2 = { k: { name: 'g', type: 'dns', startTime: 1 } };
  stopPerf(ctx2, 'k');
  await tick();
  single.disconnect();
  print('has', ['dns', 'http'].map((t) => `${t}=${hasObserver(t)}`).join(','));

  const throwing = new PerformanceObserver(() => { throw new Error('cb'); });
  throwing.observe({ type: 'mark' });
  enqueue(createPerformanceEntry('t', 'mark', 0, 0));
  process.once('uncaughtException', (err) => print('uncaught', err.message, '|', frames(err)));
  await tick();
  await tick();
  throwing.disconnect();
}

async function step4() {
  const { bufferUserTiming, bufferResourceTiming, filterBufferMapByNameAndType, clearEntriesFromBuffer,
    setResourceTimingBufferSize, setDispatchBufferFull, PerformanceObserver } = observe;
  const { createPerformanceEntry } = entries;
  const names = (l) => l.map((x) => `${x.entryType}:${x.name}:${x.startTime}`).join(',');
  for (const [n, t, s] of [['a', 'mark', 3], ['b', 'measure', 1], ['c', 'mark', 2], ['a', 'measure', 0], ['x', 'gc', 1]]) {
    bufferUserTiming(createPerformanceEntry(n, t, s, 0));
  }
  bufferUserTiming({ entryType: 'mark', name: 'plain', startTime: 5 });
  show('filter all', () => names(filterBufferMapByNameAndType()));
  show('filter mark', () => names(filterBufferMapByNameAndType(undefined, 'mark')));
  show('filter measure', () => names(filterBufferMapByNameAndType(undefined, 'measure')));
  show('filter a', () => names(filterBufferMapByNameAndType('a')));
  show('filter a mark', () => names(filterBufferMapByNameAndType('a', 'mark')));
  show('filter gc', () => names(filterBufferMapByNameAndType(undefined, 'gc')));
  show('filter resource', () => names(filterBufferMapByNameAndType(undefined, 'resource')));
  const buffered = new PerformanceObserver((l) => print('buffered', names(l.getEntries())));
  buffered.observe({ type: 'mark', buffered: true });
  show('inspect buffered', () => util.inspect(buffered));
  await tick();
  buffered.disconnect();
  clearEntriesFromBuffer('mark', 'a');
  show('after clear a', () => names(filterBufferMapByNameAndType()));
  clearEntriesFromBuffer('measure');
  clearEntriesFromBuffer('gc');
  show('after clear measure', () => names(filterBufferMapByNameAndType()));
  clearEntriesFromBuffer('mark');
  show('after clear mark', () => names(filterBufferMapByNameAndType()));

  setDispatchBufferFull((type) => {
    print('dispatch', type, filterBufferMapByNameAndType(undefined, 'resource').length);
    clearEntriesFromBuffer('resource', 'r0');
  });
  setResourceTimingBufferSize(3);
  for (let i = 0; i < 6; i++) bufferResourceTiming(createPerformanceEntry(`r${i % 4}`, 'resource', i, 0));
  show('resource now', () => names(filterBufferMapByNameAndType(undefined, 'resource')));
  await tick();
  show('resource after', () => names(filterBufferMapByNameAndType(undefined, 'resource')));
  clearEntriesFromBuffer('resource');
  setResourceTimingBufferSize(250);
  show('setResourceTimingBufferSize str', () => setResourceTimingBufferSize('x'));

  const big = createPerformanceEntry('big', 'mark', 0, 0);
  for (let i = 0; i <= 1e6; i++) bufferUserTiming(big);
  bufferUserTiming(big);
  await tick();
  clearEntriesFromBuffer('mark');
  for (let i = 0; i <= 1e6; i++) bufferUserTiming(big);
  await tick();
  clearEntriesFromBuffer('mark');
  print('done');
}

async function main() {
  step1();
  step2();
  await step3();
  await step4();
}
main();
