// duplexPair: what one side writes the other reads, end propagates as 'end', a zero-length chunk
// completes without reaching the peer, backpressure holds a write until the peer reads, and the
// sides are instances of a class named DuplexSide.
const { duplexPair, Duplex } = require('stream');

const [a, b] = duplexPair();
print('sides', a instanceof Duplex, b instanceof Duplex, a.constructor.name, duplexPair.name, duplexPair.length);
print('class', Object.getPrototypeOf(a.constructor) === Duplex, Object.getOwnPropertyNames(a.constructor.prototype).join(','));
print('symbols', Object.getOwnPropertySymbols(a).map(String).join(','), Object.getOwnPropertySymbols(a.constructor.prototype).map(String).join(','));
const sideProto = a.constructor.prototype;
print('method names', sideProto[Object.getOwnPropertySymbols(sideProto)[0]].name, sideProto._read.name, sideProto._write.name, sideProto._final.name);
print('own keys', Reflect.ownKeys(a).filter((k) => typeof k === 'string').slice(-3).join(','));
try {
  a.constructor();
} catch (err) {
  print('call without new', err.name, err.message);
}

const got = [];
b.setEncoding('utf8');
b.on('data', (c) => got.push(c));
b.on('end', () => {
  print('b end', got.join('|'));
  a.on('end', () => print('a end'));
  b.end();
});
a.on('finish', () => print('a finish'));
b.on('finish', () => print('b finish'));
a.on('close', () => print('a close'));
b.on('close', () => print('b close'));
a.resume();
print('write one', a.write('one', () => print('one flushed')));
a.write('', () => print('empty flushed'));
a.write('two', () => print('two flushed'));
a.end('last', () => print('end cb'));

const [c, d] = duplexPair({ objectMode: true });
d.on('data', (x) => {
  print('object', typeof x, JSON.stringify(x));
  d.end();
});
c.on('end', () => print('c end'));
c.resume();
c.write({ n: 1 });
c.end();

const [e, f] = duplexPair({ highWaterMark: 2 });
print('hwm', e.writableHighWaterMark, e.readableHighWaterMark);
print('backpressure', e.write('abcd'), e.writableLength);
f.once('readable', () => {
  print('f read', String(f.read()));
});
