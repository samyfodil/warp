// setFips, getFips and the deprecated fips, and what OpenSSL's fips=yes default property, which
// setFips(true) sets and no provider of node's OpenSSL answers, does to what each call fetches:
// a digest node fetched before stays in its cache, the base provider's decoders still read keys,
// the legacy EC and DH paths need no fetch, and RAND works on the thread whose DRBG exists.
//
// Left out, node aborting there under fips=yes: an EC key's JWK and details (no EC_KEY to export
// to), and a Worker created (V8's entropy source fails).
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const tls = require('tls');
const { Worker } = require('worker_threads');

const raw = (n) => fs.readFileSync(path.join(__dirname, 'keys', n));
const stack = (e) => (e.opensslErrorStack ? ' ' + JSON.stringify(e.opensslErrorStack) : '');
const fail = (e) => `throws ${e.name} ${e.code} ${e.message}${stack(e)}`;
const show = (label, f) => {
  try {
    const v = f();
    print(label, v === undefined ? 'undefined' : JSON.stringify(v));
  } catch (e) {
    print(label, fail(e));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const fn = (f) => (f ? `${f.name}/${f.length}` : 'undefined');
  const flags = (d.enumerable ? 'e' : '-') + (d.configurable ? 'c' : '-');
  return 'get' in d ? `accessor ${fn(d.get)} ${fn(d.set)} ${flags}` : `data ${fn(d.value)} ${d.writable ? 'w' : '-'}${flags}`;
};

process.on('warning', (w) => print('warning', w.name, w.code, w.message));
print('fips', desc(crypto, 'fips'), 'setFips', desc(crypto, 'setFips'), 'getFips', desc(crypto, 'getFips'));
const fipsGet = Object.getOwnPropertyDescriptor(crypto, 'fips').get;
print('deprecated prototype', Object.getPrototypeOf(fipsGet) === crypto.getFips);
show('getFips', () => crypto.getFips());
show('fips', () => crypto.fips);
show('setFips false', () => crypto.setFips(false));
show('setFips 0', () => crypto.setFips(0));

// Before fips=yes: keys, a signature, a SHA-256 hash (which caches its digest) and a Worker.
const ecPem = raw('p256.pem');
const ec = crypto.createPrivateKey(ecPem);
const ecPub = crypto.createPublicKey(ec);
const rsa = crypto.createPrivateKey(raw('rsa.pem'));
const ed = crypto.createPrivateKey(raw('ed25519.pem'));
const sig = crypto.sign('sha256', Buffer.from('x'), ec);
const h0 = crypto.createHash('sha256');
const cert = new crypto.X509Certificate(raw('x509-p256.pem'));
// What OpenSSL computes once and keeps: a key's legacy form (a PKCS#1 or SEC1 export, a JWK
// import), shared by the KeyObjects of one EVP_PKEY, and a certificate's extensions' cache.
const rsaLegacy = crypto.createPrivateKey(raw('rsa.pem'));
rsaLegacy.export({ type: 'pkcs1', format: 'der' });
const rsaJwk = crypto.createPrivateKey({
  key: crypto.createPrivateKey(raw('rsa.pem')).export({ format: 'jwk' }), format: 'jwk' });
const ecPair = crypto.generateKeyPairSync('ec', { namedCurve: 'P-256' });
ecPair.privateKey.export({ type: 'sec1', format: 'der' });
const certCA = new crypto.X509Certificate(raw('x509-p256.pem'));
certCA.ca;
const certRSA = new crypto.X509Certificate(raw('x509-rsa-sha256.pem'));
certRSA.publicKey.export({ type: 'pkcs1', format: 'der' });
const edDer = ed.export({ type: 'pkcs8', format: 'der' });
const edJwk = ed.export({ format: 'jwk' });
const { d: _, ...edJwkPub } = edJwk;
const xJwk = crypto.createPrivateKey(raw('x25519.pem')).export({ format: 'jwk' });
const xDer = crypto.createPrivateKey(raw('x25519.pem')).export({ type: 'pkcs8', format: 'der' });
const edSpki = crypto.createPublicKey(ed).export({ type: 'spki', format: 'der' });
const encPem = crypto.createPrivateKey(ecPem).export({ type: 'pkcs8', format: 'pem', cipher: 'aes-128-cbc', passphrase: 'p' });
// Objects made before, used after.
const hmac0 = crypto.createHmac('sha256', 'k');
const sign0 = crypto.createSign('sha256').update('x');
const verify0 = crypto.createVerify('sha256').update('x');
const cipher0 = crypto.createCipheriv('aes-128-cbc', Buffer.alloc(16), Buffer.alloc(16));
const worker = new Worker(`const { parentPort } = require('worker_threads');
const crypto = require('crypto');
parentPort.on('message', () => {
  let r;
  try { crypto.setFips(false); r = 'ok'; } catch (e) { r = e.name + ' ' + e.code + ' ' + e.message; }
  parentPort.postMessage([crypto.getFips(), r]);
});`, { eval: true });
const fromWorker = () => new Promise((resolve) => {
  worker.once('message', (m) => { print('worker', JSON.stringify(m)); resolve(); });
  worker.postMessage('go');
});

fromWorker().then(() => {
  show('setFips true', () => crypto.setFips(true));
  show('getFips on', () => crypto.getFips());
  return fromWorker();
}).then(() => {
  show('getHashes', () => crypto.getHashes());
  show('getCiphers', () => crypto.getCiphers().length);
  show('getCurves', () => crypto.getCurves().length);
  show('getCipherInfo', () => crypto.getCipherInfo('aes-128-cbc'));
  show('getCipherInfo keyLength', () => crypto.getCipherInfo('aes-128-cbc', { keyLength: 16 }));
  show('cached hash', () => h0.update('x').digest('hex'));
  show('createHash sha256', () => crypto.createHash('sha256').update('x').digest('hex'));
  show('createHash SHA256', () => crypto.createHash('SHA256').update('x').digest('hex'));
  show('createHash md5', () => crypto.createHash('md5'));
  show('createHash unknown', () => crypto.createHash('nope'));
  show('hash sha256', () => crypto.hash('sha256', 'x'));
  show('hash sha512', () => crypto.hash('sha512', 'x'));
  show('createHmac', () => crypto.createHmac('sha256', 'k'));
  show('createCipheriv', () => crypto.createCipheriv('aes-128-cbc', Buffer.alloc(16), Buffer.alloc(16)));
  show('createCipheriv gcm', () => crypto.createCipheriv('aes-128-gcm', Buffer.alloc(16), Buffer.alloc(12)));
  show('createDecipheriv', () => crypto.createDecipheriv('aes-128-cbc', Buffer.alloc(16), Buffer.alloc(16)));
  show('pbkdf2Sync', () => crypto.pbkdf2Sync('p', 's', 1, 8, 'sha256'));
  show('hkdfSync', () => crypto.hkdfSync('sha256', 'k', 's', 'i', 8));
  show('scryptSync', () => crypto.scryptSync('p', 's', 8));
  show('scrypt', () => crypto.scrypt('p', 's', 8, () => {}));
  show('sign', () => crypto.sign('sha256', Buffer.from('x'), ec));
  show('sign null', () => crypto.sign(null, Buffer.from('x'), ed));
  show('verify', () => crypto.verify('sha256', Buffer.from('x'), ecPub, sig));
  show('createSign', () => crypto.createSign('sha256'));
  show('createVerify', () => crypto.createVerify('sha256'));
  show('publicEncrypt', () => crypto.publicEncrypt(rsa, Buffer.from('x')));
  show('privateDecrypt', () => crypto.privateDecrypt(rsa, Buffer.alloc(256)));
  show('privateEncrypt', () => crypto.privateEncrypt(rsa, Buffer.from('x')));
  show('diffieHellman', () => crypto.diffieHellman({ privateKey: ec, publicKey: ecPub }));
  show('generateKeyPairSync ec', () => crypto.generateKeyPairSync('ec', { namedCurve: 'P-256' }));
  show('generateKeyPairSync rsa', () => crypto.generateKeyPairSync('rsa', { modulusLength: 512 }));
  show('generateKeyPairSync ed25519', () => crypto.generateKeyPairSync('ed25519'));
  show('generateKeyPairSync dh', () => crypto.generateKeyPairSync('dh', { group: 'modp1' }));
  show('generateKeySync', () => crypto.generateKeySync('hmac', { length: 64 }).type);
  show('createPrivateKey pkcs8', () => crypto.createPrivateKey(ecPem).asymmetricKeyType);
  show('createPrivateKey rsa', () => crypto.createPrivateKey(raw('rsa.pem')).asymmetricKeyType);
  show('createPrivateKey sec1 der', () => crypto.createPrivateKey({
    key: ec.export({ type: 'sec1', format: 'der' }), format: 'der', type: 'sec1' }).asymmetricKeyType);
  show('createPrivateKey ed25519', () => crypto.createPrivateKey(raw('ed25519.pem')).asymmetricKeyType);
  show('createPublicKey ed25519', () => crypto.createPublicKey(
    crypto.createPublicKey(ed).export({ type: 'spki', format: 'pem' })).asymmetricKeyType);
  show('createPublicKey', () => crypto.createPublicKey(ec).asymmetricKeyType);
  show('export pkcs8', () => ec.export({ type: 'pkcs8', format: 'der' }).length);
  show('export sec1', () => ec.export({ type: 'sec1', format: 'der' }).length);
  show('export encrypted', () => ec.export({ type: 'pkcs8', format: 'pem', cipher: 'aes-128-cbc', passphrase: 'p' }));
  show('equals', () => ec.equals(crypto.createPrivateKey(ecPem)));
  show('createSecretKey', () => crypto.createSecretKey(Buffer.alloc(4)).symmetricKeySize);
  show('ecdh', () => {
    const a = crypto.createECDH('prime256v1');
    a.generateKeys();
    return a.computeSecret(a.getPublicKey()).length;
  });
  show('getDiffieHellman', () => {
    const dh = crypto.getDiffieHellman('modp1');
    const key = dh.generateKeys(); // unpadded: now and then shorter than the prime
    return [dh.getPrime().length, key.length <= 96, key.equals(dh.getPublicKey())];
  });
  show('randomBytes', () => crypto.randomBytes(4).length);
  show('randomUUID', () => crypto.randomUUID().length);
  show('randomInt', () => typeof crypto.randomInt(10));
  show('getRandomValues', () => crypto.getRandomValues(new Uint8Array(4)).length);
  show('timingSafeEqual', () => crypto.timingSafeEqual(Buffer.alloc(2), Buffer.alloc(2)));
  show('checkPrimeSync', () => crypto.checkPrimeSync(7n));
  show('generatePrimeSync', () => typeof crypto.generatePrimeSync(16));
  show('x509 subject', () => cert.subject);
  show('x509 fingerprint256', () => cert.fingerprint256);
  show('x509 verify', () => cert.verify(cert.publicKey));
  show('x509 checkPrivateKey', () => cert.checkPrivateKey(ec));
  show('x509 legacy', () => Object.keys(cert.toLegacyObject()).join());
  show('x509 new', () => new crypto.X509Certificate(raw('x509-p256.pem')).serialNumber);
  const keys = (o) => (o === undefined ? 'undefined' : Object.keys(o).join());
  show('hmac before', () => hmac0.update('x').digest('hex'));
  show('sign before', () => typeof sign0.sign(ec, 'hex'));
  show('verify before', () => verify0.verify(ecPub, sig));
  show('cipher before', () => Buffer.concat([cipher0.update('x'), cipher0.final()]).length);
  show('rsa details', () => keys(rsa.asymmetricKeyDetails));
  show('rsa details legacy', () => keys(rsaLegacy.asymmetricKeyDetails));
  show('rsa details jwk', () => keys(rsaJwk.asymmetricKeyDetails));
  show('rsa jwk', () => keys(rsa.export({ format: 'jwk' })));
  show('rsa jwk legacy', () => keys(rsaLegacy.export({ format: 'jwk' })));
  show('rsa pkcs1', () => rsa.export({ type: 'pkcs1', format: 'der' }).length);
  show('rsa pkcs1 legacy', () => rsaLegacy.export({ type: 'pkcs1', format: 'der' }).length);
  show('rsa public pkcs1 legacy', () => crypto.createPublicKey(rsaLegacy).export({ type: 'pkcs1', format: 'der' }).length);
  show('ec pair jwk', () => keys(ecPair.publicKey.export({ format: 'jwk' })));
  show('ec pair details', () => ecPair.publicKey.asymmetricKeyDetails);
  show('createPrivateKey sec1 pem', () => crypto.createPrivateKey(raw('p256-sec1.pem')).asymmetricKeyType);
  show('createPrivateKey ed25519 der', () => crypto.createPrivateKey({ key: edDer, format: 'der', type: 'pkcs8' }).asymmetricKeyType);
  show('createPublicKey ed25519 private pem', () => crypto.createPublicKey(raw('ed25519.pem')).asymmetricKeyType);
  show('createPrivateKey ed448', () => crypto.createPrivateKey(raw('ed448.pem')).asymmetricKeyType);
  show('createPrivateKey x25519', () => crypto.createPrivateKey(raw('x25519.pem')).asymmetricKeyType);
  show('createPrivateKey encrypted', () => crypto.createPrivateKey({ key: encPem, passphrase: 'p' }).asymmetricKeyType);
  show('jwk ed25519', () => crypto.createPrivateKey({ key: edJwk, format: 'jwk' }).asymmetricKeyType);
  show('jwk ed25519 public', () => crypto.createPublicKey({ key: edJwkPub, format: 'jwk' }).asymmetricKeyType);
  show('jwk x25519', () => crypto.createPrivateKey({ key: xJwk, format: 'jwk' }).asymmetricKeyType);
  const c2 = new crypto.X509Certificate(raw('x509-p256.pem'));
  show('x509 checkIssued', () => c2.checkIssued(c2));
  show('x509 checkIssued again', () => c2.checkIssued(c2));
  show('x509 ca after', () => c2.ca);
  show('x509 fingerprint after', () => c2.fingerprint === undefined);
  show('x509 new publicKey', () => c2.publicKey.asymmetricKeyType);
  show('x509 cached fingerprint', () => certCA.fingerprint === undefined);
  show('x509 cached legacy', () => keys(certCA.toLegacyObject()));
  show('x509 rsa legacy', () => keys(certRSA.toLegacyObject()));
  show('x509 rsa publicKey details', () => keys(certRSA.publicKey.asymmetricKeyDetails));
  show('x509 legacy again', () => keys(cert.toLegacyObject()));
  show('x509 fingerprint', () => cert.fingerprint === undefined);
  show('certificate', () => crypto.Certificate.exportChallenge(Buffer.from('')));
  show('secure context', () => tls.createSecureContext());
  show('tls getCiphers', () => tls.getCiphers().length);

  const job = (label, start) => new Promise((resolve) => {
    try {
      start((e, v) => {
        print(label, e ? fail(e) : `ok ${typeof v}`);
        resolve();
      });
    } catch (e) {
      print(label, fail(e));
      resolve();
    }
  });
  return [
    ['pbkdf2 job', (d) => crypto.pbkdf2('p', 's', 1, 8, 'sha256', d)],
    ['hkdf job', (d) => crypto.hkdf('sha256', 'k', 's', 'i', 8, d)],
    ['sign job', (d) => crypto.sign('sha256', Buffer.from('x'), ec, d)],
    ['verify job', (d) => crypto.verify('sha256', Buffer.from('x'), ecPub, sig, d)],
    ['generateKeyPair job', (d) => crypto.generateKeyPair('ec', { namedCurve: 'P-256' }, d)],
    ['randomBytes job', (d) => crypto.randomBytes(4, d)],
    ['randomFill job', (d) => crypto.randomFill(Buffer.alloc(4), d)],
    ['generateKey job', (d) => crypto.generateKey('aes', { length: 128 }, d)],
    ['checkPrime job', (d) => crypto.checkPrime(Buffer.from([7]), d)],
    ['generatePrime job', (d) => crypto.generatePrime(16, d)],
  ].reduce((p, [label, start]) => p.then(() => job(label, start)), Promise.resolve());
}).then(() => {
  const subtle = crypto.subtle;
  const op = (label, f) => f().then((v) => print(label, 'ok', v && v.byteLength),
    (e) => print(label, 'rejects', e.name, e.message, e.cause ? fail(e.cause) : 'no cause'));
  return op('subtle digest', () => subtle.digest('SHA-256', Buffer.from('x')))
    .then(() => op('subtle generateKey', () => subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign'])))
    .then(() => op('subtle importKey', () => subtle.importKey('raw', Buffer.alloc(16), 'AES-GCM', true, ['encrypt'])))
    .then(() => op('subtle encrypt', () => subtle.importKey('raw', Buffer.alloc(16), 'AES-GCM', true, ['encrypt'])
      .then((k) => subtle.encrypt({ name: 'AES-GCM', iv: Buffer.alloc(12) }, k, Buffer.from('x')))))
    .then(() => op('subtle hmac', () => subtle.importKey('raw', Buffer.alloc(16), { name: 'HMAC', hash: 'SHA-256' }, true, ['sign'])
      .then((k) => subtle.sign('HMAC', k, Buffer.from('x')))))
    .then(() => op('subtle hmac verify', () => subtle.importKey('raw', Buffer.alloc(16), { name: 'HMAC', hash: 'SHA-256' }, true, ['verify'])
      .then((k) => subtle.verify('HMAC', k, Buffer.alloc(32), Buffer.from('x')))))
    .then(() => op('subtle export spki', () => subtle.importKey('spki', edSpki, 'Ed25519', true, ['verify'])
      .then((k) => subtle.exportKey('spki', k))))
    .then(() => op('subtle export pkcs8', () => subtle.importKey('pkcs8', xDer, 'X25519', true, ['deriveBits'])
      .then((k) => subtle.exportKey('pkcs8', k))))
    .then(() => op('subtle verify', () => subtle.importKey('spki', edSpki, 'Ed25519', true, ['verify'])
      .then((k) => subtle.verify('Ed25519', k, Buffer.alloc(64), Buffer.from('x')))));
}).then(() => {
  show('setFips false on', () => crypto.setFips(false));
  show('getFips off', () => crypto.getFips());
  show('createHash md5 off', () => crypto.createHash('md5').update('x').digest('hex'));
  show('fips = 1', () => { crypto.fips = 1; return crypto.fips; });
  show('setFips x', () => crypto.setFips('x'));
  show('setFips none', () => crypto.setFips());
  show('fips = false', () => { crypto.fips = false; });
  show('getFips last', () => crypto.getFips());
  return worker.terminate();
});
