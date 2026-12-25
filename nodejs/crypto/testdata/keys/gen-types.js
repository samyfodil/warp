// node gen-types.js: writes the DSA, DH and RSA-PSS keys keytypes.js reads, private keys as PKCS#8
// PEM: dsa.pem (2048-bit, 256-bit q), dsa1024.pem (160-bit q), dh.pem and dh2.pem (modp14),
// dh-prime.pem (a 512-bit prime of its own, generator 5), rsa-pss.pem (1024-bit, SHA-256 and MGF1
// SHA-256, salt 16) and rsa-pss-plain.pem (no parameters); from the openssl command, dhx.pem (an
// X9.42 key: genpkey -algorithm DHX -pkeyopt dh_rfc5114:2) and dsa-trad.pem (dsa1024.pem as a DSA
// PRIVATE KEY).
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');

const file = (name) => path.join(__dirname, name);
const write = (name, k) => fs.writeFileSync(file(name), k.privateKey.export({ format: 'pem', type: 'pkcs8' }));
write('dsa.pem', crypto.generateKeyPairSync('dsa', { modulusLength: 2048, divisorLength: 256 }));
write('dsa1024.pem', crypto.generateKeyPairSync('dsa', { modulusLength: 1024, divisorLength: 160 }));
write('dh.pem', crypto.generateKeyPairSync('dh', { group: 'modp14' }));
write('dh2.pem', crypto.generateKeyPairSync('dh', { group: 'modp14' }));
write('dh-prime.pem', crypto.generateKeyPairSync('dh', { primeLength: 512, generator: 5 }));
write('rsa-pss.pem', crypto.generateKeyPairSync('rsa-pss', { modulusLength: 1024, hashAlgorithm: 'sha256', mgf1HashAlgorithm: 'sha256', saltLength: 16 }));
write('rsa-pss-plain.pem', crypto.generateKeyPairSync('rsa-pss', { modulusLength: 1024 }));
fs.writeFileSync(file('dhx.pem'), execFileSync('openssl', ['genpkey', '-algorithm', 'DHX', '-pkeyopt', 'dh_rfc5114:2']));
fs.writeFileSync(file('dsa-trad.pem'), execFileSync('openssl', ['pkey', '-traditional', '-in', file('dsa1024.pem')], { stdio: ['ignore', 'pipe', 'ignore'] }));
