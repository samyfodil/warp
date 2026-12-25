// OpenSSL's error queue between calls. A failed createDiffieHellman(bits) leaves on it what
// generating the parameters raised; the next ThrowCryptoError reports that first, parsing a
// private key fails on it, and an operation under ClearErrorOnReturn drops it. Each case leaves
// an error, runs an operation, and then shows whether the error is still there.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const tls = require('tls');
const describe = (e) => `${e.name} ${e.code} ${e.message} ${JSON.stringify(e.opensslErrorStack)}`;
const leak = (bits = 100) => {
  try {
    crypto.createDiffieHellman(bits);
  } catch {}
};
// queued is whether an error is still queued: parsing a private key fails on one.
const queued = () => {
  try {
    crypto.createPrivateKey(probeKey);
    return 'clear';
  } catch (e) {
    return 'queued ' + e.message;
  }
};
const read = (n) => fs.readFileSync(path.join(__dirname, 'keys', n), 'utf8');
const probeKey = read('p256.pem');
const ec = crypto.createPrivateKey(probeKey);
const ecPub = crypto.createPublicKey(ec);
const ecPubPem = ecPub.export({ format: 'pem', type: 'spki' });
const rsa = crypto.createPrivateKey(read('rsa.pem'));
const rsaPem = rsa.export({ format: 'pem', type: 'pkcs8' });
const rsaPub = crypto.createPublicKey(rsa);
const cert = read('cert.pem');
const x509 = new crypto.X509Certificate(cert);
const ciphertext = crypto.publicEncrypt(rsaPub, Buffer.from('x'));

const run = (label, f, times = 1) => {
  crypto.randomBytes(1);
  for (let i = 0; i < times; i++) leak(i % 2 ? 20000 : 100);
  let r;
  try {
    const v = f();
    r = 'ok' + (v === undefined ? '' : ' ' + (Array.isArray(v) ? 'array' : typeof v === 'object' && v !== null && 'length' in v ? v.length : String(v).slice(0, 20)));
  } catch (e) {
    r = describe(e);
  }
  print(label, '|', r, '|', queued());
};

run('nothing', () => {});
run('two left', () => {}, 2);
run('dh bad generator', () => crypto.createDiffieHellman(512, 1));
run('dh modulus too small', () => crypto.createDiffieHellman(1));
run('dh group', () => crypto.getDiffieHellman('modp1'));
run('dh given prime', () => crypto.createDiffieHellman(crypto.getDiffieHellman('modp1').getPrime()));
run('dh unknown group', () => crypto.getDiffieHellman('nope'));
run('ecdh', () => crypto.createECDH('prime256v1').generateKeys());
run('ecdh bad point', () => crypto.createECDH('prime256v1').setPublicKey(Buffer.from('0411', 'hex')));
run('private pem', () => crypto.createPrivateKey(probeKey));
run('private pem twice left', () => crypto.createPrivateKey(probeKey), 2);
run('private der', () => crypto.createPrivateKey({ key: ec.export({ format: 'der', type: 'pkcs8' }), format: 'der', type: 'pkcs8' }));
run('private jwk', () => crypto.createPrivateKey({ key: ec.export({ format: 'jwk' }), format: 'jwk' }));
run('private garbage', () => crypto.createPrivateKey('garbage'));
run('public pem', () => crypto.createPublicKey(ecPubPem));
run('public from private pem', () => crypto.createPublicKey(probeKey));
run('public from cert', () => crypto.createPublicKey(cert));
run('public from key object', () => crypto.createPublicKey(ec));
run('public garbage', () => crypto.createPublicKey('garbage'));
run('secret key', () => crypto.createSecretKey(Buffer.alloc(4)));
run('export', () => ec.export({ format: 'pem', type: 'pkcs8' }));
const derSig = (s) => s.length >= 8 && s.length <= 72; // an ECDSA DER signature's length varies
run('sign pem', () => derSig(crypto.sign('sha256', Buffer.from('x'), probeKey)));
run('sign key object', () => derSig(crypto.sign('sha256', Buffer.from('x'), ec)));
run('sign async', () => crypto.sign('sha256', Buffer.from('x'), ec, () => {}));
run('sign bad padding', () => crypto.sign('sha256', Buffer.from('x'), { key: probeKey, padding: 'x' }));
run('Sign.sign pem', () => derSig(crypto.createSign('sha256').update('x').sign(probeKey)));
run('Sign.sign bad padding', () => crypto.createSign('sha256').update('x').sign({ key: 'garbage', padding: 'x' }));
run('verify pem', () => crypto.verify('sha256', Buffer.from('x'), ecPubPem, Buffer.alloc(8)));
run('Verify.verify', () => crypto.createVerify('sha256').update('x').verify(ecPub, Buffer.alloc(8)));
run('publicEncrypt', () => crypto.publicEncrypt(rsaPub, Buffer.from('x')));
run('privateDecrypt pem', () => crypto.privateDecrypt(rsaPem, ciphertext));
run('privateDecrypt key object', () => crypto.privateDecrypt(rsa, ciphertext));
run('decipher bad decrypt', () => {
  const d = crypto.createDecipheriv('aes-128-cbc', Buffer.alloc(16), Buffer.alloc(16));
  d.update(Buffer.alloc(16));
  return d.final();
});
run('decipher bad decrypt twice left', () => {
  const d = crypto.createDecipheriv('aes-128-cbc', Buffer.alloc(16), Buffer.alloc(16));
  d.update(Buffer.alloc(16));
  return d.final();
}, 2);
run('cipher', () => crypto.createCipheriv('aes-128-cbc', Buffer.alloc(16), Buffer.alloc(16)).final());
run('hash', () => crypto.createHash('sha256').digest());
run('hash not xof', () => crypto.createHash('sha256', { outputLength: 5 }));
run('crypto.hash', () => crypto.hash('sha256', 'x'));
run('hmac', () => crypto.createHmac('sha256', 'k').digest());
run('pbkdf2Sync', () => crypto.pbkdf2Sync('a', 'b', 1, 8, 'sha256'));
run('pbkdf2Sync keylen 0', () => crypto.pbkdf2Sync('a', 'b', 1, 0, 'sha256'));
run('pbkdf2 async', () => crypto.pbkdf2('a', 'b', 1, 8, 'sha256', () => {}));
run('hkdfSync', () => crypto.hkdfSync('sha256', 'a', 'b', 'c', 8));
run('scryptSync', () => crypto.scryptSync('a', 'b', 8));
run('scryptSync bad N', () => crypto.scryptSync('a', 'b', 8, { N: 3 }));
run('scryptSync maxmem', () => crypto.scryptSync('a', 'b', 8, { N: 1024, maxmem: 1024 }));
run('randomBytes 0', () => crypto.randomBytes(0));
run('randomBytes 1', () => crypto.randomBytes(1));
run('randomBytes async', () => crypto.randomBytes(4, () => {}));
run('randomFillSync', () => crypto.randomFillSync(Buffer.alloc(4)));
run('randomFillSync 0', () => crypto.randomFillSync(Buffer.alloc(0)));
run('getRandomValues', () => crypto.getRandomValues(new Uint8Array(4)));
run('getRandomValues 0', () => crypto.getRandomValues(new Uint8Array(0)));
// importKey parses the key before its promise settles; how it settles prints at the end.
const imports = [];
const importKey = (label, ...args) => run(label, () => {
  const p = crypto.subtle.importKey(...args);
  p.catch(() => {});
  imports.push([label, p]);
});
importKey('subtle importKey pkcs8', 'pkcs8', ec.export({ format: 'der', type: 'pkcs8' }), { name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign']);
importKey('subtle importKey pkcs8 rsa', 'pkcs8', rsa.export({ format: 'der', type: 'pkcs8' }), { name: 'RSASSA-PKCS1-v1_5', hash: 'SHA-256' }, true, ['sign']);
importKey('subtle importKey spki', 'spki', ecPub.export({ format: 'der', type: 'spki' }), { name: 'ECDSA', namedCurve: 'P-256' }, true, ['verify']);
importKey('subtle importKey jwk', 'jwk', ec.export({ format: 'jwk' }), { name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign']);
process.on('beforeExit', function settle() {
  process.removeListener('beforeExit', settle);
  for (const [label, p] of imports) {
    p.then((k) => print(label, 'resolved', k.type), (e) => print(label, 'rejected', describe(e), '| cause', e.cause && describe(e.cause)));
  }
});
run('randomInt', () => crypto.randomInt(10) >= 0);
run('randomInt again', () => crypto.randomInt(10) >= 0);
run('randomUUID', () => crypto.randomUUID().length);
run('randomUUID again', () => crypto.randomUUID().length);
run('randomUUID uncached', () => crypto.randomUUID({ disableEntropyCache: true }).length);
run('generatePrimeSync', () => crypto.generatePrimeSync(8).byteLength);
run('generatePrimeSync bits too small', () => crypto.generatePrimeSync(1));
run('generatePrime async', () => crypto.generatePrime(8, () => {}));
run('checkPrimeSync', () => crypto.checkPrimeSync(7n));
run('checkPrime async', () => crypto.checkPrime(7n, () => {}));
run('diffieHellman', () => crypto.diffieHellman({ privateKey: ec, publicKey: ecPub }));
run('getFips', () => crypto.getFips());
run('getCiphers', () => crypto.getCiphers());
run('getCiphers again', () => crypto.getCiphers());
run('getHashes', () => crypto.getHashes());
run('getCurves', () => crypto.getCurves());
run('getCipherInfo', () => crypto.getCipherInfo('aes-128-cbc').name);
run('timingSafeEqual', () => crypto.timingSafeEqual(Buffer.alloc(1), Buffer.alloc(1)));
run('x509 new', () => new crypto.X509Certificate(cert).subject);
run('x509 garbage', () => new crypto.X509Certificate('garbage'));
run('x509 subject', () => x509.subject);
run('x509 subject cached', () => x509.subject);
run('x509 fingerprint', () => x509.fingerprint);
run('x509 toString', () => x509.toString());
run('x509 publicKey', () => x509.publicKey.type);
run('x509 checkHost', () => x509.checkHost('x'));
run('x509 validToDate', () => x509.validToDate instanceof Date);
run('x509 toLegacyObject', () => typeof x509.toLegacyObject());
run('tls getCiphers', () => tls.getCiphers());
run('tls getCiphers again', () => tls.getCiphers());
run('tls createSecureContext', () => typeof tls.createSecureContext({ key: probeKey, cert }));
run('tls createSecureContext bad ciphers', () => tls.createSecureContext({ ciphers: 'nope' }));
