// Hash, Hmac, Cipheriv and Decipheriv are LazyTransforms, whose stream state is made the first time
// it is read; Sign and Verify are Writables: their prototypes, own keys before and after, and each
// used as a stream, alone and in a pipeline.
const crypto = require('crypto');
const { Readable, Transform, Writable, getDefaultHighWaterMark, pipeline } = require('stream');

const chain = (o) => {
  const names = [];
  for (let p = Object.getPrototypeOf(o); p; p = Object.getPrototypeOf(p)) names.push(p.constructor.name);
  return names.join('>');
};
const strings = (o) => Reflect.ownKeys(o).filter((k) => typeof k === 'string').join(',');

const key = Buffer.alloc(16, 1);
const iv = Buffer.alloc(16, 2);
const makers = {
  Hash: () => crypto.createHash('sha256', { highWaterMark: 7 }),
  Hmac: () => crypto.createHmac('sha256', 'k', { encoding: 'utf8' }),
  Cipheriv: () => crypto.createCipheriv('aes-128-cbc', key, iv),
  Decipheriv: () => crypto.createDecipheriv('aes-128-cbc', key, iv, { x: 1 }),
  Sign: () => crypto.createSign('sha256'),
  Verify: () => crypto.createVerify('sha256', { decodeStrings: false }),
};
for (const [name, make] of Object.entries(makers)) {
  const o = make();
  print(name, chain(o), 'Transform', o instanceof Transform, 'Writable', o instanceof Writable);
  print(' own', strings(o), 'options', JSON.stringify(o._options));
  print(' proto', Object.keys(Object.getPrototypeOf(o)).join(','));
  print(' ctor proto', Object.getPrototypeOf(o.constructor).name);
}

const LazyTransform = Object.getPrototypeOf(crypto.createHash('md5').constructor);
print('LazyTransform', LazyTransform.name, LazyTransform.length, Object.getPrototypeOf(LazyTransform) === Transform);
for (const name of ['_readableState', '_writableState']) {
  const d = Object.getOwnPropertyDescriptor(LazyTransform.prototype, name);
  print(' ', name, typeof d.get, d.get.name === '', typeof d.set, d.set.length, d.enumerable, d.configurable);
}

const lazy = crypto.createHash('md5');
print('before', strings(lazy));
print('readable', lazy.readable, lazy.writableHighWaterMark === getDefaultHighWaterMark(false), lazy._writableState.decodeStrings,
  lazy._writableState.defaultEncoding);
print('after', strings(lazy));
print('set before use', strings(Object.assign(crypto.createHash('md5'), { _readableState: 1 })));
print('clone', Object.keys(structuredClone(crypto.createHash('md5'))).join(','));
const h7 = crypto.createHash('sha256', { highWaterMark: 7 });
print('hwm', h7.writableHighWaterMark, h7.readableHighWaterMark);

const h = crypto.createHash('sha256');
h.write('a');
h.write(Buffer.from('b'));
h.end('63', 'hex');
print('hash stream', h.read().toString('hex'), 'digest after', h.digest('hex'));
try {
  h.update('x');
} catch (e) {
  print('update after', e.code);
}

const shake = crypto.createHash('shake128', { outputLength: 4 });
shake.end('abc');
print('shake', shake.read().toString('hex'), shake.digest('hex'));

const mac = crypto.createHmac('sha256', 'k');
mac.end('abc');
print('hmac', mac.read().toString('hex'), 'digest after', mac.digest().length);

const c = crypto.createCipheriv('aes-128-cbc', key, iv);
c.write('hello ');
c.end('world');
const ct = c.read();
print('cipher', ct.toString('hex'));
const d = crypto.createDecipheriv('aes-128-cbc', key, iv);
d.setEncoding('utf8');
d.end(ct);
print('decipher', d.read());

const s = crypto.createSign('sha256');
print('sign own', strings(s), 'writable', s.writable);
const { privateKey, publicKey } = crypto.generateKeyPairSync('ec', { namedCurve: 'P-256' });
s.write('ab');
s.end('c', () => {
  const sig = s.sign(privateKey);
  const v = crypto.createVerify('sha256');
  v.write(Buffer.from('abc'));
  v.end(() => print('verify', v.verify(publicKey, sig)));
});

const bad = crypto.createDecipheriv('aes-128-cbc', key, iv);
bad.on('error', (e) => print('bad decrypt', e.code, e.message, bad.destroyed));
bad.end(Buffer.alloc(16));
bad.resume();

const t = crypto.createHash('sha1');
t.setEncoding('hex');
t.on('data', (x) => print('data', x));
t.on('end', () => print('end'));
t.write('a');
t.end('bc');

pipeline(Readable.from(['x', 'y', 'z']), crypto.createHmac('md5', 'key'), new Writable({
  write(chunk, enc, cb) {
    print('pipeline', chunk.toString('hex'), enc);
    cb();
  },
}), (e) => print('pipeline done', e));
