// internal/event_target's classes as scripts see them: Event, CustomEvent, EventTarget and
// NodeEventTarget (MessagePort's superclass), their own keys and descriptors, the members' names and
// lengths, the instances' keys, util.inspect of each, and AbortSignal's onabort handler accessor.
const util = require('util');

const NodeEventTarget = Object.getPrototypeOf(MessagePort);
const name = (k) => typeof k === 'symbol' ? `[${k.description}]` : k;
const fn = (f) => typeof f === 'function' ? `fn(${JSON.stringify(f.name)},${f.length},${'prototype' in f})` : typeof f;
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const flags = `${d.enumerable ? 'e' : '-'}${d.configurable ? 'c' : '-'}`;
  if ('value' in d) {
    const v = typeof d.value === 'function' ? fn(d.value) : typeof d.value === 'object' ? typeof d.value : String(d.value);
    return `${name(k)}=${v} ${d.writable ? 'w' : '-'}${flags}`;
  }
  return `${name(k)}=get:${fn(d.get)} set:${fn(d.set)} ${flags}`;
};
const shape = (label, o) => print(label, Reflect.ownKeys(o).map((k) => desc(o, k)).join(' | '));

for (const [label, C] of [['Event', Event], ['CustomEvent', CustomEvent], ['EventTarget', EventTarget],
  ['NodeEventTarget', NodeEventTarget]]) {
  shape(label, C);
  shape(label + '.prototype', C.prototype);
  print(label, 'super', Object.getPrototypeOf(C) === Function.prototype ? 'Function' : Object.getPrototypeOf(C).name,
    Object.getPrototypeOf(C.prototype) === Object.prototype ? 'Object' : Object.getPrototypeOf(C.prototype).constructor.name,
    String(C).startsWith('class'), util.inspect(C));
}

const ev = new Event('ping', { bubbles: true, cancelable: true, composed: true });
shape('event', ev);
print('event', ev.type, ev.bubbles, ev.cancelable, ev.composed, ev.defaultPrevented, ev.returnValue,
  ev.eventPhase, ev.cancelBubble, ev.target, ev.currentTarget, ev.srcElement, ev.isTrusted,
  typeof ev.timeStamp, ev.timeStamp > 0, ev.composedPath().length, Object.prototype.toString.call(ev));
print('inspect', util.inspect(ev).replace(/timeStamp: [\d.]+/, 'timeStamp: N'));
print('inspect depth', util.inspect({ a: { b: ev } }, { depth: 0 }), util.inspect([ev], { depth: -1 }));
const ce = new CustomEvent('c', { detail: { x: 1 } });
shape('customEvent', ce);
print('customEvent', ce.detail.x, new CustomEvent('d').detail, new CustomEvent('d', { detail: 0 }).detail,
  Object.prototype.toString.call(ce), util.inspect(ce).replace(/timeStamp: [\d.]+/, 'timeStamp: N'));

class MyEvent extends Event {
  constructor(t) { super(t); this.own = 1; }
}
const mine = new MyEvent('m');
shape('subclass', mine);
print('subclass', mine.type, mine instanceof Event, util.inspect(mine).replace(/timeStamp: [\d.]+/, 'timeStamp: N'));

const et = new EventTarget();
print('target keys', Reflect.ownKeys(et).map((k) => `${name(k)}:${typeof et[k]}`).join(' '));
print('target', Object.prototype.toString.call(et), util.inspect(et), util.inspect({ et }, { depth: 0 }));
class MyTarget extends EventTarget {}
print('target subclass', util.inspect(new MyTarget()), new MyTarget() instanceof EventTarget);
const net = new NodeEventTarget();
print('node target keys', Reflect.ownKeys(net).map((k) => `${name(k)}:${typeof net[k]}`).join(' '));
print('node target', util.inspect(net), net.getMaxListeners(), NodeEventTarget.defaultMaxListeners);

const sig = new AbortController().signal;
shape('AbortSignal.prototype', AbortSignal.prototype);
print('signal keys', Reflect.ownKeys(sig).map((k) => `${name(k)}:${typeof sig[k]}`).join(' '));
const d = Object.getOwnPropertyDescriptor(AbortSignal.prototype, 'onabort');
print('onabort', d.get.name, d.set.name, d.get.length, d.set.length, 'prototype' in d.get, sig.onabort);

// The private fields and symbols: an object that inherits an Event's keys reads them through the
// prototype, but has none of the event's fields.
const child = Object.create(ev);
for (const k of ['type', 'target', 'cancelable', 'bubbles', 'timeStamp']) {
  try {
    print('inherited', k, String(child[k]));
  } catch (e) {
    print('inherited', k, e.name, e.message);
  }
}
const isTrusted = Object.getOwnPropertyDescriptor(Event.prototype, 'isTrusted').get;
print('isTrusted', isTrusted.call({}), isTrusted.call(ev), isTrusted.call(undefined));

// A target's kEvents and kHandlers are node's SafeMaps: type to the type's root object, whose size,
// next and resistStopPropagation follow the listeners added and removed; event to the on<event>
// handler's wrapper.
const sym = (o, d) => Object.getOwnPropertySymbols(o).find((s) => s.description === d);
const rootOf = (events, t) => {
  const root = events.get(t);
  return root === undefined ? 'none' :
    `size=${root.size} next=${typeof root.next} resist=${root.resistStopPropagation} keys=${Object.keys(root)}`;
};
const mt = new NodeEventTarget();
const events = mt[sym(mt, 'kEvents')];
print('maps', Object.prototype.toString.call(events), events instanceof Map, events.constructor.name,
  Object.getPrototypeOf(Object.getPrototypeOf(events)) === Map.prototype, util.inspect(mt[sym(mt, 'kHandlers')]));
const a = () => {};
const b = () => {};
print('initial', [...events.keys()].join(','), rootOf(events, 'newListener'));
mt.addEventListener('foo', a);
const fooRoot = events.get('foo');
print('add a', rootOf(events, 'foo'), Object.getPrototypeOf(fooRoot) === Object.prototype);
mt.addEventListener('foo', b);
print('add b', rootOf(events, 'foo'));
mt.removeEventListener('foo', a);
print('remove a', rootOf(events, 'foo'), events.get('foo') === fooRoot);
mt.removeEventListener('foo', b);
print('remove b', rootOf(events, 'foo'), `size=${fooRoot.size} next=${typeof fooRoot.next}`);
mt.addEventListener('bar', a, { once: true });
mt.dispatchEvent(new Event('bar'));
print('once', rootOf(events, 'bar'), [...events.keys()].join(','));
mt.addEventListener('baz', a);
mt.addEventListener('baz', b);
print('baz', rootOf(events, 'baz'), util.inspect(events, { depth: 0 }));
mt.removeAllListeners('baz');
print('removeAll baz', [...events.keys()].join(','));
mt.removeAllListeners();
print('removeAll', events.size, mt.eventNames().length);

const hs = new AbortController().signal;
const handlers = hs[sym(hs, 'kHandlers')];
const hevents = hs[sym(hs, 'kEvents')];
hs.onabort = a;
print('handler', util.inspect(handlers, { depth: 0 }), rootOf(hevents, 'abort'), handlers.get('abort').handler === a,
  handlers.get('abort').name);
hs.onabort = b;
print('handler swap', handlers.size, rootOf(hevents, 'abort'), handlers.get('abort').handler === b);
hs.onabort = null;
print('handler off', rootOf(hevents, 'abort'), handlers.get('abort').handler, hs.onabort);
