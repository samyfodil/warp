// Diffie-Hellman (generated, given and named groups), ECDH, crypto.diffieHellman, generatePrime and
// checkPrime: values from fixed private keys, the properties of random ones, and every error.
const crypto = require('crypto');
const util = require('util');
const show = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'throws', e.name, e.code, e.message, Object.keys(e).join());
  }
};
const big = (b) => BigInt('0x' + (Buffer.from(b).toString('hex') || '0'));
const buf = (n) => {
  let h = n.toString(16);
  if (h.length % 2) h = '0' + h;
  return Buffer.from(h, 'hex');
};
const tryOr = (f) => {
  try {
    return f();
  } catch (e) {
    return `throws ${e.code} ${e.message}`;
  }
};

// ── shapes ──
show('lengths', () => ['generatePrime', 'generatePrimeSync', 'checkPrime', 'checkPrimeSync', 'createDiffieHellman', 'createDiffieHellmanGroup', 'getDiffieHellman', 'createECDH', 'diffieHellman', 'DiffieHellman', 'DiffieHellmanGroup', 'ECDH'].map((n) => `${n}:${crypto[n].length}:${crypto[n].name}:${typeof crypto[n].prototype}`).join(' '));
show('same fn', () => crypto.getDiffieHellman === crypto.createDiffieHellmanGroup);
const dhKeys = new Set(['checkPrime', 'checkPrimeSync', 'createCipheriv', 'createDecipheriv', 'createDiffieHellman', 'createDiffieHellmanGroup', 'createECDH', 'createHash', 'createVerify', 'diffieHellman', 'generatePrime', 'generatePrimeSync', 'getCiphers', 'getCurves', 'getDiffieHellman', 'getHashes', 'Decipheriv', 'DiffieHellman', 'DiffieHellmanGroup', 'ECDH', 'Hash']);
show('keys order', () => Object.keys(crypto).filter((k) => dhKeys.has(k)).join());
show('protos', () => [crypto.DiffieHellman, crypto.DiffieHellmanGroup, crypto.ECDH].map((c) => Object.getOwnPropertyNames(c.prototype).map((k) => `${k}:${c.prototype[k].length}:${c.prototype[k].name}`).join(',')).join(' | '));
show('ECDH own', () => Object.getOwnPropertyNames(crypto.ECDH).join() + ' ' + crypto.ECDH.convertKey.length + ' ' + crypto.ECDH.convertKey.name);
show('shared methods', () => [crypto.DiffieHellman.prototype.computeSecret === crypto.ECDH.prototype.computeSecret, crypto.DiffieHellman.prototype.getPrivateKey === crypto.ECDH.prototype.getPrivateKey, crypto.DiffieHellman.prototype.getPublicKey === crypto.ECDH.prototype.getPublicKey, crypto.DiffieHellman.prototype.generateKeys === crypto.DiffieHellmanGroup.prototype.generateKeys].join());

const m2 = crypto.getDiffieHellman('modp2');
const prime = m2.getPrime();
const p = big(prime);

// ── generated parameters ──
for (const [bits, g] of [[512, undefined], [512, 5], [512, 3], [512, 7], [512, 1], [512, 0], [512, -1], [512, 4], [256, 2], [511, 2], [64, 2], [5, 2], [2, 2], [1, 2], [0, 2], [-5, 2], [10001, 2], [100000, 2]]) {
  show(`gen ${bits} ${g}`, () => {
    const dh = crypto.createDiffieHellman(bits, g);
    const q = big(dh.getPrime());
    const add = { '02': 24n, '05': 60n }[dh.getGenerator('hex')] ?? 12n;
    return [dh.verifyError, dh.getPrime().length, dh.getGenerator('hex'), add, q % add, crypto.checkPrimeSync((q - 1n) / 2n), dh.generateKeys().length <= 64, dh.getPrivateKey().length].join(' ');
  });
}
show('gen not int32 generator', () => crypto.createDiffieHellman(512, '02', 'hex'));
show('gen string generator', () => crypto.createDiffieHellman(512, 'x'));
show('float', () => crypto.createDiffieHellman(512.5));
show('2^31', () => crypto.createDiffieHellman(2 ** 31));

// ── given parameters ──
for (const g of [2, 3, 5, 1, 0, -1, Buffer.from([2]), Buffer.from([1]), Buffer.from([0]), Buffer.alloc(0), '02', 'AgM=', prime, Buffer.concat([Buffer.from([1]), prime]), Buffer.from([0, 0, 2])]) {
  show(`prime gen ${typeof g === 'object' ? 'buf:' + g.toString('hex').slice(0, 8) + '/' + g.length : g}`, () => {
    const dh = typeof g === 'string' ? crypto.createDiffieHellman(prime, g, 'hex') : crypto.createDiffieHellman(prime, g);
    return [dh.verifyError, dh.getGenerator('hex').slice(0, 16), dh.generateKeys().length > 120, dh.getPrivateKey().length].join(' ');
  });
}
show('base64 gen enc', () => crypto.createDiffieHellman(prime, 'AgM=', 'base64').getGenerator('hex'));
show('prime hex', () => crypto.createDiffieHellman(prime.toString('hex'), 'hex').verifyError);
show('prime hex gen hex', () => crypto.createDiffieHellman(prime.toString('hex'), 'hex', '05', 'hex').getGenerator('hex'));
show('prime latin1 gen', () => crypto.createDiffieHellman(prime.toString('latin1'), 'latin1', 3).getGenerator('hex'));
const primes = [['23', Buffer.from([23])], ['24', Buffer.from([24])], ['0', Buffer.from([0])], ['empty', Buffer.alloc(0)], ['2^256-1', Buffer.alloc(32, 0xff)], ['not safe 512', Buffer.from('ed798dadba201121e33184362e26bdfb42707b19df85c06d055ad0d766b2ccf96dbe7ef993e4c9a95a1d0261eae310df9b72130617490fbc92170821c8ad0fb9', 'hex')], ['safe 512', crypto.generatePrimeSync(512, { safe: true })], ['safe 256', crypto.generatePrimeSync(256, { safe: true })], ['modp2 || 01', Buffer.concat([prime, Buffer.from([1])])]];
for (const [n, q] of primes) {
  show(`prime ${n}`, () => {
    const dh = crypto.createDiffieHellman(q);
    return [dh.verifyError, dh.getPrime('hex').length, tryOr(() => (dh.generateKeys().length <= q.byteLength) + ' ' + dh.getPrivateKey().length)].join(' ');
  });
}
for (const [n, g] of [['p', p], ['p+1', p + 1n], ['p-1', p - 1n], ['p+2', p + 2n], ['2p', 2n * p], ['2p+2', 2n * p + 2n]]) {
  show(`g=${n}`, () => {
    const d = crypto.createDiffieHellman(prime, buf(g));
    return d.verifyError + ' ' + tryOr(() => d.generateKeys().length > 0) + ' ' + d.getGenerator('hex').slice(0, 6);
  });
  show(`g=${n} setPriv`, () => {
    const d = crypto.createDiffieHellman(prime, buf(g));
    d.setPrivateKey(Buffer.from([5]));
    return d.generateKeys('hex').slice(0, 12);
  });
}
show('generator big', () => crypto.createDiffieHellman(prime, Buffer.concat([prime])).verifyError);
show('types', () => crypto.createDiffieHellman(true));
show('types gen', () => crypto.createDiffieHellman(prime, true));
show('types gen obj', () => crypto.createDiffieHellman(prime, {}));
show('gen float', () => crypto.createDiffieHellman(prime, 2.5));
show('dh encodings', () => [crypto.createDiffieHellman(prime, 'buffer').verifyError, crypto.createDiffieHellman(prime, 'nope', 5).getGenerator('hex'), crypto.createDiffieHellman(prime, 'nope', '05', 'hex').getGenerator('hex')].join(' '));
show('DiffieHellman call', () => crypto.DiffieHellman(prime) instanceof crypto.DiffieHellman);
show('Group call', () => crypto.DiffieHellmanGroup('modp1') instanceof crypto.DiffieHellmanGroup);

// ── keys and secrets ──
const fresh = crypto.createDiffieHellman(prime);
show('pub before', () => fresh.getPublicKey());
show('priv before', () => fresh.getPrivateKey());
show('secret before', () => fresh.computeSecret(m2.generateKeys()).length);
show('nopriv valid', () => fresh.computeSecret(Buffer.from([2])).toString('hex'));
show('nopriv zero', () => fresh.computeSecret(Buffer.from([0])).toString('hex'));
const a = crypto.createDiffieHellman(prime);
a.setPrivateKey(Buffer.from('0102030405', 'hex'));
show('setPrivateKey pub', () => a.getPublicKey('hex'));
show('setPrivateKey gen', () => [a.generateKeys('hex').slice(0, 16), a.getPrivateKey('hex')].join(' '));
const b = crypto.createDiffieHellman(prime);
b.setPrivateKey(Buffer.from('0a0b0c', 'hex'));
b.generateKeys();
show('secret', () => [a.computeSecret(b.getPublicKey()).toString('hex').slice(0, 16), a.computeSecret(b.getPublicKey()).length, b.computeSecret(a.getPublicKey('hex'), 'hex', 'base64').slice(0, 10)].join(' '));
for (const [n, k] of [['0', Buffer.from([0])], ['1', Buffer.from([1])], ['2', Buffer.from([2])], ['p-1', buf(p - 1n)], ['p', prime], ['p+1', buf(p + 1n)], ['p+2', buf(p + 2n)], ['2p+2', buf(2n * p + 2n)], ['p-2', buf(p - 2n)], ['3', buf(3n)], ['p*p', buf(p * p)], ['huge', buf((1n << 2048n) + 2n)], ['empty', Buffer.alloc(0)], ['long', Buffer.alloc(300, 1)]]) {
  show(`computeSecret ${n}`, () => a.computeSecret(k).toString('hex').slice(0, 16) + ' ' + a.computeSecret(k).length);
}
show('setPublicKey', () => {
  const c = crypto.createDiffieHellman(prime);
  c.setPublicKey(Buffer.from([5]));
  return c.getPublicKey('hex') + ' ' + tryOr(() => c.getPrivateKey());
});
show('setPrivateKey 0', () => {
  const c = crypto.createDiffieHellman(prime);
  c.setPrivateKey(Buffer.from([0]));
  return c.getPublicKey('hex');
});
show('setPrivateKey big', () => {
  const c = crypto.createDiffieHellman(prime);
  c.setPrivateKey(buf(p + 1n));
  return c.getPublicKey('hex').slice(0, 10) + ' ' + c.generateKeys('hex').slice(0, 10);
});
for (const [n, k, peer] of [['0', 0n, 2n], ['1', 1n, 2n], ['q', (p - 1n) / 2n, 4n], ['p-1', p - 1n, 4n]]) {
  show(`priv ${n} key`, () => {
    const d = crypto.createDiffieHellman(prime);
    d.setPrivateKey(buf(k));
    return tryOr(() => d.generateKeys('hex').slice(0, 8)) + ' ' + tryOr(() => d.computeSecret(buf(peer)).toString('hex').slice(0, 8));
  });
}
show('small secret padding', () => {
  const c = crypto.createDiffieHellman(Buffer.from([0xfb]));
  c.setPrivateKey(Buffer.from([3]));
  return c.generateKeys('hex') + ' ' + c.computeSecret(Buffer.from([2])).toString('hex');
});
show('pub stays', () => {
  const d = crypto.createDiffieHellman(prime);
  d.setPublicKey(Buffer.from([9]));
  d.setPrivateKey(Buffer.from([3]));
  const before = d.getPublicKey('hex');
  d.generateKeys();
  return before + ' ' + d.getPublicKey('hex').slice(0, 8);
});
show('pubkey pad', () => {
  const d = crypto.createDiffieHellman(prime);
  d.setPrivateKey(Buffer.from([1]));
  return d.generateKeys('hex') + ' ' + d.getPrivateKey('hex') + ' ' + d.getPrivateKey().length;
});
show('priv leading zeros', () => {
  const d = crypto.createDiffieHellman(prime);
  d.setPrivateKey(Buffer.from([0, 0, 3]));
  return d.getPrivateKey('hex');
});
show('pub leading zeros', () => {
  const d = crypto.createDiffieHellman(prime);
  d.setPublicKey(Buffer.from([0, 0, 3]));
  return d.getPublicKey('hex');
});
show('secret padded', () => {
  for (let i = 1; i < 2000; i++) {
    const d = crypto.createDiffieHellman(prime);
    d.setPrivateKey(buf(BigInt(i)));
    const s = d.computeSecret(Buffer.from([2]));
    if (s[0] === 0) return i + ' ' + s.length + ' ' + s.toString('hex').slice(0, 6);
  }
  return 'none';
});
show('pub padded', () => {
  for (let i = 1; i < 2000; i++) {
    const d = crypto.createDiffieHellman(prime);
    d.setPrivateKey(buf(BigInt(i)));
    const s = d.generateKeys();
    if (s.length < 128) return i + ' ' + s.length;
  }
  return 'none';
});
show('setPrivateKey types', () => fresh.setPrivateKey(5));
show('setPublicKey enc', () => {
  const d = crypto.createDiffieHellman(prime);
  d.setPublicKey('0a0b', 'hex');
  return d.getPublicKey('base64');
});
show('computeSecret enc', () => {
  const d = crypto.createDiffieHellman(prime);
  d.setPrivateKey(Buffer.from([3]));
  return d.computeSecret('Ag==', 'base64', 'hex').slice(0, 16);
});
show('computeSecret bad enc', () => {
  const d = crypto.createDiffieHellman(prime);
  d.setPrivateKey(Buffer.from([3]));
  return d.computeSecret('02', 'nope');
});
show('computeSecret type', () => fresh.computeSecret(5));
show('getPrime enc', () => [fresh.getPrime('base64').slice(0, 8), fresh.getPrime('buffer').length, fresh.getPrime('nope')].join(' '));
show('small p compute', () => {
  const d = crypto.createDiffieHellman(Buffer.from([23]));
  d.setPrivateKey(Buffer.from([3]));
  return d.computeSecret(Buffer.from([2])).toString('hex') + ' ' + d.computeSecret(Buffer.from([21])).toString('hex');
});
show('small p compute nopriv', () => crypto.createDiffieHellman(Buffer.from([23])).computeSecret(Buffer.from([2])).toString('hex'));
const even = Buffer.alloc(64, 0xff);
even[63] = 0xfe;
show('even p', () => crypto.createDiffieHellman(even).verifyError);
show('even p gen', () => crypto.createDiffieHellman(even).generateKeys().length);
show('even p compute', () => {
  const d = crypto.createDiffieHellman(even);
  d.setPrivateKey(Buffer.from([3]));
  return d.computeSecret(Buffer.from([2])).toString('hex');
});
const huge = Buffer.alloc(1251);
huge[0] = 2;
show('huge p', () => {
  const d = crypto.createDiffieHellman(huge);
  return d.verifyError + ' ' + d.getPrime().length;
});
show('huge p gen', () => crypto.createDiffieHellman(huge).generateKeys().length);
show('huge p compute', () => {
  const d = crypto.createDiffieHellman(huge);
  d.setPrivateKey(Buffer.from([3]));
  return d.computeSecret(Buffer.from([2])).length;
});
const giant = Buffer.alloc(4097);
giant[0] = 1;
show('giant p', () => crypto.createDiffieHellman(giant).verifyError);

// ── named groups ──
for (const g of ['modp1', 'modp2', 'modp5', 'modp14', 'modp15', 'modp16', 'modp17', 'modp18', 'MODP14', 'modp3', 'nope', 'ffdhe2048']) {
  show(`group ${g}`, () => {
    const dh = crypto.getDiffieHellman(g);
    // A group's private key fills its last byte half the time (MODP14's 225 bits), so the longest
    // of 8 would be a byte short once in 256 runs, in node too.
    let max = 0;
    for (let i = 0; i < 32; i++) {
      const d = crypto.getDiffieHellman(g);
      d.generateKeys();
      max = Math.max(max, d.getPrivateKey().length);
    }
    return [dh.verifyError, dh.getPrime().length, dh.getGenerator('hex'), crypto.createHash('sha256').update(dh.getPrime()).digest('hex').slice(0, 12), max, typeof dh.setPublicKey, typeof dh.setPrivateKey, Object.keys(dh).join(), dh instanceof crypto.DiffieHellmanGroup, Object.getPrototypeOf(dh) === crypto.DiffieHellmanGroup.prototype].join(' ');
  });
}
show('getDiffieHellman type', () => crypto.getDiffieHellman(5));
show('group same keys', () => {
  const g = crypto.createDiffieHellmanGroup('modp14');
  return g.generateKeys('hex') === g.generateKeys('hex');
});
show('dh same keys', () => {
  const g = crypto.createDiffieHellman(prime);
  return g.generateKeys('hex') === g.generateKeys('hex');
});
show('group agree', () => {
  const x = crypto.getDiffieHellman('modp14');
  const y = crypto.getDiffieHellman('modp14');
  x.generateKeys();
  y.generateKeys();
  return x.computeSecret(y.getPublicKey()).equals(y.computeSecret(x.getPublicKey())) + ' ' + x.computeSecret(y.getPublicKey()).length;
});
const g14 = crypto.getDiffieHellman('modp14');
const p14 = big(g14.getPrime());
g14.generateKeys();
for (const k of [2n, 3n, 4n, 5n, p14 - 2n, p14 - 3n]) show(`modp14 pub ${k > 100n ? 'p-' + (p14 - k) : k}`, () => g14.computeSecret(buf(k)).length);
show('modp14 as prime', () => {
  const d = crypto.createDiffieHellman(g14.getPrime());
  d.generateKeys();
  return d.verifyError + ' ' + (d.getPrivateKey().length <= 29) + ' ' + d.computeSecret(buf(p14 - 2n)).length;
});
show('modp14 gen 5', () => {
  const d = crypto.createDiffieHellman(g14.getPrime(), 5);
  d.generateKeys();
  return d.verifyError + ' ' + d.getPrivateKey().length;
});
show('modp14 setPriv long', () => {
  const d = crypto.createDiffieHellman(g14.getPrime());
  d.setPrivateKey(Buffer.alloc(40, 0xff));
  return d.generateKeys('hex').slice(0, 8) + ' ' + d.getPrivateKey().length;
});
show('setPublicKey big then gen', () => {
  const d = crypto.createDiffieHellman(g14.getPrime(), 5);
  d.setPrivateKey(Buffer.from([2]));
  d.setPublicKey(Buffer.from([7]));
  d.generateKeys();
  return d.getPublicKey('hex').slice(0, 8);
});
show('props', () => [Object.keys(fresh).join(), typeof crypto.DiffieHellman(prime)].join(' | '));
show('verifyError desc', () => JSON.stringify(Object.getOwnPropertyDescriptor(fresh, 'verifyError')));
show('inspect dh', () => util.inspect(crypto.createDiffieHellman(g14.getPrime())));
show('inspect group', () => util.inspect(g14, { showHidden: true }));
show('inspect ecdh', () => util.inspect(crypto.createECDH('prime256v1')));

// ── ECDH ──
for (const c of ['prime256v1', 'P-256', 'secp384r1', 'secp521r1', 'x25519', 'X25519', 'Ed25519', 'nope', 'PRIME256V1']) {
  show(`createECDH ${c}`, () => {
    const e = crypto.createECDH(c);
    const k = e.generateKeys();
    const n = { prime256v1: 32, secp384r1: 48, secp521r1: 66 }[c];
    return [k.length, e.getPrivateKey().length <= n, e.getPublicKey('hex', 'compressed').length / 2, e.getPublicKey(null, 'hybrid')[0] >= 6].join(' ');
  });
}
show('createECDH type', () => crypto.createECDH(5));
const fixed = (c, hex) => {
  const e = crypto.createECDH(c);
  e.setPrivateKey(hex, 'hex');
  return e;
};
const orders = {
  prime256v1: 'ffffffff00000000ffffffffffffffffbce6faada7179e84f3b9cac2fc632551',
  secp384r1: 'ffffffffffffffffffffffffffffffffffffffffffffffffc7634d81f4372ddf581a0db248b0a77aecec196accc52973',
  secp521r1: '01ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffa51868783bf2f966b7fcc0148f709a5d03bb5c9b8899c47aebb6fb71e91386409',
};
for (const [c, n] of [['prime256v1', 32], ['secp384r1', 48], ['secp521r1', 66]]) {
  const x = fixed(c, '01'.padStart(2 * n, '0'));
  const y = fixed(c, '0102030405060708090a');
  show(`${c} pub`, () => x.getPublicKey('hex'));
  show(`${c} pub forms`, () => [y.getPublicKey('hex', 'compressed'), y.getPublicKey('base64', 'hybrid').slice(0, 12), y.getPublicKey(undefined, 'uncompressed').length].join(' '));
  show(`${c} priv`, () => y.getPrivateKey('hex'));
  show(`${c} secret`, () => [x.computeSecret(y.getPublicKey()).toString('hex'), y.computeSecret(x.getPublicKey('hex', 'compressed'), 'hex', 'base64'), y.computeSecret(x.getPublicKey(null, 'hybrid')).length].join(' '));
  show(`${c} generateKeys replaces`, () => {
    const e = fixed(c, '0102030405060708090a');
    const k = e.generateKeys('hex', 'compressed');
    return (k.length / 2) + ' ' + (e.getPrivateKey('hex') !== '0102030405060708090a') + ' ' + (e.getPublicKey('hex', 'compressed') === k);
  });
  show(`${c} agree`, () => {
    const u = crypto.createECDH(c);
    const v = crypto.createECDH(c);
    u.generateKeys();
    v.generateKeys();
    return u.computeSecret(v.getPublicKey()).equals(v.computeSecret(u.getPublicKey())) + ' ' + u.computeSecret(v.getPublicKey()).length;
  });
  const ord = BigInt('0x' + orders[c]);
  for (const [k, v] of [['0', '00'], ['n', orders[c]], ['n-1', (ord - 1n).toString(16)], ['n+1', (ord + 1n).toString(16)], ['long', 'ff'.repeat(n + 1)], ['empty', ''], ['00..01', '00'.repeat(n + 3) + '01']]) {
    show(`${c} setPrivateKey ${k}`, () => {
      const e = crypto.createECDH(c);
      e.setPrivateKey(v.length % 2 ? '0' + v : v, 'hex');
      return e.getPrivateKey('hex').slice(0, 8) + ' ' + e.getPrivateKey().length + ' ' + e.getPublicKey('hex').slice(0, 10);
    });
  }
  for (const [k, v] of [['inf', '00'], ['bad', '04' + '11'.repeat(2 * n)], ['short', '0411'], ['x only', '02' + 'ff'.repeat(n)], ['type 05', '05' + y.getPublicKey('hex').slice(2)], ['hybrid wrong', '07' + y.getPublicKey('hex').slice(2)], ['hybrid', '06' + y.getPublicKey('hex').slice(2)], ['empty', '']]) {
    show(`${c} computeSecret ${k}`, () => x.computeSecret(v, 'hex').toString('hex').slice(0, 16));
    show(`${c} setPublicKey ${k}`, () => {
      const e = crypto.createECDH(c);
      e.setPublicKey(v, 'hex');
      return e.getPublicKey('hex').slice(0, 10);
    });
    show(`${c} convertKey ${k}`, () => crypto.ECDH.convertKey(v, c, 'hex', 'hex', 'compressed'));
  }
  show(`${c} convertKey`, () => [crypto.ECDH.convertKey(y.getPublicKey(), c, null, 'hex', 'compressed'), crypto.ECDH.convertKey(y.getPublicKey('hex', 'compressed'), c, 'hex', 'hex'), crypto.ECDH.convertKey(y.getPublicKey('hex', 'compressed'), c, 'hex', 'base64', 'hybrid')].join(' '));
}
const e = crypto.createECDH('prime256v1');
show('ecdh pub before', () => e.getPublicKey());
show('ecdh priv before', () => e.getPrivateKey());
show('ecdh secret before', () => e.computeSecret(fixed('prime256v1', '05').getPublicKey()).length);
show('format bad', () => fixed('prime256v1', '05').getPublicKey('hex', 'nope'));
show('format gen bad', () => crypto.createECDH('prime256v1').generateKeys('hex', 'nope'));
show('convertKey curve', () => crypto.ECDH.convertKey('04', 'nope'));
show('convertKey not a curve', () => crypto.ECDH.convertKey('04', 'X25519'));
show('convertKey curve type', () => crypto.ECDH.convertKey('04', 5));
show('convertKey format', () => crypto.ECDH.convertKey(fixed('prime256v1', '05').getPublicKey(), 'prime256v1', null, null, 'nope'));
show('setPublicKey pub only', () => {
  const x = crypto.createECDH('prime256v1');
  x.setPublicKey(fixed('prime256v1', '05').getPublicKey());
  return x.getPublicKey('hex').slice(0, 10) + ' ' + tryOr(() => x.getPrivateKey()) + ' ' + tryOr(() => x.computeSecret(fixed('prime256v1', '07').getPublicKey()).length);
});
show('pub after setPublic then priv', () => {
  const x = fixed('prime256v1', '05');
  x.setPublicKey(fixed('prime256v1', '07').getPublicKey());
  return x.getPublicKey('hex').slice(0, 12) + ' ' + tryOr(() => x.computeSecret(fixed('prime256v1', '09').getPublicKey()).length);
});
show('ECDH props', () => [Object.keys(e).join(), typeof e.setPublicKey, crypto.ECDH('prime256v1') instanceof crypto.ECDH].join(' '));

// ── crypto.diffieHellman ──
const kp = (t, o) => crypto.generateKeyPairSync(t, o);
const ec1 = kp('ec', { namedCurve: 'P-256' });
const ec2 = kp('ec', { namedCurve: 'P-256' });
const ec3 = kp('ec', { namedCurve: 'P-384' });
const x1 = kp('x25519');
const x2 = kp('x25519');
const y1 = kp('x448');
const y2 = kp('x448');
const ed = kp('ed25519');
const lowOrder = crypto.createPublicKey({ key: { kty: 'OKP', crv: 'X25519', x: Buffer.alloc(32).toString('base64url') }, format: 'jwk' });
show('dh ec', () => crypto.diffieHellman({ privateKey: ec1.privateKey, publicKey: ec2.publicKey }).equals(crypto.diffieHellman({ privateKey: ec2.privateKey, publicKey: ec1.publicKey })));
show('dh ec matches ECDH', () => {
  const ecdh = crypto.createECDH('prime256v1');
  ecdh.setPrivateKey(Buffer.from(ec1.privateKey.export({ format: 'jwk' }).d, 'base64url'));
  const pub = ec2.publicKey.export({ format: 'jwk' });
  const point = Buffer.concat([Buffer.from([4]), Buffer.from(pub.x, 'base64url'), Buffer.from(pub.y, 'base64url')]);
  return ecdh.computeSecret(point).equals(crypto.diffieHellman({ privateKey: ec1.privateKey, publicKey: ec2.publicKey }));
});
show('dh ec priv as pub', () => crypto.diffieHellman({ privateKey: ec1.privateKey, publicKey: ec2.privateKey }).length);
show('dh x25519', () => crypto.diffieHellman({ privateKey: x1.privateKey, publicKey: x2.publicKey }).equals(crypto.diffieHellman({ privateKey: x2.privateKey, publicKey: x1.publicKey })));
show('dh x448', () => crypto.diffieHellman({ privateKey: y1.privateKey, publicKey: y2.publicKey }).length);
show('dh curves', () => crypto.diffieHellman({ privateKey: ec1.privateKey, publicKey: ec3.publicKey }));
show('dh types', () => crypto.diffieHellman({ privateKey: ec1.privateKey, publicKey: x1.publicKey }));
show('dh ed', () => crypto.diffieHellman({ privateKey: ed.privateKey, publicKey: ed.publicKey }));
show('dh pub as priv', () => crypto.diffieHellman({ privateKey: ec1.publicKey, publicKey: ec2.publicKey }));
show('dh secret key', () => crypto.diffieHellman({ privateKey: crypto.createSecretKey(Buffer.alloc(4)), publicKey: ec2.publicKey }));
show('dh not key', () => crypto.diffieHellman({ privateKey: 'x', publicKey: ec2.publicKey }));
show('dh pub not key', () => crypto.diffieHellman({ privateKey: ec1.privateKey, publicKey: {} }));
show('dh pub secret', () => crypto.diffieHellman({ privateKey: ec1.privateKey, publicKey: crypto.createSecretKey(Buffer.alloc(4)) }));
show('dh options', () => crypto.diffieHellman(5));
show('dh cb type', () => crypto.diffieHellman({}, 5));
show('dh x25519 low order', () => crypto.diffieHellman({ privateKey: x1.privateKey, publicKey: lowOrder }));

// ── generatePrime, checkPrime ──
const desc = (q) => (q instanceof ArrayBuffer ? `ab(${q.byteLength}) ${BigInt('0x' + Buffer.from(q).toString('hex')).toString(2).length}` : typeof q === 'bigint' ? `big ${q.toString(2).length} ${crypto.checkPrimeSync(q)}` : String(q));
// With options.add, probable_prime_dh rounds the random start up to rem modulo add, which now and
// then carries it, and the prime, one bit past size (in node as here); such a prime shows as of size.
const descPrime = (q, size, o) => {
  if (o?.add === undefined || !(q instanceof ArrayBuffer)) return desc(q);
  const big = (v) => (typeof v === 'bigint' ? v : BigInt('0x' + Buffer.from(v).toString('hex')));
  const p = big(q);
  const bits = p.toString(2).length;
  return `ab ${bits === size + 1 ? size : bits} ${p % big(o.add)} ${crypto.checkPrimeSync(p)}`;
};
for (const [n, o] of [[1], [2], [3], [4], [8], [2, { safe: true }], [3, { safe: true }], [4, { safe: true }], [5, { safe: true }], [6, { safe: true }], [16, { add: 12n, rem: 11n }], [16, { add: 12n, rem: 11n, safe: true }], [8, { add: 1n << 10n }], [16, { add: 12n, rem: 12n }], [16, { add: 12n, rem: 13n }], [16, { rem: 3n }], [16, { add: 6n }], [16, { add: Buffer.from([12]), rem: new Uint8Array([11]) }], [64, { bigint: true }], [64, { bigint: 1 }], [64, { safe: 1 }], [64, { add: 'x' }], [64, { rem: -1n }], [64, null], [64, 5], [0], [-1], [1.5], ['8'], [2 ** 31]]) {
  show(`gp ${n} ${util.inspect(o)}`, () => descPrime(crypto.generatePrimeSync(n, o), n, o));
}
show('gp 256 safe', () => {
  const q = crypto.generatePrimeSync(256, { safe: true, bigint: true });
  return [q.toString(2).length, crypto.checkPrimeSync(q), crypto.checkPrimeSync((q - 1n) / 2n)].join(' ');
});
show('gp 128 add rem', () => {
  const q = crypto.generatePrimeSync(128, { add: 1000n, rem: 7n, bigint: true });
  return [q.toString(2).length, q % 1000n, crypto.checkPrimeSync(q)].join(' ');
});
const rounds = (label, n, f) => show(label, () => {
  const s = new Set();
  for (let i = 0; i < n; i++) s.add(Buffer.from(f()).toString('hex'));
  return [...s].sort().join();
});
rounds('gp2 rounds', 50, () => crypto.generatePrimeSync(2));
rounds('gp3 rounds', 50, () => crypto.generatePrimeSync(3));
rounds('gp3 safe rounds', 50, () => crypto.generatePrimeSync(3, { safe: true }));
rounds('gp6 safe rounds', 50, () => crypto.generatePrimeSync(6, { safe: true }));
rounds('gp5 rounds', 200, () => crypto.generatePrimeSync(5));
rounds('gp4 add 6 rounds', 200, () => crypto.generatePrimeSync(4, { add: 6n }));
rounds('gp5 add 6 rem 5', 400, () => crypto.generatePrimeSync(5, { add: 6n, rem: 5n }));
rounds('gp5 add 12 rem 11 safe', 200, () => crypto.generatePrimeSync(5, { add: 12n, rem: 11n, safe: true }));
for (const c of [0n, 1n, 2n, 3n, 4n, 5n, 9n, 561n, (1n << 127n) - 1n, (1n << 128n) + 1n, (1n << 521n) - 1n, -1n, Buffer.alloc(0), Buffer.from([0, 0, 7]), new Uint16Array([7]), new ArrayBuffer(1), new DataView(new ArrayBuffer(2)), 'x', 7]) {
  show(`cp ${typeof c === 'bigint' ? c : util.inspect(c)}`, () => crypto.checkPrimeSync(c));
}
for (const o of [{ checks: 1 }, { checks: 0 }, { checks: -1 }, { checks: 1.5 }, { checks: '1' }, null, 5, { checks: 2 ** 31 }]) show(`cp opt ${util.inspect(o)}`, () => crypto.checkPrimeSync(7n, o));
show('gp cb type', () => crypto.generatePrime(8));
show('gp cb opt', () => crypto.generatePrime(8, { safe: 1 }, () => {}));
show('cp cb type', () => crypto.checkPrime(7n));
show('cp cb opt', () => crypto.checkPrime(7n, { checks: -1 }, () => {}));
show('cp bad cand cb', () => crypto.checkPrime('x', () => {}));

// ── jobs, one after another ──
const job = (label, start) => new Promise((resolve) => {
  start(function (err, v) {
    const self = this === undefined ? 'undefined' : this && this.constructor && this.constructor.name;
    print(label, arguments.length, err === null ? 'null' : err === undefined ? 'undefined' : `${err.name} ${err.code} ${err.message} ${Object.keys(err).join()}`, desc(v instanceof Buffer ? v.length : v), self);
    resolve();
  });
});
(async () => {
  await job('dh async', (cb) => crypto.diffieHellman({ privateKey: x1.privateKey, publicKey: x2.publicKey }, cb));
  await job('dh async curves', (cb) => crypto.diffieHellman({ privateKey: ec1.privateKey, publicKey: ec3.publicKey }, cb));
  await job('dh async low order', (cb) => crypto.diffieHellman({ privateKey: x1.privateKey, publicKey: lowOrder }, cb));
  await job('gp async err', (cb) => crypto.generatePrime(1, cb));
  await job('gp async safe err', (cb) => crypto.generatePrime(4, { safe: true }, cb));
  await job('gp async', (cb) => crypto.generatePrime(16, { bigint: true }, cb));
  await job('gp async ab', (cb) => crypto.generatePrime(24, cb));
  await job('cp async', (cb) => crypto.checkPrime(7n, cb));
  await job('cp async opt', (cb) => crypto.checkPrime(Buffer.from([9]), { checks: 3 }, cb));
  let sync = true;
  crypto.checkPrime(7n, () => print('cp async after sync code', sync));
  sync = false;
})();
