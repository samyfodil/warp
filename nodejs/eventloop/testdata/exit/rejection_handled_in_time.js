// A rejection handled in a tick or a promise job of the same checkpoint is not reported; one
// handled in a later callback is, and then warns (no 'rejectionHandled' listener).
process.on('unhandledRejection', (r) => print('unh', r));
const p1 = Promise.reject(1);
Promise.resolve().then(() => p1.catch(() => print('caught in microtask')));
const p2 = Promise.reject(2);
process.nextTick(() => p2.catch(() => print('caught in tick')));
const p3 = Promise.reject(3);
setTimeout(() => p3.catch(() => print('caught in timer')));
