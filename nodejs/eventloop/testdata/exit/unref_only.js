// The process ends with nothing refed: an unref'd timer and an unref'd immediate are all there is,
// so neither runs. Only toggleTimerRef(false) tells the loop the timer no longer counts.
const t0 = Date.now();
setTimeout(() => print('unref timer fired'), 3000).unref();
setImmediate(() => print('unref immediate ran')).unref();
process.on('beforeExit', () => print('beforeExit'));
process.on('exit', () => print('exit before the timer:', Date.now() - t0 < 2500));
print('main done');
