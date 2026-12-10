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

// once through what it calls: a subclass's on and prependListener, an own removeListener, a
// listener's own call and apply, and Function.prototype's call, apply and bind replaced.
const log = [];
class Sub extends EE {
  on(n, f) { log.push('on:' + n); return super.on(n, f); }
  prependListener(n, f) { log.push('prepend:' + n); return super.prependListener(n, f); }
}
const s = new Sub();
s.once('a', (x) => log.push('a:' + x));
s.prependOnceListener('b', () => log.push('b'));
s.emit('a', 1); s.emit('a', 2); s.emit('b'); s.emit('b');
print(log.join(), s.listenerCount('a'), s.listenerCount('b'));

log.length = 0;
const o = new EE();
o.removeListener = function (n, f) { log.push('own remove:' + n + ':' + (typeof f.listener)); return EE.prototype.removeListener.call(this, n, f); };
o.once('c', function () { log.push('c this=' + (this === o) + ' args=' + arguments.length); });
o.emit('c'); o.emit('c');
o.once('c', function (...a) { log.push('c2 ' + a.join('+')); });
o.emit('c', 1, 2, 3);
print(log.join(), o.listenerCount('c'));

log.length = 0;
const p = new EE();
const l0 = function () { log.push('l0 ran'); };
l0.call = function (thisArg, ...a) { log.push('own call this=' + (thisArg === p) + ' n=' + a.length); };
l0.apply = function (thisArg, a) { log.push('own apply ' + Array.isArray(a) + ' ' + a.length + ' ' + a[0]); };
p.once('d', l0); p.emit('d');
p.once('d', l0); p.emit('d', 'v', 'w');
print(log.join());

log.length = 0;
const { call, apply, bind } = Function.prototype;
Function.prototype.apply = function (thisArg, a) { log.push('global apply ' + a.length); return Reflect.apply(this, thisArg, a); };
Function.prototype.call = function (thisArg, ...a) { log.push('global call ' + a.length); return Reflect.apply(this, thisArg, a); };
const q = new EE();
q.once('e', (x) => log.push('e:' + x));
q.emit('e', 7);
q.once('e', () => log.push('e0'));
q.emit('e');
Function.prototype.apply = apply;
Function.prototype.call = call;
Function.prototype.bind = function (...a) { log.push('global bind ' + a.length); return Reflect.apply(bind, this, a); };
q.once('f', () => log.push('f'));
q.emit('f');
Function.prototype.bind = bind;
print(log.join());
print(t(() => { const z = new EE(); z.on = 5; return z.once('g', () => {}); }));
