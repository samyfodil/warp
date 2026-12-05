// structuredClone and postMessage of the crypto module's objects: an X509Certificate, the
// KeyObjects and a CryptoKey are each copied over the same certificate or key, and a copy twice in
// one message is one object; a transfer list takes none of them.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const { format } = require('util');
const log = (...a) => print(format(...a));
const t = (n, f) => {
  try {
    log(n, f());
  } catch (e) {
    log(n, 'throws', e.name, e.code, e.message);
  }
};

const cert = new crypto.X509Certificate(fs.readFileSync(path.join(__dirname, 'keys', 'cert.pem')));
const c = structuredClone(cert);
log('x509', c.constructor.name, c instanceof crypto.X509Certificate, c !== cert, c.subject, c.serialNumber,
  c.fingerprint256 === cert.fingerprint256, c.raw.equals(cert.raw), c.publicKey.equals(cert.publicKey));
log(Object.getPrototypeOf(c) === crypto.X509Certificate.prototype, c.toString() === cert.toString());

const secret = crypto.createSecretKey(Buffer.from('abc'));
const rsa = crypto.generateKeyPairSync('rsa', { modulusLength: 1024 });
const ec = crypto.generateKeyPairSync('ec', { namedCurve: 'P-256' });
const ed = crypto.generateKeyPairSync('ed25519');
const pub = crypto.createPublicKey(fs.readFileSync(path.join(__dirname, 'keys', 'p256.pem')));
for (const k of [secret, rsa.publicKey, rsa.privateKey, ec.publicKey, ec.privateKey, ed.publicKey, ed.privateKey, pub]) {
  const k2 = structuredClone(k);
  log(k2.constructor.name, k2.type, k2.asymmetricKeyType, k2.symmetricKeySize, k2.equals(k), k2 !== k,
    Object.getPrototypeOf(k2) === Object.getPrototypeOf(k), k2 instanceof crypto.KeyObject, Object.keys(k2));
}
log(structuredClone(ec.privateKey).export({ type: 'pkcs8', format: 'pem' }) === ec.privateKey.export({ type: 'pkcs8', format: 'pem' }),
  structuredClone(secret).export().toString(), structuredClone(rsa.publicKey).asymmetricKeyDetails);
const o = structuredClone({ a: secret, b: secret, c: [cert, cert] });
log('identity', o.a === o.b, o.c[0] === o.c[1], o.a.equals(secret));
t('transfer key', () => structuredClone(secret, { transfer: [secret] }));
t('transfer cert', () => structuredClone(cert, { transfer: [cert] }));

(async () => {
  const hmac = await crypto.subtle.generateKey({ name: 'HMAC', hash: 'SHA-256' }, true, ['sign', 'verify']);
  const pair = await crypto.subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-384' }, false, ['sign', 'verify']);
  for (const k of [hmac, pair.publicKey, pair.privateKey]) {
    const k2 = structuredClone(k);
    log('cryptokey', k2.constructor.name, k2 instanceof CryptoKey, k2 !== k, k2.type, k2.extractable, k2.algorithm, k2.usages,
      k2.algorithm !== k.algorithm, k2.usages !== k.usages);
  }
  const data = Buffer.from('message');
  const sig = await crypto.subtle.sign('HMAC', structuredClone(hmac), data);
  log('hmac', await crypto.subtle.verify('HMAC', hmac, sig, data));
  const esig = await crypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-384' }, structuredClone(pair.privateKey), data);
  log('ecdsa', await crypto.subtle.verify({ name: 'ECDSA', hash: 'SHA-384' }, structuredClone(pair.publicKey), esig, data));
  t('export unextractable', () => structuredClone(pair.privateKey).extractable);

  const { port1, port2 } = new MessageChannel();
  port2.once('message', (m) => {
    log('port', m.cert.subject === cert.subject, m.key.equals(secret), m.pub.equals(ed.publicKey), m.ck.algorithm.name,
      m.ck instanceof CryptoKey, m.cert instanceof crypto.X509Certificate);
    port2.close();
  });
  port1.postMessage({ cert, key: secret, pub: ed.publicKey, ck: hmac });
})();
