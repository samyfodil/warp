// Under --openssl-legacy-provider (gen.js run so): the legacy provider's ciphers are listed and
// fetched, through ciphersweep.js, and its names find them.
const crypto = require('crypto');
const { sweep, show, bytes } = require('./ciphersweep.js');

const names = crypto.getCiphers();
print('ciphers', names.length, names.join());
const legacy = ['bf', 'bf-cbc', 'bf-cfb', 'bf-ecb', 'bf-ofb', 'blowfish', 'cast', 'cast-cbc', 'cast5-cbc', 'cast5-cfb',
  'cast5-ecb', 'cast5-ofb', 'des', 'des-cbc', 'des-cfb', 'des-cfb1', 'des-cfb8', 'des-ecb', 'des-ofb', 'desx', 'desx-cbc',
  'idea', 'idea-cbc', 'idea-cfb', 'idea-ecb', 'idea-ofb', 'rc2', 'rc2-128', 'rc2-40', 'rc2-40-cbc', 'rc2-64', 'rc2-64-cbc',
  'rc2-cbc', 'rc2-cfb', 'rc2-ecb', 'rc2-ofb', 'rc4', 'rc4-40', 'rc4-hmac-md5', 'seed', 'seed-cbc', 'seed-cfb', 'seed-ecb',
  'seed-ofb'];
sweep(legacy);

for (const n of ['SEED-OFB128', '1.2.410.200004.1.6', 'IDEA-CFB64', 'BLOWFISH', '1.3.6.1.4.1.3029.1.2', 'RC2-128',
  '1.2.840.113549.3.4', 'CAST-CBC', 'DESX', '1.3.14.3.2.9', 'rc5-cbc']) {
  print('name', JSON.stringify(n), JSON.stringify(crypto.getCipherInfo(n)));
}
for (const [name, klen] of [['rc2-cbc', 5], ['rc2-40-cbc', 16], ['rc2-64-cbc', 3], ['bf-cbc', 60], ['cast5-cbc', 7],
  ['rc4', 3], ['rc4-40', 16], ['rc4-hmac-md5', 9], ['bf-ecb', 0], ['rc2-ecb', 0]]) {
  show(`keylen ${name} ${klen}`, () => {
    const info = crypto.getCipherInfo(name);
    const c = crypto.createCipheriv(name, bytes(klen, 1), info.ivLength ? bytes(info.ivLength, 2) : null);
    return Buffer.concat([c.update(bytes(24, 3)), c.final()]).toString('hex');
  });
}
