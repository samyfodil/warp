// Signatures' options: RSA paddings in crypto.sign/verify (which take a padding that is not a uint32
// as the default) and in the Sign and Verify streams (which give OpenSSL the padding before the
// digest), PSS salt lengths, keys too small for a digest, EdDSA, keys that do not sign, and the
// streams' states.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const show = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'throws', e.name, e.code, e.message);
  }
};
const key = (n) => crypto.createPrivateKey(fs.readFileSync(path.join(__dirname, 'keys', n)));
const rsa = key('rsa.pem');
const rsaPub = crypto.createPublicKey(rsa);
const small = key('rsa512.pem');
const ec = key('p256.pem');
const ecPub = crypto.createPublicKey(ec);
const msg = Buffer.from('the quick brown fox');
const h = (b) => crypto.createHash('sha256').update(b).digest('hex').slice(0, 16);
const { RSA_PKCS1_PSS_PADDING: PSS, RSA_X931_PADDING: X931 } = crypto.constants;
// A PSS signature with a salt is random: its length stands for it.
const sig = (s, padding) => (padding === PSS ? `pss(${s.length})` : h(s));
const good = crypto.sign('sha256', msg, rsa);

for (const p of [undefined, 0, 1, 2, 3, 4, 5, 6, 7, -1, -5, 0x7fffffff]) {
  for (const d of ['sha256', 'sha224', 'sha3-256', 'blake2s256', 'shake256']) {
    show(`sign ${p} ${d}`, () => {
      const s = crypto.sign(d, msg, { key: rsa, padding: p });
      return sig(s, p) + ' ' + crypto.verify(d, msg, { key: rsaPub, padding: p }, s);
    });
    show(`Sign ${p} ${d}`, () => {
      const s = crypto.createSign(d).update(msg).sign({ key: rsa, padding: p });
      return sig(s, p) + ' ' + crypto.createVerify(d).update(msg).verify({ key: rsaPub, padding: p }, s);
    });
  }
  show(`verify ${p} bad`, () => crypto.verify('sha256', msg, { key: rsaPub, padding: p }, Buffer.alloc(256, 1)));
  show(`verify ${p} good`, () => crypto.verify('sha256', msg, { key: rsaPub, padding: p }, good));
  show(`Verify ${p} bad`, () => crypto.createVerify('sha256').update(msg).verify({ key: rsaPub, padding: p }, Buffer.alloc(256, 1)));
  show(`Verify ${p} good`, () => crypto.createVerify('sha256').update(msg).verify({ key: rsaPub, padding: p }, good));
  show(`ecdsa ${p}`, () => crypto.verify('sha256', msg, { key: ecPub, padding: p }, crypto.sign('sha256', msg, { key: ec, padding: p })));
}

const salts = [-3, -2, -1, 0, 20, 32, 222, 223];
for (const s of [undefined, -1, -2, -3, -4, -5, 0, 1, 32, 222, 223, 300]) {
  show(`pss salt ${s}`, () => {
    const x = crypto.sign('sha256', msg, { key: rsa, padding: PSS, saltLength: s });
    return salts.map((v) => crypto.verify('sha256', msg, { key: rsaPub, padding: PSS, saltLength: v }, x)).join() + ' ' +
      crypto.verify('sha256', msg, { key: rsaPub, padding: PSS }, x);
  });
  show(`Sign pss salt ${s}`, () => {
    const x = crypto.createSign('sha256').update(msg).sign({ key: rsa, padding: PSS, saltLength: s });
    return crypto.createVerify('sha256').update(msg).verify({ key: rsaPub, padding: PSS, saltLength: s }, x);
  });
  show(`verify pss salt ${s}`, () => crypto.verify('sha256', msg, { key: rsaPub, padding: PSS, saltLength: s }, good));
  show(`Verify pss salt ${s}`, () => crypto.createVerify('sha256').update(msg).verify({ key: rsaPub, padding: PSS, saltLength: s }, good));
  show(`pkcs1 salt ${s}`, () => h(crypto.sign('sha256', msg, { key: rsa, saltLength: s })));
}
print('pss empty salt', h(crypto.sign('sha512', msg, { key: rsa, padding: PSS, saltLength: 0 })));

for (const d of ['sha1', 'sha256', 'sha384', 'sha512', 'sha3-512', 'md5-sha1']) {
  show(`small ${d}`, () => h(crypto.sign(d, msg, small)));
  show(`small pss ${d}`, () => crypto.sign(d, msg, { key: small, padding: PSS }).length);
  show(`small pss digest ${d}`, () => crypto.sign(d, msg, { key: small, padding: PSS, saltLength: -1 }).length);
  show(`small pss empty ${d}`, () => h(crypto.sign(d, msg, { key: small, padding: PSS, saltLength: 0 })));
  show(`small x931 ${d}`, () => h(crypto.sign(d, msg, { key: small, padding: X931 })));
  show(`small Sign ${d}`, () => h(crypto.createSign(d).update(msg).sign(small)));
  show(`small verify ${d}`, () => crypto.verify(d, msg, crypto.createPublicKey(small), Buffer.alloc(64, 1)));
}

for (const t of ['ed25519', 'ed448']) {
  const k = key(`${t}.pem`);
  const pub = crypto.createPublicKey(k);
  show(`${t}`, () => {
    const s = crypto.sign(null, msg, k);
    return s.toString('hex') + ' ' + crypto.verify(null, msg, pub, s) + ' ' + crypto.verify(undefined, Buffer.from('x'), pub, s);
  });
  show(`${t} digest`, () => crypto.sign('sha256', msg, k));
  show(`${t} verify digest`, () => crypto.verify('sha512', msg, pub, Buffer.alloc(64)));
  show(`${t} Sign`, () => crypto.createSign('sha256').update(msg).sign(k));
  show(`${t} Verify`, () => crypto.createVerify('sha256').update(msg).verify(pub, Buffer.alloc(64)));
}
for (const t of ['x25519', 'x448']) {
  const k = key(`${t}.pem`);
  show(`${t} sign`, () => crypto.sign('sha256', msg, k));
  show(`${t} verify`, () => crypto.verify('sha256', msg, crypto.createPublicKey(k), Buffer.alloc(64)));
  show(`${t} Sign`, () => crypto.createSign('sha256').update(msg).sign(k));
  show(`${t} Verify`, () => crypto.createVerify('sha256').update(msg).verify(crypto.createPublicKey(k), Buffer.alloc(64)));
}

const s = crypto.createSign('sha256').update(msg);
show('Sign', () => h(s.sign(rsa)));
show('Sign again', () => s.sign(rsa));
show('Sign update after', () => s.update('x'));
const failed = crypto.createSign('sha256').update(msg);
show('Sign failing', () => failed.sign({ key: rsa, padding: 2 }));
show('Sign after failing', () => failed.sign(rsa));
const v = crypto.createVerify('sha256').update(msg);
show('Verify', () => v.verify(rsaPub, good));
show('Verify again', () => v.verify(rsaPub, good));
show('Verify update after', () => v.update('x'));
show('Verify p1363 short', () => crypto.createVerify('sha256').update(msg).verify({ key: ecPub, dsaEncoding: 'ieee-p1363' }, Buffer.alloc(63)));
show('verify p1363 short', () => crypto.verify('sha256', msg, { key: ecPub, dsaEncoding: 'ieee-p1363' }, Buffer.alloc(63)));
show('Verify p1363', () => {
  const x = crypto.createSign('sha256').update(msg).sign({ key: ec, dsaEncoding: 'ieee-p1363' });
  return x.length + ' ' + crypto.createVerify('sha256').update(msg).verify({ key: ecPub, dsaEncoding: 'ieee-p1363' }, x);
});
show('Verify short rsa', () => crypto.createVerify('sha256').update(msg).verify(rsaPub, good.subarray(1)));
show('verify short rsa', () => crypto.verify('sha256', msg, rsaPub, good.subarray(1)));
show('x931 short signature', () => {
  const x = crypto.sign('sha256', msg, { key: rsa, padding: X931 });
  const i = x.findIndex((b) => b !== 0);
  return crypto.verify('sha256', msg, { key: rsaPub, padding: X931 }, x.subarray(i)) + ' ' + i;
});
