// The web globals: EventTarget and Event (listeners, once, capture flags, handleEvent objects,
// stopImmediatePropagation, dispatch results), AbortController / AbortSignal (abort reasons,
// throwIfAborted, AbortSignal.abort / timeout / any), DOMException, and events.once and
// events.addAbortListener on them.
const events = require('events');

print('globals', typeof EventTarget, typeof Event, typeof AbortController, typeof AbortSignal,
      typeof DOMException);
print('enumerable', Object.keys(globalThis).filter((k) => /Abort|Event|DOMException/.test(k)).length);

const et = new EventTarget();
const log = [];
const obj = { handleEvent(e) { log.push('obj:' + e.type + ':' + (this === obj)); } };
et.addEventListener('ping', (e) => log.push('fn:' + e.type + ':' + e.eventPhase));
et.addEventListener('ping', obj);
et.addEventListener('ping', () => log.push('once'), { once: true });
et.addEventListener('ping', (e) => { log.push('stopper'); e.stopImmediatePropagation(); });
et.addEventListener('ping', () => log.push('never'));
const ev = new Event('ping', { cancelable: true });
print('dispatch', et.dispatchEvent(ev), ev.defaultPrevented, ev.target === et, ev.currentTarget);
et.dispatchEvent(new Event('ping'));
print('log', log.join(' '));

const et2 = new EventTarget();
et2.addEventListener('x', (e) => e.preventDefault());
const cancelable = new Event('x', { cancelable: true });
print('preventDefault', et2.dispatchEvent(cancelable), cancelable.defaultPrevented);
print('not cancelable', et2.dispatchEvent(new Event('x')));
const dup = () => log.push('dup');
et2.addEventListener('y', dup);
et2.addEventListener('y', dup);
log.length = 0;
et2.dispatchEvent(new Event('y'));
et2.removeEventListener('y', dup);
et2.dispatchEvent(new Event('y'));
print('dedup and remove', log.join(' '));
print('event props', ev.type, ev.bubbles, ev.composed, ev.isTrusted, typeof ev.timeStamp, ev.cancelable);
try {
  new Event();
} catch (e) {
  print('Event()', e.name, e.code);
}

const ac = new AbortController();
const sig = ac.signal;
print('signal', sig.aborted, sig.reason, sig instanceof EventTarget, sig instanceof AbortSignal);
let onabort = 0;
sig.onabort = () => onabort++;
sig.addEventListener('abort', (e) => print('abort event', e.type, sig.aborted));
ac.abort();
print('after abort', sig.aborted, sig.reason.name, sig.reason.code, sig.reason.message, onabort,
      sig.reason instanceof DOMException, sig.reason instanceof Error);
ac.abort('again');
print('abort is idempotent', sig.reason.name);
try {
  sig.throwIfAborted();
} catch (e) {
  print('throwIfAborted', e.name);
}

const custom = new AbortController();
custom.abort(new Error('my reason'));
print('custom reason', custom.signal.reason.message);
print('AbortSignal.abort', AbortSignal.abort().aborted, AbortSignal.abort('why').reason);

const a1 = new AbortController();
const a2 = new AbortController();
const any = AbortSignal.any([a1.signal, a2.signal]);
print('any before', any.aborted);
a2.abort('second');
print('any after', any.aborted, any.reason);

const dom = new DOMException('msg', 'NotFoundError');
print('DOMException', dom.name, dom.message, dom.code, DOMException.NOT_FOUND_ERR, String(dom),
      Object.prototype.toString.call(dom));
print('DOMException default', new DOMException().name, new DOMException('x', { name: 'DataCloneError', cause: 1 }).cause);

try {
  new AbortSignal();
} catch (e) {
  print('new AbortSignal', e.name, e.code);
}

(async () => {
  // AbortSignal.timeout's timer does not keep the process alive (it is unref'd), so this one does.
  const keepAlive = setTimeout(() => {}, 5000);
  const t = AbortSignal.timeout(5);
  await new Promise((resolve) => t.addEventListener('abort', resolve));
  print('timeout', t.reason.name, t.reason.code);

  const target = new EventTarget();
  setTimeout(() => target.dispatchEvent(new Event('go')), 1);
  const [e] = await events.once(target, 'go');
  print('events.once on EventTarget', e.type);

  const late = new AbortController();
  const disposable = events.addAbortListener(late.signal, () => print('abort listener ran'));
  print('disposable', typeof disposable[Symbol.dispose]);
  late.abort();

  const ac3 = new AbortController();
  const p = events.once(new events.EventEmitter(), 'never', { signal: ac3.signal });
  ac3.abort();
  try {
    await p;
  } catch (err) {
    print('once aborted', err.name, err.code);
  }
  clearTimeout(keepAlive);
})();
