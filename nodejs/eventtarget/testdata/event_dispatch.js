// EventTarget's listener rules: the order, once, capture as part of a listener's identity,
// duplicates, removal and addition while a dispatch runs, stopImmediatePropagation against listeners
// that resist it, handleEvent objects, listeners' errors and rejected promises, the options' reads in
// node's order, the signal option, NodeEventTarget's methods and warnings, nested dispatch, and
// events.getEventListeners / getMaxListeners / setMaxListeners on targets.
const events = require('events');

const NodeEventTarget = Object.getPrototypeOf(MessagePort);
const uncaught = [];
process.on('uncaughtException', (e) => uncaught.push(e && e.message));
const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name}: ${w.message} ${w.type} ${w.count} ${w.target === undefined}`));

let log = [];
const t = new EventTarget();
const a = () => log.push('a');
const b = { handleEvent(e) { log.push('b:' + (this === b) + ':' + e.type); } };
t.addEventListener('x', a);
t.addEventListener('x', a);
t.addEventListener('x', a, true);
t.addEventListener('x', a, { capture: true });
t.addEventListener('x', b);
t.addEventListener('x', function () { log.push('this:' + (this === t)); }, { once: true });
print('dispatch 1', t.dispatchEvent(new Event('x')), log.join(' '));
log = [];
t.removeEventListener('x', a, { capture: true });
print('dispatch 2', t.dispatchEvent(new Event('x')), log.join(' '));
log = [];
t.removeEventListener('x', a);
t.removeEventListener('x', b);
print('dispatch 3', t.dispatchEvent(new Event('x')), log.join(' '));

// A listener removing the next one, the current one, adding one while it is the last, and while
// it is not.
log = [];
const u = new EventTarget();
const l3 = () => log.push('l3');
const late = () => log.push('late');
const late2 = () => log.push('late2');
u.addEventListener('y', () => { log.push('l1'); u.removeEventListener('y', l2); });
const l2 = () => log.push('l2');
u.addEventListener('y', l2);
u.addEventListener('y', l3);
u.addEventListener('y', function self() { log.push('l4'); u.removeEventListener('y', self); u.addEventListener('y', late); });
u.dispatchEvent(new Event('y'));
print('mutation 1', log.join(' '));
log = [];
const v = new EventTarget();
v.addEventListener('z', () => { log.push('m1'); v.addEventListener('z', late2); });
v.addEventListener('z', () => log.push('m2'));
v.dispatchEvent(new Event('z'));
print('mutation 2', log.join(' '));
log = [];
const w = new EventTarget();
w.addEventListener('z', () => { log.push('only'); w.addEventListener('z', late2); });
w.dispatchEvent(new Event('z'));
print('mutation 3', log.join(' '));
log = [];
w.dispatchEvent(new Event('z'));
print('mutation 4', log.join(' '));

// stopImmediatePropagation, and listeners that resist it (events.addAbortListener's).
log = [];
const ac = new AbortController();
ac.signal.addEventListener('abort', (e) => { log.push('s1'); e.stopImmediatePropagation(); });
ac.signal.addEventListener('abort', () => log.push('s2'));
const disposable = events.addAbortListener(ac.signal, () => log.push('resist'));
ac.signal.addEventListener('abort', () => log.push('s3'));
ac.abort();
print('stop', log.join(' '), typeof disposable[Symbol.dispose]);
log = [];
const st = new EventTarget();
st.addEventListener('q', (e) => { e.stopPropagation(); log.push('p1:' + e.cancelBubble); });
st.addEventListener('q', (e) => { log.push('p2'); e.stopImmediatePropagation(); log.push('p2b:' + e.cancelBubble); });
st.addEventListener('q', () => log.push('p3'));
const qe = new Event('q', { cancelable: true });
print('stop 2', st.dispatchEvent(qe), log.join(' '), qe.cancelBubble, qe.eventPhase, qe.currentTarget);

// During a dispatch: the event's target, phase and path; after: none.
const pt = new EventTarget();
pt.addEventListener('p', (e) => print('during', e.target === pt, e.currentTarget === pt, e.eventPhase,
  e.composedPath().length, e.composedPath()[0] === pt, e.srcElement === pt));
const pe = new Event('p');
pt.dispatchEvent(pe);
print('after', pe.target === pt, pe.currentTarget, pe.eventPhase, pe.composedPath().length);

// preventDefault, returnValue and the dispatch result, initEvent before and during dispatch.
const dt = new EventTarget();
dt.addEventListener('d', (e) => { e.preventDefault(); e.initEvent('changed', false, false); });
const de = new Event('d', { cancelable: true });
print('prevented', dt.dispatchEvent(de), de.defaultPrevented, de.returnValue, de.type, de.cancelable);
const ie = new Event('i');
ie.initEvent('j', true, true);
print('initEvent', ie.type, ie.bubbles, ie.cancelable, ie.initEvent.length);
ie.cancelBubble = false;
print('cancelBubble', ie.cancelBubble);
ie.cancelBubble = 1;
print('cancelBubble', ie.cancelBubble);

// The options are read in node's order; a boolean is capture; null is no options.
const reads = [];
const opts = new Proxy({ once: true }, { get(o, k) { reads.push(typeof k === 'symbol' ? `[${k.description}]` : k); return o[k]; } });
t.addEventListener('o', () => {}, opts);
print('option reads', reads.join(','));
t.addEventListener('o', () => {}, null);
const rreads = [];
t.removeEventListener('o', () => {}, new Proxy({}, { get(o, k) { rreads.push(String(k)); return o[k]; } }));
print('remove option reads', rreads.join(','));

// Errors in listeners, handleEvent objects and returned promises reach uncaughtException.
const et = new EventTarget();
et.addEventListener('e', () => { throw new Error('thrown'); });
et.addEventListener('e', () => Promise.reject(new Error('rejected')));
et.addEventListener('e', { handleEvent() { throw new Error('handleEvent threw'); } });
et.addEventListener('e', { get handleEvent() { return undefined; } });
et.addEventListener('e', { handleEvent: 5 });
et.addEventListener('e', () => ({ then(ok, fail) { fail(new Error('thenable')); } }));
et.addEventListener('e', () => log.push('after errors'));
log = [];
print('errors dispatch', et.dispatchEvent(new Event('e')), log.join(' '));

// The signal option: an aborted signal adds nothing; aborting removes the listener.
log = [];
const sc = new AbortController();
const sigT = new EventTarget();
sigT.addEventListener('s', () => log.push('signalled'), { signal: sc.signal });
sigT.dispatchEvent(new Event('s'));
sc.abort();
sigT.dispatchEvent(new Event('s'));
sigT.addEventListener('s', () => log.push('never'), { signal: sc.signal });
sigT.dispatchEvent(new Event('s'));
print('signal', log.join(' '), events.getEventListeners(sigT, 's').length);

// Nested dispatch of another event of the same type on the same target.
log = [];
const nt = new EventTarget();
let depth = 0;
nt.addEventListener('n', (e) => {
  log.push('n' + depth);
  if (depth++ === 0) nt.dispatchEvent(new Event('n'));
});
nt.addEventListener('n', () => log.push('n2'));
nt.dispatchEvent(new Event('n'));
print('nested', log.join(' '));

// NodeEventTarget: node-style listeners get the value, not an event.
log = [];
const n = new NodeEventTarget();
const nl = (v) => log.push('nl:' + v);
print('on', n.on('m', nl) === n, n.addListener('m', (v) => log.push('add:' + v)) === n,
  n.once('m', (v) => log.push('once:' + v)) === n);
print('emit', n.emit('m', 7), n.emit('m', 8), n.emit('none', 1), log.join(' '));
print('names', n.eventNames().join(','), n.listenerCount('m'), n.listenerCount('none'), n.listenerCount(undefined));
print('off', n.off('m', nl) === n, n.listenerCount('m'), n.removeListener('m', () => {}) === n, n.listenerCount('m'));
n.on('k', () => {});
print('removeAll', n.removeAllListeners('m') === n, n.eventNames().join(','), n.removeAllListeners() === n,
  n.eventNames().join(','));
n.addEventListener('ev', (e) => log.push('event:' + e.constructor.name + ':' + e.detail));
log = [];
n.emit('ev', 'payload');
print('emit to event listener', log.join(' '));
print('max', n.setMaxListeners(2), n.getMaxListeners(), events.getMaxListeners(n));
for (let i = 0; i < 4; i++) n.on('many', () => {});
const t2 = new EventTarget();
events.setMaxListeners(1, t2);
t2.addEventListener('w', () => {});
t2.addEventListener('w', () => {});
t2.addEventListener('w', () => {});
print('getEventListeners', events.getEventListeners(n, 'many').length, events.getEventListeners(t2, 'w').length,
  events.getEventListeners(t2, 'none').length, events.getMaxListeners(t2));

// The listener argument: undefined and null warn and add nothing, other primitives throw.
const pt2 = new EventTarget();
pt2.addEventListener('u', undefined);
pt2.addEventListener('u', null);
print('nullish listener', events.getEventListeners(pt2, 'u').length);

// Listeners' errors reach uncaughtException on later ticks, the promises' after a microtask, and
// the warnings after them. Each handled uncaught exception costs a turn of the loop (node's
// setImmediate(noop) after one), so a fixed timer races the five on a loaded machine: wait for them.
let turns = 0;
setTimeout(function report() {
  if ((uncaught.length < 5 || warnings.length < 4) && ++turns < 1000) {
    setTimeout(report, 5);
    return;
  }
  print('uncaught', uncaught.sort().join(' / '));
  print('warnings', warnings.join(' / '));
}, 20);
