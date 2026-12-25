// Synchronous EventEmitter semantics. print() is console.log under node, a Go collector under warp.
const EventEmitter = require('events');
const { EventEmitter: EE2 } = require('events');

print('same ctor', EventEmitter === EE2, typeof EventEmitter.once, typeof EventEmitter.on);
print('defaultMaxListeners', EventEmitter.defaultMaxListeners);

// Ordering: on, prepend, once, prependOnce.
{
  const e = new EventEmitter();
  const log = [];
  e.on('x', (a) => log.push('on1:' + a));
  e.on('x', (a) => log.push('on2:' + a));
  e.prependListener('x', (a) => log.push('pre:' + a));
  e.once('x', (a) => log.push('once:' + a));
  e.prependOnceListener('x', (a) => log.push('preonce:' + a));
  print('emit1', e.emit('x', 1), log.join(','));
  log.length = 0;
  print('emit2', e.emit('x', 2), log.join(','));
  print('emit none', e.emit('nothing'));
  print('count', e.listenerCount('x'), e.listeners('x').length, e.rawListeners('x').length);
}

// this, arguments, return value of on().
{
  const e = new EventEmitter();
  let self;
  const r = e.on('a', function (...args) { self = this; print('args', args.length, args.join('|')); });
  print('chain', r === e);
  e.emit('a', 1, 'two', null);
  print('this', self === e);
  e.emit('a');
}

// Removal during emit: the listeners called are the ones present when emit started.
{
  const e = new EventEmitter();
  const log = [];
  function b() { log.push('b'); }
  function a() { log.push('a'); e.removeListener('x', b); }
  e.on('x', a);
  e.on('x', b);
  e.emit('x');
  print('removal during emit 1', log.join(','));
  log.length = 0;
  e.emit('x');
  print('removal during emit 2', log.join(','));
  // Adding during emit doesn't run the new one in the same emit.
  const f = new EventEmitter();
  const l2 = [];
  f.on('y', () => { l2.push('first'); f.on('y', () => l2.push('added')); });
  f.emit('y');
  print('add during emit 1', l2.join(','));
  l2.length = 0;
  f.emit('y');
  print('add during emit 2', l2.join(','));
}

// once() listeners removed, wrappers visible in rawListeners.
{
  const e = new EventEmitter();
  function h() {}
  e.once('o', h);
  const raw = e.rawListeners('o');
  print('raw is wrapper', raw[0] !== h, raw[0].listener === h, e.listeners('o')[0] === h);
  e.off('o', h);
  print('off once', e.listenerCount('o'));
  e.once('o', h);
  raw.length = 0;
  e.rawListeners('o')[0]();
  print('call raw once', e.listenerCount('o'));
}

// newListener / removeListener events.
{
  const e = new EventEmitter();
  const log = [];
  e.on('newListener', (name, fn) => log.push('new:' + String(name) + ':' + typeof fn + ':' + e.listenerCount(name)));
  e.on('removeListener', (name, fn) => log.push('rm:' + String(name) + ':' + fn.name));
  function foo() {}
  function bar() {}
  e.on('ev', foo);
  e.once('ev', bar);
  e.removeListener('ev', foo);
  e.emit('ev');
  e.on(Symbol('s'), foo);
  print('meta events', log.join(','));
  print('eventNames', e.eventNames().map(String).join(','));
  log.length = 0;
  e.removeAllListeners();
  print('removeAll', log.join(','), e.eventNames().length);
}

// removeAllListeners(type), listenerCount(type, fn), removing a missing listener.
{
  const e = new EventEmitter();
  function f() {}
  e.on('a', f); e.on('a', f); e.on('a', () => {}); e.on('b', f);
  print('count with fn', e.listenerCount('a', f), e.listenerCount('a'), e.listenerCount('b', () => {}));
  e.removeListener('a', f);
  print('remove one dup', e.listenerCount('a'), e.listenerCount('a', f));
  e.removeListener('zzz', f);
  e.removeAllListeners('a');
  print('removeAll a', e.eventNames().join(','));
  print('static listenerCount', EventEmitter.listenerCount(e, 'b'));
}

// error event.
{
  const e = new EventEmitter();
  try { e.emit('error', new Error('boom')); } catch (err) { print('error thrown', err.message); }
  try { e.emit('error', 'str'); } catch (err) { print('unhandled str', err.code, err.message, err.context); }
  try { e.emit('error'); } catch (err) { print('unhandled none', err.code, err.message); }
  try { e.emit('error', 42); } catch (err) { print('unhandled num', err.message); }
  try { e.emit('error', { a: 1 }); } catch (err) { print('unhandled obj', err.message); }
  e.on('error', (err) => print('handled', err.message));
  print('emit error handled', e.emit('error', new Error('caught')));
  const m = new EventEmitter();
  m.on(EventEmitter.errorMonitor, (err) => print('monitor', err.message));
  try { m.emit('error', new Error('mon')); } catch (err) { print('after monitor', err.message); }
}

// Argument validation.
{
  const e = new EventEmitter();
  for (const bad of [undefined, 1, 'x', {}, null]) {
    try { e.on('x', bad); } catch (err) { print('bad listener', err.name, err.code, err.message); }
  }
  for (const bad of [-1, 'a', NaN]) {
    try { e.setMaxListeners(bad); } catch (err) { print('bad max', err.name, err.code, err.message); }
  }
  try { EventEmitter.defaultMaxListeners = -1; } catch (err) { print('bad default', err.code, err.message); }
}

// Max listeners.
{
  const e = new EventEmitter();
  print('getMax', e.getMaxListeners(), EventEmitter.getMaxListeners(e));
  e.setMaxListeners(2);
  print('setMax', e.getMaxListeners());
  e.setMaxListeners(0);
  for (let i = 0; i < 20; i++) e.on('x', () => {});
  print('unlimited', e.listenerCount('x'));
}

// Inheritance: util.inherits and class extends, EventEmitter.call(this).
{
  const util = require('util');
  function Old() { EventEmitter.call(this); }
  util.inherits(Old, EventEmitter);
  const o = new Old();
  o.on('z', (v) => print('old style', v));
  o.emit('z', 'ok');
  class New extends EventEmitter {}
  const n = new New();
  n.once('z', (v) => print('class style', v, n instanceof EventEmitter));
  n.emit('z', 'ok');
  print('own events', Object.getPrototypeOf(n._events) === null, n._eventsCount);
}

// captureRejections: a rejected promise from a listener becomes an 'error' event.
{
  const e = new EventEmitter({ captureRejections: true });
  e.on('x', async () => { throw new Error('async boom'); });
  e.on('error', (err) => print('captured', err.message));
  e.emit('x');
}

// A listener that is no function: checkListener's frames, under each method and alias that checks it.
{
  const frames = (err) => err.stack.split('\n').filter((l) => l.includes('node:events')).map((l) => l.trim().slice(3)).join(' | ');
  class Sub extends EventEmitter {}
  for (const [label, f] of [
    ['on', () => new EventEmitter().on('x', 5)],
    ['addListener', () => new Sub().addListener('x', 5)],
    ['prependListener', () => new Sub().prependListener('x', {})],
    ['once', () => new Sub().once('x', null)],
    ['prependOnceListener', () => new EventEmitter().prependOnceListener('x', 'f')],
    ['off', () => new Sub().off('x', 1)],
    ['removeListener', () => new EventEmitter().removeListener('x', 1)],
    ['call on {}', () => EventEmitter.prototype.on.call({}, 'x', 5)],
  ]) {
    try {
      f();
      print('listener', label, 'no throw');
    } catch (err) {
      print('listener', label, err.code, frames(err));
    }
  }
}

// 'removeListener' runs in removeListener's frame: for a lone listener and for one of a list, called
// as removeListener and as off.
{
  const frames = () => new Error().stack.split('\n').filter((l) => l.includes('node:events')).map((l) => l.trim().slice(3)).join(' | ');
  class Sub extends EventEmitter {}
  const e = new Sub();
  e.on('removeListener', (type) => print('removed', type, frames()));
  const f = () => {};
  const g = () => {};
  e.on('one', f);
  e.removeListener('one', f);
  e.on('one', f);
  e.off('one', f);
  e.on('two', f);
  e.on('two', g);
  e.removeListener('two', g);
  e.off('two', f);
}
