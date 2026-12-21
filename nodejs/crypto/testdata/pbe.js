// Decrypting encrypted private keys as node does, through OpenSSL's PBE and PEM layers: PKCS#8
// under PBES2 with each cipher node exports one with, PBES1, PKCS#12's PBEs, PBES2's PRFs and
// scrypt, SEC1 PEM with each DEK-Info cipher, and algorithm identifiers and headers OpenSSL refuses
// (keys/gen-pbe.js made keys/pbe.json). Each case prints the key or the error.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const cases = JSON.parse(fs.readFileSync(path.join(__dirname, 'keys', 'pbe.json'), 'utf8'));
const describe = (e) => `${e.name} ${e.code} ${e.message} ${JSON.stringify(e.opensslErrorStack)}`;
const digest = (k) => crypto.createHash('sha256').update(crypto.createPublicKey(k).export({ format: 'der', type: 'spki' })).digest('hex').slice(0, 8);
for (const [label, kind, data, pass = 'pass'] of cases) {
  const passphrase = pass.startsWith('hex:') ? Buffer.from(pass.slice(4), 'hex') : pass;
  const opts = kind === 'pem' ? { key: data, passphrase } : { key: Buffer.from(data, 'base64'), format: 'der', type: 'pkcs8', passphrase };
  let r;
  try {
    const k = crypto.createPrivateKey(opts);
    r = `ok ${k.asymmetricKeyType} ${digest(k)}`;
  } catch (e) {
    r = describe(e);
  }
  print(label, '|', r);
}
