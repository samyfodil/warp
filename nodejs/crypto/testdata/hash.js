// Hashes and HMAC: every digest, the input and output encodings, copy(), SHAKE lengths, hash(),
// and node's errors.
const crypto = require('crypto');
const show = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'throws', e.name, e.code, e.message);
  }
};

const algorithms = ['md5', 'sha1', 'sha224', 'sha256', 'sha384', 'sha512', 'sha512-224', 'sha512-256',
  'sha3-224', 'sha3-256', 'sha3-384', 'sha3-512', 'shake128', 'shake256', 'RSA-SHA256', 'SHA256', 'sha-256',
  'sha1WithRSAEncryption', 'id-rsassa-pkcs1-v1_5-with-sha3-256'];
const inputs = ['', 'abc', 'The quick brown fox jumps over the lazy dog', 'é漢字🚀', 'x'.repeat(1000)];
for (const a of algorithms) {
  print(a, inputs.map((i) => crypto.createHash(a).update(i).digest('hex')).join(' '));
}

const h = crypto.createHash('sha256');
h.update('ab');
h.update(Buffer.from('cd'));
h.update('6566', 'hex');
h.update('Z2g=', 'base64');
h.update(new Uint16Array([0x6a69]));
h.update(new DataView(new Uint8Array([0x6b]).buffer));
h.update('lm', 'utf16le');
h.update('nópq', 'latin1');
print('chained', h.digest('hex'));
for (const enc of ['hex', 'base64', 'base64url', 'latin1', 'binary', 'utf16le', 'ucs2', 'buffer', undefined, 'nope']) {
  const d = crypto.createHash('md5').update('abc').digest(enc);
  print('digest', enc, Buffer.isBuffer(d) ? `Buffer(${d.toString('hex')})` : JSON.stringify(d));
}

const base = crypto.createHash('sha512').update('shared prefix ');
const c1 = base.copy();
const c2 = base.copy();
c1.update('one');
c2.update('two');
print('copy', c1.digest('hex').slice(0, 32), c2.digest('hex').slice(0, 32), base.digest('hex').slice(0, 32));
const s = crypto.createHash('shake256', { outputLength: 10 }).update('abc');
print('shake', s.copy().digest('hex'), s.copy({ outputLength: 40 }).digest('hex'), s.digest('hex'));
print('shake128 zero', crypto.createHash('shake128', { outputLength: 0 }).update('x').digest('hex'));
print('sha256 same length', crypto.createHash('sha256', { outputLength: 32 }).update('x').digest('hex'));
show('sha256 other length', () => crypto.createHash('sha256', { outputLength: 16 }));
show('outputLength type', () => crypto.createHash('shake128', { outputLength: 'x' }));

print('hash()', crypto.hash('sha1', 'abc'), crypto.hash('md5', 'abc', 'base64'),
  crypto.hash('sha256', Buffer.from('abc'), 'buffer').toString('hex'));
show('hash() encoding', () => crypto.hash('sha1', 'abc', 'nope'));
show('hash() input', () => crypto.hash('sha1', 5));

show('unknown', () => crypto.createHash('nope'));
show('not a string', () => crypto.createHash(5));
show('update type', () => crypto.createHash('sha1').update(5));
show('odd hex', () => crypto.createHash('sha1').update('abc', 'hex'));
show('digest twice', () => { const x = crypto.createHash('sha1'); x.digest(); return x.digest(); });
show('update after digest', () => { const x = crypto.createHash('sha1'); x.digest(); return x.update('a'); });
show('copy after digest', () => { const x = crypto.createHash('sha1'); x.digest(); return x.copy(); });
print('Hash without new', crypto.Hash('md5').update('a').digest('hex'), crypto.createHash('md5') instanceof crypto.Hash);
print('hashes', ['md5', 'sha1', 'sha256', 'sha512', 'sha3-256', 'shake256', 'RSA-SHA256'].every((n) => crypto.getHashes().includes(n)),
  crypto.getHashes().every((n) => { try { crypto.createHash(n); return true; } catch { return false; } }));

// HMAC
const keys = ['key', Buffer.from('0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b', 'hex'), 'k'.repeat(200), '',
  new Uint8Array([1, 2, 3]).buffer, crypto.createSecretKey(Buffer.from('secret'))];
for (const a of ['md5', 'sha1', 'sha256', 'sha384', 'sha512', 'sha3-256', 'sha512-256']) {
  print('hmac', a, keys.map((k) => crypto.createHmac(a, k).update('Hi There').digest('hex')).join(' '));
}
print('hmac key encoding', crypto.createHmac('sha256', '6b6579', { encoding: 'hex' }).update('x').digest('base64'));
const mac = crypto.createHmac('sha1', 'k').update('a');
print('hmac digest twice', mac.digest('hex'), JSON.stringify(mac.digest('hex')), mac.digest().length);
show('hmac unknown', () => crypto.createHmac('nope', 'k'));
show('hmac shake', () => crypto.createHmac('shake128', 'k'));
show('hmac no key', () => crypto.createHmac('sha1'));
show('hmac key type', () => crypto.createHmac('sha1', 5));
show('hmac public key', () => crypto.createHmac('sha1', crypto.createPublicKey(require('fs').readFileSync(__dirname + '/keys/rsa-pub.pem'))));
