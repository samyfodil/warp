'use strict';
// Workers as threads: Atomics.wait / notify on shared memory across them, several running at
// once, ES module workers (a file and a data: URL), environment data, a BroadcastChannel across
// threads, a heap snapshot of a worker, its event loop's utilization, and unref.
const { Worker, setEnvironmentData, getEnvironmentData, BroadcastChannel } = require('worker_threads');
const path = require('path');

function exited(w) {
  return new Promise((resolve) => w.on('exit', resolve));
}

async function main() {
  // Ping-pong over shared memory: each side waits for the other's store.
  {
    const sab = new SharedArrayBuffer(8);
    const a = new Int32Array(sab);
    const w = new Worker(`
      const a = new Int32Array(require('worker_threads').workerData);
      for (let i = 1; i <= 100; i += 2) {
        Atomics.wait(a, 0, i - 1);
        Atomics.store(a, 0, i + 1);
        Atomics.notify(a, 0);
      }
    `, { eval: true, workerData: sab });
    for (let i = 0; i < 100; i += 2) {
      Atomics.store(a, 0, i + 1);
      Atomics.notify(a, 0);
      Atomics.wait(a, 0, i + 1);
    }
    console.log('1 ping-pong', Atomics.load(a, 0), await exited(w));
  }

  // Several workers at once, each summing its slice into shared memory.
  {
    const n = 4;
    const sab = new SharedArrayBuffer(8 * n);
    const sums = new Float64Array(sab);
    const ws = [];
    for (let k = 0; k < n; k++) {
      ws.push(new Worker(`
        const { workerData: { sab, k } } = require('worker_threads');
        let s = 0;
        for (let i = k * 1e6; i < (k + 1) * 1e6; i++) s += i;
        new Float64Array(sab)[k] = s;
      `, { eval: true, workerData: { sab, k } }));
    }
    const codes = await Promise.all(ws.map(exited));
    console.log('2 parallel', codes, sums.reduce((x, y) => x + y), ws.map((w) => w.threadId > 0));
  }

  // An ES module worker from a file, and one from a data: URL.
  {
    const w = new Worker(path.join(__dirname, 'threads_esm.mjs'), { workerData: 5 });
    w.on('message', (m) => console.log('3 esm', m));
    console.log('3 esm exit', await exited(w));
    const d = new Worker(new URL('data:text/javascript,import { parentPort } from "worker_threads"; parentPort.postMessage(typeof require)'));
    d.on('message', (m) => console.log('4 data url', m));
    console.log('4 data url exit', await exited(d));
    const e = new Worker('throw new Error("esm eval")', { eval: true, type: 'module' });
    e.on('error', (err) => console.log('5 error', err.message));
    console.log('5 exit', await exited(e));
  }

  // Environment data the worker inherits at its start.
  {
    setEnvironmentData('k', { v: 1 });
    const w = new Worker(`
      const { getEnvironmentData, setEnvironmentData, parentPort } = require('worker_threads');
      setEnvironmentData('k2', 2);
      parentPort.postMessage([getEnvironmentData('k'), getEnvironmentData('k2')]);
    `, { eval: true });
    setEnvironmentData('k', 'changed after');
    w.on('message', (m) => console.log('6 env data', JSON.stringify(m), getEnvironmentData('k2')));
    await exited(w);
  }

  // A BroadcastChannel between the threads.
  {
    const bc = new BroadcastChannel('warp-worker-test');
    const got = new Promise((resolve) => { bc.onmessage = (e) => resolve(e.data); });
    const w = new Worker(`
      const bc = new (require('worker_threads').BroadcastChannel)('warp-worker-test');
      bc.postMessage('from worker');
      bc.close();
    `, { eval: true });
    // Its exit and its message can reach a busy parent in one poll, and the exit is delivered first.
    const exit = exited(w);
    console.log('7 broadcast', await got, await exit);
    bc.close();
  }

  // A worker's heap snapshot, and its event loop.
  {
    const w = new Worker(`
      const { parentPort } = require('worker_threads');
      parentPort.on('message', () => parentPort.close());
      parentPort.postMessage('ready');
    `, { eval: true });
    await new Promise((resolve) => w.once('message', resolve));
    const stream = await w.getHeapSnapshot();
    let text = '';
    // node's async iterator over a worker's snapshot stream never ends; its events do.
    stream.on('data', (chunk) => { text += chunk; });
    await new Promise((resolve) => stream.on('end', resolve));
    const snapshot = JSON.parse(text);
    console.log('8 snapshot', typeof snapshot.snapshot, Array.isArray(snapshot.nodes), Array.isArray(snapshot.strings));
    const elu = w.performance.eventLoopUtilization();
    console.log('9 elu', Object.keys(elu), elu.utilization >= 0 && elu.utilization <= 1);
    w.postMessage('done');
    console.log('10 exit', await exited(w));
    await w.getHeapSnapshot().catch((e) => console.log('11 not running', e.code, e.message));
  }

  // An unref'd worker does not keep the process alive.
  {
    const w = new Worker(`setInterval(() => {}, 1000)`, { eval: true });
    w.unref();
    w.on('exit', () => console.log('never'));
    process.on('exit', (c) => console.log('12 process exit', c));
  }
}

main();
