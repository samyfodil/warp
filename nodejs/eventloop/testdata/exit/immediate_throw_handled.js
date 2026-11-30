// An immediate that throws: the rest of its batch still runs in the same check phase.
process.on('uncaughtException', (e, o) => print('caught', e.message, o));
setTimeout(() => {
  setImmediate(() => { process.nextTick(() => print('tick A')); throw new Error('A'); });
  setImmediate(() => { print('B'); process.nextTick(() => print('tick B')); });
  setImmediate(() => print('C'));
  setTimeout(() => print('timeout'), 0);
}, 0);
