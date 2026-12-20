'use strict';
// v8.setFlagsFromString: the flags it sets reach the contexts made after and the code parsed
// after, and Workers, with no implication enforced; V8's messages for the flags it refuses. The gc
// extension it turns on: its function's shape; what it reads of its options and in which order;
// that it frees what nothing holds; an async collection's promise and when it settles; a heap
// snapshot.
const fs = require('fs');
const os = require('os');
const path = require('path');
const v8 = require('v8');
const vm = require('vm');
const { Worker } = require('worker_threads');

const print = (...args) => console.log(...args);
const show = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'throws', String(e));
  }
};

print('before', typeof globalThis.gc, vm.runInNewContext('typeof gc'));
v8.setFlagsFromString('--expose-gc');
print('after', typeof globalThis.gc, vm.runInNewContext('typeof gc'));
const ctx = vm.createContext();
const gc = vm.runInContext('gc', ctx);
show('descriptor', () => JSON.stringify(vm.runInContext('Object.getOwnPropertyDescriptor(globalThis, "gc")', ctx)));
show('own keys', () => Reflect.ownKeys(gc).join());
show('length name', () => `${gc.length} ${gc.name}`);
show('string', () => String(gc));
show('prototype', () => JSON.stringify(Object.getOwnPropertyDescriptor(gc, 'prototype')) + ' ' + Reflect.ownKeys(gc.prototype).join());
show('caller', () => JSON.stringify(Object.getOwnPropertyDescriptor(gc, 'caller')));
show('new', () => {
  const o = new gc();
  return `${typeof o} ${Object.getPrototypeOf(o) === gc.prototype}`;
});
show('returns', () => JSON.stringify([gc(), gc(1), gc({}), gc(null), gc({ type: 'major' }),
  gc({ type: 'minor', execution: 'sync' }), gc({ type: 'major', flavor: 'last-resort' }), gc(() => 1)]));

const reads = [];
const spy = (values) => new Proxy({}, {
  get(target, key) {
    reads.push(String(key));
    return values[key];
  },
});
gc(spy({}));
print('reads', reads.splice(0).join());
gc(spy({ type: 'minor', execution: 'sync', flavor: 'regular', filename: 'x' }));
print('reads', reads.splice(0).join());
show('getter', () => gc({ get type() { throw new Error('boom'); } }));
show('later getter', () => gc({ type: 'major', get flavor() { throw new TypeError('flavor'); } }));
show('not a string', () => gc({ type: { toString() { return 'major'; } } }));

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'gcext-'));
const named = path.join(tmp, 'named.heapsnapshot');
gc(spy({ type: 'major-snapshot', filename: named }));
print('reads', reads.splice(0).join());
const snapshot = JSON.parse(fs.readFileSync(named, 'utf8'));
print('snapshot', Object.keys(snapshot).slice(0, 3).join(), Array.isArray(snapshot.nodes));
const cwd = process.cwd();
process.chdir(tmp);
gc({ type: 'major-snapshot' });
process.chdir(cwd);
print('default name', fs.readdirSync(tmp).sort().join());
fs.rmSync(tmp, { recursive: true });

let weak;
(() => {
  weak = new WeakRef({});
})();
const registry = new FinalizationRegistry((held) => print('finalized', held));
(() => {
  registry.register({}, 'held');
})();

v8.setFlagsFromString('--bogus --foo');
v8.setFlagsFromString('--stack-trace-limit=abc --expose-gc');
v8.setFlagsFromString('--expose-gc=1');
v8.setFlagsFromString('   --stack-trace-limit \t 3  --  --bogus');
print('stack trace limit', Error.stackTraceLimit, vm.runInNewContext('Error.stackTraceLimit'));
const features = '[typeof Atomics.pause, typeof ShadowRealm, typeof Float16Array, typeof DisposableStack]';
v8.setFlagsFromString('--harmony');
print('no implication', vm.runInNewContext(features).join());
v8.setFlagsFromString('--js-atomics-pause --harmony-shadow-realm --js-float16array --js-explicit-resource-management');
print('features', typeof Atomics.pause, vm.runInNewContext(features).join());
show('using', () => new vm.Script('{ using x = null; }') && 'parses');
v8.setFlagsFromString('--no-js-explicit-resource-management');
show('no using', () => new vm.Script('{ using y = null; }') && 'parses');
print('features off', vm.runInNewContext(features).join());

setImmediate(() => {
  gc();
  print('weak ref', weak.deref());
  const order = [];
  const p = gc({ execution: 'async' });
  print('async', p instanceof Promise, p instanceof vm.runInContext('Promise', ctx));
  p.then((v) => order.push(`gc done ${v}`));
  Promise.resolve().then(() => order.push('microtask'));
  setImmediate(() => {
    // registry is read here so that it lives to its cleanup, as V8's context, which every closure
    // of the file holds, keeps it; warp's closures hold only what they read.
    print('order', order.join(), typeof registry);
    const worker = new Worker('console.log("worker", typeof gc, typeof Atomics.pause, typeof DisposableStack)', { eval: true });
    worker.on('exit', () => {
      v8.setFlagsFromString('--no-expose-gc');
      print('off', vm.runInNewContext('typeof gc'));
      v8.setFlagsFromString('--expose-gc-as=collect');
      print('as after no', vm.runInNewContext('[typeof gc, typeof collect]').join());
      v8.setFlagsFromString('--expose-gc');
      print('as', vm.runInNewContext('[typeof gc, typeof collect]').join());
    });
  });
});
