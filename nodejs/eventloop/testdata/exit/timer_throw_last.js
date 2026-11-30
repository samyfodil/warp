// The last timer of the phase throws: the timers phase's own checkpoint still runs its tick,
// before the immediate.
process.on('uncaughtException', (e, o) => print('caught', e.message, o));
setTimeout(() => {
  setImmediate(() => print('immediate'));
  setTimeout(() => {
    process.nextTick(() => print('tick'));
    throw new Error('last');
  }, 0);
}, 0);
