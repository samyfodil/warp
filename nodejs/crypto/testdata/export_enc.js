// Exporting private keys encrypted, as node does through OpenSSL: PKCS#8 under PBES2 (an
// EncryptedPrivateKeyInfo, PEM or DER) and PKCS#1 or SEC1 PEM under a DEK-Info header, with each
// cipher, odd names and passphrases, and generateKeyPair's privateKeyEncoding with one. The bytes are
// random, so each case prints their shape (the DER's tags, OIDs and small integers, an octet
// string's length; the PEM headers with the IV's length) and the key the passphrase decrypts, or
// the error. node crashes encrypting PKCS#8 under AES key wrap, which is left out, and under
// Triple DES key wrap when the key fills whole blocks.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const read = (n) => crypto.createPrivateKey(fs.readFileSync(path.join(__dirname, 'keys', n)));
const p256 = read('p256.pem');
const rsa = read('rsa512.pem');
const ed = read('ed25519.pem');
const describe = (e) => `${e.name} ${e.code} ${e.message} ${JSON.stringify(e.opensslErrorStack)}`;
const digest = (k) => crypto.createHash('sha256').update(crypto.createPublicKey(k).export({ format: 'der', type: 'spki' })).digest('hex').slice(0, 8);

const oid = (b) => {
  const a = [Math.floor(b[0] / 40), b[0] % 40];
  for (let i = 1, v = 0; i < b.length; i++) {
    v = v * 128 + (b[i] & 127);
    if (!(b[i] & 128)) {
      a.push(v);
      v = 0;
    }
  }
  return a.join('.');
};
const walk = (b) => {
  const out = [];
  for (let i = 0; i < b.length;) {
    const tag = b[i++];
    if ((tag & 0x1f) === 0x1f) while (b[i++] & 0x80);
    let len = b[i++];
    if (len & 0x80) {
      const n = len & 0x7f;
      len = 0;
      for (let j = 0; j < n; j++) len = len * 256 + b[i++];
    }
    const v = b.subarray(i, i + len);
    i += len;
    if (tag & 0x20) out.push(`${tag.toString(16)}[${walk(v)}]`);
    else if (tag === 6) out.push(oid(v));
    else if (tag === 2 && v.length <= 4) out.push(`i${v.readIntBE(0, v.length)}`);
    else if (tag === 5) out.push('null');
    else out.push(`${tag.toString(16)}(${v.length})`);
  }
  return out.join(' ');
};
const shape = (out) => {
  if (Buffer.isBuffer(out)) return `der ${walk(out)}`;
  const m = out.match(/^-----BEGIN ([^-]+)-----\n((?:[^\n]+: [^\n]+\n)*)\n?([^-]*)-----END /);
  if (!m) return `pem? ${JSON.stringify(out)}`;
  const headers = m[2].replace(/,([0-9A-F]+)\n/g, (_, iv) => `,<${iv.length / 2}>\n`).trim().replace(/\n/g, '; ');
  const body = Buffer.from(m[3].replace(/\n/g, ''), 'base64');
  return `${m[1]} {${headers}} ${headers ? `(${body.length})` : walk(body)}`;
};
const roundTrip = (out, type, passphrase) => {
  try {
    const k = crypto.createPrivateKey(Buffer.isBuffer(out) ? { key: out, format: 'der', type, passphrase } : { key: out, passphrase });
    return `ok ${k.asymmetricKeyType} ${digest(k)}`;
  } catch (e) {
    return describe(e);
  }
};
const show = (label, k, opts) => {
  let r;
  try {
    const out = k.export(opts);
    r = `${shape(out)} | ${roundTrip(out, opts.type, opts.passphrase)}`;
  } catch (e) {
    r = describe(e);
  }
  print(label, '|', r);
};

// Each cipher once (node finds the same EVP_CIPHER by any of its names), the legacy provider's
// among them whether it is loaded or not.
const legacy = ['bf-cbc', 'bf-cfb', 'bf-ecb', 'bf-ofb', 'cast5-cbc', 'cast5-cfb', 'cast5-ecb', 'cast5-ofb', 'des-cbc',
  'des-cfb', 'des-cfb1', 'des-cfb8', 'des-ecb', 'des-ofb', 'desx-cbc', 'idea-cbc', 'idea-cfb', 'idea-ecb', 'idea-ofb',
  'rc2-40-cbc', 'rc2-64-cbc', 'rc2-cbc', 'rc2-cfb', 'rc2-ecb', 'rc2-ofb', 'rc4', 'rc4-40', 'rc4-hmac-md5', 'seed-cbc',
  'seed-cfb', 'seed-ecb', 'seed-ofb'];
const seen = new Set();
for (const name of [...crypto.getCiphers(), ...legacy]) {
  const info = crypto.getCipherInfo(name);
  const id = info ? info.nid : name;
  if (seen.has(id)) continue;
  seen.add(id);
  if (!info || info.mode !== 'wrap') show(`pkcs8 ${name}`, p256, { format: 'pem', type: 'pkcs8', cipher: name, passphrase: 'pass' });
  show(`sec1 ${name}`, p256, { format: 'pem', type: 'sec1', cipher: name, passphrase: 'pass' });
}

for (const name of ['AES-128-CBC', 'aes128', 'des3', '2.16.840.1.101.3.4.1.2', 'nope', '']) {
  show(`pkcs8 name ${JSON.stringify(name)}`, p256, { format: 'pem', type: 'pkcs8', cipher: name, passphrase: 'pass' });
  show(`sec1 name ${JSON.stringify(name)}`, p256, { format: 'pem', type: 'sec1', cipher: name, passphrase: 'pass' });
}
for (const [label, passphrase] of [['empty', ''], ['buffer', Buffer.from('pass')], ['1023', 'p'.repeat(1023)],
  ['1024', 'p'.repeat(1024)], ['2000', 'p'.repeat(2000)], ['utf-8', 'pässwörd'], ['zero byte', 'pa\0ss']]) {
  show(`pkcs8 passphrase ${label}`, p256, { format: 'pem', type: 'pkcs8', cipher: 'aes-128-cbc', passphrase });
  show(`sec1 passphrase ${label}`, p256, { format: 'pem', type: 'sec1', cipher: 'aes-128-cbc', passphrase });
}
show('pkcs8 der', p256, { format: 'der', type: 'pkcs8', cipher: 'aes-256-cbc', passphrase: 'pass' });
show('pkcs8 der sm4', p256, { format: 'der', type: 'pkcs8', cipher: 'sm4-cbc', passphrase: 'pass' });
show('pkcs1 pem', rsa, { format: 'pem', type: 'pkcs1', cipher: 'aes-256-cbc', passphrase: 'pass' });
show('pkcs1 pem des-ede3-cbc', rsa, { format: 'pem', type: 'pkcs1', cipher: 'des-ede3-cbc', passphrase: 'pass' });
show('pkcs1 pem aes-128-ecb', rsa, { format: 'pem', type: 'pkcs1', cipher: 'aes-128-ecb', passphrase: 'pass' });
show('pkcs1 der', rsa, { format: 'der', type: 'pkcs1', cipher: 'aes-256-cbc', passphrase: 'pass' });
show('sec1 der', p256, { format: 'der', type: 'sec1', cipher: 'aes-256-cbc', passphrase: 'pass' });
show('rsa pkcs8 der', rsa, { format: 'der', type: 'pkcs8', cipher: 'aes-128-cbc', passphrase: 'pass' });
show('ed25519 pkcs8', ed, { format: 'pem', type: 'pkcs8', cipher: 'aes-256-cbc', passphrase: 'pass' });
show('ed25519 pkcs8 rc2-40-cbc', ed, { format: 'pem', type: 'pkcs8', cipher: 'rc2-40-cbc', passphrase: 'pass' });
show('pkcs8 des3-wrap', p256, { format: 'pem', type: 'pkcs8', cipher: 'des3-wrap', passphrase: 'pass' });
// OpenSSL 3.5's PKCS#8 of ed25519.pem under a key wrap and "pass" (openssl pkcs8 -topk8 -v2
// aes128-wrap): parameters node's OpenSSL crashes writing, and reads.
for (const n of ['ed25519-aes128-wrap.der', 'ed25519-id-aes128-wrap-pad.der']) {
  print('read', n, '|', roundTrip(fs.readFileSync(path.join(__dirname, 'keys', n)), 'pkcs8', 'pass'));
}

const gen = (label, type, opts, privateKeyEncoding) => {
  let r;
  try {
    const { privateKey } = crypto.generateKeyPairSync(type, { ...opts, publicKeyEncoding: { type: 'spki', format: 'pem' }, privateKeyEncoding });
    const k = crypto.createPrivateKey({ key: privateKey, format: privateKeyEncoding.format, type: privateKeyEncoding.type, passphrase: privateKeyEncoding.passphrase });
    r = `${shape(privateKey)} | ok ${k.asymmetricKeyType}`;
  } catch (e) {
    r = describe(e);
  }
  print('generate', label, '|', r);
};
gen('ec pkcs8', 'ec', { namedCurve: 'P-256' }, { type: 'pkcs8', format: 'pem', cipher: 'aes-256-cbc', passphrase: 'pass' });
gen('ec sec1', 'ec', { namedCurve: 'P-256' }, { type: 'sec1', format: 'pem', cipher: 'aes-128-cbc', passphrase: 'pass' });
gen('ec pkcs8 der', 'ec', { namedCurve: 'P-256' }, { type: 'pkcs8', format: 'der', cipher: 'camellia-128-cbc', passphrase: 'pass' });
gen('ec pkcs8 bf-cbc', 'ec', { namedCurve: 'P-256' }, { type: 'pkcs8', format: 'pem', cipher: 'bf-cbc', passphrase: 'pass' });
gen('ec sec1 bf-cbc', 'ec', { namedCurve: 'P-256' }, { type: 'sec1', format: 'pem', cipher: 'bf-cbc', passphrase: 'pass' });
gen('ec pkcs8 aes-128-gcm', 'ec', { namedCurve: 'P-256' }, { type: 'pkcs8', format: 'pem', cipher: 'aes-128-gcm', passphrase: 'pass' });
gen('ed25519 pkcs8', 'ed25519', {}, { type: 'pkcs8', format: 'pem', cipher: 'aes-128-cbc', passphrase: '' });
gen('x25519 pkcs8 nope', 'x25519', {}, { type: 'pkcs8', format: 'pem', cipher: 'nope', passphrase: 'pass' });
// One after the other: the pool may finish two jobs in either order.
crypto.generateKeyPair('ec', { namedCurve: 'P-256', privateKeyEncoding: { type: 'pkcs8', format: 'pem', cipher: 'aes-128-gcm', passphrase: 'pass' } }, (err, pub, priv) => {
  print('generate async aes-128-gcm |', err ? describe(err) : shape(priv));
  crypto.generateKeyPair('ec', { namedCurve: 'P-256', privateKeyEncoding: { type: 'pkcs8', format: 'pem', cipher: 'aes-128-cbc', passphrase: 'pass' } },
    (err, pub, priv) => print('generate async aes-128-cbc |', err ? describe(err) : shape(priv)));
});
