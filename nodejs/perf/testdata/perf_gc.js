// gc entries: an observer of 'gc' installs the binding's tracking and hears collections as
// PerformanceNodeEntry objects, the detail's kind and flags also as deprecated accessors (DEP0152);
// v8's GCProfiler names the same collections. Which collections run, and when, is the engine's: this
// prints only what holds for any of them.
const { PerformanceObserver, PerformanceEntry, performance, constants } = require('perf_hooks');
const v8 = require('v8');

process.on('warning', (w) => print('warning', w.name, w.code, w.message));

const churn = () => {
  let keep = [];
  for (let i = 0; i < 400000; i++) {
    keep.push({ i, s: `x${i}` });
    if (keep.length > 50000) keep = [];
  }
};
const tick = () => new Promise((resolve) => setTimeout(resolve, 5));

(async () => {
  print('constants', constants.NODE_PERFORMANCE_GC_MAJOR, constants.NODE_PERFORMANCE_GC_MINOR,
    constants.NODE_PERFORMANCE_GC_INCREMENTAL, constants.NODE_PERFORMANCE_GC_WEAKCB,
    constants.NODE_PERFORMANCE_GC_FLAGS_FORCED);
  const seen = [];
  let calls = 0;
  const obs = new PerformanceObserver((list, observer) => {
    calls++;
    if (calls === 1) print('callback', observer === obs, list.getEntries().every((e) => e.entryType === 'gc'));
    seen.push(...list.getEntries());
  });
  obs.observe({ entryTypes: ['gc'] });
  const profiler = new v8.GCProfiler();
  profiler.start();
  const before = performance.now();
  for (let round = 0; round < 100 && seen.length === 0; round++) {
    churn();
    await tick();
  }
  const types = profiler.stop().statistics.map((s) => s.gcType);
  print('profiled', types.length > 0, types.every((t) => ['Scavenge', 'MarkSweepCompact', 'IncrementalMarking', 'Unknown'].includes(t)));
  print('entries', seen.length > 0);
  const e = seen[0];
  print('entry', e.name, e.entryType, e.constructor.name, e instanceof PerformanceEntry,
    Object.keys(e.detail).join(), Object.keys(e.toJSON()).join());
  print('times', seen.every((x) => typeof x.startTime === 'number' && x.startTime >= 0 && x.startTime <= performance.now()),
    seen.every((x) => typeof x.duration === 'number' && x.duration >= 0), seen.some((x) => x.startTime >= before));
  print('kinds', seen.every((x) => [1, 2, 4, 8].includes(x.detail.kind)), seen.every((x) => Number.isInteger(x.detail.flags)));
  print('accessors', e.kind === e.detail.kind, e.flags === e.detail.flags, Object.keys(e).join());
  obs.disconnect();
  const n = seen.length;
  churn();
  await tick();
  print('disconnected', seen.length === n);
  await tick();
})();
