// DSA, DH and RSA-PSS key objects over the fixed keys in keys/ (made by keys/gen-types.js): their
// details, every export (deterministic, so their digests) and the keys they read back as, the
// exports they refuse, equality, signatures (randomized, so verified) and DH agreement.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const read = (n) => fs.readFileSync(path.join(__dirname, 'keys', n));
const describe = (e) => `${e.name} ${e.code} ${e.message} ${JSON.stringify(e.opensslErrorStack)}`;
const show = (label, f) => {
  let r;
  try {
    r = f();
  } catch (e) {
    r = describe(e);
  }
  print(label, '|', r);
};
const details = (k) => JSON.stringify(k.asymmetricKeyDetails, (_, v) => (typeof v === 'bigint' ? `${v}n` : v));
const digest = (b) => crypto.createHash('sha256').update(b).digest('hex').slice(0, 16);
const msg = Buffer.from('the quick brown fox');

const files = ['dsa.pem', 'dsa1024.pem', 'dsa-trad.pem', 'dh.pem', 'dh2.pem', 'dh-prime.pem', 'dhx.pem', 'rsa-pss.pem',
  'rsa-pss-plain.pem'];
const priv = {};
const pub = {};
for (const f of files) {
  const k = crypto.createPrivateKey(read(f));
  const p = crypto.createPublicKey(k);
  priv[f] = k;
  pub[f] = p;
  print('key', f, k.type, k.asymmetricKeyType, details(k), p.type, p.asymmetricKeyType, details(p));
  for (const [format, type] of [['pem', 'pkcs8'], ['der', 'pkcs8'], ['pem', 'pkcs1'], ['pem', 'sec1'], ['jwk']]) {
    show(`  private ${format} ${type}`, () => {
      const out = k.export({ format, type });
      const again = format === 'jwk' ? null : crypto.createPrivateKey(format === 'der' ? { key: out, format, type } : out);
      return `${digest(out)} ${again && again.equals(k)}`;
    });
  }
  for (const [format, type] of [['pem', 'spki'], ['der', 'spki'], ['pem', 'pkcs1'], ['jwk']]) {
    show(`  public ${format} ${type}`, () => {
      const out = p.export({ format, type });
      const again = format === 'jwk' ? null : crypto.createPublicKey(format === 'der' ? { key: out, format, type } : out);
      return `${digest(out)} ${again && again.equals(p)}`;
    });
  }
  show('  public of the PEM', () => crypto.createPublicKey(read(f)).equals(p));
  show('  equals', () => [k.equals(crypto.createPrivateKey(read(f))), k.equals(p), p.equals(k)].join(' '));
}
show('dsa1024 traditional', () => priv['dsa-trad.pem'].equals(priv['dsa1024.pem']));
show('dh other key', () => priv['dh.pem'].equals(priv['dh2.pem']));

// Signatures: DSA's in DER and IEEE P1363, RSA-PSS's within the key's parameters. A DSA signature's
// size in DER is its random numbers', so its shape stands for it.
const size = (f, opts, sig) => (f.startsWith('dsa') && opts.dsaEncoding !== 'ieee-p1363'
  ? `der ${sig[0] === 0x30 && sig[1] === sig.length - 2}` : sig.length);
for (const f of ['dsa.pem', 'dsa1024.pem', 'rsa-pss.pem', 'rsa-pss-plain.pem', 'dh.pem']) {
  for (const [label, alg, opts] of [['sha256', 'sha256', {}], ['sha1', 'sha1', {}], ['sha512', 'sha512', {}], ['null', null, {}],
    ['p1363', 'sha256', { dsaEncoding: 'ieee-p1363' }], ['salt 8', 'sha256', { saltLength: 8 }],
    ['salt 32', 'sha256', { saltLength: 32 }], ['pkcs1 padding', 'sha256', { padding: crypto.constants.RSA_PKCS1_PADDING }],
    ['salt max', 'sha512', { saltLength: crypto.constants.RSA_PSS_SALTLEN_MAX_SIGN }]]) {
    show(`sign ${f} ${label}`, () => {
      const sig = crypto.sign(alg, msg, { key: priv[f], ...opts });
      return [size(f, opts, sig), crypto.verify(alg, msg, { key: pub[f], ...opts }, sig),
        crypto.verify(alg, Buffer.from('other'), { key: pub[f], ...opts }, sig)].join(' ');
    });
  }
  show(`stream ${f}`, () => {
    const sig = crypto.createSign('SHA256').update(msg).sign(priv[f]);
    return [size(f, {}, sig), crypto.createVerify('SHA256').update(msg).verify(pub[f], sig)].join(' ');
  });
}
show('verify rsa-pss salt auto', () => {
  const sig = crypto.sign('sha256', msg, { key: priv['rsa-pss-plain.pem'], saltLength: 20 });
  return crypto.verify('sha256', msg, { key: pub['rsa-pss-plain.pem'], saltLength: crypto.constants.RSA_PSS_SALTLEN_AUTO }, sig);
});

// DSA's other digests, and signatures that are not ones.
for (const alg of ['md5', 'sha3-256', 'shake256', 'ripemd160']) {
  show(`sign dsa.pem ${alg}`, () => {
    const sig = crypto.sign(alg, msg, priv['dsa.pem']);
    return [sig.length > 0, crypto.verify(alg, msg, pub['dsa.pem'], sig)].join(' ');
  });
}
show('verify dsa garbage', () => crypto.verify('sha256', msg, pub['dsa.pem'], Buffer.from('3006020101020101', 'hex')));
show('verify dsa p1363 length', () => crypto.verify('sha256', msg, { key: pub['dsa.pem'], dsaEncoding: 'ieee-p1363' }, Buffer.alloc(63)));

// DH agreement, between keys of one group and of others.
const agree = (a, b) => crypto.diffieHellman({ privateKey: priv[a], publicKey: pub[b] });
show('dh agree', () => {
  const s = agree('dh.pem', 'dh2.pem');
  return [s.length, s.equals(agree('dh2.pem', 'dh.pem'))].join(' ');
});
show('dh agree self', () => agree('dh.pem', 'dh.pem').length);
show('dh agree prime', () => agree('dh-prime.pem', 'dh-prime.pem').length);
show('dh agree groups', () => agree('dh.pem', 'dh-prime.pem').length);
show('dh agree dhx', () => agree('dhx.pem', 'dhx.pem').length);
show('dh agree dsa', () => agree('dsa.pem', 'dsa.pem').length);
show('dh agree mixed', () => agree('dh.pem', 'dsa.pem').length);
show('dh public as private', () => crypto.diffieHellman({ privateKey: pub['dh.pem'], publicKey: pub['dh2.pem'] }).length);
show('dh private as public', () => crypto.diffieHellman({ privateKey: priv['dh.pem'], publicKey: priv['dh2.pem'] }).equals(agree('dh.pem', 'dh2.pem')));

// Keys made from the fixed ones' parts: odd RSA-PSS parameters, DH parameters and public keys.
const tlv = (tag, ...parts) => {
  const body = Buffer.concat(parts);
  let len = Buffer.from([body.length]);
  if (body.length >= 128) {
    let h = body.length.toString(16);
    if (h.length % 2) h = '0' + h;
    len = Buffer.concat([Buffer.from([0x80 | (h.length / 2)]), Buffer.from(h, 'hex')]);
  }
  return Buffer.concat([Buffer.from([tag]), len, body]);
};
const seq = (...parts) => tlv(0x30, ...parts);
const hex = (h) => Buffer.from(h, 'hex');
const int = (n) => {
  let h = n.toString(16);
  if (h.length % 2) h = '0' + h;
  let b = hex(h);
  if (b[0] & 0x80) b = Buffer.concat([hex('00'), b]);
  return tlv(0x02, b);
};
const children = (der) => {
  const out = [];
  for (let i = 0; i < der.length;) {
    let len = der[i + 1];
    let hl = 2;
    if (len & 0x80) {
      hl = 2 + (len & 0x7f);
      len = parseInt(der.subarray(i + 2, i + hl).toString('hex'), 16);
    }
    out.push({ der: der.subarray(i, i + hl + len), body: der.subarray(i + hl, i + hl + len) });
    i += hl + len;
  }
  return out;
};
const big = (c) => BigInt('0x' + c.body.toString('hex'));
const parts = (k, type) => children(children(k.export({ format: 'der', type }))[0].body);
const pkcs8 = (oid, param, key) => seq(int(0), seq(oid, ...(param ? [param] : [])), tlv(0x04, key));
const spki = (oid, param, key) => seq(seq(oid, ...(param ? [param] : [])), tlv(0x03, hex('00'), key));
const oidPSS = hex('06092a864886f70d01010a');
const oidDH = hex('06092a864886f70d010301');
const nul = hex('0500');
const sha256 = seq(hex('0609608648016503040201'), nul);
const sha512 = seq(hex('0609608648016503040203'), nul);
const md5 = seq(hex('06082a864886f70d0205'), nul);
const mgf1 = (h) => seq(hex('06092a864886f70d010108'), h);

const rsaKey = parts(priv['rsa-pss.pem'], 'pkcs8')[2].body;
for (const [label, params] of [['empty', seq()], ['sha256 no null', seq(tlv(0xa0, seq(hex('0609608648016503040201'))))],
  ['md5', seq(tlv(0xa0, md5))], ['mgf1 md5', seq(tlv(0xa1, mgf1(md5)))], ['sha512 mgf1 sha256', seq(tlv(0xa0, sha512), tlv(0xa1, mgf1(sha256)))],
  ['negative salt', seq(tlv(0xa2, hex('0201ff')))], ['salt 200', seq(tlv(0xa0, sha256), tlv(0xa2, int(200)))],
  ['salt 0', seq(tlv(0xa2, int(0)))], ['trailer 2', seq(tlv(0xa3, int(2)))]]) {
  show(`pss ${label}`, () => {
    const k = crypto.createPrivateKey({ key: pkcs8(oidPSS, params, rsaKey), format: 'der', type: 'pkcs8' });
    const p = crypto.createPublicKey(k);
    const out = [k.asymmetricKeyType, details(k)];
    for (const f of [() => digest(k.export({ format: 'der', type: 'pkcs8' })), () => digest(p.export({ format: 'der', type: 'spki' })),
      () => crypto.sign('sha256', msg, k).length, () => crypto.sign(null, msg, k).length,
      () => crypto.sign('sha256', msg, { key: k, saltLength: 0 }).length,
      () => crypto.verify('sha256', msg, p, crypto.sign('sha256', msg, { key: k, saltLength: 20 })),
      () => crypto.createSign('sha256').update(msg).sign(k).length]) {
      try {
        out.push(f());
      } catch (e) {
        out.push(describe(e));
      }
    }
    return out.join(' | ');
  });
}

// Signatures node made, which verify: DSA's in DER and IEEE P1363, RSA-PSS's with the key's salt
// length, with none, and with MGF1's digest other than the signature's.
const pssMixed = crypto.createPublicKey(crypto.createPrivateKey({
  key: pkcs8(oidPSS, seq(tlv(0xa0, sha512), tlv(0xa1, mgf1(sha256))), rsaKey), format: 'der', type: 'pkcs8' }));
for (const [label, key, alg, opts, sig] of [
  ['dsa sha256', pub['dsa.pem'], 'sha256', {}, '3045022029836b42ffd21f657fe1155e6d2f318cde7c4252e5db2af707047fc6ae5f06910221009d1e3b124085938144e4ad1a7699fc38e63e3e32c7878fb55d8e20cb66461d3d'],
  ['dsa1024 sha1 p1363', pub['dsa1024.pem'], 'sha1', { dsaEncoding: 'ieee-p1363' }, '4b198d0ee4206303c9f75ff1121a73e01a21259538530e137287ab962f46f20ede4a4ef02b3b08d5'],
  ['rsa-pss', pub['rsa-pss.pem'], null, {}, 'c90dec9ea69cf44482b38aad98f4ef80b00347aa9a1266b8e847e96b8ae53d2c350a4ded23033508e3272967f8654bc4f4439c9e98f3a56e2bbc6088b9e1cad84216ecdf1deb2c36404a4f8fff092dbdc3e08d65592c7671031957edb5aa0779f0af0c740a02f565192038d4a53b1f08db9b4212f419dc9817807e41795e056c'],
  ['rsa-pss-plain sha384 salt 0', pub['rsa-pss-plain.pem'], 'sha384', { saltLength: 0 }, 'a714907d9edf4bec7cb9402bc45dada7ae886d01efb7a92949613940e9c8c526155e1ff5ff610158824c764fb4ca8648f9d83cae564f73690b3584f923227763346951f38c2e15e36f8b90e784071d6ab6f6029612cb60bec67a5b25897c7d57b0abf056a71bc94acd22364a074c7b269ecd2056f62f7760a4ce6fefb4222b1f'],
  ['pss sha512 mgf1 sha256', pssMixed, null, {}, '6d125eebb0b702fc17dbd0ac75cecc218c7b4d0e9b5b8184214a725e4600e5c7b4366cf9d917b20ff67bec1ccf2d25e50ce49ada3440cd7b0214e902402f1d60e879f3b042f48ca44a93e95a5875e02fe910368b4d859f9a50343fb9b4b55e90c2b7744ccda74efa9df925c3842c8edff39b080bc2811b70db43fab23413f4cc']]) {
  show(`verify fixed ${label}`, () => [crypto.verify(alg, msg, { key, ...opts }, hex(sig)),
    crypto.verify(alg, Buffer.from('other'), { key, ...opts }, hex(sig))].join(' '));
}

const groupOf = (k) => children(children(parts(k, 'spki')[0].body)[1].body).map(big);
const [dhP, dhG] = groupOf(pub['dh.pem']);
const dhPub = (y) => crypto.createPublicKey({ key: spki(oidDH, seq(int(dhP), int(dhG)), int(y)), format: 'der', type: 'spki' });
for (const [label, y] of [['0', 0n], ['1', 1n], ['2', 2n], ['p-2', dhP - 2n], ['p-1', dhP - 1n], ['p', dhP], ['p+1', dhP + 1n]]) {
  show(`dh agree y=${label}`, () => crypto.diffieHellman({ privateKey: priv['dh.pem'], publicKey: dhPub(y) }).toString('hex').slice(0, 16));
}
const primeParams = groupOf(pub['dh-prime.pem']);
for (const [label, y] of [['1', 1n], ['p-2', primeParams[0] - 2n]]) {
  show(`dh agree prime y=${label}`, () => crypto.diffieHellman({ privateKey: priv['dh-prime.pem'],
    publicKey: crypto.createPublicKey({ key: spki(oidDH, seq(int(primeParams[0]), int(primeParams[1])), int(y)), format: 'der', type: 'spki' }) }).length);
}
show('dh small group', () => {
  const p = crypto.createPublicKey({ key: spki(oidDH, seq(int(5n), int(2n)), int(3n)), format: 'der', type: 'spki' });
  return [p.asymmetricKeyType, details(p), digest(p.export({ format: 'der', type: 'spki' })),
    crypto.diffieHellman({ privateKey: priv['dh.pem'], publicKey: p }).length].join(' ');
});
const dhX = parts(priv['dh.pem'], 'pkcs8')[2].body;
for (const [label, params, key] of [['length', seq(int(dhP), int(dhG), int(256)), dhX], ['negative key', seq(int(dhP), int(dhG)), hex('0201ff')]]) {
  show(`dh ${label}`, () => {
    const k = crypto.createPrivateKey({ key: pkcs8(oidDH, params, key), format: 'der', type: 'pkcs8' });
    const p = crypto.createPublicKey(k);
    return [digest(k.export({ format: 'der', type: 'pkcs8' })), digest(p.export({ format: 'der', type: 'spki' })),
      crypto.diffieHellman({ privateKey: k, publicKey: pub['dh2.pem'] }).length,
      crypto.diffieHellman({ privateKey: priv['dh2.pem'], publicKey: p }).length].join(' ');
  });
}
show('dsa negative public key', () => {
  const [alg] = parts(pub['dsa1024.pem'], 'spki');
  const p = crypto.createPublicKey({ key: seq(alg.der, tlv(0x03, hex('00'), hex('0201ff'))), format: 'der', type: 'spki' });
  return [details(p), digest(p.export({ format: 'der', type: 'spki' })),
    crypto.verify('sha256', msg, p, crypto.sign('sha256', msg, priv['dsa1024.pem']))].join(' ');
});
// Its details fail to export the key to a legacy DSA, and leave nothing queued for what fails next.
show('after its details', () => crypto.createPrivateKey({ key: Buffer.from('3000', 'hex'), format: 'der', type: 'pkcs8' }));

// Traditional DSA keys, which OpenSSL reads without checking their numbers: with parameters it
// cannot sign with, or verify with.
const pemBody = (s) => Buffer.from(s.toString().replace(/-----[^-]+-----/g, '').replace(/\s+/g, ''), 'base64');
const [, dsaP, dsaQ, dsaG, dsaY, dsaX] = children(children(pemBody(read('dsa-trad.pem')))[0].body).map(big);
const tradDSA = (p, q, g) => `-----BEGIN DSA PRIVATE KEY-----\n${
  seq(int(0n), int(p), int(q), int(g), int(dsaY), int(dsaX)).toString('base64').match(/.{1,64}/g).join('\n')}\n-----END DSA PRIVATE KEY-----\n`;
for (const [label, p, q, g] of [['even p', dsaP + 1n, dsaQ, dsaG], ['even q', dsaP, dsaQ + 1n, dsaG],
  ['q of 192 bits', dsaP, 0xffffffffffffffffffffffff99def836146bc9b1b4d22831n, dsaG], ['zero g', dsaP, dsaQ, 0n]]) {
  show(`dsa ${label}`, () => {
    const k = crypto.createPrivateKey(tradDSA(p, q, g));
    const sig = crypto.sign('sha256', msg, k);
    return [size('dsa', {}, sig), crypto.verify('sha256', msg, crypto.createPublicKey(k), sig)].join(' ');
  });
}
