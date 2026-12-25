// Under --openssl-legacy-provider (gen.js run so): the legacy provider's digests (MD4, MDC-2,
// Whirlpool) are listed, and Hash, Hmac, PBKDF2, HKDF, signatures and RSA-OAEP take them.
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
const msg = Buffer.from('the quick brown fox');
const h = (b) => crypto.createHash('sha256').update(b).digest('hex').slice(0, 16);
const hex = (b) => Buffer.from(b).toString('hex');
const { RSA_PKCS1_PSS_PADDING: PSS, RSA_X931_PADDING: X931 } = crypto.constants;

print('hashes', crypto.getHashes().join());
for (const d of ['md4', 'RSA-MD4', 'md4WithRSAEncryption', 'MD4', 'mdc2', 'RSA-MDC2', 'mdc2WithRSA', 'whirlpool', 'WHIRLPOOL']) {
  show(`hash ${d}`, () => {
    const x = crypto.createHash(d).update(msg);
    return [x.copy().update('more').digest('hex'), x.digest('hex'), crypto.hash(d, '')].join(' ');
  });
  show(`hmac ${d}`, () => crypto.createHmac(d, 'key').update(msg).digest('hex'));
  show(`pbkdf2 ${d}`, () => hex(crypto.pbkdf2Sync('password', 'salt', 2, 24, d)));
  show(`hkdf ${d}`, () => hex(crypto.hkdfSync(d, 'ikm', 'salt', 'info', 24)));
  show(`rsa ${d}`, () => {
    const s = crypto.sign(d, msg, rsa);
    const em = crypto.publicDecrypt({ key: rsaPub, padding: crypto.constants.RSA_PKCS1_PADDING }, s);
    return [h(s), em.toString('hex'), crypto.verify(d, msg, rsaPub, s)].join(' ');
  });
  show(`pss ${d}`, () => h(crypto.sign(d, msg, { key: rsa, padding: PSS, saltLength: 0 })));
  show(`pss verify ${d}`, () => crypto.verify(d, msg, { key: rsaPub, padding: PSS }, Buffer.alloc(256, 1)));
  show(`x931 ${d}`, () => h(crypto.sign(d, msg, { key: rsa, padding: X931 })));
  show(`ecdsa ${d}`, () => crypto.verify(d, msg, crypto.createPublicKey(ec), crypto.sign(d, msg, ec)));
  show(`stream ${d}`, () => {
    const s = crypto.createSign(d).update(msg).sign(rsa);
    return h(s) + ' ' + crypto.createVerify(d).update(msg).verify(rsaPub, s);
  });
  show(`oaep ${d}`, () => crypto.privateDecrypt({ key: rsa, oaepHash: d }, crypto.publicEncrypt({ key: rsaPub, oaepHash: d }, msg)).toString());
}
