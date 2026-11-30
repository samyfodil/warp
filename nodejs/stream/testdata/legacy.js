// The legacy Stream class (lib/internal/streams/legacy.js): an EventEmitter subclass whose pipe()
// moves 'data' to dest.write, pauses on a false return and resumes on 'drain', ends dest on 'end'
// (or destroys it on 'close'), unless { end: false }, re-emits an error nobody else hears and removes
// its listeners after; eventNames() lists events with listeners.
const { Stream } = require('stream');
const EventEmitter = require('events');

print('class', typeof Stream, Stream.length, Object.getPrototypeOf(Stream) === EventEmitter,
  new Stream() instanceof EventEmitter, Stream.prototype.pipe.length, typeof Stream.prototype.eventNames);

function source() {
  const s = new Stream();
  s.readable = true;
  s.paused = 0;
  s.resumed = 0;
  s.pause = () => { s.paused++; };
  s.resume = () => { s.resumed++; };
  return s;
}

function dest(full) {
  const d = new Stream();
  d.writable = true;
  d.got = [];
  d.ended = 0;
  d.destroyed = 0;
  d.write = (c) => { d.got.push(String(c)); return !full; };
  d.end = () => { d.ended++; };
  d.destroy = () => { d.destroyed++; };
  return d;
}

{
  const s = source(), d = dest(false);
  let piped = null;
  d.on('pipe', (src) => { piped = src === s; });
  print('returns dest', s.pipe(d) === d, 'pipe event', piped);
  print('names', s.eventNames().join(','), '|', d.eventNames().join(','));
  s.emit('data', 'a');
  s.emit('data', 'b');
  s.emit('end');
  s.emit('end');
  print('ended', d.got.join(''), d.ended, d.destroyed, s.paused);
  print('after cleanup', s.listenerCount('data'), s.listenerCount('end'), d.listenerCount('drain'),
    d.listenerCount('error'), d.listenerCount('close'));
}

{
  const s = source(), d = dest(true);
  s.pipe(d);
  s.emit('data', 'x');
  print('backpressure paused', s.paused);
  d.emit('drain');
  print('drain resumed', s.resumed);
  s.readable = false;
  d.emit('drain');
  print('not readable', s.resumed);
  s.emit('close');
  print('close destroys', d.ended, d.destroyed);
}

{
  const s = source(), d = dest(false);
  s.on('end', () => s.emit('close'));
  s.pipe(d);
  s.emit('end');
  print('close inside end: once', d.ended, d.destroyed);
}

{
  const s = source(), d = dest(false);
  s.pipe(d, { end: false });
  s.emit('end');
  print('end false', d.ended, s.listenerCount('data'));
}

{
  const s = source(), d = dest(false);
  d._isStdio = true;
  s.pipe(d);
  s.emit('end');
  print('stdio', d.ended);
}

{
  const s = source(), d = dest(false);
  s.pipe(d);
  try {
    s.emit('error', new Error('boom'));
  } catch (e) {
    print('unheard error rethrown', e.message, s.listenerCount('data'));
  }
  const s2 = source(), d2 = dest(false);
  s2.on('error', (e) => print('heard', e.message));
  s2.pipe(d2);
  s2.emit('error', new Error('quiet'));
  print('heard cleanup', s2.listenerCount('data'), d2.listenerCount('drain'));
}

{
  const s = source();
  s.on('x', () => {});
  s.on('y', () => {});
  s.removeAllListeners('y');
  const sym = Symbol('z');
  s.on(sym, () => {});
  print('eventNames', s.eventNames().map(String).join(','));
}
