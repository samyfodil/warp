// node gen.js: writes the key fixtures the crypto cases use (the keys are random, so they are made
// once and kept), and vectors.json: signatures and ciphertexts node made with them whose schemes are
// randomized (ECDSA, RSA-PSS, RSA-OAEP), which the cases check warp verifies and decrypts.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const out = (name, data) => fs.writeFileSync(path.join(__dirname, name), data);
const pem = { format: 'pem' };

const rsa = crypto.generateKeyPairSync('rsa', { modulusLength: 2048 });
out('rsa.pem', rsa.privateKey.export({ ...pem, type: 'pkcs8' }));
out('rsa-pkcs1.pem', rsa.privateKey.export({ ...pem, type: 'pkcs1' }));
out('rsa-pub.pem', rsa.publicKey.export({ ...pem, type: 'spki' }));
for (const [name, curve] of [['p256', 'P-256'], ['p384', 'P-384'], ['p521', 'P-521']]) {
  const ec = crypto.generateKeyPairSync('ec', { namedCurve: curve });
  out(`${name}.pem`, ec.privateKey.export({ ...pem, type: 'pkcs8' }));
  out(`${name}-sec1.pem`, ec.privateKey.export({ ...pem, type: 'sec1' }));
}
for (const t of ['ed25519', 'x25519', 'ed448', 'x448']) {
  const k = crypto.generateKeyPairSync(t);
  out(`${t}.pem`, k.privateKey.export({ ...pem, type: 'pkcs8' }));
}
// The smallest RSA key OpenSSL takes, which the longer digests' signatures do not fit.
out('rsa512.pem', crypto.generateKeyPairSync('rsa', { modulusLength: 512 }).privateKey.export({ ...pem, type: 'pkcs8' }));

const key = (n) => crypto.createPrivateKey(fs.readFileSync(path.join(__dirname, n)));
const msg = Buffer.from('the quick brown fox');
const v = {
  ecdsaP256: crypto.sign('sha256', msg, key('p256.pem')).toString('hex'),
  ecdsaP384P1363: crypto.sign('sha384', msg, { key: key('p384.pem'), dsaEncoding: 'ieee-p1363' }).toString('hex'),
  ecdsaP521: crypto.sign('sha512', msg, key('p521.pem')).toString('hex'),
  pss: crypto.sign('sha256', msg, { key: key('rsa.pem'), padding: crypto.constants.RSA_PKCS1_PSS_PADDING }).toString('hex'),
  pssDigestSalt: crypto.sign('sha256', msg, {
    key: key('rsa.pem'), padding: crypto.constants.RSA_PKCS1_PSS_PADDING,
    saltLength: crypto.constants.RSA_PSS_SALTLEN_DIGEST,
  }).toString('hex'),
  oaep: crypto.publicEncrypt(key('rsa.pem'), msg).toString('hex'),
  oaep256: crypto.publicEncrypt({ key: key('rsa.pem'), oaepHash: 'sha256', oaepLabel: Buffer.from('label') }, msg).toString('hex'),
};
out('vectors.json', JSON.stringify(v, null, 2) + '\n');
