// The option spreads of Readable.from, Readable.wrap and Transform: options' own enumerable keys
// defined on a fresh object, as { ...options } does, never assigned. A setter on Object.prototype
// does not run, and an own __proto__ key stays a key rather than becoming the prototype.
const { Readable, Transform } = require('stream');
const EventEmitter = require('events');

function legacy() {
  const src = new EventEmitter();
  src.pause = () => {};
  src.resume = () => {};
  return src;
}

Object.defineProperty(Object.prototype, 'probe', {
  set(v) { print('setter ran', v); },
  configurable: true,
});
Readable.from(['a'], { probe: 1 }).destroy();
Readable.from('s', { probe: 2 }).destroy();
Readable.wrap(legacy(), { probe: 3 }).destroy();
new Transform({ readableHighWaterMark: 0, probe: 4, transform(c, e, cb) { cb(null, c); } }).destroy();
delete Object.prototype.probe;
print('setters checked');

const own = (json) => JSON.parse(json);
print('from iterable', Readable.from(['a'], own('{"__proto__": {"encoding": "utf8"}}')).readableEncoding);
print('from string', Readable.from('s', own('{"__proto__": {"highWaterMark": 5}}')).readableHighWaterMark);
print('wrap', Readable.wrap(legacy(), own('{"__proto__": {"highWaterMark": 7}}')).readableHighWaterMark);
const t = new Transform(own('{"__proto__": {"objectMode": true}, "readableHighWaterMark": 0}'));
print('transform', t.readableObjectMode, t.writableObjectMode, t.readableHighWaterMark);
