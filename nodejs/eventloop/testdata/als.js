// AsyncLocalStorage across every kind of continuation the loop has, nested stores, exit,
// enterWith, bind/snapshot, AsyncResource and disable.
const { AsyncLocalStorage, AsyncResource, executionAsyncId, triggerAsyncId } = require('async_hooks');
const als = new AsyncLocalStorage();
const other = new AsyncLocalStorage();
const s = () => JSON.stringify(als.getStore());

const steps = [];
function step(name) { steps.push(name + ' ' + s()); }

als.run({ id: 1 }, async () => {
  step('sync');
  await null;
  step('await');
  await new Promise((resolve) => setTimeout(resolve, 1));
  step('await timeout');
  Promise.resolve().then(() => step('then'));
  queueMicrotask(() => step('microtask'));
  process.nextTick(() => step('tick'));
  process.nextTick((a, b) => step('tick args ' + a + b), 'x', 'y');
  setImmediate(() => {
    step('immediate');
    setTimeout(() => {
      step('timeout');
      const iv = setInterval(() => {
        step('interval');
        clearInterval(iv);
        als.run({ id: 2 }, () => {
          setImmediate(() => step('inner immediate'));
          other.run('o', () => step('both ' + other.getStore()));
        });
        als.exit(() => step('exit'));
        step('after exit');
        setTimeout(done, 5);
      }, 1);
    }, 0);
  });
});
print('outside', s());

function done() {
  step('done');
  const bound = als.run({ id: 3 }, () => AsyncLocalStorage.bind(() => s()));
  const snap = als.run({ id: 4 }, () => AsyncLocalStorage.snapshot());
  const res = als.run({ id: 5 }, () => new AsyncResource('Thing'));
  print('bind', bound(), 'snapshot', snap(() => s()), 'resource', res.runInAsyncScope(() => s()));
  print('resource bind', als.run({ id: 6 }, () => res.bind(() => s()))());
  als.enterWith({ id: 7 });
  print('enterWith', s());
  Promise.resolve().then(() => {
    print('enterWith then', s());
    als.disable();
    print('disabled', s());
    als.run({ id: 8 }, () => print('run after disable', s()));
    print(steps.join('\n'));
    print(typeof executionAsyncId(), typeof triggerAsyncId());
  });
}
