// events.once / events.on, the MaxListenersExceededWarning, and process as an EventEmitter.
const EventEmitter = require('events');
const { once, on } = EventEmitter;

print('process is emitter', process instanceof EventEmitter, typeof process.on, typeof process.emit);
print('process warning listeners', process.listenerCount('warning'));

process.on('warning', (w) => {
  print('warning', w.name, w.message, w.type, w.count, w.emitter instanceof EventEmitter);
});

// The warning is emitted once per event name, from a tick, not synchronously.
{
  const e = new EventEmitter();
  for (let i = 0; i < 11; i++) e.on('leak', () => {});
  e.on('leak', () => {});
  print('added 12, sync');
  class Sub extends EventEmitter {}
  const s = new Sub();
  s.setMaxListeners(1);
  s.on('x', () => {}); s.on('x', () => {});
}

process.emitWarning('custom message', 'CustomWarning', 'CODE1');
process.emitWarning('plain');

async function main() {
  const e = new EventEmitter();
  setTimeout(() => e.emit('ready', 1, 2), 5);
  const args = await once(e, 'ready');
  print('once args', JSON.stringify(args), e.listenerCount('ready'), e.listenerCount('error'));

  const f = new EventEmitter();
  setTimeout(() => f.emit('error', new Error('failed')), 5);
  try {
    await once(f, 'ready');
  } catch (err) {
    print('once rejected', err.message, f.listenerCount('ready'), f.listenerCount('error'));
  }

  const g = new EventEmitter();
  setTimeout(() => g.emit('error', new Error('as event')), 5);
  const [err] = await once(g, 'error');
  print('once error event', err.message);

  const h = new EventEmitter();
  setTimeout(() => { h.emit('data', 'a'); h.emit('data', 'b'); h.emit('data', 'c'); }, 5);
  const got = [];
  for await (const [v] of on(h, 'data')) {
    got.push(v);
    if (got.length === 3) break;
  }
  print('on iterator', got.join(','), h.listenerCount('data'), h.listenerCount('error'));

  try { await once(e, 'x', null); } catch (err) { print('once bad options', err.code); }
}
main().then(() => print('done'));
