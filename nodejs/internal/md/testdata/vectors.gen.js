// Writes vectors.json: node's digests (run with --openssl-legacy-provider) of messages of lengths
// around the block boundaries, byte i of each being (31 * i + 7) & 255.
const crypto = require('crypto');
const lengths = [0, 1, 3, 7, 8, 9, 31, 32, 33, 55, 56, 57, 63, 64, 65, 119, 120, 127, 128, 129, 1000, 4099];
const out = {};
for (const alg of ['md4', 'ripemd160', 'sm3', 'mdc2', 'whirlpool', 'md5-sha1', 'blake2b512', 'blake2s256']) {
  out[alg] = lengths.map((n) => {
    const m = Buffer.alloc(n).map((_, i) => (31 * i + 7) & 255);
    return [n, crypto.createHash(alg).update(m).digest('hex')];
  });
}
const lines = Object.entries(out).map(([alg, v]) => `${JSON.stringify(alg)}: [\n${v.map((e) => '  ' + JSON.stringify(e)).join(',\n')}\n]`);
require('fs').writeFileSync(__dirname + '/vectors.json', `{\n${lines.join(',\n')}\n}\n`);
