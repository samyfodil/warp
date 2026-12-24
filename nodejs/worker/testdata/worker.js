'use strict';
// Worker threads: messages both ways, workerData, eval'd code and its argv, exit codes, errors the
// worker throws (and rejects), uncaughtException in the worker, terminate (also of a busy loop),
// nested workers, and threadId / isMainThread / resourceLimits.
const { Worker, isMainThread, threadId, resourceLimits, MessageChannel, receiveMessageOnPort } = require('worker_threads');

// An eval'd worker's exit waits until the parent has seen it online. One that posts and exits at
// once could otherwise be seen exiting first, and node's exit handling drains the public port before
// the internal one: its messages would come before 'online', as they do in node for a parent busy
// that long.
const gated = (code) => `{ const g = require('worker_threads').workerData.gate; process.on('exit', () => Atomics.wait(g, 0, 0, 10000)); }\n${code}`;

function run(code, opts = {}, onMessage, start) {
  return new Promise((resolve) => {
    const gate = new Int32Array(new SharedArrayBuffer(4));
    const w = new Worker(opts.eval === false ? code : gated(code), { eval: true, ...opts, workerData: { gate, data: opts.workerData } });
    const events = [];
    w.on('online', () => { Atomics.store(gate, 0, 1); Atomics.notify(gate, 0); events.push('online'); });
    w.on('message', (m) => { events.push(['message', m]); if (onMessage) onMessage(w, m); });
    w.on('error', (e) => events.push(['error', e && e.name, e && e.message, e && e.code]));
    w.on('exit', (code) => { events.push(['exit', code]); resolve({ w, events }); });
    if (start) start(w);
  });
}

async function main() {
  console.log('main', isMainThread, threadId, resourceLimits);

  let r = await run(`
    const { parentPort, workerData, isMainThread, threadId } = require('worker_threads');
    parentPort.postMessage({ isMainThread, threadId: typeof threadId, data: workerData.data, argv: process.argv.slice(1) });
  `, { workerData: { a: [1, 2], m: new Map([[1, 'x']]) }, argv: ['x', 3] });
  console.log('1', JSON.stringify(r.events, (k, v) => v instanceof Map ? [...v] : v));

  r = await run(`
    const { parentPort } = require('worker_threads');
    parentPort.on('message', (m) => {
      if (m === 'bye') { parentPort.close(); return; }
      parentPort.postMessage(m * 2);
    });
  `, {}, (w, m) => w.postMessage(m < 8 ? m : 'bye'), (w) => w.postMessage(1));
  console.log('2', JSON.stringify(r.events));

  r = await run(`process.exit(3)`);
  console.log('3', JSON.stringify(r.events));
  r = await run(`process.exitCode = 4`);
  console.log('4', JSON.stringify(r.events));
  r = await run(`throw new RangeError('boom')`);
  console.log('5', JSON.stringify(r.events));
  r = await run(`Promise.reject(new TypeError('rejected'))`);
  console.log('6', JSON.stringify(r.events));
  r = await run(`
    process.on('uncaughtException', (e) => require('worker_threads').parentPort.postMessage('caught ' + e.message));
    setTimeout(() => { throw new Error('late'); }, 1);
  `);
  console.log('7', JSON.stringify(r.events));
  r = await run(`
    process.on('exit', (c) => require('worker_threads').parentPort.postMessage('exit event ' + c));
    throw new Error('with exit listener');
  `);
  // The exit listener's message and the error come over two ports, which nothing orders.
  console.log('8', JSON.stringify(r.events.filter((e) => e[0] !== 'message')), JSON.stringify(r.events.filter((e) => e[0] === 'message')));
  r = await run(`const e = new Error('custom'); e.code = 'E_X'; e.extra = 1; throw e;`);
  console.log('9', JSON.stringify(r.events));
  r = await run(`throw 42`);
  console.log('10', JSON.stringify(r.events));

  // terminate: an idle worker, then one spinning in a loop.
  {
    const w = new Worker(`setInterval(() => {}, 1000); require('worker_threads').parentPort.postMessage('up');`, { eval: true });
    await new Promise((res) => w.once('message', res));
    console.log('11 terminate', await w.terminate(), w.threadId);
  }
  {
    const w = new Worker(`require('worker_threads').parentPort.postMessage('spin'); for (;;) {}`, { eval: true });
    await new Promise((res) => w.once('message', res));
    console.log('12 terminate busy', await w.terminate());
  }

  // A worker that starts a worker of its own.
  r = await run(`
    const { Worker, parentPort, threadId } = require('worker_threads');
    const inner = new Worker("require('worker_threads').parentPort.postMessage(require('worker_threads').threadId - " + threadId + ")", { eval: true });
    inner.on('message', (m) => parentPort.postMessage('inner ' + m));
    inner.on('exit', (c) => parentPort.postMessage('inner exit ' + c));
  `);
  console.log('13', JSON.stringify(r.events));

  // A port of a MessageChannel handed to the worker in the transfer list.
  {
    const { port1, port2 } = new MessageChannel();
    r = await run(`
      const { workerData: { data: { port } } } = require('worker_threads');
      port.postMessage('via port');
      port.close();
    `, { workerData: { port: port2 }, transferList: [port2] });
    console.log('14', JSON.stringify(r.events), receiveMessageOnPort(port1));
    port1.close();
  }

  // The resource limits a worker sees and reports.
  r = await run(`
    const { resourceLimits, parentPort } = require('worker_threads');
    parentPort.postMessage(Object.keys(resourceLimits).map((k) => [k, typeof resourceLimits[k]]));
  `, { resourceLimits: { stackSizeMb: 8 } });
  console.log('15', JSON.stringify(r.events), Object.keys(r.w.resourceLimits));

  r = await run('./nope.js', { eval: false });
  const nope = `Cannot find module '${require('path').join(process.cwd(), 'nope.js')}'`;
  console.log('17', JSON.stringify(r.events.map((e) => Array.isArray(e) ? e.map((x) => x === nope ? 'nope' : x) : e)));

  // Constructor errors.
  for (const [args, label] of [[['x.js'], 'bare'], [[1], 'number'],
    [['1', { eval: true, env: 1 }], 'env'], [['1', { eval: true, name: 1 }], 'name']]) {
    try {
      new Worker(...args);
    } catch (e) {
      console.log('16', label, e.name, e.code, e.message);
    }
  }
}

main();
