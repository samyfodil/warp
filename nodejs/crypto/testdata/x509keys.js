// Certificates over every key type and signature algorithm (keys/x509-*.pem, made by
// keys/gen-x509.sh): the public key each holds, which keys verify it and which private keys match
// it, its legacy object's key fields, and what Web Crypto makes of its key.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const dir = path.join(__dirname, 'keys');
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
const digest = (b) => crypto.createHash('sha256').update(b).digest('hex').slice(0, 16);

// Each file: the certificate, the key that signed it, and its own key when that is another.
const certs = {};
for (const f of fs.readdirSync(dir).filter((f) => /^x509-.*\.pem$/.test(f)).sort()) {
  const text = fs.readFileSync(path.join(dir, f), 'latin1');
  const keys = text.match(/-----BEGIN PRIVATE KEY-----[^-]+-----END PRIVATE KEY-----/g).map((k) => crypto.createPrivateKey(k));
  certs[f.slice(5, -4)] = { x: new crypto.X509Certificate(text), signer: keys[0], own: keys[keys.length - 1] };
}
const names = Object.keys(certs);
// The certificates of EC keys on curves EC_curve_nid2nist has no name for.
const noNIST = new Set(['brainpool', 'secp256k1', 'sm2']);

for (const n of names) {
  const { x, signer, own } = certs[n];
  show(`${n} publicKey`, () => {
    const k = x.publicKey;
    const spki = k.export({ format: 'der', type: 'spki' });
    return [k.type, k.asymmetricKeyType, details(k), digest(spki), k.equals(crypto.createPublicKey(own)),
      spki.equals(crypto.createPublicKey(own).export({ format: 'der', type: 'spki' }))].join(' ');
  });
  show(`${n} verify`, () => names.filter((m) => {
    try {
      return x.verify(crypto.createPublicKey(certs[m].own));
    } catch (e) {
      return describe(e);
    }
  }).join(',') + ` signer:${x.verify(crypto.createPublicKey(signer))} self:${x.verify(x.publicKey)}`);
  show(`${n} checkPrivateKey`, () => names.filter((m) => x.checkPrivateKey(certs[m].own)).join(',') +
    ` signer:${x.checkPrivateKey(signer)}`);
  show(`${n} serialNumber`, () => x.serialNumber);
  // node v23.11.1 crashes on the legacy object of an EC key on a curve without a NIST name (it
  // reads EC_curve_nid2nist's NULL).
  if (noNIST.has(n)) continue;
  show(`${n} legacy`, () => {
    const o = x.toLegacyObject();
    return ['bits', 'exponent', 'modulus', 'pubkey', 'asn1Curve', 'nistCurve', 'serialNumber'].map((f) => {
      const v = o[f];
      return `${f}=${v === undefined ? '-' : Buffer.isBuffer(v) ? digest(v) : typeof v === 'string' && v.length > 20 ? digest(v) : v}`;
    }).join(' ');
  });
}
show('verify private', () => certs['rsa-sha256'].x.verify(certs['rsa-sha256'].own));
show('verify secret', () => certs['rsa-sha256'].x.verify(crypto.createSecretKey(Buffer.alloc(16))));
show('checkPrivateKey public', () => certs['rsa-sha256'].x.checkPrivateKey(crypto.createPublicKey(certs['rsa-sha256'].own)));
show('verify string', () => certs['rsa-sha256'].x.verify('x'));

// Web Crypto takes a certificate's key as the SubjectPublicKeyInfo it is, and an RSA-PSS key for no
// RSA algorithm.
const algs = [{ name: 'RSA-PSS', hash: 'SHA-256' }, { name: 'RSASSA-PKCS1-v1_5', hash: 'SHA-256' },
  { name: 'RSA-OAEP', hash: 'SHA-256' }, { name: 'ECDSA', namedCurve: 'P-256' }, { name: 'ECDH', namedCurve: 'P-256' },
  { name: 'Ed25519' }, { name: 'Ed448' }, { name: 'X25519' }, { name: 'X448' }];
const usages = { 'RSA-PSS': ['verify'], 'RSASSA-PKCS1-v1_5': ['verify'], 'RSA-OAEP': ['encrypt'], ECDSA: ['verify'], ECDH: [],
  Ed25519: ['verify'], Ed448: ['verify'], X25519: [], X448: [] };
(async () => {
  for (const n of ['rsa-sha256', 'rsa3', 'rsa-bige', 'pss', 'pss256', 'dsa-sha256', 'dh', 'dhx', 'p256', 'brainpool', 'secp256k1',
    'sect163k1', 'sm2', 'ed25519', 'ed448', 'x25519', 'x448']) {
    const spki = certs[n].x.publicKey.export({ format: 'der', type: 'spki' });
    const r = [];
    for (const alg of algs) {
      try {
        const k = await crypto.subtle.importKey('spki', spki, alg, true, usages[alg.name]);
        r.push(`${alg.name}:${k.algorithm.name}`);
      } catch (e) {
        r.push(`${alg.name}:${e.name}:${e.message}`);
      }
    }
    print('subtle spki', n, '|', r.join(' '));
    for (const alg of algs.slice(0, 2)) {
      try {
        const k = certs[n].x.publicKey.toCryptoKey(alg, true, usages[alg.name]);
        print('toCryptoKey', n, alg.name, '|', k.algorithm.name, k.type);
      } catch (e) {
        print('toCryptoKey', n, alg.name, '|', describe(e));
      }
    }
  }
  for (const n of ['pss', 'dsa-sha256', 'dh']) {
    const pkcs8 = certs[n].own.export({ format: 'der', type: 'pkcs8' });
    try {
      await crypto.subtle.importKey('pkcs8', pkcs8, algs[0], true, ['sign']);
      print('subtle pkcs8', n, '| ok');
    } catch (e) {
      print('subtle pkcs8', n, '|', describe(e));
    }
  }
})();
