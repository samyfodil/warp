'use strict';
// Atomics.waitAsync on node's loop. V8 settles a wait from a task of its platform's, even for a
// notify from the same thread: the poll phase runs it, after the script's ticks and promise jobs
// and before the check phase's immediates. A timeout is a delayed task whose clock starts when the
// loop flushes it. Waits that are still outstanding keep the process alive no more than the
// platform's tasks do, timed or not.
const s = new Int32Array(new SharedArrayBuffer(16));
const log = [];
const wait = (i, t, label) => Atomics.waitAsync(s, i, 0, t).value.then((v) => log.push(label + ' ' + v));

wait(0, undefined, 'wait');
wait(1, 20, 'timed');
Promise.resolve().then(() => log.push('micro'));
process.nextTick(() => log.push('tick'));
setImmediate(() => {
  log.push('immediate');
  wait(0, undefined, 'wait2');
  log.push('notified ' + Atomics.notify(s, 0));
  Promise.resolve().then(() => log.push('micro2'));
  setImmediate(() => log.push('immediate2'));
});
log.push('notified ' + Atomics.notify(s, 0));
log.push('not-equal ' + JSON.stringify(Atomics.waitAsync(s, 2, 1)));
log.push('timeout 0 ' + JSON.stringify(Atomics.waitAsync(s, 2, 0, 0)));
log.push('sync');

setTimeout(() => {
  print(log.join('\n'));
  wait(3, undefined, 'never');
  wait(3, 60000, 'never timed');
}, 100);
