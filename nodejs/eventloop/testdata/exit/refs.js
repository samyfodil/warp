// An unref'd timer or immediate does not keep the process alive; ref() puts it back. toggleTimerRef
// and toggleImmediateRef carry these to the loop.
const t0 = Date.now();
const long = setTimeout(() => print('unref timer fired'), 3000);
long.unref();
const idle = setImmediate(() => print('unref immediate ran'));
idle.unref();
setTimeout(() => {
  print('ref timer', long.hasRef(), idle.hasRef());
  const again = setTimeout(() => print('re-ref timer fired'), 30);
  again.unref();
  again.ref();
  const gone = setTimeout(() => print('cleared timer fired'), 10);
  clearTimeout(gone);
  setImmediate(() => print('ref immediate ran')).unref().ref();
}, 20);
process.on('exit', () => print('exit before the unref timer:', Date.now() - t0 < 2500));
