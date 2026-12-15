// The errors internal/event_target and internal/abort_controller throw, with the frames node's
// stack traces show for them, and the frames around the listeners they call.
const events = require('events');

const NodeEventTarget = Object.getPrototypeOf(MessagePort);
const keep = (l) => l.includes('node:internal/event_target') || l.includes('node:internal/abort_controller') ||
  l.includes('node:internal/validators') || l.includes('node:internal/webidl') || l.includes('node:events');
// V8 12.4 (node 23) names a method call on a plain function by "Function", newer V8 by the function's
// name, so node's own EventEmitter.setMaxListeners(n, this) shows as either.
const sameV8 = (l) => l.replace('at Function.setMaxListeners (node:events', 'at EventEmitter.setMaxListeners (node:events');
const stack = (e) => String(e.stack).split('\n').slice(1).map((l) => sameV8(l.trim())).map((l) => keep(l) ? l : 'user')
  .slice(0, 4).join(' | ');
const err = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, String(e.message).split('\n')[0], '|', stack(e));
  }
};
const frames = () => new Error().stack.split('\n').slice(1).map((l) => l.trim()).filter(keep).join(' | ');

err('new Event()', () => new Event());
err('Event()', () => Event('x'));
err('new Event(x, 5)', () => new Event('x', 5));
err('new Event(x, [])', () => new Event('x', []));
err('new Event(symbol)', () => new Event(Symbol('s')));
err('new CustomEvent()', () => new CustomEvent());
err('initEvent()', () => new Event('x').initEvent());
const proto = Event.prototype;
for (const k of ['type', 'target', 'currentTarget', 'srcElement', 'cancelable', 'defaultPrevented', 'timeStamp',
  'returnValue', 'bubbles', 'composed', 'eventPhase', 'cancelBubble']) {
  err('get ' + k, () => Object.getOwnPropertyDescriptor(proto, k).get.call({}));
}
err('set cancelBubble', () => Object.getOwnPropertyDescriptor(proto, 'cancelBubble').set.call({}, true));
for (const k of ['stopImmediatePropagation', 'preventDefault', 'composedPath', 'stopPropagation']) {
  err(k, () => proto[k].call({}));
}
err('detail', () => Object.getOwnPropertyDescriptor(CustomEvent.prototype, 'detail').get.call(new Event('x')));
err('cancelable on inherited', () => Object.create(new Event('x')).cancelable);

const t = new EventTarget();
err('addEventListener()', () => t.addEventListener('x'));
err('addEventListener this', () => EventTarget.prototype.addEventListener.call({}, 'x', () => {}));
err('addEventListener 5', () => t.addEventListener('x', 5));
err('addEventListener options', () => t.addEventListener('x', () => {}, 5));
err('addEventListener signal', () => t.addEventListener('x', () => {}, { signal: 1 }));
err('addEventListener symbol', () => t.addEventListener(Symbol('s'), () => {}));
err('addEventListener getter throws', () => t.addEventListener('x', () => {}, { get once() { throw new Error('once getter'); } }));
err('removeEventListener()', () => t.removeEventListener('x'));
err('removeEventListener this', () => EventTarget.prototype.removeEventListener.call(null, 'x', () => {}));
err('removeEventListener 5', () => t.removeEventListener('x', 5));
err('dispatchEvent()', () => t.dispatchEvent());
err('dispatchEvent this', () => EventTarget.prototype.dispatchEvent.call({}, new Event('x')));
err('dispatchEvent object', () => t.dispatchEvent({ type: 'x' }));
const rec = new EventTarget();
rec.addEventListener('r', (e) => err('recursion', () => rec.dispatchEvent(e)));
rec.dispatchEvent(new Event('r'));

const n = new NodeEventTarget();
err('emit 5', () => n.emit(5));
err('on this', () => NodeEventTarget.prototype.on.call(new EventTarget(), 'x', () => {}));
err('setMaxListeners -1', () => n.setMaxListeners(-1));
err('getMaxListeners this', () => NodeEventTarget.prototype.getMaxListeners.call({}));

const sig = new AbortController().signal;
const onabort = Object.getOwnPropertyDescriptor(AbortSignal.prototype, 'onabort');
err('onabort get this', () => onabort.get.call({}));
err('onabort set this', () => onabort.set.call(5, () => {}));
err('new AbortSignal', () => new AbortSignal());
err('aborted this', () => Object.getOwnPropertyDescriptor(AbortSignal.prototype, 'aborted').get.call({}));
err('reason this', () => Object.getOwnPropertyDescriptor(AbortSignal.prototype, 'reason').get.call({}));
err('throwIfAborted this', () => AbortSignal.prototype.throwIfAborted.call({}));
err('throwIfAborted', () => AbortSignal.abort('why').throwIfAborted());
err('timeout -1', () => AbortSignal.timeout(-1));
err('timeout x', () => AbortSignal.timeout('x'));
err('any 5', () => AbortSignal.any(5));
err('any [5]', () => AbortSignal.any([5]));
err('signal of {}', () => Object.getOwnPropertyDescriptor(AbortController.prototype, 'signal').get.call({}));
err('abort of {}', () => AbortController.prototype.abort.call({}));

// The frames around listeners and handlers the targets call.
const ft = new EventTarget();
ft.addEventListener('f', () => print('listener frames', frames()));
ft.addEventListener('f', { handleEvent() { print('handleEvent frames', frames()); } });
ft.dispatchEvent(new Event('f'));
const fn = new NodeEventTarget();
fn.on('g', () => print('node listener frames', frames()));
fn.emit('g', 1);
const fc = new AbortController();
fc.signal.onabort = () => print('onabort frames', frames());
fc.signal.addEventListener('abort', () => print('abort listener frames', frames()));
fc.abort();
const fe = new EventTarget();
fe.addEventListener('h', () => { throw new Error('listener threw'); });
process.once('uncaughtException', (e) => print('uncaught frames', stack(e)));
fe.dispatchEvent(new Event('h'));
