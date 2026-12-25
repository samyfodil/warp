// Key objects, key pairs, signatures and RSA encryption, over the fixed keys in keys/ (made by
// keys/gen.js). Deterministic results (exports, RSA PKCS#1 and Ed25519 signatures, raw RSA) are
// compared with node's; randomized ones are verified, and node's own (keys/vectors.json) verified
// and decrypted.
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
const read = (n) => fs.readFileSync(path.join(__dirname, 'keys', n));
const vectors = JSON.parse(read('vectors.json'));
const details = (k) => JSON.stringify(k.asymmetricKeyDetails, (_, v) => (typeof v === 'bigint' ? `${v}n` : v));
const msg = Buffer.from('the quick brown fox');

const files = ['rsa.pem', 'rsa-pkcs1.pem', 'rsa512.pem', 'p256.pem', 'p256-sec1.pem', 'p384.pem', 'p521-sec1.pem', 'ed25519.pem', 'x25519.pem',
  'ed448.pem', 'x448.pem'];
const priv = {};
for (const f of files) {
  const k = crypto.createPrivateKey(read(f));
  priv[f] = k;
  const pub = crypto.createPublicKey(k);
  print('key', f, k.type, k.asymmetricKeyType, details(k), pub.type, pub.asymmetricKeyType, Object.prototype.toString.call(k),
    k instanceof crypto.KeyObject, k.symmetricKeySize);
  print('  spki', pub.export({ type: 'spki', format: 'pem' }).split('\n').slice(1, -2).join(''));
  print('  spki der', pub.export({ type: 'spki', format: 'der' }).toString('base64'));
  print('  pkcs8', k.export({ type: 'pkcs8', format: 'der' }).toString('base64'));
  print('  jwk', JSON.stringify(k.export({ format: 'jwk' })), JSON.stringify(pub.export({ format: 'jwk' })));
  if (k.asymmetricKeyType === 'rsa') {
    print('  pkcs1', k.export({ type: 'pkcs1', format: 'pem' }).length, pub.export({ type: 'pkcs1', format: 'der' }).toString('base64'));
  }
  if (k.asymmetricKeyType === 'ec') print('  sec1', k.export({ type: 'sec1', format: 'der' }).toString('base64'));
  // Every export reads back as the same key.
  const again = [
    crypto.createPrivateKey(k.export({ type: 'pkcs8', format: 'pem' })),
    crypto.createPrivateKey({ key: k.export({ type: 'pkcs8', format: 'der' }), format: 'der', type: 'pkcs8' }),
    crypto.createPrivateKey({ key: k.export({ format: 'jwk' }), format: 'jwk' }),
    crypto.createPublicKey({ key: pub.export({ format: 'jwk' }), format: 'jwk' }),
    crypto.createPublicKey({ key: pub.export({ type: 'spki', format: 'der' }), format: 'der', type: 'spki' }),
    crypto.createPublicKey(k.export({ type: 'pkcs8', format: 'pem' })),
  ];
  print('  round trip', again.map((a, i) => a.equals(i < 3 ? k : pub)).join(','), k.equals(pub), pub.equals(crypto.createPublicKey(read(f))));
}
print('equal files', priv['rsa.pem'].equals(priv['rsa-pkcs1.pem']), priv['p256.pem'].equals(priv['p256-sec1.pem']),
  priv['p256.pem'].equals(priv['p384.pem']));
print('public from spki', crypto.createPublicKey(read('rsa-pub.pem')).equals(crypto.createPublicKey(priv['rsa.pem'])));

const secret = crypto.createSecretKey(Buffer.from('0123456789abcdef'));
print('secret', secret.type, secret.symmetricKeySize, secret.asymmetricKeyType, secret.export().toString(),
  JSON.stringify(secret.export({ format: 'jwk' })), secret.equals(crypto.createSecretKey('0123456789abcdef', 'utf8')),
  secret.equals(crypto.createSecretKey(Buffer.from('0123456789abcdeF'))), secret.equals(priv['rsa.pem']));
print('secret key from ArrayBuffer', crypto.createSecretKey(new Uint8Array([1, 2]).buffer).export().toString('hex'));

// Deterministic signatures: RSA PKCS#1 v1.5 and Ed25519 are node's byte for byte.
for (const alg of ['sha256', 'sha1', 'sha512', 'RSA-SHA384', 'sha3-256', undefined]) {
  const sig = crypto.sign(alg, msg, priv['rsa.pem']);
  print('rsa sign', alg, sig.toString('base64').slice(0, 48), crypto.verify(alg, msg, crypto.createPublicKey(priv['rsa.pem']), sig));
}
const edSig = crypto.sign(null, msg, priv['ed25519.pem']);
print('ed25519 sign', edSig.toString('hex'), crypto.verify(null, msg, crypto.createPublicKey(priv['ed25519.pem']), edSig),
  crypto.verify(undefined, Buffer.from('other'), priv['ed25519.pem'], edSig));
const s = crypto.createSign('SHA256');
s.update('the quick ');
s.update(Buffer.from('brown fox'));
const streamSig = s.sign(priv['rsa.pem'], 'base64');
print('createSign', streamSig === crypto.sign('sha256', msg, priv['rsa.pem']).toString('base64'));
const v = crypto.createVerify('RSA-SHA256');
v.update('the quick brown fox');
print('createVerify', v.verify(read('rsa-pub.pem'), streamSig, 'base64'),
  crypto.createVerify('sha256').update('nope').verify(read('rsa-pub.pem'), streamSig, 'base64'));
print('sign with PEM and objects', crypto.sign('sha256', msg, read('rsa.pem')).equals(crypto.sign('sha256', msg, { key: read('rsa.pem') })),
  crypto.sign('sha256', msg, { key: read('rsa.pem').toString(), format: 'pem' }).length);

// Randomized signatures: ours verify, and node's verify.
const p256pub = crypto.createPublicKey(priv['p256.pem']);
const ecSig = crypto.sign('sha256', msg, priv['p256.pem']);
print('ecdsa', ecSig[0] === 0x30, crypto.verify('sha256', msg, p256pub, ecSig), crypto.verify('sha256', Buffer.from('x'), p256pub, ecSig),
  crypto.verify('sha256', msg, p256pub, Buffer.from(vectors.ecdsaP256, 'hex')));
const p1363 = crypto.sign('sha384', msg, { key: priv['p384.pem'], dsaEncoding: 'ieee-p1363' });
print('ecdsa p1363', p1363.length, crypto.verify('sha384', msg, { key: priv['p384.pem'], dsaEncoding: 'ieee-p1363' }, p1363),
  crypto.verify('sha384', msg, { key: crypto.createPublicKey(priv['p384.pem']), dsaEncoding: 'ieee-p1363' }, Buffer.from(vectors.ecdsaP384P1363, 'hex')),
  crypto.verify('sha384', msg, priv['p384.pem'], p1363));
print('ecdsa p521', crypto.verify('sha512', msg, priv['p521-sec1.pem'], Buffer.from(vectors.ecdsaP521, 'hex')));
const PSS = crypto.constants.RSA_PKCS1_PSS_PADDING;
const pssSig = crypto.sign('sha256', msg, { key: priv['rsa.pem'], padding: PSS });
print('pss', pssSig.length, crypto.verify('sha256', msg, { key: read('rsa-pub.pem'), padding: PSS }, pssSig),
  crypto.verify('sha256', msg, { key: read('rsa-pub.pem'), padding: PSS }, Buffer.from(vectors.pss, 'hex')),
  crypto.verify('sha256', msg, { key: read('rsa-pub.pem'), padding: PSS, saltLength: 32 }, Buffer.from(vectors.pssDigestSalt, 'hex')),
  crypto.verify('sha256', msg, read('rsa-pub.pem'), pssSig));

show('sign no key', () => crypto.sign('sha256', msg));
show('sign public key', () => crypto.sign('sha256', msg, read('rsa-pub.pem')));
show('sign bad digest', () => crypto.sign('nope', msg, priv['rsa.pem']));
show('createSign bad digest', () => crypto.createSign('nope'));
show('ed25519 with digest', () => crypto.sign('sha256', msg, priv['ed25519.pem']));
show('dsaEncoding', () => crypto.sign('sha256', msg, { key: priv['p256.pem'], dsaEncoding: 'x' }));
show('padding type', () => crypto.sign('sha256', msg, { key: priv['rsa.pem'], padding: 'x' }));
show('verify signature type', () => crypto.verify('sha256', msg, priv['rsa.pem'], 'sig'));
show('x25519 sign', () => crypto.sign(null, msg, priv['x25519.pem']));

// RSA encryption: OAEP is randomized (ours and node's decrypt); PKCS#1 type 1 and no padding are not.
const rsaPub = crypto.createPublicKey(priv['rsa.pem']);
const oaep = crypto.publicEncrypt(rsaPub, msg);
print('oaep', oaep.length, crypto.privateDecrypt(priv['rsa.pem'], oaep).toString(),
  crypto.privateDecrypt(priv['rsa.pem'], Buffer.from(vectors.oaep, 'hex')).toString(),
  crypto.privateDecrypt({ key: priv['rsa.pem'], oaepHash: 'sha256', oaepLabel: Buffer.from('label') }, Buffer.from(vectors.oaep256, 'hex')).toString());
const pkcs1 = crypto.publicEncrypt({ key: rsaPub, padding: crypto.constants.RSA_PKCS1_PADDING }, msg);
print('pkcs1 encrypt', pkcs1.length);
const pe = crypto.privateEncrypt(priv['rsa.pem'], msg);
print('privateEncrypt', pe.toString('base64').slice(0, 40), crypto.publicDecrypt(rsaPub, pe).toString(),
  crypto.publicDecrypt(read('rsa.pem'), pe).toString());
const raw = Buffer.alloc(256, 0);
raw[255] = 42;
print('no padding', crypto.privateDecrypt({ key: priv['rsa.pem'], padding: crypto.constants.RSA_NO_PADDING },
  crypto.publicEncrypt({ key: rsaPub, padding: crypto.constants.RSA_NO_PADDING }, raw)).equals(raw));
show('pkcs1 decrypt', () => crypto.privateDecrypt({ key: priv['rsa.pem'], padding: crypto.constants.RSA_PKCS1_PADDING }, pkcs1));
show('oaep garbage', () => crypto.privateDecrypt(priv['rsa.pem'], Buffer.alloc(256, 1)));
show('encrypt too long', () => crypto.publicEncrypt(rsaPub, Buffer.alloc(300)));
show('ec encrypt', () => crypto.publicEncrypt(priv['p256.pem'], msg));

// Parsing and export errors.
show('garbage PEM', () => crypto.createPrivateKey('garbage'));
show('public as private', () => crypto.createPrivateKey(read('rsa-pub.pem')));
show('key type', () => crypto.createPrivateKey(5));
show('der without type', () => crypto.createPrivateKey({ key: Buffer.alloc(4), format: 'der' }));
show('bad format', () => crypto.createPrivateKey({ key: read('rsa.pem'), format: 'xyz' }));
show('bad jwk', () => crypto.createPrivateKey({ key: { kty: 'RSA', n: 'AQAB', e: 'AQAB' }, format: 'jwk' }));
show('jwk kty', () => crypto.createPublicKey({ key: { kty: 'nope' }, format: 'jwk' }));
show('export pkcs1 of ec', () => priv['p256.pem'].export({ type: 'pkcs1', format: 'pem' }));
show('export sec1 of rsa', () => priv['rsa.pem'].export({ type: 'sec1', format: 'pem' }));
show('export spki of private', () => priv['rsa.pem'].export({ type: 'spki', format: 'pem' }));
show('export pkcs8 of public', () => rsaPub.export({ type: 'pkcs8', format: 'pem' }));
show('export no type', () => rsaPub.export({ format: 'pem' }));
show('export options', () => rsaPub.export());
show('secret export format', () => secret.export({ format: 'pem' }));
show('equals type', () => secret.equals('x'));
show('create private from KeyObject', () => crypto.createPrivateKey(priv['rsa.pem']));
show('create public from secret', () => crypto.createPublicKey(secret));

// Key pairs: the keys are random, their shapes are not.
for (const [type, opts] of [['rsa', { modulusLength: 1024 }], ['ec', { namedCurve: 'P-256' }], ['ec', { namedCurve: 'secp384r1' }],
  ['ed25519', undefined], ['x25519', {}], ['ed448', {}], ['x448', undefined]]) {
  const { publicKey, privateKey } = crypto.generateKeyPairSync(type, opts);
  print('generateKeyPairSync', type, publicKey.type, privateKey.type, privateKey.asymmetricKeyType, details(privateKey),
    crypto.createPublicKey(privateKey).equals(publicKey));
}
const encoded = crypto.generateKeyPairSync('ec', {
  namedCurve: 'P-256',
  publicKeyEncoding: { type: 'spki', format: 'pem' },
  privateKeyEncoding: { type: 'sec1', format: 'der' },
});
print('encoded pair', encoded.publicKey.split('\n')[0], Buffer.isBuffer(encoded.privateKey),
  crypto.createPrivateKey({ key: encoded.privateKey, format: 'der', type: 'sec1' }).asymmetricKeyType);
show('keygen type', () => crypto.generateKeyPairSync('nope'));
show('keygen modulus', () => crypto.generateKeyPairSync('rsa', {}));
show('keygen curve', () => crypto.generateKeyPairSync('ec', { namedCurve: 'nope' }));
show('keygen encoding', () => crypto.generateKeyPairSync('ed25519', { publicKeyEncoding: 'pem' }));
show('keygen encoding type', () => crypto.generateKeyPairSync('ed25519', { privateKeyEncoding: { format: 'pem', type: 'pkcs1' } }));
const hmacKey = crypto.generateKeySync('hmac', { length: 64 });
print('generateKeySync', hmacKey.type, hmacKey.symmetricKeySize, crypto.generateKeySync('aes', { length: 256 }).symmetricKeySize);
show('generateKeySync aes length', () => crypto.generateKeySync('aes', { length: 100 }));

const steps = [
  (next) => crypto.generateKeyPair('ec', { namedCurve: 'P-384' }, (err, pub, pk) => {
    print('generateKeyPair', err, pub.type, pk.asymmetricKeyType, details(pk)); next();
  }),
  (next) => crypto.generateKeyPair('ed25519', { privateKeyEncoding: { type: 'pkcs8', format: 'pem' } }, (err, pub, pk) => {
    print('generateKeyPair encoded', err, pub.type, pk.split('\n')[0]); next();
  }),
  (next) => crypto.sign('sha256', msg, priv['rsa.pem'], (err, sig) => {
    print('sign async', err, sig.equals(crypto.sign('sha256', msg, priv['rsa.pem']))); next();
  }),
  (next) => crypto.verify('sha256', msg, rsaPub, crypto.sign('sha256', msg, priv['rsa.pem']), (err, ok) => {
    print('verify async', err, ok); next();
  }),
  (next) => crypto.generateKey('hmac', { length: 128 }, (err, k) => { print('generateKey', err, k.symmetricKeySize); next(); }),
];
const run = () => { const st = steps.shift(); if (st) st(run); else print('done'); };
run();
