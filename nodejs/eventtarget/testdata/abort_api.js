// internal/abort_controller: AbortController and AbortSignal's classes and members, the instances'
// keys, util.inspect of them, abort reasons, the abort event, AbortSignal.abort / timeout / any and
// their dependent signals, onabort, util.aborted, and transferable signals across a MessageChannel.
const util = require('util');
const events = require('events');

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
const keys = (o) => Reflect.ownKeys(o).map((k) => `${name(k)}:${typeof o[k] === 'object' ? (o[k] === null ? 'null' : 'object') : String(o[k])}`).join(' ');

shape('AbortController', AbortController);
shape('AbortController.prototype', AbortController.prototype);
shape('AbortSignal', AbortSignal);
print('classes', String(AbortController).startsWith('class'), String(AbortSignal).startsWith('class'),
  Object.getPrototypeOf(AbortSignal) === EventTarget, util.inspect(AbortSignal), util.inspect(AbortController));

const ac = new AbortController();
print('controller keys', keys(ac));
const s = ac.signal;
print('signal', s === ac.signal, s.aborted, s.reason, keys(s), util.inspect(s), util.inspect(ac),
  util.inspect({ ac }, { depth: 0 }), Object.prototype.toString.call(s), Object.prototype.toString.call(ac));
let log = [];
s.onabort = (e) => log.push(`onabort:${e.type}:${e.isTrusted}:${e.target === s}:${e.constructor.name}`);
s.addEventListener('abort', (e) => log.push(`listener:${s.aborted}:${s.reason.name}:${s.reason.message}`));
ac.abort();
ac.abort('again');
print('aborted', log.join(' '), s.aborted, s.reason instanceof DOMException, s.reason.code, keys(s),
  util.inspect(s));
const ac2 = new AbortController();
ac2.abort(undefined);
print('abort(undefined)', ac2.signal.reason instanceof DOMException, ac2.signal.reason.name);
const ac3 = new AbortController();
ac3.abort(null);
print('abort(null)', ac3.signal.reason);
const ac4 = new AbortController();
ac4.abort('reason');
print('signal after abort', ac4.signal.aborted, ac4.signal.reason);

const pre = AbortSignal.abort();
print('AbortSignal.abort', pre.aborted, pre.reason.name, pre.reason.message, AbortSignal.abort(5).reason,
  keys(pre));
let fired = 0;
pre.addEventListener('abort', () => fired++);
print('listener on aborted', fired);

// any: aborted inputs abort the result at once; a later abort reaches it, once; composite inputs.
const a1 = new AbortController();
const a2 = new AbortController();
const any = AbortSignal.any([a1.signal, a2.signal]);
const anyOfAny = AbortSignal.any([any]);
log = [];
any.addEventListener('abort', () => log.push('any:' + any.reason));
anyOfAny.addEventListener('abort', () => log.push('anyOfAny:' + anyOfAny.reason));
print('any keys', keys(any), keys(a1.signal));
a2.abort('second');
a1.abort('first');
print('any', any.aborted, any.reason, anyOfAny.reason, log.join(' '));
print('any of aborted', AbortSignal.any([AbortSignal.abort('pre'), a1.signal]).reason,
  AbortSignal.any([]).aborted, keys(AbortSignal.any([])));
const iterable = new Set([new AbortController().signal]);
print('any iterable', AbortSignal.any(iterable).aborted);

// timeout: a signal aborted by an unref'd timer, started once the transfer below is done; the
// process is kept alive past it.
const timeout = () => {
  const ts = AbortSignal.timeout(80);
  print('timeout keys', keys(ts));
  ts.addEventListener('abort', () => {
    print('timeout', ts.aborted, ts.reason.name, ts.reason.message, ts.reason instanceof DOMException);
  });
  setTimeout(() => {}, 200);
};

// util.aborted resolves once the signal aborts, holding the listener weakly on the resource.
const uc = new AbortController();
const resource = {};
util.aborted(uc.signal, resource).then((v) => print('util.aborted', v));
util.aborted(AbortSignal.abort(), resource).then((v) => print('util.aborted pre', v));
util.aborted(5, resource).catch((e) => print('util.aborted bad', e.code));
uc.abort();

// events.once with a signal, and addAbortListener.
const ec = new AbortController();
const et = new EventTarget();
events.once(et, 'never', { signal: ec.signal }).catch((e) => print('events.once', e.name, e.code, e.cause));
ec.abort('cancelled');

// A transferable signal crosses a MessageChannel: its abort reaches the clone.
const tc = new AbortController();
const ts2 = util.transferableAbortSignal(tc.signal);
print('transferable', ts2 === tc.signal, keys(tc.signal).includes('[kTransferable]'));
const { port1, port2 } = new MessageChannel();
port2.onmessage = ({ data }) => {
  print('received', data instanceof AbortSignal, data.aborted);
  data.addEventListener('abort', () => {
    print('clone aborted', data.reason);
    port1.close();
    timeout();
  });
  tc.abort('remote');
};
port1.postMessage(ts2, [ts2]);
const tac = util.transferableAbortController();
print('transferableAbortController', tac instanceof AbortController, tac.signal.aborted);
