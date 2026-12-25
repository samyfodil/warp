// EC keys on every curve OpenSSL 3.0 has (getCurves): generation, encodings, signatures, ECDH and
// JWK; curve names; explicit parameters; keys on curves OpenSSL does not have; SM2 keys and their
// signatures. Keys are fixed wherever their bytes show.
const c = require('crypto');
const show = (l, f) => {
  try {
    const v = f();
    print(l, typeof v === 'string' ? v : JSON.stringify(v));
  } catch (e) {
    print(l, 'ERR', e.name, e.code, e.message, JSON.stringify(e.opensslErrorStack), e.library, e.reason);
  }
};
const hex = (h) => Buffer.from(h, 'hex');
const der = (k, type) => k.export({ type, format: 'der' });
const pkcs8 = (h) => c.createPrivateKey({ key: hex(h), format: 'der', type: 'pkcs8' });
const spkiKey = (b) => c.createPublicKey({ key: b, format: 'der', type: 'spki' });
const msg = Buffer.from('x');
const attempt = (f) => {
  try {
    return f();
  } catch (e) {
    return `${e.code} ${e.message}`;
  }
};

const curves = c.getCurves();
print('curves', curves.length, curves.join(' '));
for (const nc of curves) {
  show(nc, () => {
    const { publicKey, privateKey } = c.generateKeyPairSync('ec', { namedCurve: nc });
    return [publicKey.asymmetricKeyType, publicKey.asymmetricKeyDetails, ...[
      () => der(publicKey, 'spki').length,
      () => der(privateKey, 'sec1').length,
      () => der(privateKey, 'pkcs8').length,
      () => c.verify('sha256', msg, publicKey, c.sign('sha256', msg, privateKey)),
      () => c.sign('sha256', msg, { key: privateKey, dsaEncoding: 'ieee-p1363' }).length,
      () => JSON.stringify(privateKey.export({ format: 'jwk' })).length,
      () => c.diffieHellman({ privateKey, publicKey: c.generateKeyPairSync('ec', { namedCurve: nc }).publicKey }).length,
    ].map(attempt)];
  });
  show(nc + ' ecdh', () => {
    const a = c.createECDH(nc), b = c.createECDH(nc);
    a.generateKeys();
    b.generateKeys();
    const s = a.computeSecret(b.getPublicKey());
    return [s.equals(b.computeSecret(a.getPublicKey())), s.length, a.getPublicKey().length, a.getPublicKey(null, 'compressed').length];
  });
}

// Curve names: generateKeyPair takes NIST names and the CFRG key types, createECDH short names only.
for (const n of ['B-163', 'K-571', 'P-192', 'P-224', 'ED25519', 'X25519', 'ED448', 'SHA256', 'foo', 'secp256k1', 'Oakley-EC2N-4',
  'wap-wsg-idm-ecid-wtls1', 'SM2', 'prime192v1', 'c2pnb163v1']) {
  show('gen ' + n, () => {
    const k = c.generateKeyPairSync('ec', { namedCurve: n });
    return [k.publicKey.asymmetricKeyType, k.publicKey.asymmetricKeyDetails];
  });
}
for (const n of ['B-163', 'SHA256', 'foo', 'Oakley-EC2N-3', 'secp112r1', 'sect163k1', 'P-256', 'prime256v1']) {
  show('ecdh ' + n, () => {
    const e = c.createECDH(n), f = c.createECDH(n);
    const p = e.generateKeys();
    f.generateKeys();
    return [p.length, e.getPublicKey(null, 'compressed').length, e.computeSecret(f.getPublicKey()).length];
  });
}
show('paramEncoding', () => c.generateKeyPairSync('ec', { namedCurve: 'P-256', paramEncoding: 'other' }));

// The ECDH class on a binary curve and on a prime one Go does not have, with fixed keys.
const ecdhOf = (n, d) => {
  const e = c.createECDH(n);
  e.setPrivateKey(hex(d));
  return e;
};
const b163 = ecdhOf('sect163k1', '0102030405060708090a0b0c0d0e0f1011121314');
show('b163 keys', () => [b163.getPublicKey('hex'), b163.getPublicKey('hex', 'compressed'), b163.getPublicKey('hex', 'hybrid')]);
show('b163 convert', () => {
  const h = c.ECDH.convertKey(b163.getPublicKey(), 'sect163k1', null, 'hex', 'hybrid');
  return [h, c.ECDH.convertKey(h, 'sect163k1', 'hex', 'hex', 'compressed'),
    c.ECDH.convertKey(b163.getPublicKey(null, 'compressed'), 'sect163k1', null, 'hex', 'uncompressed') === b163.getPublicKey('hex')];
});
show('b163 secret', () => b163.computeSecret(ecdhOf('sect163k1', '05').getPublicKey()).toString('hex'));
const p112 = ecdhOf('secp112r1', '0102030405060708090a0b0c0d');
show('p112 keys', () => [p112.getPublicKey('hex'), p112.getPublicKey('hex', 'compressed')]);
show('p112 secret', () => p112.computeSecret(ecdhOf('secp112r1', '07').getPublicKey()).toString('hex'));
show('p112 private out of range', () => ecdhOf('secp112r1', 'db7c2abf62e35e7628dfac6561c5').getPrivateKey('hex'));
// sect163k1's b is 1, so (0, 1) is a point of order 2.
const order2 = Buffer.concat([Buffer.from([4]), Buffer.alloc(21), Buffer.alloc(20), Buffer.from([1])]);
show('ecdh order2 even', () => ecdhOf('sect163k1', '02').computeSecret(order2).toString('hex'));
show('ecdh order2 odd', () => ecdhOf('sect163k1', '03').computeSecret(order2).toString('hex'));
show('ecdh setPublic order2', () => {
  const e = ecdhOf('sect163k1', '03');
  e.setPublicKey(order2);
  return e.getPublicKey('hex');
});
show('ecdh off curve', () => b163.computeSecret(Buffer.concat([Buffer.from([4]), Buffer.alloc(41, 1)])));

// JWK.
const k1 = { kty: 'EC', x: 'rwXDwilgZ2C6UeGU_WUnS7GiVezENcGjteKrp-nIL-s', y: 'mSpzS_72AlNMXpCZMVNxSKcCw55Xh-91WfSeFSiuxx8', crv: 'secp256k1',
  d: 'I-XAyvD44_o86qL4B-7FzgKsv58lwmCASc9rppgsyBo' };
const k1b = { kty: 'EC', x: 'gSva3dAhWR_nNtiVcK8HwgiLDHSfVP_60E8gi2H9WKo', y: 'ofADslQWHw6UHb2S7-tDn4SA19d9r9mK7OdWFy0lP2g', crv: 'secp256k1',
  d: 'o8G7YLbGALv0gt7VxSGCOPjhGPpQO5YZwYeAiKMFbw4' };
const k1Key = c.createPrivateKey({ key: k1, format: 'jwk' });
show('jwk k1', () => [k1Key.asymmetricKeyDetails, der(k1Key, 'pkcs8').toString('hex'), k1Key.export({ format: 'jwk' }),
  c.createPublicKey({ key: k1, format: 'jwk' }).equals(c.createPublicKey(k1Key))]);
show('jwk mismatched d', () => c.createPrivateKey({ key: { ...k1, d: k1b.d }, format: 'jwk' }).export({ format: 'jwk' }));
show('jwk d zero', () => c.createPrivateKey({ key: { ...k1, d: 'AA' }, format: 'jwk' }).export({ format: 'jwk' }));
show('jwk d order', () => c.createPrivateKey({ key: { ...k1, d: hex('FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141').toString('base64url') },
  format: 'jwk' }).export({ format: 'jwk' }));
show('jwk x off curve', () => c.createPublicKey({ key: { ...k1, x: k1b.y }, format: 'jwk' }));
show('jwk x long', () => c.createPublicKey({ key: { ...k1, x: Buffer.concat([Buffer.from([0]), Buffer.from(k1.x, 'base64url')]).toString('base64url') },
  format: 'jwk' }).export({ format: 'jwk' }));
show('jwk crv unknown', () => c.createPublicKey({ key: { ...k1, crv: 'brainpoolP256r1' }, format: 'jwk' }));
const bp = pkcs8('308188020100301406072a8648ce3d020106092b2403030208010107046d306b02010104200e28b2cf9219cc79bd708add1fbb33a22c2cb422855dbceca596f0a51bcbae36a14403420004713bcbdb6790b01fb351db2e339d8b448ff31f74d2e43325fb9ad399a976a6447310ad44a67e27fcdac21abf9462a78deadf11ba9580e5dfda0297adbd84be59');
show('jwk bp export', () => bp.export({ format: 'jwk' }));
show('jwk p224 export', () => c.generateKeyPairSync('ec', { namedCurve: 'P-224' }).publicKey.export({ format: 'jwk' }));
show('bp keys', () => [bp.asymmetricKeyDetails, der(c.createPublicKey(bp), 'spki').toString('hex'), der(bp, 'sec1').toString('hex')]);

// Signatures on curves Go does not have.
for (const n of ['secp256k1', 'brainpoolP256r1', 'sect163k1', 'secp112r1', 'sect571r1', 'SM2', 'prime192v1', 'c2pnb163v1']) {
  show('sig ' + n, () => {
    const k = c.generateKeyPairSync('ec', { namedCurve: n });
    const s = c.sign('sha256', msg, k.privateKey);
    const p = c.sign('sha512', msg, { key: k.privateKey, dsaEncoding: 'ieee-p1363' });
    return [c.verify('sha256', msg, k.publicKey, s), c.verify('sha1', msg, k.publicKey, s), p.length,
      c.verify('sha512', msg, { key: k.publicKey, dsaEncoding: 'ieee-p1363' }, p)];
  });
}
show('sig bp stream', () => {
  const s = c.createSign('sha384').update(msg).sign(bp);
  return [c.createVerify('sha384').update(msg).verify(c.createPublicKey(bp), s), c.verify('sha384', msg, bp, s)];
});
show('dh mismatch', () => c.diffieHellman({ privateKey: k1Key, publicKey: c.createPublicKey(bp) }));
show('dh k1', () => c.diffieHellman({ privateKey: k1Key, publicKey: c.createPublicKey({ key: k1b, format: 'jwk' }) }).toString('hex'));

// Explicit parameters: a key generated with them keeps them, and is its named curve's.
const tlvLen = (n) => n < 128 ? Buffer.from([n]) : n < 256 ? Buffer.from([0x81, n]) : Buffer.from([0x82, n >> 8, n & 255]);
const tlv = (t, ...b) => {
  const v = Buffer.concat(b);
  return Buffer.concat([Buffer.from([t]), tlvLen(v.length), v]);
};
const seq = (...b) => tlv(0x30, ...b);
const int = (h) => {
  let b = hex(h.length % 2 ? '0' + h : h);
  while (b.length > 1 && b[0] === 0 && b[1] < 128) b = b.subarray(1);
  if (b[0] & 128) b = Buffer.concat([Buffer.from([0]), b]);
  return tlv(2, b);
};
const oct = (b) => tlv(4, b);
const bits = (b) => tlv(3, Buffer.from([0]), b);
const ecPublicKey = hex('06072a8648ce3d0201');
const primeField = hex('06072a8648ce3d0101');
const prime256v1 = hex('06082a8648ce3d030107');
const p256e = pkcs8('308201790201003082010306072a8648ce3d02013081f7020101302c06072a8648ce3d0101022100ffffffff00000001000000000000000000000000ffffffffffffffffffffffff305b0420ffffffff00000001000000000000000000000000fffffffffffffffffffffffc04205ac635d8aa3a93e7b3ebbd55769886bc651d06b0cc53b0f63bce3c3e27d2604b031500c49d360886e704936a6678e1139d26b7819f7e900441046b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c2964fe342e2fe1a7f9b8ee7eb4a7c0f9e162bce33576b315ececbb6406837bf51f5022100ffffffff00000000ffffffffffffffffbce6faada7179e84f3b9cac2fc632551020101046d306b02010104200d9a40465d75593627f478a4678bf60477deda1508b79aed32abbd0b601582fba144034200049221f13ca7d4569490e313c280a583ebd628daf53abd29812a6563e3b917ef3e29f0c236dde548a362e0b08ab955d158b08835ac887a09341fcca0d008a3e179');
const p256eP = c.createPublicKey(p256e);
const spkiE = der(p256eP, 'spki');
show('explicit', () => [p256e.asymmetricKeyType, p256e.asymmetricKeyDetails, spkiE.toString('hex'), der(p256e, 'sec1').toString('hex')]);
show('explicit reimport', () => {
  const k = spkiKey(spkiE);
  return [k.asymmetricKeyDetails, der(k, 'spki').equals(spkiE), k.equals(p256eP)];
});
show('explicit jwk', () => p256e.export({ format: 'jwk' }));
show('explicit equals named', () => [p256e.equals(c.createPrivateKey({ key: p256e.export({ format: 'jwk' }), format: 'jwk' })),
  p256eP.equals(c.createPublicKey({ key: p256e.export({ format: 'jwk' }), format: 'jwk' }))]);
show('explicit sign', () => c.verify('sha256', msg, p256eP, c.sign('sha256', msg, p256e)));
show('explicit gen', () => {
  const k = c.generateKeyPairSync('ec', { namedCurve: 'P-256', paramEncoding: 'explicit' });
  const s = der(k.publicKey, 'spki');
  return [k.publicKey.asymmetricKeyDetails, s.length, s.subarray(0, s.length - 65).toString('hex'), der(k.privateKey, 'sec1').length,
    der(k.privateKey, 'pkcs8').length];
});

// P-256's parameters built by hand: without a seed, the base point compressed, no cofactor; and a
// seed that is not P-256's.
const P = 'ffffffff00000001000000000000000000000000ffffffffffffffffffffffff';
const A = 'ffffffff00000001000000000000000000000000fffffffffffffffffffffffc';
const B = '5ac635d8aa3a93e7b3ebbd55769886bc651d06b0cc53b0f63bce3c3e27d2604b';
const GX = '6b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c296';
const GY = '4fe342e2fe1a7f9b8ee7eb4a7c0f9e162bce33576b315ececbb6406837bf51f5';
const N = 'ffffffff00000000ffffffffffffffffbce6faada7179e84f3b9cac2fc632551';
const jwkE = p256e.export({ format: 'jwk' });
const Q = Buffer.concat([Buffer.from([4]), Buffer.from(jwkE.x, 'base64url'), Buffer.from(jwkE.y, 'base64url')]);
const params = (base, cof, seed, version = '1', p = P) => seq(int(version), seq(primeField, int(p)),
  seq(oct(hex(A)), oct(hex(B)), ...(seed ? [bits(seed)] : [])), oct(base), int(N), ...(cof ? [int(cof)] : []));
const spki = (prm, q) => seq(seq(ecPublicKey, prm), bits(q));
const gComp = Buffer.concat([Buffer.from([2 + (parseInt(GY.slice(-1), 16) & 1)]), hex(GX)]);
const gFull = hex('04' + GX + GY);
for (const [l, prm] of [['noseed comp nocof', params(gComp)], ['seed bogus', params(gFull, '1', hex('0102'))],
  ['cofactor 2', params(gFull, '2')], ['version 2', params(gFull, '', null, '2')], ['version 3', params(gFull, '', null, '3')]]) {
  show(l, () => {
    const k = spkiKey(spki(prm, Q));
    return [k.asymmetricKeyDetails, der(k, 'spki').toString('hex'), k.equals(p256eP)];
  });
}
show('base off curve', () => spkiKey(spki(params(hex('04' + GX + GX)), Q)));
show('order wrong', () => spkiKey(spki(seq(int('1'), seq(primeField, int(P)), seq(oct(hex(A)), oct(hex(B))), oct(gFull), int('03')), Q)));
show('field even', () => spkiKey(spki(params(gFull, '', null, '1', P.slice(0, -1) + 'e'), Q)));
const Qc = Buffer.concat([Buffer.from([2 + (Q[64] & 1)]), Q.subarray(1, 33)]);
show('named compressed', () => {
  const k = spkiKey(spki(prime256v1, Qc));
  return [der(k, 'spki').toString('hex'), k.export({ format: 'jwk' }).x === jwkE.x, k.equals(p256eP)];
});
show('named hybrid', () => {
  const H = Buffer.from(Q);
  H[0] = 6 + (Q[64] & 1);
  return der(spkiKey(spki(prime256v1, H)), 'spki').toString('hex');
});
show('named hybrid wrong bit', () => {
  const H = Buffer.from(Q);
  H[0] = 7 - (Q[64] & 1);
  return der(spkiKey(spki(prime256v1, H)), 'spki').toString('hex');
});
const d = Buffer.from(jwkE.d, 'base64url');
show('sec1 nopub', () => {
  const k = c.createPrivateKey({ key: seq(int('1'), oct(d), tlv(0xa0, prime256v1)), format: 'der', type: 'sec1' });
  return [der(k, 'sec1').toString('hex'), der(k, 'pkcs8').toString('hex'), der(c.createPublicKey(k), 'spki').toString('hex')];
});

// secp112r1 with explicit parameters, and the same parameters with an order not the curve's.
const p112e = pkcs8('3081d602010030819706072a8648ce3d020130818b020101301a06072a8648ce3d0101020f00db7c2abf62e35e668076bead208b3037040edb7c2abf62e35e668076bead2088040e659ef8ba043916eede8911702b2203150000f50b028e4d696e676875615175290472783fb1041d0409487239995a5ee76b55f9c2f098a89ce5af8724c0a23e0e0ff77500020f00db7c2abf62e35e7628dfac6561c502010104373035020101040ed5f319b1aa347ebdf56f8cfd36e9a120031e0004c05fd3587fe0ebd566f506866480455a3a801a6d181e1fbaef8a7608');
const e112 = der(c.createPublicKey(p112e), 'spki');
show('p112 explicit', () => [p112e.asymmetricKeyDetails, e112.toString('hex'), der(p112e, 'sec1').toString('hex'), p112e.export({ format: 'jwk' })]);
show('p112 explicit equals', () => [spkiKey(e112).equals(c.createPublicKey(p112e)), c.verify('sha1', msg, spkiKey(e112), c.sign('sha1', msg, p112e))]);
const bad = e112.toString('hex').replace('db7c2abf62e35e7628dfac6561c5', 'db7c2abf62e35e7628dfac6561c7');
show('custom order', () => {
  const k = spkiKey(hex(bad));
  return [k.asymmetricKeyType, k.asymmetricKeyDetails, der(k, 'spki').toString('hex') === bad, k.equals(spkiKey(e112))];
});
show('custom order jwk', () => spkiKey(hex(bad)).export({ format: 'jwk' }));
show('custom order verify', () => c.verify('sha1', msg, spkiKey(hex(bad)), c.sign('sha1', msg, p112e)));
// 5 divides the order: s has no inverse, and OpenSSL's, by Fermat's little theorem, is wrong.
show('custom order verify s 5', () => c.verify('sha1', msg, spkiKey(hex(bad)), hex('3006020101020105')));

// Oakley-EC2N-3 and -4 have no OID: their keys encode with explicit parameters only, and they do not sign.
const oak = c.generateKeyPairSync('ec', { namedCurve: 'Oakley-EC2N-3' });
show('oakley details', () => [oak.publicKey.asymmetricKeyDetails, oak.privateKey.asymmetricKeyType]);
for (const [t, f] of [['sec1', 'der'], ['sec1', 'pem'], ['pkcs8', 'der'], ['pkcs8', 'pem']]) {
  show(`oakley ${t} ${f}`, () => oak.privateKey.export({ type: t, format: f }));
}
show('oakley spki', () => der(oak.publicKey, 'spki'));
show('oakley pkcs8 enc', () => oak.privateKey.export({ type: 'pkcs8', format: 'pem', cipher: 'aes-128-cbc', passphrase: 'x' }));
show('oakley sec1 enc', () => oak.privateKey.export({ type: 'sec1', format: 'pem', cipher: 'aes-128-cbc', passphrase: 'x' }));
show('oakley sign', () => c.sign('sha256', msg, oak.privateKey));
show('oakley jwk', () => oak.privateKey.export({ format: 'jwk' }));
show('oakley dh', () => c.diffieHellman({ privateKey: oak.privateKey, publicKey: c.generateKeyPairSync('ec', { namedCurve: 'Oakley-EC2N-3' }).publicKey }).length);
show('oakley explicit', () => {
  const k = c.generateKeyPairSync('ec', { namedCurve: 'Oakley-EC2N-3', paramEncoding: 'explicit' }).publicKey;
  const s = der(k, 'spki');
  return [s.subarray(0, s.length - 41).toString('hex'), spkiKey(s).asymmetricKeyDetails];
});

// SM2: a key on the SM2 curve that is read is an SM2 key (no asymmetricKeyType), and signs with
// SM3 only, crypto.sign over its Z and the data, a Sign over the digest alone; a generated one is an
// EC key.
const sm2 = pkcs8('308187020100301306072a8648ce3d020106082a811ccf5501822d046d306b0201010420d46812887993a7eb9f670e0962900e96788bd19fda043c7c864d702a2073b515a14403420004b7197d7da4e97b49c5c5df3e7927429dee7fd4bb04027ade6f396301b4114e6e486f906a3683b9371513dad594fb682c4b888e22e8dede0addd0ba52a5849203');
const sm2P = c.createPublicKey(sm2);
const hello = Buffer.from('hello sm2');
const oneshot = hex('30450221008b71648cfe2c63745672fc5ddd9244f7a94a4de39247f4bc22e715dd0c72db66022036839aa9334d907cea75b19ca1f991a3c024fe3429decd8f44faee0c359c584e');
const stream = hex('30440220285928b324c1b70ee3adb42ddb629075db7396c889de955ab6585d3bf25a7e7802203b021f2a27c19e443592908cd87b7fa45976c63300d2de62e7c3605f6d6c6ee7');
show('sm2 types', () => [sm2.asymmetricKeyType, sm2P.asymmetricKeyType, sm2.asymmetricKeyDetails, sm2P.asymmetricKeyDetails]);
show('sm2 encodings', () => [der(sm2P, 'spki').toString('hex'), der(sm2, 'pkcs8').toString('hex')]);
show('sm2 sec1', () => der(sm2, 'sec1'));
show('sm2 jwk', () => sm2.export({ format: 'jwk' }));
show('sm2 pub jwk', () => sm2P.export({ format: 'jwk' }));
show('sm2 reimport', () => {
  const k = c.createPrivateKey(sm2.export({ type: 'pkcs8', format: 'pem' }));
  const p = spkiKey(der(sm2P, 'spki'));
  return [k.asymmetricKeyType, k.equals(sm2), p.asymmetricKeyType, p.equals(sm2P)];
});
const sm2gen = c.generateKeyPairSync('ec', { namedCurve: 'SM2' });
show('sm2 gen', () => [sm2gen.publicKey.asymmetricKeyType, sm2gen.privateKey.asymmetricKeyDetails, attempt(() => sm2gen.privateKey.export({ format: 'jwk' })),
  spkiKey(der(sm2gen.publicKey, 'spki')).equals(sm2gen.publicKey), c.verify('sha256', msg, sm2gen.publicKey, c.sign('sha256', msg, sm2gen.privateKey))]);
show('sm2 gen ecdsa sm3', () => {
  const s = c.sign('sm3', hello, sm2gen.privateKey);
  return [c.verify('sm3', hello, sm2gen.publicKey, s), c.verify('sm3', hello, spkiKey(der(sm2gen.publicKey, 'spki')), s)];
});
show('sm2 dh', () => c.diffieHellman({ privateKey: sm2, publicKey: sm2gen.publicKey }));
show('sm2 node oneshot', () => [c.verify('sm3', hello, sm2P, oneshot), c.verify(null, hello, sm2P, oneshot), c.verify('SM3', hello, sm2, oneshot),
  c.createVerify('sm3').update(hello).verify(sm2P, oneshot)]);
show('sm2 node stream', () => [c.createVerify('sm3').update(hello).verify(sm2P, stream), c.verify('sm3', hello, sm2P, stream)]);
show('sm2 oneshot', () => {
  const s = c.sign(null, hello, sm2);
  return [c.verify(null, hello, sm2P, s), c.verify('sm3', hello, sm2P, s), c.verify('RSA-SM3', hello, sm2P, s)];
});
show('sm2 oneshot sha256', () => c.sign('sha256', hello, sm2));
show('sm2 verify sha256', () => c.verify('sha256', hello, sm2P, oneshot));
show('sm2 oneshot sha1', () => c.sign('sha1', hello, sm2));
show('sm2 p1363', () => {
  const s = c.sign('sm3', hello, { key: sm2, dsaEncoding: 'ieee-p1363' });
  return [s[0], c.verify('sm3', hello, { key: sm2P, dsaEncoding: 'ieee-p1363' }, s), c.verify('sm3', hello, sm2P, s),
    c.verify('sm3', hello, { key: sm2P, dsaEncoding: 'ieee-p1363' }, Buffer.alloc(64))];
});
show('sm2 stream', () => {
  const s = c.createSign('sm3').update(hello).sign(sm2);
  return [c.createVerify('sm3').update(hello).verify(sm2P, s), c.verify('sm3', hello, sm2P, s)];
});
show('sm2 stream sha256', () => c.createSign('sha256').update(hello).sign(sm2));
show('sm2 stream verify sha256', () => c.createVerify('sha256').update(hello).verify(sm2P, stream));
show('sm2 stream p1363', () => {
  const s = c.createSign('sm3').update(hello).sign({ key: sm2, dsaEncoding: 'ieee-p1363' });
  return [s[0], c.createVerify('sm3').update(hello).verify({ key: sm2P, dsaEncoding: 'ieee-p1363' }, s)];
});
const flip = (s) => Buffer.concat([s.subarray(0, -1), Buffer.from([s[s.length - 1] ^ 1])]);
show('sm2 rejects', () => [c.verify('sm3', hello, sm2P, flip(oneshot)), c.verify('sm3', hello, sm2P, Buffer.concat([oneshot, Buffer.from([0])])),
  c.verify('sm3', hello, sm2P, hex('3006020100020101')), c.verify('sm3', Buffer.from('hello sm3'), sm2P, oneshot)]);
show('sm2 ecdh', () => c.createECDH('SM2').generateKeys().length);

// Errors of jobs are undecorated.
c.sign('sm3', hello, sm2, (e, s) => {
  print('async sm2 sign', e, c.verify('sm3', hello, sm2P, s));
  c.verify('sm3', hello, sm2P, oneshot, (e, ok) => {
    print('async sm2 verify', e, ok);
    c.sign('sha256', hello, sm2, (e) => {
      print('async sm2 sha256', e.name, e.code, e.message, JSON.stringify(e.opensslErrorStack));
      c.sign('sha256', msg, oak.privateKey, (e) => print('async oakley sign', e.name, e.code, e.message, JSON.stringify(e.opensslErrorStack)));
    });
  });
});
