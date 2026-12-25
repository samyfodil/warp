'use strict';
// A port's messages reach its listeners through node's per-context emitMessage
// (lib/internal/per_context/messageport.js), which hands them to the port's hybrid dispatch with
// kCurrentlyReceivingPorts set while that runs, or, when the port has none, a MessageEvent to its
// onmessage: the frames of a listener's call by onmessage, by addEventListener and by
// on('message'), of the reads emitMessage makes, and of the errors it throws, with this file's
// path as <file>.
const { MessageChannel } = require('worker_threads');
const kHybrid = Symbol.for('nodejs.internal.kHybridDispatch');
const kPorts = Symbol.for('nodejs.internal.kCurrentlyReceivingPorts');
const frames = (e) => String(e.stack).split('\n').slice(1).map((s) => s.trim().slice(3).split(__filename).join('<file>'))
  .join(' | ');
const ports = (p) => [Object.hasOwn(p, kPorts), JSON.stringify(p[kPorts])].join(' ');
const ch = (label, listen) => new Promise((resolve) => {
  const { port1, port2 } = new MessageChannel();
  listen(port1, (e) => {
    print(label, e?.data ?? e, ports(port1), '|', frames(new Error('x')));
    setImmediate(() => {
      print(label, 'after', ports(port1));
      delete port1[kHybrid];
      port1.close();
      resolve();
    });
  });
  port2.postMessage(label);
});
// An uncaught error of label's port: its frames, then the port's kCurrentlyReceivingPorts.
const uncaught = (label, setup) => new Promise((resolve) => {
  const { port1, port2 } = new MessageChannel();
  process.once('uncaughtException', (e) => {
    print(label, e.name, e.message, '|', frames(e));
    setImmediate(() => {
      print(label, 'after', ports(port1));
      delete port1[kHybrid];
      port1.close();
      resolve();
    });
  });
  setup(port1);
  port2.postMessage(label);
});
ch('onmessage', (p, f) => { p.onmessage = function onmsg(e) { f(e); }; })
  .then(() => ch('listener', (p, f) => { p.addEventListener('message', function listener(e) { f(e); }); p.start(); }))
  .then(() => ch('on', (p, f) => { p.on('message', function on(d) { f(d); }); }))
  .then(() => ch('once', (p, f) => { p.once('message', (d) => f(d)); }))
  .then(() => ch('plain', (p, f) => {
    Object.defineProperty(p, kHybrid, {
      configurable: true,
      get: function hybridGetter() {
        print('plain hybrid read |', frames(new Error('x')));
        return 1;
      },
    });
    Object.defineProperty(p, 'onmessage', {
      get: function onmessageGetter() {
        print('plain onmessage read |', frames(new Error('x')));
        return function onmsg(e) {
          const C = Object.getPrototypeOf(e).constructor;
          print('plain event', C.name, C.length, Object.getOwnPropertyNames(C.prototype).join(),
            JSON.stringify(Object.keys(e)), e.target === p, e.type, JSON.stringify(e.ports), this === p);
          f(e);
        };
      },
    });
    p.start();
    p.ref();
  }))
  .then(() => ch('hybrid getter', (p, f) => {
    Object.defineProperty(p, kHybrid, {
      configurable: true,
      get: function hybridGetter() {
        print('hybrid getter read |', frames(new Error('x')));
        return function hybrid(data) { f(data); };
      },
    });
    p.start();
    p.ref();
  }))
  .then(() => ch('not function', (p, f) => {
    p[kHybrid] = null;
    p.onmessageerror = 1;
    p.start();
    p.ref();
    setTimeout(() => f('nothing called'), 20);
  }))
  .then(() => uncaught('read-only ports', (p) => {
    Object.defineProperty(p, kPorts, { value: 'fixed', writable: false });
    p.on('message', () => print('not here'));
  }))
  .then(() => uncaught('listener throws', (p) => {
    p.on('message', function thrower() { throw new Error('from listener'); });
  }))
  .then(() => uncaught('hybrid throws', (p) => {
    p[kHybrid] = function hybrid(data, type, event) {
      print('hybrid', data, type, event, arguments.length, ports(this));
      throw new Error('from hybrid');
    };
    p.start();
    p.ref();
  }))
  .then(() => uncaught('onmessage throws', (p) => {
    p[kHybrid] = undefined;
    Object.defineProperty(p, 'onmessage', { value: function onmsg() { throw new Error('from onmessage'); } });
    p.start();
    p.ref();
  }));
