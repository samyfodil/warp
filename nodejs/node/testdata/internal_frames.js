// The frames of node's library functions that warp writes in Go are node's: emit calling a listener
// (its one, or each of several), processTicksAndRejections running a tick (from the line for its count
// of arguments) and the promise jobs after the ticks, runNextTicks between two timers or immediates,
// and the timers' own functions called with process as their receiver; each at node's position, with
// its receiver's type.
const EventEmitter = require('events');
const mine = /\(node:(events|internal\/process\/task_queues|internal\/timers):/;
const internal = (stack) => stack.split('\n').slice(1).map((l) => l.trim()).filter((l) => mine.test(l)).join(' < ');
const at = (label) => print(label, internal(new Error().stack));

const e = new EventEmitter();
e.on('one', () => at('emit one'));
e.emit('one');
e.on('two', () => at('emit each 1'));
e.on('two', () => at('emit each 2'));
e.emit('two');
class Sub extends EventEmitter {}
const s = new Sub();
s.on('x', function () { at('emit sub'); });
s.emit('x');
const holder = {};
e.on('builtin', Error.captureStackTrace);
(function viaBuiltin() { e.emit('builtin', holder); })();
print('emit builtin', internal(holder.stack), holder.stack.includes('at viaBuiltin'));
e.on('boom', () => { throw new Error('listener'); });
try {
  e.emit('boom');
} catch (x) {
  print('emit throw', internal(x.stack));
}

process.nextTick(() => at('tick 0'));
process.nextTick((a) => at('tick 1'), 1);
process.nextTick((a, b, c, d) => at('tick 4'), 1, 2, 3, 4);
process.nextTick((...a) => at('tick 5'), 1, 2, 3, 4, 5);
process.nextTick(() => Promise.resolve().then(() => at('promise in tick')));
(async () => {
  await null;
  at('await after ticks');
})();

setTimeout(function t1() {
  at('timer');
  Promise.resolve().then(() => at('promise between timers'));
}, 1);
setTimeout(function t2() {
  process.nextTick(() => at('tick between timers'));
}, 1);
// The immediates are queued by the last timer, after which they run, and the last of them leaves the
// rejection: a top-level setImmediate races the timers.
setTimeout(function t3() {
  e.emit('one');
  setImmediate(() => {
    at('immediate');
    process.nextTick(() => at('tick between immediates'));
  });
  setImmediate(() => {
    process.on('unhandledRejection', () => at('unhandled rejection'));
    Promise.reject(new Error('r'));
  });
}, 1);
// All three timers are due when the loop first looks: one started a millisecond after the first is
// not due in the same pass, in node too, and its tick would not run between timers.
for (const until = Date.now() + 5; Date.now() < until;);
