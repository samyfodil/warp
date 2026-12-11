// With captureRejections, emit hands what a listener returns to addCatch, which reads its then and
// calls it, and a rejection reaches the emitter's Symbol.for('nodejs.rejection') method or its 'error'
// event from emitUnhandledRejectionOrErr, a tick. Each runs in node's frames for these library
// functions, at node's positions.
const EventEmitter = require('events');
const mine = /\(node:(events|internal\/process\/task_queues):|at node:events:/;
const internal = (stack) => stack.split('\n').slice(1).map((l) => l.trim()).filter((l) => mine.test(l)).join(' < ');
const at = (label) => print(label, internal(new Error().stack));

const e = new EventEmitter({ captureRejections: true });
e.on('getter', () => ({ get then() { at('then getter'); return undefined; } }));
e.emit('getter');
e.on('then', () => ({ then(f, r) { at('then call'); } }));
e.emit('then');
e.on('each', () => {});
e.on('each', () => ({ then(f, r) { at('then each'); } }));
e.emit('each');

const r = new EventEmitter({ captureRejections: true });
r[Symbol.for('nodejs.rejection')] = function (err, type) { at('rejection method ' + type + ' ' + err.message); };
r.on('rej', async () => { throw new Error('boom'); });
r.emit('rej');

const q = new EventEmitter({ captureRejections: true });
q.on('error', (err) => { at('error event ' + err.message); });
q.on('rej', async () => { throw new Error('boom2'); });
q.emit('rej');

const t = new EventEmitter({ captureRejections: true });
t.on('error', (err) => { at('then throws ' + err.message); });
t.on('x', () => ({ get then() { throw new Error('getter'); } }));
t.emit('x');

const u = new EventEmitter({ captureRejections: true });
u.on('error', (err) => { at('sync reject ' + err.message); });
u.on('y', () => ({ then(f, rj) { rj(new Error('sync')); } }));
u.emit('y');

// The rejection handler addCatch gives then is an anonymous function of node's, which queues a tick.
const v = new EventEmitter({ captureRejections: true });
const nextTick = process.nextTick;
process.nextTick = function (...a) {
  process.nextTick = nextTick;
  at('nextTick from handler');
  return nextTick.apply(this, a);
};
v.on('error', () => {});
v.on('w', () => ({ then(f, rj) { rj(new Error('w')); } }));
v.emit('w');

// The rejection method is read twice, for its typeof and for the call.
const g = new EventEmitter({ captureRejections: true });
let reads = 0;
Object.defineProperty(g, Symbol.for('nodejs.rejection'), {
  get() {
    at('rejection getter ' + ++reads);
    return function (err) { at('rejection via getter ' + err.message); };
  },
});
g.on('rej', async () => { throw new Error('boom3'); });
g.emit('rej');

// addCatch reads the emitter's capture flag before anything else.
const p = new Proxy(new EventEmitter({ captureRejections: true }), {
  get(t, k, rcv) {
    if (typeof k === 'symbol' && k.description === 'kCapture') at('capture read');
    return Reflect.get(t, k, rcv);
  },
});
p.on('z', () => 1);
p.emit('z');

// With no rejection method, the flag is off while 'error' is emitted, and back after.
const capture = (k) => typeof k === 'symbol' && k.description === 'kCapture';
const pe = new Proxy(new EventEmitter({ captureRejections: true }), {
  get(t, k, rcv) {
    if (capture(k)) at('capture get');
    return Reflect.get(t, k, rcv);
  },
  set(t, k, v, rcv) {
    if (capture(k)) at('capture set ' + v);
    return Reflect.set(t, k, v, rcv);
  },
});
pe.on('error', (err) => { at('proxy error ' + err.message); });
pe.on('rej', async () => { throw new Error('boom4'); });
pe.emit('rej');
