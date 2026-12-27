const { performance, PerformanceObserver, PerformanceEntry } = require('perf_hooks');
print(typeof performance.now(), performance.now() >= 0, performance.timeOrigin > 1.6e12);
print(performance === globalThis.performance, typeof PerformanceObserver, typeof globalThis.PerformanceMark);
performance.mark('a');
for (let i = 0; i < 1e5; i++);
performance.mark('b');
const m = performance.measure('a-b', 'a', 'b');
print(m.name, m.entryType, m.duration >= 0, m instanceof PerformanceEntry);
print(performance.getEntriesByType('mark').map((e) => e.name).join(','));
const obs = new PerformanceObserver((list) => {
  print('observed', list.getEntries().map((e) => e.entryType + ':' + e.name).join(','));
  obs.disconnect();
  later();
});
obs.observe({ entryTypes: ['mark'] });
performance.mark('c');
const nt = performance.nodeTiming;
print(nt.name, nt.entryType, nt.bootstrapComplete > 0, nt.loopStart > 0 || nt.loopStart === -1, typeof nt.idleTime);
const elu = performance.eventLoopUtilization();
print(typeof elu.idle, typeof elu.active, typeof elu.utilization);
print(Object.getOwnPropertyDescriptor(globalThis, 'performance').enumerable, Object.keys(performance.toJSON()).sort().join(','));
const t = performance.timerify(function f(x) { return x + 1; });
print(t(1), t.name);
const later = () => setTimeout(() => {
  const nt2 = performance.nodeTiming;
  print('later', nt2.loopStart > 0, nt2.loopExit);
  print(JSON.stringify(Object.keys(nt2.toJSON())));
}, 5);
