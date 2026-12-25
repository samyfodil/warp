'use strict';
// A worker that throws after its exit listener posts a message, while the parent is busy until the
// worker is done: the parent sees both of the worker's ports signaled and the thread gone at once.
// node joins the thread first (its environment's threadsafe immediates come by an async handle made
// before any port's), so its exit drains the public port, then the internal one: the message comes
// before the error.
const { Worker } = require('worker_threads');

function run() {
  return new Promise((resolve) => {
    const done = new Int32Array(new SharedArrayBuffer(4));
    const w = new Worker(`
      const { parentPort, workerData: done } = require('worker_threads');
      process.on('exit', (c) => {
        parentPort.postMessage('exit event ' + c);
        Atomics.store(done, 0, 1);
      });
      throw new Error('with exit listener');
    `, { eval: true, workerData: done });
    const events = [];
    w.on('message', (m) => events.push(m));
    w.on('error', (e) => events.push('error ' + e.message));
    w.on('exit', (code) => resolve(events.concat('exit ' + code).join(', ')));
    const limit = Date.now() + 10000;
    while (Atomics.load(done, 0) === 0 && Date.now() < limit);
    const end = Date.now() + 200;
    while (Date.now() < end);
  });
}

(async () => {
  print('busy', await run());
  print('busy again', await run());
})();
