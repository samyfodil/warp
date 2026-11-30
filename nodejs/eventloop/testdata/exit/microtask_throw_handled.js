// A queueMicrotask callback that throws is an uncaught exception, and the microtasks after it run.
process.on('uncaughtException', (e, o) => print('caught', e.message, o));
queueMicrotask(() => { throw new Error('qm'); });
queueMicrotask(() => print('qm 2'));
Promise.resolve().then(() => print('then'));
process.nextTick(() => print('tick'));
setTimeout(() => print('timeout'));
