// node --openssl-legacy-provider gen-pbe.js: writes pbe.json, the encrypted forms of p256.pem that
// pbe.js decrypts, each [label, "pem" or "der", data, passphrase if not "pass" ("hex:" before its
// bytes)]: PKCS#8 under PBES2 and SEC1 PEM under DEK-Info with each cipher node exports them with,
// PBES1 and PKCS#12's PBEs and PBES2's PRFs and scrypt from the openssl command (3.x, with its
// legacy provider), and algorithm identifiers and headers made by hand, most of which OpenSSL
// refuses.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');

const key = crypto.createPrivateKey(fs.readFileSync(path.join(__dirname, 'p256.pem')));
const passphrase = 'pass';
const p8 = key.export({ format: 'der', type: 'pkcs8' });
const cases = [];
const add = (label, kind, data, pass) => {
  const c = [label, kind, kind === 'der' ? data.toString('base64') : data];
  if (pass !== undefined) c.push(pass);
  cases.push(c);
};

const seen = new Set();
for (const name of crypto.getCiphers()) {
  const info = crypto.getCipherInfo(name);
  // node crashes exporting a key under a key wrap cipher.
  if (!info || seen.has(info.nid) || info.mode === 'wrap') continue;
  seen.add(info.nid);
  for (const type of ['pkcs8', 'sec1']) {
    try {
      add(`${type} ${info.name}`, 'pem', key.export({ format: 'pem', type, cipher: name, passphrase }));
    } catch (e) {
      console.error(`skip ${type} ${name}: ${e.code} ${e.message}`);
    }
  }
}

const topk8 = (args) => execFileSync('openssl', ['pkcs8', '-topk8', '-inform', 'DER', '-outform', 'DER',
  '-passout', `pass:${passphrase}`, '-provider', 'legacy', '-provider', 'default', ...args], { input: p8 });
const tryTopk8 = (label, args) => {
  try {
    add(label, 'der', topk8(args));
  } catch (e) {
    console.error(`skip ${label}: ${e.stderr}`);
  }
};
for (const v1 of ['PBE-MD5-DES', 'PBE-SHA1-DES', 'PBE-MD5-RC2-64', 'PBE-SHA1-RC2-64', 'PBE-SHA1-RC4-128',
  'PBE-SHA1-RC4-40', 'PBE-SHA1-3DES', 'PBE-SHA1-2DES', 'PBE-SHA1-RC2-128', 'PBE-SHA1-RC2-40']) {
  tryTopk8(`v1 ${v1}`, ['-v1', v1]);
}
tryTopk8('v1 PBE-SHA1-3DES iter 1', ['-v1', 'PBE-SHA1-3DES', '-iter', '1']);
for (const prf of ['hmacWithSHA1', 'hmacWithSHA224', 'hmacWithSHA256', 'hmacWithSHA384', 'hmacWithSHA512',
  'hmacWithSHA512-224', 'hmacWithSHA512-256', 'hmacWithMD5', 'hmacWithSM3', 'id-hmacWithSHA3-256']) {
  tryTopk8(`v2 aes-128-cbc ${prf}`, ['-v2', 'aes-128-cbc', '-v2prf', prf]);
}
tryTopk8('v2 rc2-cbc', ['-v2', 'rc2-cbc']);
tryTopk8('v2 rc2-40-cbc', ['-v2', 'rc2-40-cbc']);
tryTopk8('v2 rc2-64-cbc', ['-v2', 'rc2-64-cbc']);
tryTopk8('scrypt aes-256-cbc', ['-scrypt', '-v2', 'aes-256-cbc']);
tryTopk8('scrypt camellia-128-cbc', ['-scrypt', '-v2', 'camellia-128-cbc', '-scrypt_N', '1024']);

const tlv = (tag, ...body) => {
  const b = Buffer.concat(body);
  let len = [b.length];
  if (b.length >= 128) {
    len = [];
    for (let m = b.length; m > 0; m >>= 8) len.unshift(m & 255);
    len.unshift(0x80 | len.length);
  }
  return Buffer.concat([Buffer.from([tag, ...len]), b]);
};
const seq = (...xs) => tlv(0x30, ...xs);
const oid = (s) => {
  const a = s.split('.').map(Number);
  const out = [40 * a[0] + a[1]];
  for (const v of a.slice(2)) {
    const b = [v & 127];
    for (let m = v >> 7; m > 0; m >>= 7) b.unshift(0x80 | (m & 127));
    out.push(...b);
  }
  return tlv(6, Buffer.from(out));
};
const int = (n) => {
  const b = [];
  let v = n;
  do {
    b.unshift(v & 255);
    v >>= 8;
  } while (!(v === 0 && !(b[0] & 0x80)) && !(v === -1 && b[0] & 0x80));
  return tlv(2, Buffer.from(b));
};
const oct = (b) => tlv(4, b);
const nul = Buffer.from([5, 0]);
const epki = (alg, data) => seq(alg, oct(data));
const junk = Buffer.concat([crypto.createHash('sha512').update('a').digest(), crypto.createHash('sha512').update('b').digest()]);
const salt = Buffer.from('0102030405060708', 'hex');
const iv16 = Buffer.from('000102030405060708090a0b0c0d0e0f', 'hex');

const pbkdf2OID = '1.2.840.113549.1.5.12';
const pbes2OID = '1.2.840.113549.1.5.13';
const pkcs5 = (n) => `1.2.840.113549.1.5.${n}`;
const pkcs12PBE = (n) => `1.2.840.113549.1.12.1.${n}`;
const aes = (n) => `2.16.840.1.101.3.4.1.${n}`;
const pbkdf2 = (iter, keyLen, prf) => {
  const f = [oct(salt), int(iter)];
  if (keyLen !== undefined) f.push(int(keyLen));
  if (prf) f.push(seq(oid(prf), nul));
  return seq(oid(pbkdf2OID), seq(...f));
};
const pbes2 = (kdf, enc) => seq(oid(pbes2OID), seq(kdf, enc));
const encAlg = (o, ...params) => seq(oid(o), ...params);
const hand = (label, alg, data = junk) => add(label, 'der', epki(alg, data));

// The PBES2 cases that get to decrypting do so with data encrypted as they say, by PBKDF2 with
// HMAC-SHA1 and 2048 rounds.
const kdfKey = (n) => crypto.pbkdf2Sync(passphrase, salt, 2048, n, 'sha1');
const encrypt = (cipher, k, iv, data = p8) => {
  const c = crypto.createCipheriv(cipher, k, iv);
  return Buffer.concat([c.update(data), c.final()]);
};

hand('outer pbkdf2', pbkdf2(2048));
hand('outer unknown', seq(oid('1.2.3.4'), nul));
hand('outer pbes2 no params', seq(oid(pbes2OID)));
hand('pbes1 md2-des', seq(oid(pkcs5(1)), seq(oct(salt), int(2048))));
hand('pbes1 md2-rc2', seq(oid(pkcs5(4)), seq(oct(salt), int(2048))));
hand('pbes1 sha1-des null params', seq(oid(pkcs5(10)), nul));
hand('pbes1 sha1-des no params', seq(oid(pkcs5(10))));
hand('pbes1 sha1-des short params', seq(oid(pkcs5(10)), seq(oct(salt))));
hand('pbes1 md5-des iter 0', seq(oid(pkcs5(3)), seq(oct(salt), int(0))));
hand('pbes1 md5-des iter -1', seq(oid(pkcs5(3)), seq(oct(salt), int(-1))));
hand('pkcs12 3des null params', seq(oid(pkcs12PBE(3)), nul));
hand('pkcs12 3des iter -1', seq(oid(pkcs12PBE(3)), seq(oct(salt), int(-1))));
hand('pkcs12 3des iter 0', seq(oid(pkcs12PBE(3)), seq(oct(salt), int(0))));
hand('pkcs12 rc4 iter 1', seq(oid(pkcs12PBE(1)), seq(oct(salt), int(1))));
hand('pbes2 kdf unknown', pbes2(seq(oid('1.2.3.4'), nul), encAlg(aes(2), oct(iv16))));
hand('pbes2 kdf pbes2', pbes2(seq(oid(pbes2OID), nul), encAlg(aes(2), oct(iv16))));
hand('pbes2 cipher unknown', pbes2(pbkdf2(2048), encAlg('1.2.3.4', oct(iv16))));
hand('pbes2 prf unknown', pbes2(pbkdf2(2048, undefined, '1.2.3.4'), encAlg(aes(2), oct(iv16))));
hand('pbes2 prf md2', pbes2(pbkdf2(2048, undefined, '1.2.840.113549.2.2'), encAlg(aes(2), oct(iv16))));
hand('pbes2 keylength 8', pbes2(pbkdf2(2048, 8), encAlg(aes(2), oct(iv16))));
hand('pbes2 keylength 16', pbes2(pbkdf2(2048, 16), encAlg(aes(2), oct(iv16))), encrypt('aes-128-cbc', kdfKey(16), iv16));
hand('pbes2 iter 0', pbes2(pbkdf2(0), encAlg(aes(2), oct(iv16))));
hand('pbes2 iter -1', pbes2(pbkdf2(-1), encAlg(aes(2), oct(iv16))));
hand('pbes2 aes-128-cbc no iv', pbes2(pbkdf2(2048), encAlg(aes(2))), encrypt('aes-128-cbc', kdfKey(16), Buffer.alloc(16)));
hand('pbes2 aes-128-cbc null iv', pbes2(pbkdf2(2048), encAlg(aes(2), nul)));
hand('pbes2 aes-128-cbc iv 8', pbes2(pbkdf2(2048), encAlg(aes(2), oct(salt))));
hand('pbes2 aes-128-cbc iv integer', pbes2(pbkdf2(2048), encAlg(aes(2), int(5))));
hand('pbes2 aes-128-cbc iv context', pbes2(pbkdf2(2048), encAlg(aes(2), tlv(0x84, iv16))));
hand('pbes2 aes-128-ecb', pbes2(pbkdf2(2048), encAlg(aes(1))), encrypt('aes-128-ecb', kdfKey(16), null));
hand('pbes2 aes-128-ecb empty iv', pbes2(pbkdf2(2048), encAlg(aes(1), oct(Buffer.alloc(0)))), encrypt('aes-128-ecb', kdfKey(16), null));
hand('pbes2 aes-128-ecb iv 16', pbes2(pbkdf2(2048), encAlg(aes(1), oct(iv16))));
hand('pbes2 aes-128-gcm', pbes2(pbkdf2(2048), encAlg(aes(6), seq(oct(iv16.subarray(0, 12)), int(16)))));
hand('pbes2 aes-128-gcm no params', pbes2(pbkdf2(2048), encAlg(aes(6))));
hand('pbes2 aes-128-ccm', pbes2(pbkdf2(2048), encAlg(aes(7), seq(oct(iv16.subarray(0, 12)), int(12)))));
hand('pbes2 aes-128-xts', pbes2(pbkdf2(2048), encAlg('1.3.111.2.1619.0.1.1', oct(iv16))));
hand('pbes2 aes-128-wrap', pbes2(pbkdf2(2048), encAlg(aes(5))),
  encrypt('id-aes128-wrap', kdfKey(16), Buffer.from('a6a6a6a6a6a6a6a6', 'hex'), Buffer.concat([p8, Buffer.alloc((8 - p8.length % 8) % 8)])));
hand('pbes2 aes-128-wrap iv', pbes2(pbkdf2(2048), encAlg(aes(5), oct(salt))));
hand('pbes2 aes-128-wrap-pad', pbes2(pbkdf2(2048), encAlg(aes(8))), encrypt('id-aes128-wrap-pad', kdfKey(16), Buffer.from('a65959a6', 'hex')));
hand('pbes2 aes-128-wrap junk', pbes2(pbkdf2(2048), encAlg(aes(5))));
hand('pbes2 des3-wrap', pbes2(pbkdf2(2048), encAlg('1.2.840.113549.1.9.16.3.6')));
hand('pbes2 rc2 no params', pbes2(pbkdf2(2048), encAlg('1.2.840.113549.3.2')));
hand('pbes2 rc2 null params', pbes2(pbkdf2(2048), encAlg('1.2.840.113549.3.2', nul)));
hand('pbes2 rc2 iv only', pbes2(pbkdf2(2048), encAlg('1.2.840.113549.3.2', oct(salt))));
hand('pbes2 rc2 version 7', pbes2(pbkdf2(2048), encAlg('1.2.840.113549.3.2', seq(int(7), oct(salt)))));
hand('pbes2 rc2 iv 4', pbes2(pbkdf2(2048), encAlg('1.2.840.113549.3.2', seq(int(58), oct(salt.subarray(0, 4))))));
for (const [v, bits] of [[58, 128], [120, 64], [160, 40]]) {
  hand(`pbes2 rc2 version ${v}`, pbes2(pbkdf2(2048), encAlg('1.2.840.113549.3.2', seq(int(v), oct(salt)))),
    encrypt(`rc2-${bits}-cbc`.replace('rc2-128-cbc', 'rc2-cbc'), kdfKey(bits / 8), salt));
}
hand('pbes2 wrong data', pbes2(pbkdf2(2048), encAlg(aes(2), oct(iv16))));
add('pbes2 aes-256-cbc wrong passphrase', 'pem', key.export({ format: 'pem', type: 'pkcs8', cipher: 'aes-256-cbc', passphrase }), 'wrong');
add('v1 PBE-SHA1-3DES wrong passphrase', 'der', topk8(['-v1', 'PBE-SHA1-3DES']), 'wrong');
add('v1 PBE-SHA1-3DES passphrase not utf-8', 'der', topk8(['-v1', 'PBE-SHA1-3DES']), 'hex:ff');
add('v1 PBE-SHA1-3DES passphrase past U+10FFFF', 'der', topk8(['-v1', 'PBE-SHA1-3DES']), 'hex:f4908080');

const sec1 = key.export({ format: 'pem', type: 'sec1', cipher: 'aes-128-cbc', passphrase });
const dek = (label, info) => add(`dek ${label}`, 'pem', sec1.replace(/DEK-Info: [^\n]*/, `DEK-Info: ${info}`));
const iv = sec1.match(/DEK-Info: AES-128-CBC,([0-9A-F]+)/)[1];
dek('aes-128-cbc lower', `aes-128-cbc,${iv.toLowerCase()}`);
dek('aes128 alias', `AES128,${iv}`);
dek('aes-128-ecb iv', `AES-128-ECB,${iv}`);
dek('aes-128-ecb', 'AES-128-ECB');
dek('aes-128-cbc no iv', 'AES-128-CBC');
dek('aes-128-cbc bad iv chars', `AES-128-CBC,${iv.slice(0, 30)}zz`);
dek('aes-128-cbc short iv', `AES-128-CBC,${iv.slice(0, 30)}`);
dek('aes-128-cbc long iv', `AES-128-CBC,${iv}00`);
dek('aes-128-cbc spaces', `AES-128-CBC ,${iv}`);
dek('unknown cipher', `NOPE-CBC,${iv}`);
dek('chacha20-poly1305', `ChaCha20-Poly1305,${iv.slice(0, 24)}`);
dek('id-aes128-wrap', `id-aes128-wrap,${iv.slice(0, 16)}`);
dek('aes-128-xts', `AES-128-XTS,${iv}`);
add('dek wrong passphrase', 'pem', sec1, 'wrong');

fs.writeFileSync(path.join(__dirname, 'pbe.json'), `[\n${cases.map((c) => JSON.stringify(c)).join(',\n')}\n]\n`);
console.error(`${cases.length} cases`);
