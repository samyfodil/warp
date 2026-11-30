// PBKDF2, scrypt and HKDF: vectors, sync and callback forms, their options and errors, and
// timingSafeEqual.
const crypto = require('crypto');
const show = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'throws', e.name, e.code, e.message);
  }
};
const hex = (b) => Buffer.from(b).toString('hex');

for (const [digest, iter, len] of [['sha1', 1, 20], ['sha1', 2, 20], ['sha1', 4096, 25], ['sha256', 1000, 32],
  ['sha512', 10, 64], ['md5', 3, 7], ['sha3-256', 5, 40], ['SHA256', 1, 1]]) {
  print('pbkdf2', digest, iter, len, hex(crypto.pbkdf2Sync('password', 'salt', iter, len, digest)));
}
print('pbkdf2 buffers', hex(crypto.pbkdf2Sync(Buffer.from('pass\0word'), new Uint8Array([115, 97, 0, 108, 116]), 7, 16, 'sha256')),
  hex(crypto.pbkdf2Sync(new ArrayBuffer(3), '', 1, 8, 'sha1')));
show('pbkdf2 keylen 0', () => crypto.pbkdf2Sync('p', 's', 1, 0, 'sha1'));
show('pbkdf2 digest', () => crypto.pbkdf2Sync('p', 's', 1, 8, 'nope'));
show('pbkdf2 no digest', () => crypto.pbkdf2Sync('p', 's', 1, 8));
show('pbkdf2 iterations', () => crypto.pbkdf2Sync('p', 's', 0, 8, 'sha1'));
show('pbkdf2 keylen', () => crypto.pbkdf2Sync('p', 's', 1, -1, 'sha1'));
show('pbkdf2 keylen type', () => crypto.pbkdf2Sync('p', 's', 1, '8', 'sha1'));
show('pbkdf2 password', () => crypto.pbkdf2Sync(5, 's', 1, 8, 'sha1'));
show('pbkdf2 callback', () => crypto.pbkdf2('p', 's', 1, 8, 'sha1'));
show('pbkdf2 async digest', () => crypto.pbkdf2('p', 's', 1, 8, 'nope', () => {}));

for (const [opts, len] of [[{}, 16], [{ N: 16, r: 1, p: 1 }, 64], [{ cost: 1024, blockSize: 8, parallelization: 16 }, 32],
  [{ N: 2, r: 1, p: 1 }, 8], [{ N: 0 }, 10]]) {
  print('scrypt', JSON.stringify(opts), len, hex(crypto.scryptSync('password', 'NaCl', len, opts)));
}
print('scrypt empty', hex(crypto.scryptSync('', '', 16, { N: 16, r: 1, p: 1 })), hex(crypto.scryptSync('x', 'y', 0)));
show('scrypt N', () => crypto.scryptSync('p', 's', 16, { N: 3 }));
show('scrypt N and cost', () => crypto.scryptSync('p', 's', 16, { N: 16, cost: 16 }));
show('scrypt maxmem', () => crypto.scryptSync('p', 's', 16, { N: 1024, r: 8, maxmem: 1024 }));
show('scrypt r type', () => crypto.scryptSync('p', 's', 16, { r: 'x' }));
show('scrypt keylen', () => crypto.scryptSync('p', 's', -1));

show('hkdf length 0', () => crypto.hkdfSync('sha384', 'k', 's', 'i', 0));
for (const [digest, len] of [['sha256', 42], ['sha1', 20], ['sha512', 64], ['md5', 5]]) {
  const bits = crypto.hkdfSync(digest, 'input key', 'salt', 'info', len);
  print('hkdf', digest, len, bits instanceof ArrayBuffer, hex(bits));
}
print('hkdf key forms', hex(crypto.hkdfSync('sha256', Buffer.from('k'), Buffer.alloc(0), '', 16)),
  hex(crypto.hkdfSync('sha256', crypto.createSecretKey(Buffer.from('k')), new Uint8Array(4), Buffer.from('i'), 16)));
show('hkdf digest', () => crypto.hkdfSync('nope', 'k', 's', 'i', 16));
show('hkdf too long', () => crypto.hkdfSync('sha1', 'k', 's', 'i', 255 * 20 + 1));
show('hkdf info', () => crypto.hkdfSync('sha1', 'k', 's', 'i'.repeat(1025), 8));
show('hkdf key type', () => crypto.hkdfSync('sha1', 5, 's', 'i', 8));
show('hkdf length', () => crypto.hkdfSync('sha1', 'k', 's', 'i', -1));

print('timingSafeEqual', crypto.timingSafeEqual(Buffer.from('abc'), Buffer.from('abc')),
  crypto.timingSafeEqual(Buffer.from('abc'), Buffer.from('abd')),
  crypto.timingSafeEqual(new Uint16Array([1, 2]), new Uint8Array([1, 0, 2, 0])),
  crypto.timingSafeEqual(new ArrayBuffer(2), new DataView(new ArrayBuffer(2))));
show('timingSafeEqual length', () => crypto.timingSafeEqual(Buffer.from('a'), Buffer.from('ab')));
show('timingSafeEqual type', () => crypto.timingSafeEqual('a', Buffer.from('a')));
show('timingSafeEqual type 2', () => crypto.timingSafeEqual(Buffer.from('a'), 'a'));

// The callback forms, one after another (their completion order is the thread pool's).
const steps = [
  (next) => crypto.pbkdf2('password', 'salt', 2, 20, 'sha1', (err, key) => { print('pbkdf2 async', err, hex(key)); next(); }),
  (next) => crypto.pbkdf2('p', 's', 1, 0, 'sha1', (err, key) => { print('pbkdf2 async keylen 0', err.message, key); next(); }),
  (next) => crypto.scrypt('password', 'NaCl', 16, { N: 16, r: 1, p: 1 }, (err, key) => { print('scrypt async', err, hex(key)); next(); }),
  (next) => crypto.scrypt('password', 'NaCl', 8, (err, key) => { print('scrypt async defaults', err, hex(key)); next(); }),
  (next) => crypto.hkdf('sha256', 'input key', 'salt', 'info', 16, (err, bits) => { print('hkdf async', err, hex(bits)); next(); }),
];
const run = () => { const s = steps.shift(); if (s) s(run); else print('done'); };
run();
print('sync part done');
