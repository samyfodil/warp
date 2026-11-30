// Ciphers: AES (CBC, ECB, CTR, CFB, OFB, GCM) and ChaCha20-Poly1305 with fixed keys and IVs, in one
// piece and streamed across update() calls with output encodings, padding off, AEAD tags (lengths,
// AAD, IVs other than 96 bits), round trips, and node's errors.
const crypto = require('crypto');
const show = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'throws', e.name, e.code, e.message);
  }
};
const key = (n) => Buffer.from(Array.from({ length: n }, (_, i) => (i * 7 + 3) & 0xff));
const iv16 = Buffer.from('000102030405060708090a0b0c0d0e0f', 'hex');
const plain = Buffer.from('The quick brown fox jumps over the lazy dog. ' + 'é漢字🚀'.repeat(3));

function encrypt(name, k, iv, data, opts, chunks = 1) {
  const c = crypto.createCipheriv(name, k, iv, opts);
  if (opts && opts.aad) c.setAAD(opts.aad);
  const parts = [];
  const step = Math.ceil(data.length / chunks);
  for (let i = 0; i < data.length; i += step) parts.push(c.update(data.subarray(i, i + step)));
  parts.push(c.final());
  const tag = opts && opts.aead ? c.getAuthTag() : null;
  return { ct: Buffer.concat(parts), tag, parts: parts.map((p) => p.length).join('+') };
}

function decrypt(name, k, iv, ct, opts, tag) {
  const d = crypto.createDecipheriv(name, k, iv, opts);
  if (opts && opts.aad) d.setAAD(opts.aad);
  if (tag) d.setAuthTag(tag);
  return Buffer.concat([d.update(ct), d.final()]);
}

const modes = [['aes-128-cbc', 16, iv16], ['aes-192-cbc', 24, iv16], ['aes-256-cbc', 32, iv16], ['aes-128-ecb', 16, null],
  ['aes-256-ecb', 32, Buffer.alloc(0)], ['aes-128-ctr', 16, iv16], ['aes-256-ctr', 32, iv16], ['aes-192-cfb', 24, iv16],
  ['aes-128-ofb', 16, iv16], ['aes128', 16, iv16], ['AES-256-CBC', 32, iv16]];
for (const [name, klen, iv] of modes) {
  const whole = encrypt(name, key(klen), iv, plain);
  const streamed = encrypt(name, key(klen), iv, plain, undefined, 7);
  print(name, whole.ct.toString('hex'), streamed.ct.equals(whole.ct), streamed.parts,
    decrypt(name, key(klen), iv, whole.ct).equals(plain));
}

// A counter that wraps: the CTR counter carries into the next byte.
const ctrIV = Buffer.from('00000000000000000000000000fffffe', 'hex');
print('ctr carry', encrypt('aes-128-ctr', key(16), ctrIV, Buffer.alloc(64)).ct.toString('hex'));

for (const [name, klen, iv, opts] of [
  ['aes-128-gcm', 16, Buffer.alloc(12, 1), { aead: true }],
  ['aes-256-gcm', 32, Buffer.alloc(12, 2), { aead: true, aad: Buffer.from('header') }],
  ['aes-192-gcm', 24, Buffer.alloc(16, 3), { aead: true }],
  ['aes-128-gcm', 16, Buffer.alloc(1, 4), { aead: true, aad: Buffer.from('a') }],
  ['aes-128-gcm', 16, Buffer.alloc(60, 5), { aead: true, authTagLength: 8 }],
  ['aes-256-gcm', 32, Buffer.alloc(12, 6), { aead: true, authTagLength: 13 }],
  ['aes-128-gcm', 16, Buffer.from('fffffffffffffffffffffffffffffff0', 'hex'), { aead: true }],
  ['chacha20-poly1305', 32, Buffer.alloc(12, 7), { aead: true, aad: Buffer.from('chacha'), authTagLength: 16 }],
  ['chacha20-poly1305', 32, Buffer.alloc(12, 8), { aead: true, authTagLength: 12 }],
]) {
  const whole = encrypt(name, key(klen), iv, plain, opts);
  const streamed = encrypt(name, key(klen), iv, plain, opts, 5);
  const back = decrypt(name, key(klen), iv, whole.ct, opts, whole.tag);
  print(name, iv.length, whole.ct.toString('hex'), whole.tag.toString('hex'), streamed.ct.equals(whole.ct),
    streamed.tag.equals(whole.tag), streamed.parts, back.equals(plain));
  const bad = Buffer.from(whole.tag);
  bad[0] ^= 1;
  show(`${name} bad tag`, () => decrypt(name, key(klen), iv, whole.ct, opts, bad));
  show(`${name} no tag`, () => decrypt(name, key(klen), iv, whole.ct, opts, null));
}
print('gcm empty', encrypt('aes-128-gcm', key(16), Buffer.alloc(12), Buffer.alloc(0), { aead: true }).tag.toString('hex'));

// Output encodings across update() and final(): the partial characters and base64 groups carry over.
for (const enc of ['hex', 'base64', 'base64url', 'latin1', 'utf16le']) {
  const c = crypto.createCipheriv('aes-128-ctr', key(16), iv16);
  let out = '';
  for (let i = 0; i < plain.length; i += 5) out += c.update(plain.subarray(i, i + 5), undefined, enc);
  out += c.final(enc);
  const d = crypto.createDecipheriv('aes-128-ctr', key(16), iv16);
  print('encoding', enc, out, d.update(out, enc).equals(plain));
}
const text = 'é漢字🚀 over utf-8 boundaries';
const tc = crypto.createCipheriv('aes-256-cbc', key(32), iv16);
const tct = tc.update(text, 'utf8', 'base64') + tc.final('base64');
const td = crypto.createDecipheriv('aes-256-cbc', key(32), iv16);
let dec = '';
const raw = Buffer.from(tct, 'base64');
for (let i = 0; i < raw.length; i += 3) dec += td.update(raw.subarray(i, i + 3), undefined, 'utf8');
dec += td.final('utf8');
print('utf8 across chunks', tct, dec === text);

const np = crypto.createCipheriv('aes-128-cbc', key(16), iv16).setAutoPadding(false);
print('no padding', Buffer.concat([np.update(Buffer.alloc(32, 9)), np.final()]).toString('hex'));
show('no padding partial', () => { const c = crypto.createCipheriv('aes-128-cbc', key(16), iv16); c.setAutoPadding(false); c.update(Buffer.alloc(5)); return c.final(); });
show('decrypt no padding', () => { const d = crypto.createDecipheriv('aes-128-cbc', key(16), iv16); d.setAutoPadding(false); return Buffer.concat([d.update(Buffer.alloc(16)), d.final()]).toString('hex'); });
show('bad decrypt', () => { const d = crypto.createDecipheriv('aes-128-cbc', key(16), iv16); d.update(Buffer.alloc(16)); return d.final(); });
show('wrong final block', () => { const d = crypto.createDecipheriv('aes-128-cbc', key(16), iv16); d.update(Buffer.alloc(10)); return d.final(); });
show('empty decrypt', () => crypto.createDecipheriv('aes-128-cbc', key(16), iv16).final());
show('final twice', () => { const c = crypto.createCipheriv('aes-128-ctr', key(16), iv16); c.final(); return c.final(); });
show('update after final', () => { const c = crypto.createCipheriv('aes-128-cbc', key(16), iv16); c.final(); return c.update('x'); });
show('key length', () => crypto.createCipheriv('aes-128-cbc', key(15), iv16));
show('iv length', () => crypto.createCipheriv('aes-128-cbc', key(16), Buffer.alloc(15)));
show('iv for ecb', () => crypto.createCipheriv('aes-128-ecb', key(16), iv16));
show('gcm empty iv', () => crypto.createCipheriv('aes-128-gcm', key(16), Buffer.alloc(0)));
show('chacha iv', () => crypto.createCipheriv('chacha20-poly1305', key(32), Buffer.alloc(8)));
show('unknown cipher', () => crypto.createCipheriv('aes-128-xyz', key(16), iv16));
show('tag length', () => crypto.createCipheriv('aes-128-gcm', key(16), Buffer.alloc(12), { authTagLength: 7 }));
show('tag length type', () => crypto.createCipheriv('aes-128-gcm', key(16), Buffer.alloc(12), { authTagLength: 'x' }));
show('getAuthTag early', () => crypto.createCipheriv('aes-128-gcm', key(16), Buffer.alloc(12)).getAuthTag());
show('getAuthTag cbc', () => { const c = crypto.createCipheriv('aes-128-cbc', key(16), iv16); c.final(); return c.getAuthTag(); });
show('setAuthTag length', () => crypto.createDecipheriv('aes-128-gcm', key(16), Buffer.alloc(12)).setAuthTag(Buffer.alloc(3)));
show('setAAD late', () => { const c = crypto.createCipheriv('aes-128-gcm', key(16), Buffer.alloc(12)); c.update('x'); c.final(); return c.setAAD(Buffer.from('a')); });
show('setAAD cbc', () => crypto.createCipheriv('aes-128-cbc', key(16), iv16).setAAD(Buffer.from('a')));
show('data type', () => crypto.createCipheriv('aes-128-cbc', key(16), iv16).update(5));
show('key type', () => crypto.createCipheriv('aes-128-cbc', 5, iv16));
show('output encoding', () => crypto.createCipheriv('aes-128-ctr', key(16), iv16).update('x', 'utf8', 'nope'));
print('string key and iv', crypto.createCipheriv('aes-128-cbc', '0123456789abcdef', 'fedcba9876543210').final('hex'));
print('secret key object', crypto.createCipheriv('aes-128-cbc', crypto.createSecretKey(key(16)), iv16).final('hex'));
print('Cipheriv without new', crypto.Cipheriv('aes-128-cbc', key(16), iv16) instanceof crypto.Cipheriv);
print('ciphers', ['aes-128-cbc', 'aes-256-gcm', 'aes-192-ctr', 'chacha20-poly1305', 'aes128'].every((c) => crypto.getCiphers().includes(c)));
for (const n of ['aes-128-cbc', 'aes-256-gcm', 'aes-192-ctr', 'AES-128-ECB', 'chacha20-poly1305', 'nope']) {
  print('getCipherInfo', n, JSON.stringify(crypto.getCipherInfo(n)));
}
print('getCipherInfo lengths', JSON.stringify(crypto.getCipherInfo('aes-128-cbc', { keyLength: 16 })),
  JSON.stringify(crypto.getCipherInfo('aes-128-cbc', { keyLength: 32 })), JSON.stringify(crypto.getCipherInfo('aes-128-gcm', { ivLength: 16 })));
