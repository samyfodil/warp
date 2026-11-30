const dc = require('diagnostics_channel');
const tc = dc.tracingChannel('funcs');
const noop = () => {};
tc.subscribe({ start: noop, end: noop, asyncStart: noop, asyncEnd: noop, error: noop });

const results = [];
tc.traceSync((a) => a, { i: -1 }, null, -1);
const sync0 = hostFunctionCount();
for (let i = 0; i < 200; i++) results.push(tc.traceSync((a) => a, { i }, null, i));
print('traceSync', results.length, results[199], hostFunctionCount() - sync0);

(async () => {
  await tc.tracePromise(async (a) => a, { i: -1 }, null, -1);
  const promise0 = hostFunctionCount();
  let sum = 0;
  for (let i = 0; i < 200; i++) sum += await tc.tracePromise(async (a) => a, { i }, null, i);
  print('tracePromise', sum, hostFunctionCount() - promise0);
  await tc.tracePromise(async () => { throw new Error('x'); }, { i: -1 }).catch(noop);
  const failed0 = hostFunctionCount();
  for (let i = 0; i < 50; i++) await tc.tracePromise(async () => { throw new Error('x'); }, { i }).catch(noop);
  print('tracePromise rejected', hostFunctionCount() - failed0);
})();
