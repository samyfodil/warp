'use strict';
// internal/worker's frames: the stacks user callbacks see under a Worker's constructor, its
// events ('online', 'message', 'error', 'exit'), process's 'worker' event, the worker_threads
// diagnostics channel, terminate's deprecated callback, getHeapSnapshot of a stopped worker,
// process.chdir's wrapper and the constructor's errors; and the module's shapes.
const util = require('util');
const dc = require('diagnostics_channel');
const wt = require('worker_threads');
const { Worker, SHARE_ENV } = wt;

const internal = (stack) => stack.split('\n').slice(1)
  .filter((l) => !l.includes(__filename) && (l.includes('node:internal/worker') || l.includes('node:events')))
  .map((l) => l.trim()).slice(0, 5).join(' | ');
const desc = (o) => Reflect.ownKeys(o).map((k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const v = 'value' in d ? d.value : d.get;
  const fn = typeof v === 'function' ? `${v.name}/${v.length}` : typeof v;
  return `${String(k)}:${fn}:${d.enumerable ? 'e' : ''}${d.writable ? 'w' : ''}${d.configurable ? 'c' : ''}`;
}).join(' ');
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message.replace(process.cwd(), '<cwd>'), '|', internal(e.stack));
  }
};

print('exports', Object.keys(wt).join(' '));
print('Worker', desc(Worker));
print('Worker.prototype', desc(Worker.prototype));
print('chain', Object.getPrototypeOf(Worker) === require('events'), typeof SHARE_ENV, String(SHARE_ENV));
print('chdir', process.chdir.name, process.chdir.length);
t('chdir missing', () => process.chdir('/nonexistent-dir-for-frames'));

t('bare path', () => new Worker('x.js'));
t('number', () => new Worker(1));
t('eval number', () => new Worker(1, { eval: true }));
t('env', () => new Worker('1', { eval: true, env: 1 }));
t('name', () => new Worker('1', { eval: true, name: 1 }));
t('execArgv', () => new Worker('1', { eval: true, execArgv: 'x' }));
t('argv', () => new Worker('1', { eval: true, argv: 'x' }));
t('getter options', () => new Worker('1', { get eval() { throw new Error('eval getter'); } }));
t('env value', () => new Worker('1', { eval: true, env: { A: { toString() { throw new Error('env value'); } } } }));
t('limits', () => new Worker('1', { eval: true, resourceLimits: { get stackSizeMb() { throw new Error('limit'); } } }));
t('transferList', () => new Worker('1', { eval: true, transferList: { get length() { throw new Error('tl'); } } }));
wt.setEnvironmentData('fn', () => {});
t('environment data', () => new Worker('1', { eval: true }));
wt.setEnvironmentData('fn', undefined);
const setMax = process.stderr.setMaxListeners;
process.stderr.setMaxListeners = function() { throw new Error('pipe'); };
t('pipe', () => new Worker('1', { eval: true }));
process.stderr.setMaxListeners = setMax;
print('environment', wt.getEnvironmentData('fn'));

dc.subscribe('worker_threads', ({ worker }) => {
  print('channel', worker instanceof Worker, internal(new Error().stack));
});
process.once('worker', (w) => print('worker event', w instanceof Worker, internal(new Error().stack)));

const w = new Worker(`
  const { parentPort } = require('worker_threads');
  parentPort.postMessage('hi');
  parentPort.once('message', () => { throw new RangeError('in worker'); });
`, { eval: true, name: '  framed  ' });
print('perf', desc(w.performance), w.performance.eventLoopUtilization.name, w.performance.eventLoopUtilization.length);
print('elu before online', JSON.stringify(w.performance.eventLoopUtilization()));
print('stdio', w.stdin, w.stdout.constructor.name, w.stderr.constructor.name);
w.once('online', () => print('online', internal(new Error().stack)));
w.once('message', (m) => {
  print('message', m, internal(new Error().stack));
  w.postMessage('go');
});
w.once('error', (e) => print('error', e.name, e.message, internal(new Error().stack)));
w.once('exit', async (code) => {
  print('exit', code, internal(new Error().stack));
  print('after exit', w.threadId, JSON.stringify(w.resourceLimits), w.postMessage('x'), w.ref(), w.unref());
  print('terminate after exit', await w.terminate());
  try {
    await w.getHeapSnapshot();
  } catch (e) {
    print('snapshot', e.code, e.message, internal(e.stack));
  }
  const w2 = new Worker('setInterval(() => {}, 1000)', { eval: true });
  process.once('warning', (warning) => print('warning', warning.code, internal(warning.stack)));
  w2.once('online', () => w2.terminate((err, c) => print('terminate cb', err, c, internal(new Error().stack))));
});
