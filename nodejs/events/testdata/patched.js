// EventEmitter's paths through what a program can replace or break: EventEmitter.init and its call,
// _events and _eventsCount set by hand, listener arrays and wrappers edited from outside, and 'error'
// given as a String object.
const EE = require('events');
const t = (f) => { try { return String(f()); } catch (e) { return `${e.name}: ${e.message}`; } };
const keys = (o) => o ? Reflect.ownKeys(o).map(String).join() : String(o);

const init = EE.init;
const seen = [];
EE.init = function (opts) { seen.push(typeof opts); return init.call(this, opts); };
const a = new EE({ captureRejections: false });
print(seen.join(), keys(a._events), a._eventsCount, Object.getPrototypeOf(a._events));
EE.init = function () { this.mine = 1; };
const b = new EE();
print(b.mine, b._events, b._eventsCount, t(() => b.on('x', () => {})), keys(b._events), b._eventsCount);
EE.init = { call() { return 'odd'; } };
print(t(() => new EE()._events));
EE.init = null;
print(t(() => new EE()));
EE.init = init;

let calls = 0;
init.call = function (self, opts) { calls++; return Reflect.apply(init, self, [opts]); };
const c = new EE();
print(calls, keys(c._events), c._eventsCount);
delete init.call;
const d = new EE();
print(calls, keys(d._events));

const e = new EE();
e._events = undefined;
print(t(() => e.emit('x')), t(() => e.on('x', () => print('x ran'))), t(() => e.emit('x')), e._eventsCount);
e._events = null;
print(t(() => e.emit('x')), t(() => e.listenerCount('x')), t(() => e.removeListener('x', () => {})));
e._events = { __proto__: null };
e._eventsCount = '3';
const f1 = () => {}, f2 = () => {};
e.on('y', f1);
print(e._eventsCount, typeof e._eventsCount);
e.removeListener('y', f1);
print(e._eventsCount, keys(e._events));
e._eventsCount = 1;
e.on('z', f1);
e.removeListener('z', f1);
print(e._eventsCount, keys(e._events), Object.getPrototypeOf(e._events));

const g = new EE();
g.on('w', f1); g.on('w', f2);
g._events.w.push('not a function');
print(t(() => g.emit('w')), g.listenerCount('w'));
g._events.w = [f1];
g.removeListener('w', f1);
print(keys(g._events), g._eventsCount);
g.on('v', f1); g.on('v', f2);
Object.defineProperty(g._events.v, 'length', { value: 2, writable: true });
g.removeListener('v', f2);
print(g._events.v === f1, g.listenerCount('v'));

const h = new EE();
const w = function () {};
h.once('u', w);
const wrapped = h.rawListeners('u')[0];
print(wrapped === w, wrapped.listener === w);
h.removeListener('u', w);
print(keys(h._events), h._eventsCount);
h.once('u', w); h.once('u', w);
h._events.u[0].listener = null;
h.removeListener('u', w);
print(h.listenerCount('u'), h.rawListeners('u')[0].listener === w);

const removed = [];
const k = new EE();
k.on('removeListener', (n) => removed.push(n));
k.on('q', f1); k.on('q', f2); k.on('r', f1);
k.removeListener('q', f2); k.removeListener('q', f1); k.removeListener('r', f1);
print(removed.join(), keys(k._events), k._eventsCount);
k.removeAllListeners();
print(removed.join(), keys(k._events), k._eventsCount);

const m = new EE();
print(t(() => m.emit(new String('error'))), t(() => m.emit('error', new Error('plain'))));
print(t(() => m.emit('error', 'str')), t(() => m.emit('error')));
m._events = { error: undefined };
print(t(() => m.emit('error', 'x')));
m._events = Object.create({ error: () => print('inherited error listener') });
print(t(() => m.emit('error', 'y')));
