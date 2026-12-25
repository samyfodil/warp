// Every cipher getCiphers lists, without the legacy provider, through ciphersweep.js; the legacy
// provider's ciphers are known (getCipherInfo) but not fetched, and the names only a provider
// knows find a cipher while that provider is loaded.
const crypto = require('crypto');
const { sweep, show, bytes } = require('./ciphersweep.js');

const names = crypto.getCiphers();
print('ciphers', names.length, names.join());
sweep(names);

for (const n of ['bf-cbc', 'BF', 'rc4', 'des-ecb', 'idea', 'seed-ofb', 'SEED-OFB128', 'rc2-40', '1.2.410.200004.1.6',
  'AES-128-GCM', '2.16.840.1.101.3.4.1.2', 'AES128-WRAP-PAD', 'SM4-OFB128', 'aes-128-cbc-cts', 'AES-128-SIV', 'null',
  '1.3.14.3.2.17', 'ChaCha20', 'aes-128-xyz', '']) {
  print('name', JSON.stringify(n), JSON.stringify(crypto.getCipherInfo(n)));
  show(' create', () => crypto.createCipheriv(n, bytes(16, 1), bytes(8, 2)) !== undefined);
  show(' info keyLength', () => JSON.stringify(crypto.getCipherInfo(n, { keyLength: 16 })));
}
for (const nid of [-1, 0, 1, 5, 91, 419, 1018, 1139, 1140, 1247, 1248, 5000]) {
  print('nid', nid, JSON.stringify(crypto.getCipherInfo(nid)));
}
show('xts duplicated', () => crypto.createCipheriv('aes-128-xts', Buffer.alloc(32, 5), bytes(16, 2)));
show('xts duplicated decrypt', () => crypto.createDecipheriv('aes-256-xts', Buffer.alloc(64, 5), bytes(16, 2)));
show('wrap iv', () => crypto.createCipheriv('id-aes128-wrap', bytes(16, 1), Buffer.alloc(8, 0xa6)).update(bytes(16, 3)).toString('hex'));
show('unwrap bad', () => {
  const d = crypto.createDecipheriv('id-aes128-wrap', bytes(16, 1), bytes(8, 2));
  return d.update(bytes(24, 3));
});
show('unwrap pad bad', () => {
  const d = crypto.createDecipheriv('id-aes128-wrap-pad', bytes(16, 1), bytes(4, 2));
  return d.update(bytes(24, 3));
});
show('ccm long message', () => {
  const c = crypto.createCipheriv('aes-128-ccm', bytes(16, 1), bytes(13, 2), { authTagLength: 16 });
  return c.update(Buffer.alloc(65536)).length;
});
show('ccm aad long', () => {
  const c = crypto.createCipheriv('aes-128-ccm', bytes(16, 1), bytes(13, 2), { authTagLength: 16 });
  return c.setAAD(bytes(5, 3), { plaintextLength: 65536 });
});
show('ccm decrypt no tag', () => {
  const d = crypto.createDecipheriv('aes-128-ccm', bytes(16, 1), bytes(12, 2), { authTagLength: 16 });
  return d.update(bytes(16, 3));
});
show('gcm tag 4 default', () => {
  const d = crypto.createDecipheriv('aes-128-gcm', bytes(16, 1), bytes(12, 2));
  return d.setAuthTag(bytes(4, 3)) !== undefined;
});
show('chacha20 counter', () => {
  const iv = Buffer.concat([Buffer.from([0xff, 0xff, 0xff, 0xff]), bytes(12, 2)]);
  const c = crypto.createCipheriv('chacha20', bytes(32, 1), iv);
  return c.update(Buffer.alloc(192)).toString('hex');
});
show('ctr wrap', () => {
  const c = crypto.createCipheriv('aes-128-ctr', bytes(16, 1), Buffer.alloc(16, 0xff));
  return c.update(Buffer.alloc(48)).toString('hex');
});
show('sm4 ctr wrap', () => {
  const c = crypto.createCipheriv('sm4-ctr', bytes(16, 1), Buffer.alloc(16, 0xff));
  return c.update(Buffer.alloc(48)).toString('hex');
});
// OBJ_nid2sn raises "unknown nid" for a NID its table leaves unused, and nothing for one outside
// it; the next error node throws reports it. A throw takes the whole queue, so each starts empty.
const badFinal = () => crypto.createDecipheriv('aes-128-cbc', bytes(16, 1), bytes(16, 2)).final();
show('drain', badFinal);
for (const nid of [118, 0, -1, 1248, 5000]) {
  crypto.getCipherInfo(nid);
  try {
    badFinal();
  } catch (e) {
    print('after nid', nid, e.code, JSON.stringify(e.opensslErrorStack));
  }
}
