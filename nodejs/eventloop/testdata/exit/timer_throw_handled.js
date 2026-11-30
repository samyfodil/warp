// A timer that throws, with 'uncaughtException' listening: the next due timer runs with no
// checkpoint in between (node restarts processTimers), the ticks and promise jobs left behind run
// at the checkpoint after it.
process.on('uncaughtException', (e, o) => print('caught', e.message, o));
setTimeout(() => {
  process.nextTick(() => print('tick A'));
  Promise.resolve().then(() => print('promise A'));
  throw new Error('A');
}, 1);
setTimeout(() => { print('B'); process.nextTick(() => print('tick B')); }, 1);
setTimeout(() => print('C'), 1);
const start = Date.now();
while (Date.now() - start < 5);
