'use strict';
// internal/process/task_queues: its exports; setupTaskQueue's nextTick (process.nextTick) and
// runNextTicks, which runs the queued ticks and then the microtasks at once, the microtasks alone
// when no tick is queued, and the frames of a tick it runs. Under node it runs with
// --expose-internals; warp's test hands it the module.
const tq = globalThis.taskQueues ?? require('internal/process/task_queues');
// The frames up to the first of this file's after a node frame, with its path as <file>.
const frames = (e) => {
  const out = [];
  let node = false;
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out.push(f);
    if (f.includes('node:')) node = true;
    else if (node && f.includes('<file>')) break;
  }
  return out.join(' | ');
};
const shape = (f) => typeof f === 'function' ?
  [typeof f, JSON.stringify(f.name), f.length, Object.hasOwn(f, 'prototype')].join(' ') : typeof f;
for (const k of Reflect.ownKeys(tq)) print('export', k, shape(tq[k]));
print('queueMicrotask', tq.queueMicrotask === globalThis.queueMicrotask);
const s = tq.setupTaskQueue();
print('setup proto', Object.getPrototypeOf(s) === Object.prototype);
for (const k of Reflect.ownKeys(s)) print('setup', k, shape(s[k]));
const s2 = tq.setupTaskQueue();
print('setup again', s === s2, s.nextTick === s2.nextTick, s.runNextTicks === s2.runNextTicks,
  s.nextTick === process.nextTick);
const log = [];
process.nextTick(() => log.push('tick'));
Promise.resolve().then(() => log.push('micro'));
queueMicrotask(() => log.push('queued'));
s.runNextTicks();
print('ran', log.join());
log.length = 0;
Promise.resolve().then(() => log.push('micro only'));
print('micro only', s.runNextTicks(), log.join());
log.length = 0;
print('nothing', s.runNextTicks.call(42), log.join());
// A tick's frames as runNextTicks runs it, called as a method and plainly.
process.nextTick(() => print('method', frames(new Error('tick'))));
s.runNextTicks();
const { runNextTicks } = s;
process.nextTick(() => print('plain', frames(new Error('tick'))));
runNextTicks();
process.nextTick(() => print('later tick'));
