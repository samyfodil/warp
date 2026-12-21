// node gen-encrypted.js: writes encrypted forms of gen.js's keys, under the passphrase "pass", which
// the key parsing cases read (encrypting is randomized, so they are made once and kept).
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const read = (n) => crypto.createPrivateKey(fs.readFileSync(path.join(__dirname, n)));
const out = (name, data) => fs.writeFileSync(path.join(__dirname, name), data);
const passphrase = 'pass';
const rsa = read('rsa.pem');
const p256 = read('p256.pem');
const ed25519 = read('ed25519.pem');

out('rsa-enc.pem', rsa.export({ format: 'pem', type: 'pkcs8', cipher: 'aes-256-cbc', passphrase }));
out('rsa-pkcs1-enc.pem', rsa.export({ format: 'pem', type: 'pkcs1', cipher: 'aes-128-cbc', passphrase }));
out('p256-sec1-enc.pem', p256.export({ format: 'pem', type: 'sec1', cipher: 'des-ede3-cbc', passphrase }));
out('p256-enc.der', p256.export({ format: 'der', type: 'pkcs8', cipher: 'aes-128-cbc', passphrase }));
out('ed25519-enc.pem', ed25519.export({ format: 'pem', type: 'pkcs8', cipher: 'aes-192-cbc', passphrase }));
