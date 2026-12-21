// Every digest node lists, by every name it lists, in each operation that takes one: Hash, Hmac,
// PBKDF2, HKDF, RSA signatures (PKCS#1 v1.5 with what it puts before the digest, PSS with no salt,
// X9.31), ECDSA, the Sign and Verify streams, and RSA-OAEP. legacy.js has the legacy provider's.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const show = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'throws', e.name, e.code, e.message);
  }
};
const key = (n) => crypto.createPrivateKey(fs.readFileSync(path.join(__dirname, 'keys', n)));
const rsa = key('rsa.pem');
const rsaPub = crypto.createPublicKey(rsa);
const ec = key('p256.pem');
const ecPub = crypto.createPublicKey(ec);
const msg = Buffer.from('the quick brown fox');
const h = (b) => crypto.createHash('sha256').update(b).digest('hex').slice(0, 16);
const hex = (b) => Buffer.from(b).toString('hex');

print('hashes', crypto.getHashes().join());
for (const d of crypto.getHashes()) {
  show(`hash ${d}`, () => {
    const x = crypto.createHash(d).update(msg);
    return [x.copy().digest('hex'), crypto.hash(d, msg), crypto.createHash(d).digest('hex').slice(0, 16)].join(' ');
  });
  show(`hmac ${d}`, () => crypto.createHmac(d, 'key').update(msg).digest('hex'));
  show(`pbkdf2 ${d}`, () => hex(crypto.pbkdf2Sync('password', 'salt', 2, 24, d)));
  show(`hkdf ${d}`, () => hex(crypto.hkdfSync(d, 'ikm', 'salt', 'info', 24)));
  show(`rsa ${d}`, () => {
    const s = crypto.sign(d, msg, rsa);
    const em = crypto.publicDecrypt({ key: rsaPub, padding: crypto.constants.RSA_PKCS1_PADDING }, s);
    return [h(s), em.toString('hex').slice(0, 40), crypto.verify(d, msg, rsaPub, s), crypto.verify(d, Buffer.from('x'), rsaPub, s)].join(' ');
  });
  show(`pss ${d}`, () => {
    const s = crypto.sign(d, msg, { key: rsa, padding: crypto.constants.RSA_PKCS1_PSS_PADDING, saltLength: 0 });
    return h(s) + ' ' + crypto.verify(d, msg, { key: rsaPub, padding: crypto.constants.RSA_PKCS1_PSS_PADDING, saltLength: 0 }, s);
  });
  show(`x931 ${d}`, () => {
    const s = crypto.sign(d, msg, { key: rsa, padding: crypto.constants.RSA_X931_PADDING });
    return h(s) + ' ' + crypto.verify(d, msg, { key: rsaPub, padding: crypto.constants.RSA_X931_PADDING }, s);
  });
  show(`ecdsa ${d}`, () => crypto.verify(d, msg, ecPub, crypto.sign(d, msg, ec)));
  show(`stream ${d}`, () => {
    const s = crypto.createSign(d).update(msg).sign(rsa);
    return h(s) + ' ' + crypto.createVerify(d).update(msg).verify(rsaPub, s);
  });
  show(`stream ecdsa ${d}`, () => crypto.createVerify(d).update(msg).verify(ecPub, crypto.createSign(d).update(msg).sign(ec)));
  show(`oaep ${d}`, () => {
    const c = crypto.publicEncrypt({ key: rsaPub, oaepHash: d, oaepLabel: Buffer.from('label') }, msg);
    return crypto.privateDecrypt({ key: rsa, oaepHash: d, oaepLabel: Buffer.from('label') }, c).toString();
  });
}

// Names node does not list, and the legacy provider's digests without it.
for (const d of ['nope', 'SHA-256', 'sha2-256', 'SHA512/256', 'RIPEMD-160', 'shake-128', 'md4', 'mdc2', 'whirlpool']) {
  show(`unlisted hash ${d}`, () => crypto.createHash(d).update(msg).digest('hex').slice(0, 16));
  show(`unlisted hmac ${d}`, () => crypto.createHmac(d, 'k').update(msg).digest('hex').slice(0, 16));
  show(`unlisted pbkdf2 ${d}`, () => hex(crypto.pbkdf2Sync('p', 's', 1, 8, d)));
  show(`unlisted hkdf ${d}`, () => hex(crypto.hkdfSync(d, 'a', 'b', 'c', 8)));
  show(`unlisted sign ${d}`, () => h(crypto.sign(d, msg, rsa)));
  show(`unlisted verify ${d}`, () => crypto.verify(d, msg, rsaPub, Buffer.alloc(256)));
  show(`unlisted Sign ${d}`, () => h(crypto.createSign(d).update(msg).sign(rsa)));
  show(`unlisted oaep ${d}`, () => crypto.publicEncrypt({ key: rsaPub, oaepHash: d }, msg).length);
}
