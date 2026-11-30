// 'unhandledRejection' after the checkpoint's ticks and promise jobs, its listener's tick in the same
// checkpoint, and 'rejectionHandled' for a promise handled later.
process.on('unhandledRejection', (r, p) => {
  print('unh', r, p instanceof Promise);
  process.nextTick(() => print('tick from unh'));
});
process.on('rejectionHandled', (p) => print('rejectionHandled', p instanceof Promise));
const p = Promise.reject(1);
process.nextTick(() => print('tick 1'));
Promise.resolve().then(() => print('then 1'));
setTimeout(() => {
  print('timeout');
  p.catch(() => print('late catch'));
  process.nextTick(() => print('tick 2'));
}, 1);
