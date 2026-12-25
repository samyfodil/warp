// generateKeyPair for RSA (any exponent), RSA-PSS, DSA and DH, as OpenSSL 3.0 generates them: the
// keys are random, so the case prints what they must be (sizes, how d and g are derived, y = g^x),
// the restrictions and parameters they carry, and every refusal, sync and async.
const crypto = require('crypto');
const { promisify } = require('util');

process.on('warning', (w) => print('warning', w.name, w.code, w.message));

const describe = (e) => `${e.name} ${e.code} ${e.message} ${JSON.stringify(e.opensslErrorStack)}`;
const show = (label, f) => {
  let r;
  try {
    r = f();
  } catch (e) {
    r = describe(e);
  }
  print(label, '|', r);
};
const details = (k) => JSON.stringify(k.asymmetricKeyDetails, (_, v) => (typeof v === 'bigint' ? `${v}n` : v));
const label = (o) => JSON.stringify(o, (_, v) => (v && v.type === 'Buffer' ? `<${v.data.length} bytes>` : v));
const msg = Buffer.from('the quick brown fox');

const big = (b64) => BigInt('0x' + (Buffer.from(b64, 'base64url').toString('hex') || '0'));
const bits = (n) => (n === 0n ? 0 : n.toString(2).length);
const gcd = (a, b) => {
  while (b) [a, b] = [b, a % b];
  return a;
};
const inv = (a, m) => {
  let [r0, r1, s0, s1] = [a % m, m, 1n, 0n];
  while (r1) {
    const q = r0 / r1;
    [r0, r1] = [r1, r0 - q * r1];
    [s0, s1] = [s1, s0 - q * s1];
  }
  return ((s0 % m) + m) % m;
};
const modPow = (b, e, m) => {
  let r = 1n;
  b %= m;
  for (; e > 0n; e >>= 1n) {
    if (e & 1n) r = (r * b) % m;
    b = (b * b) % m;
  }
  return r;
};

// Every INTEGER of a DER structure, in order, inside SEQUENCEs and OCTET and BIT STRINGs.
const ints = (der) => {
  const out = [];
  const walk = (b) => {
    for (let i = 0; i < b.length;) {
      const tag = b[i++];
      let len = b[i++];
      if (len & 0x80) {
        const n = len & 0x7f;
        len = 0;
        for (let k = 0; k < n; k++) len = len * 256 + b[i++];
      }
      const v = b.subarray(i, i + len);
      i += len;
      if (tag === 0x02) out.push(BigInt('0x' + (v.toString('hex') || '0')));
      else if (tag === 0x30 || tag === 0x04) walk(v);
      else if (tag === 0x03) walk(v.subarray(1));
    }
  };
  walk(der);
  return out;
};

// An SPKI's AlgorithmIdentifier, in hex.
const algId = (der) => {
  const off = der[1] & 0x80 ? 2 + (der[1] & 0x7f) : 2;
  return der.subarray(off, off + 2 + der[off + 1]).toString('hex');
};

// ── RSA ──

// An RSA key's numbers: n's and the primes' sizes, p the larger, and d the inverse of e modulo
// lcm(p-1, q-1) for SP 800-56B's keys (2048 bits and up, e past 16 bits), (p-1)(q-1) for others.
const rsaShape = (k, modulusLength) => {
  const j = k.export({ format: 'jwk' });
  const [n, e, d, p, q, dp, dq, qi] = ['n', 'e', 'd', 'p', 'q', 'dp', 'dq', 'qi'].map((f) => big(j[f]));
  const phi = (p - 1n) * (q - 1n);
  const sp = modulusLength >= 2048 && bits(e) > 16;
  const dOK = sp ? d === inv(e, phi / gcd(p - 1n, q - 1n)) && bits(d) > modulusLength >> 1 : d === inv(e, phi);
  return [bits(n), n === p * q, p > q, bits(p), bits(q), sp ? 'sp800-56b' : 'multiprime', dOK,
    dp === d % (p - 1n), dq === d % (q - 1n), qi === inv(q, p), j.e].join(' ');
};

for (const [ml, e] of [[512, undefined], [512, 3], [512, 17], [512, 0xffffffff], [1023, 65537], [1024, 3], [2048, 65537],
  [2048, 3], [2048, 0x10003], [2049, 65537]]) {
  show(`rsa ${ml} e=${e}`, () => {
    const k = crypto.generateKeyPairSync('rsa', { modulusLength: ml, publicExponent: e });
    return details(k.privateKey) + ' ' + rsaShape(k.privateKey, ml);
  });
}
for (const [ml, e] of [[511, 3], [0, 65537], [256, 0], [512, 0], [512, 1], [512, 2], [512, 0x10000], [2048, 0x100000]]) {
  show(`rsa ${ml} e=${e}`, () => crypto.generateKeyPairSync('rsa', { modulusLength: ml, publicExponent: e }));
}
show('rsa e=-1', () => crypto.generateKeyPairSync('rsa', { modulusLength: 512, publicExponent: -1 }));
show('rsa e=2^32', () => crypto.generateKeyPairSync('rsa', { modulusLength: 512, publicExponent: 2 ** 32 }));

// Operations Go's own RSA refuses for an exponent past 2^31-1.
for (const [ml, e] of [[512, 0xffffffff], [1024, 0x80000001], [1024, 3]]) {
  show(`rsa ${ml} e=${e} ops`, () => {
    const { publicKey, privateKey } = crypto.generateKeyPairSync('rsa', { modulusLength: ml, publicExponent: e });
    const r = [];
    for (const h of ['sha1', 'sha256']) {
      r.push(`${h}:${crypto.verify(h, msg, publicKey, crypto.sign(h, msg, privateKey))}`);
    }
    r.push(String(crypto.privateDecrypt(privateKey, crypto.publicEncrypt(publicKey, msg))));
    r.push(crypto.publicEncrypt({ key: publicKey, padding: crypto.constants.RSA_PKCS1_PADDING }, msg).length);
    r.push(String(crypto.publicDecrypt(publicKey, crypto.privateEncrypt(privateKey, msg))));
    const raw = Buffer.alloc(ml / 8, 1);
    r.push(crypto.privateDecrypt({ key: privateKey, padding: crypto.constants.RSA_NO_PADDING },
      crypto.publicEncrypt({ key: publicKey, padding: crypto.constants.RSA_NO_PADDING }, raw)).equals(raw));
    const jwk = publicKey.export({ format: 'jwk' });
    r.push(jwk.e, crypto.createPublicKey({ key: jwk, format: 'jwk' }).equals(publicKey));
    r.push(crypto.createPrivateKey(privateKey.export({ format: 'pem', type: 'pkcs1' })).equals(privateKey));
    return r.join(' ');
  });
}
show('rsa 1024 e=3 oaep sha512', () => {
  const { publicKey } = crypto.generateKeyPairSync('rsa', { modulusLength: 1024, publicExponent: 3 });
  return crypto.publicEncrypt({ key: publicKey, oaepHash: 'sha512' }, msg).length;
});
show('rsa decrypt garbage', () => {
  const { privateKey } = crypto.generateKeyPairSync('rsa', { modulusLength: 512, publicExponent: 0xffffffff });
  return crypto.privateDecrypt(privateKey, Buffer.alloc(64, 7));
});
show('rsa pkcs1 decrypt garbage', () => {
  const { privateKey } = crypto.generateKeyPairSync('rsa', { modulusLength: 512, publicExponent: 0xffffffff });
  return crypto.privateDecrypt({ key: privateKey, padding: crypto.constants.RSA_PKCS1_PADDING }, Buffer.alloc(64, 7));
});
show('rsa verify wrong', () => {
  const { publicKey, privateKey } = crypto.generateKeyPairSync('rsa', { modulusLength: 512, publicExponent: 0xffffffff });
  const sig = crypto.sign('sha1', msg, privateKey);
  sig[10] ^= 1;
  return crypto.verify('sha1', msg, publicKey, sig);
});

// ── RSA-PSS ──

const pssCases = [{}, { hashAlgorithm: 'sha256' }, { hashAlgorithm: 'sha256', mgf1HashAlgorithm: 'sha512' }, { saltLength: 16 },
  { hashAlgorithm: 'sha512', saltLength: 0 }, { mgf1HashAlgorithm: 'sha384' }, { hashAlgorithm: 'sha1' }, { saltLength: 20 },
  { hashAlgorithm: 'RSA-SHA256' }, { hashAlgorithm: 'SHA384' }, { hashAlgorithm: 'sha512-224' }, { mgf1HashAlgorithm: 'sha512-256' },
  { hashAlgorithm: 'md5' }, { hashAlgorithm: 'sha3-256' }, { hashAlgorithm: 'shake256' }, { hashAlgorithm: 'md5-sha1' },
  { hashAlgorithm: 'ripemd160' }, { hashAlgorithm: 'sha256', mgf1HashAlgorithm: 'sm3' }, { mgf1HashAlgorithm: 'md5' },
  { saltLength: 1000 }, { hashAlgorithm: 'whirlpool' }, { mgf1HashAlgorithm: 'md4' }, { publicExponent: 3, hashAlgorithm: 'sha256' },
  { hash: 'sha256' }, { mgf1Hash: 'sha512' }, { hash: 'sha256', hashAlgorithm: 'sha256' }];
for (const o of pssCases) {
  show(`pss ${JSON.stringify(o)}`, () => {
    const { publicKey, privateKey } = crypto.generateKeyPairSync('rsa-pss', { modulusLength: 1024, ...o });
    const r = [details(privateKey), details(publicKey) === details(privateKey), privateKey.asymmetricKeyType];
    const tryOr = (f) => {
      try {
        return f();
      } catch (e) {
        return e.message;
      }
    };
    r.push(tryOr(() => algId(publicKey.export({ format: 'der', type: 'spki' }))));
    r.push(tryOr(() => crypto.createPrivateKey(privateKey.export({ format: 'pem', type: 'pkcs8' })).equals(privateKey)));
    r.push(privateKey.equals(privateKey), crypto.createPublicKey(privateKey).equals(publicKey));
    for (const h of [undefined, 'sha256', 'sha1']) {
      r.push(`${h}:${tryOr(() => crypto.verify(h, msg, publicKey, crypto.sign(h, msg, privateKey)))}`);
    }
    r.push(tryOr(() => crypto.verify('sha256', msg, { key: publicKey, saltLength: 32 },
      crypto.sign('sha256', msg, { key: privateKey, saltLength: 32 }))));
    return r.join(' ');
  });
}
for (const o of [{ hashAlgorithm: 'nope' }, { mgf1HashAlgorithm: 'nope' }, { hashAlgorithm: '' }, { hashAlgorithm: 5 },
  { mgf1HashAlgorithm: {} }, { saltLength: -1 }, { saltLength: 1.5 }, { saltLength: 2 ** 31 }, { saltLength: '1' },
  { hash: 'sha256', hashAlgorithm: 'sha512' }, { mgf1Hash: 'sha1', mgf1HashAlgorithm: 'sha256' }, { hash: 5 },
  { mgf1Hash: 'nope' }, { modulusLength: 511 }, { publicExponent: 0 }, { publicExponent: 4 }, { modulusLength: 'x' }]) {
  show(`pss ${JSON.stringify(o)}`, () => crypto.generateKeyPairSync('rsa-pss', { modulusLength: 1024, ...o }));
}
for (const [label, enc] of [['spki pem', { publicKeyEncoding: { type: 'spki', format: 'pem' } }],
  ['pkcs8 der', { privateKeyEncoding: { type: 'pkcs8', format: 'der' } }],
  ['pkcs1', { publicKeyEncoding: { type: 'pkcs1', format: 'pem' } }], ['jwk', { privateKeyEncoding: { format: 'jwk' } }]]) {
  for (const o of [{ hashAlgorithm: 'sha256' }, { hashAlgorithm: 'md5' }]) {
    show(`pss enc ${label} ${o.hashAlgorithm}`, () => {
      const k = crypto.generateKeyPairSync('rsa-pss', { modulusLength: 1024, ...o, ...enc });
      return [typeof k.publicKey, typeof k.privateKey].join(' ');
    });
  }
}

// ── DSA ──

// A DSA key's numbers: p's and q's sizes, q dividing p-1, g = 2^((p-1)/q), x in [1, q) and y = g^x.
const dsaShape = (k) => {
  const [, p, q, g, x] = ints(k.export({ format: 'der', type: 'pkcs8' }));
  const y = ints(crypto.createPublicKey(k).export({ format: 'der', type: 'spki' }))[3];
  return [bits(p), bits(q), (p - 1n) % q === 0n, g === modPow(2n, (p - 1n) / q, p), x >= 1n && x < q, modPow(g, x, p) === y].join(' ');
};
for (const [ml, dl] of [[1024], [1024, 160], [1024, 256], [1024, 0], [1000], [961], [2048], [2048, 160], [2048, 256], [2049, 160]]) {
  show(`dsa ${ml}/${dl}`, () => {
    const { publicKey, privateKey } = crypto.generateKeyPairSync('dsa', { modulusLength: ml, divisorLength: dl });
    return [details(privateKey), dsaShape(privateKey), crypto.verify('sha256', msg, publicKey, crypto.sign('sha256', msg, privateKey)),
      crypto.createPublicKey(privateKey).equals(publicKey)].join(' ');
  });
}
for (const [ml, dl] of [[512], [513], [768], [960], [511], [0], [1024, 128], [1024, 1024], [1024, 2048], [2048, 512], [2048, 2048],
  [2048, 128], [1024, -1], [1024, 1.5], [1024, 'x'], [-1], [1024, null]]) {
  show(`dsa ${ml}/${dl}`, () => details(crypto.generateKeyPairSync('dsa', { modulusLength: ml, divisorLength: dl }).privateKey));
}

// ── DH ──

// A DH key's numbers: how many its encodings carry, p's size, g, x's size (at most the group's key
// length, for a named group) and y = g^x.
const dhShape = (k, keyLength) => {
  const s = ints(k.export({ format: 'der', type: 'pkcs8' }));
  const pub = ints(crypto.createPublicKey(k).export({ format: 'der', type: 'spki' }));
  const [p, g, x, y] = [s[1], s[2], s[s.length - 1], pub[pub.length - 1]];
  return [s.length, pub.length, bits(p), g, keyLength ? bits(x) <= keyLength : bits(x), modPow(g, x, p) === y].join(' ');
};
const agree = (a, b) => crypto.diffieHellman({ privateKey: a.privateKey, publicKey: b.publicKey })
  .equals(crypto.diffieHellman({ privateKey: b.privateKey, publicKey: a.publicKey }));
for (const [group, keyLength] of [['modp1'], ['modp2'], ['modp5', 200], ['modp14', 225], ['MODP14', 225], ['Modp15', 275], ['modp18', 400]]) {
  show(`dh ${group}`, () => {
    const a = crypto.generateKeyPairSync('dh', { group });
    const b = crypto.generateKeyPairSync('dh', { group });
    return [a.privateKey.asymmetricKeyType, details(a.privateKey), dhShape(a.privateKey, keyLength), agree(a, b)].join(' ');
  });
}
const modp14 = crypto.getDiffieHellman('modp14').getPrime();
const p3 = Buffer.from((2n ** 511n + 3n).toString(16), 'hex'); // p % 8 == 3: 2 is no quadratic residue
const p7 = Buffer.from((2n ** 511n + 7n).toString(16), 'hex');
for (const [label, prime, generator, keyLength] of [['modp14 g2', modp14, 2, 225], ['modp14 g5', modp14, 5], ['modp14 g0', modp14, 0],
  ['modp14 g1', modp14, 1], ['p%8==3 g2', p3, 2], ['p%8==7 g2', p7, 2], ['p%8==3 g3', p3, 3]]) {
  show(`dh prime ${label}`, () => {
    const k = crypto.generateKeyPairSync('dh', { prime, generator });
    const x = ints(k.privateKey.export({ format: 'der', type: 'pkcs8' })).pop();
    return [dhShape(k.privateKey, keyLength), label === 'p%8==3 g2' ? `x odd ${x & 1n}` : ''].join(' ');
  });
}
show('createDiffieHellman p%8==3 g2', () => {
  const d = crypto.createDiffieHellman(p3, 2);
  d.generateKeys();
  const x = BigInt('0x' + d.getPrivateKey('hex'));
  return [bits(x), x & 1n].join(' ');
});
for (const [label, prime] of [['even', Buffer.from((2n ** 600n).toString(16), 'hex')], ['tiny', Buffer.from([23])], ['empty', Buffer.alloc(0)],
  ['10001 bits', Buffer.concat([Buffer.from([1]), Buffer.alloc(1250, 0xff)])]]) {
  show(`dh prime ${label}`, () => details(crypto.generateKeyPairSync('dh', { prime }).privateKey));
}
for (const [g, mod, rem] of [[2, 24n, 23n], [5, 60n, 59n], [3, 12n, 11n], [undefined, 24n, 23n]]) {
  show(`dh primeLength 512 g${g}`, () => {
    const k = crypto.generateKeyPairSync('dh', { primeLength: 512, generator: g });
    const p = ints(k.privateKey.export({ format: 'der', type: 'pkcs8' }))[1];
    return [dhShape(k.privateKey), p % mod === rem].join(' ');
  });
}
for (const o of [{ primeLength: 511 }, { primeLength: 10001 }, { primeLength: 512, generator: 1 }, { primeLength: 512, generator: 0 },
  { primeLength: 100, generator: 1 }, {}, { group: 'modp5', prime: modp14 }, { group: 'modp5', primeLength: 512 },
  { group: 'modp5', generator: 2 }, { prime: modp14, primeLength: 512 }, { group: 5 }, { group: 'ffdhe2048' }, { group: 'nope' },
  { group: null, primeLength: 512, generator: 'x' }, { prime: 'x' }, { primeLength: -1 }, { primeLength: 512, generator: -1 },
  { primeLength: 1.5 }]) {
  show(`dh ${label(o)}`, () => details(crypto.generateKeyPairSync('dh', o).privateKey));
}
show('dh options', () => crypto.generateKeyPairSync('dh'));
show('dsa options', () => crypto.generateKeyPairSync('dsa', 5));

for (const [t, o] of [['dsa', { modulusLength: 1024 }], ['dh', { group: 'modp5' }]]) {
  for (const enc of [{ type: 'pkcs1', format: 'pem' }, { type: 'sec1', format: 'pem' }, { format: 'jwk' }]) {
    show(`${t} priv ${JSON.stringify(enc)}`, () => crypto.generateKeyPairSync(t, { ...o, privateKeyEncoding: enc }).privateKey);
  }
  for (const enc of [{ type: 'pkcs1', format: 'pem' }, { format: 'jwk' }]) {
    show(`${t} pub ${JSON.stringify(enc)}`, () => crypto.generateKeyPairSync(t, { ...o, publicKeyEncoding: enc }).publicKey);
  }
  show(`${t} encoded`, () => {
    const k = crypto.generateKeyPairSync(t, { ...o, publicKeyEncoding: { type: 'spki', format: 'der' },
      privateKeyEncoding: { type: 'pkcs8', format: 'pem', cipher: 'aes-128-cbc', passphrase: 'pw' } });
    const priv = crypto.createPrivateKey({ key: k.privateKey, passphrase: 'pw' });
    return [k.privateKey.split('\n')[0], crypto.createPublicKey(priv).export({ format: 'der', type: 'spki' }).equals(k.publicKey)].join(' ');
  });
}

// ── async jobs, one at a time ──

const gen = promisify(crypto.generateKeyPair);
const asyncCases = [['rsa e=0', 'rsa', { modulusLength: 512, publicExponent: 0 }], ['rsa e=2', 'rsa', { modulusLength: 512, publicExponent: 2 }],
  ['rsa 256', 'rsa', { modulusLength: 256 }], ['rsa e=3', 'rsa', { modulusLength: 512, publicExponent: 3 }],
  ['dsa 512', 'dsa', { modulusLength: 512 }], ['dsa 511', 'dsa', { modulusLength: 511 }], ['dsa 1024/160', 'dsa', { modulusLength: 1024, divisorLength: 160 }],
  ['dh g1', 'dh', { primeLength: 512, generator: 1 }], ['dh tiny', 'dh', { prime: Buffer.from([23]) }],
  ['dh even', 'dh', { prime: Buffer.from((2n ** 600n).toString(16), 'hex') }], ['dh modp5', 'dh', { group: 'modp5' }],
  ['pss md5 spki', 'rsa-pss', { modulusLength: 1024, hashAlgorithm: 'md5', publicKeyEncoding: { type: 'spki', format: 'pem' } }],
  ['pss whirlpool', 'rsa-pss', { modulusLength: 1024, hashAlgorithm: 'whirlpool' }],
  ['pss sha256', 'rsa-pss', { modulusLength: 1024, hashAlgorithm: 'sha256' }]];
(async () => {
  for (const [label, t, o] of asyncCases) {
    try {
      const { publicKey, privateKey } = await gen(t, o);
      print('async', label, '|', typeof publicKey === 'string' ? 'string' : details(privateKey));
    } catch (e) {
      print('async', label, '|', describe(e));
    }
  }
  show('async unknown group', () => crypto.generateKeyPair('dh', { group: 'nope' }, () => print('called')));
  show('async invalid digest', () => crypto.generateKeyPair('rsa-pss', { modulusLength: 512, hashAlgorithm: 'nope' }, () => print('called')));
  show('async invalid mgf1 digest', () => crypto.generateKeyPair('rsa-pss', { modulusLength: 512, mgf1HashAlgorithm: 'x' }, () => print('called')));

  // Web Crypto's RSA keys: the exponent goes through a JS int32 on its way to generateKeyPair.
  for (const e of [[1], [2], [0], [3], [1, 0, 1], [0, 0, 0, 0, 3], [0xff, 0xff, 0xff, 0xff], [0x80, 0, 0, 1], [1, 0, 0, 0, 1], [0x7f, 0xff, 0xff, 0xff]]) {
    try {
      const k = await crypto.subtle.generateKey({ name: 'RSA-OAEP', modulusLength: 512, publicExponent: new Uint8Array(e), hash: 'SHA-256' },
        true, ['encrypt', 'decrypt']);
      const jwk = await crypto.subtle.exportKey('jwk', k.publicKey);
      print('subtle e', e, '|', k.publicKey.algorithm.publicExponent, jwk.e);
    } catch (err) {
      print('subtle e', e, '|', describe(err), err.cause && describe(err.cause));
    }
  }
  for (const ml of [256, 511, 0]) {
    try {
      await crypto.subtle.generateKey({ name: 'RSA-PSS', modulusLength: ml, publicExponent: new Uint8Array([1, 0, 1]), hash: 'SHA-256' }, true, ['sign']);
      print('subtle ml', ml, '| ok');
    } catch (err) {
      print('subtle ml', ml, '|', describe(err), err.cause && describe(err.cause));
    }
  }
  const k = await crypto.subtle.generateKey({ name: 'RSASSA-PKCS1-v1_5', modulusLength: 1024, publicExponent: new Uint8Array([0xff, 0xff, 0xff, 0xff].slice(1)), hash: 'SHA-256' },
    true, ['sign', 'verify']);
  const sig = await crypto.subtle.sign('RSASSA-PKCS1-v1_5', k.privateKey, msg);
  print('subtle sign e=2^24-1', '|', await crypto.subtle.verify('RSASSA-PKCS1-v1_5', k.publicKey, sig, msg),
    rsaShape(crypto.KeyObject.from(k.privateKey), 1024));
})();
