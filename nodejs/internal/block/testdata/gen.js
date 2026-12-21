// node --openssl-legacy-provider gen.js > ecb.txt: each block cipher's encryption, by node's
// OpenSSL, of four blocks under keys of each length given, one case a line: cipher, key,
// plaintext, ciphertext. The CBC ciphers, there for RC2's effective key bits, have a zero IV. The
// inputs are SHA-256 of a counter, so a run makes the same file.
const crypto = require('crypto');

let n = 0;
const bytes = (len) => {
  let out = Buffer.alloc(0);
  while (out.length < len) out = Buffer.concat([out, crypto.createHash('sha256').update(String(n++)).digest()]);
  return out.subarray(0, len);
};

const ciphers = [
  ['sm4-ecb', 16, [16]],
  ['aria-128-ecb', 16, [16]], ['aria-192-ecb', 16, [24]], ['aria-256-ecb', 16, [32]],
  ['camellia-128-ecb', 16, [16]], ['camellia-192-ecb', 16, [24]], ['camellia-256-ecb', 16, [32]],
  ['seed-ecb', 16, [16]],
  ['idea-ecb', 8, [16]],
  ['des-ecb', 8, [8]],
  ['bf-ecb', 8, [16, 0, 1, 4, 56, 57, 72, 73, 200]],
  ['cast5-ecb', 8, [16, 0, 1, 5, 10, 11, 15, 17, 32]],
  ['rc2-ecb', 8, [16, 0, 1, 5, 8, 32, 128, 129, 300]],
  ['rc2-40-cbc', 8, [5, 16]],
  ['rc2-64-cbc', 8, [8, 16]],
];
for (const [name, blockLen, keyLens] of ciphers) {
  for (const [i, keyLen] of keyLens.entries()) {
    for (let j = 0; j < (i === 0 ? 8 : 2); j++) {
      const key = bytes(keyLen);
      const plain = bytes(4 * blockLen);
      const iv = name.endsWith('-cbc') ? Buffer.alloc(blockLen) : null;
      const c = crypto.createCipheriv(name, key, iv).setAutoPadding(false);
      const out = Buffer.concat([c.update(plain), c.final()]);
      console.log([name, key.toString('hex'), plain.toString('hex'), out.toString('hex')].join('\t'));
    }
  }
}
