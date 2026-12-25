'use strict';
// postMessageToThread: to a worker and back, from a worker to the main thread, to a thread with
// no listener or none at all, to itself, to a listener that throws, with a timeout, with a value
// that cannot be cloned, and the frames of its errors. Then an Atomics.waitAsync another thread
// settles while this one's loop keeps running.
const { Worker, postMessageToThread, threadId } = require('worker_threads');

const frames = (e) => e.stack.split('\n').slice(1, 3).map((l) => l.split(__filename).join('messaging.js'));
async function attempt(p) {
  try {
    await p;
    return 'ok';
  } catch (e) {
    return [e.name, e.code, e.message, frames(e)];
  }
}

const worker = `
  const { parentPort, postMessageToThread } = require('worker_threads');
  const frames = (e) => e.stack.split('\\n').slice(1, 3);
  async function attempt(p) {
    try { await p; return 'ok'; } catch (e) { return [e.name, e.code, e.message, frames(e)]; }
  }
  process.on('workerMessage', (v, source) => {
    if (v === 'throw') throw new Error('listener');
    parentPort.postMessage(['worker got', v, source]);
  });
  parentPort.on('message', async () => {
    const out = [];
    out.push(['to main', await attempt(postMessageToThread(0, 'from worker'))]);
    out.push(['to nobody', await attempt(postMessageToThread(42, 1))]);
    out.push(['timeout 0', await attempt(postMessageToThread(0, 'late', 0))]);
    out.push(['uncloneable', await attempt(postMessageToThread(0, Symbol('s')))]);
    parentPort.postMessage(['results', out]);
  });
  parentPort.postMessage('ready');
`;

async function main() {
  console.log(postMessageToThread.name, postMessageToThread.length,
    Object.getPrototypeOf(postMessageToThread) === Object.getPrototypeOf(async () => {}));
  console.log('self', JSON.stringify(await attempt(postMessageToThread(threadId, 1))));
  console.log('none', JSON.stringify(await attempt(postMessageToThread(5, 1))));
  console.log('list not a number', JSON.stringify(await attempt(postMessageToThread(5, 1, 'x'))));
  console.log('negative timeout', JSON.stringify(await attempt(postMessageToThread(5, 1, [], -1))));
  console.log('string id', JSON.stringify(await attempt(postMessageToThread(String(threadId + 1), 1))));

  const got = [];
  process.on('workerMessage', (v, source) => got.push([v, source]));
  const w = new Worker(worker, { eval: true });
  const messages = [];
  const results = new Promise((resolve) => w.on('message', (m) => {
    if (m === 'ready') return resolve();
    messages.push(m);
  }));
  await results;
  console.log('to worker', JSON.stringify(await attempt(postMessageToThread(w.threadId, 'hi'))));
  console.log('listener throws', JSON.stringify(await attempt(postMessageToThread(w.threadId, 'throw'))));
  const done = new Promise((resolve) => w.on('message', (m) => m[0] === 'results' && resolve(m[1])));
  w.postMessage('go');
  for (const r of await done) console.log('worker', JSON.stringify(r));
  await new Promise((resolve) => setTimeout(resolve, 50));
  console.log('worker got', JSON.stringify(messages.filter((m) => m[0] === 'worker got')));
  console.log('main got', JSON.stringify(got.sort()));
  await w.terminate();

  // The main thread waits on memory a worker notifies; its loop goes on meanwhile.
  const s = new Int32Array(new SharedArrayBuffer(8));
  let ticks = 0;
  const iv = setInterval(() => ticks++, 1);
  const waited = Atomics.waitAsync(s, 0, 0).value;
  const n = new Worker(`
    const { workerData: s } = require('worker_threads');
    setTimeout(() => { Atomics.store(s, 0, 1); Atomics.notify(s, 0); }, 30);
  `, { eval: true, workerData: s });
  console.log('waited', await waited, ticks > 0);
  clearInterval(iv);
  await new Promise((resolve) => n.on('exit', resolve));
}

main();
