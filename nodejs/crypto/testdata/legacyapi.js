// lib/crypto.js's exports, every one's place and property, Cipher and Decipher among them (which it
// takes from internal/crypto/cipher, which exports neither), and the randomBytes aliases, which
// settle on the object they are read or set on.
//
// fips and setFips are left out of the export list: they come with OpenSSL's fips=yes default
// property, which every fetch under it answers.
const crypto = require('crypto');

process.on('warning', (w) => print('warning', w.name, w.code, w.message));

const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const flags = (d.enumerable ? 'e' : '-') + (d.configurable ? 'c' : '-');
  if ('get' in d) {
    const fn = (f) => (f ? `${typeof f}:${f.name}` : 'undefined');
    return `accessor ${fn(d.get)} ${fn(d.set)} ${flags}`;
  }
  return `data ${typeof d.value} ${d.writable ? 'w' : '-'}${flags}`;
};
const hidden = new Set(['fips', 'setFips']);
print('exports', Reflect.ownKeys(crypto).filter((k) => !hidden.has(k)).map(String).join());
for (const k of Reflect.ownKeys(crypto)) if (!hidden.has(k)) print(' ', String(k), desc(crypto, k));

print('prng before', desc(crypto, 'prng'));
const prng = crypto.prng;
print('prng', prng === crypto.randomBytes, desc(crypto, 'prng'));
crypto.rng = 5;
print('rng set', crypto.rng, desc(crypto, 'rng'));
const inheriting = Object.create(crypto);
print('inherited', inheriting.pseudoRandomBytes === crypto.randomBytes, desc(inheriting, 'pseudoRandomBytes'),
  desc(crypto, 'pseudoRandomBytes'));
inheriting.pseudoRandomBytes = 'x';
print('inherited set', inheriting.pseudoRandomBytes, desc(inheriting, 'pseudoRandomBytes'));
print('again', crypto.pseudoRandomBytes === crypto.randomBytes, desc(crypto, 'pseudoRandomBytes'));
const g = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(inheriting), 'rng');
print('rng now', desc(crypto, 'rng'), g.value);
