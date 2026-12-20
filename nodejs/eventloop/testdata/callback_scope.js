'use strict';
// What runs as a callback's scope closes (node's InternalCallbackScope::Close): the microtasks from
// C++ when no tick is queued, a rejection waiting to be reported or not, and then, for ticks or
// rejections, processTicksAndRejections. Each case is a callback of its own loop turn, a message, an
// fs callback, the only immediate or the only timer, which starts the next from its last microtask;
// the frames are of a microtask's continuation, of a tick, of the rejection listeners and warnings
// processPromiseRejections reaches, and of the errors it raises.
const fs = require('fs');
const { MessageChannel } = require('worker_threads');
const lines = (stack) => String(stack).split('\n').map((l) => l.trim()).filter((l) => l.startsWith('at '))
  .map((l) => l.split(__filename).join('<file>')).join(' | ') || '-';
const frames = () => lines(new Error().stack.split('\n').slice(2).filter((l) => !l.includes(__filename)).join('\n'));
const onUnhandled = (reason) => print('  unhandledRejection', reason, '|', frames());
const onHandled = (p) => print('  rejectionHandled', p instanceof Promise, '|', frames());
process.on('unhandledRejection', onUnhandled);
process.on('rejectionHandled', onHandled);
process.on('warning', (w) => print('  warning', w.name, w.message, w.id, '|', frames(), '|', lines(w.stack)));
const uncaught = (make) => (done) => {
  const reason = make();
  process.off('unhandledRejection', onUnhandled);
  process.once('uncaughtException', (e, origin) => {
    print('  uncaughtException', origin, e === reason, e.name, e.code, Object.keys(e), '|', frames());
    print('  error', String(e.stack).split('\n')[0], '|', lines(e.stack));
    process.on('unhandledRejection', onUnhandled);
    setTimeout(done, 1);
  });
  Promise.reject(reason);
};
const errorLike = Object.create(Error.prototype);
const ownStack = { get stack() { return 'own stack'; } };
const bodies = {
  await: async (done) => { await null; print('  continued |', frames()); done(); },
  rejected: async (done) => {
    try {
      await Promise.reject(new Error('r'));
    } catch {
      print('  caught |', frames());
    }
    done();
  },
  asyncThrow: async (done) => {
    const f = async () => { throw new Error('t'); };
    try {
      await f();
    } catch {
      print('  caught |', frames());
    }
    done();
  },
  unhandled: async (done) => {
    Promise.reject('u');
    await null;
    print('  continued |', frames());
    setTimeout(done, 1);
  },
  tick: async (done) => {
    process.nextTick(() => print('  tick |', frames()));
    try {
      await Promise.reject(new Error('k'));
    } catch {
      print('  caught |', frames());
    }
    done();
  },
  late: (done) => {
    const p = Promise.reject(new Error('late'));
    setTimeout(() => {
      p.catch(() => {});
      setTimeout(done, 1);
    }, 1);
  },
  lateWarned: (done) => {
    process.off('rejectionHandled', onHandled);
    const p = Promise.reject(new Error('lateWarned'));
    setTimeout(() => {
      p.catch(() => {});
      setTimeout(() => {
        process.on('rejectionHandled', onHandled);
        done();
      }, 1);
    }, 1);
  },
  uncaughtString: uncaught(() => 'v'),
  uncaughtError: uncaught(() => new Error('w')),
  uncaughtErrorLike: uncaught(() => errorLike),
  uncaughtOwnStack: uncaught(() => ownStack),
};
const { port1, port2 } = new MessageChannel();
let onMessage;
port1.on('message', () => onMessage());
const sources = {
  message: (cb) => { onMessage = cb; port2.postMessage(0); },
  fs: (cb) => fs.stat(__filename, () => cb()),
  immediate: (cb) => setImmediate(cb),
  timeout: (cb) => setTimeout(cb, 0),
};
const cases = [];
for (const source of Object.keys(sources)) for (const body of Object.keys(bodies)) cases.push([source, body]);
const next = (i) => {
  if (i === cases.length) {
    port1.close();
    return;
  }
  const [source, body] = cases[i];
  sources[source](() => {
    print(source, body);
    bodies[body](() => queueMicrotask(() => next(i + 1)));
  });
};
next(0);
