// crypto.Certificate over SPKACs this case signs: every key type and signature algorithm, the
// signatures, challenges, encodings and base64 OpenSSL refuses, and the errors each failure leaves
// on OpenSSL's queue, which the next error node throws reports.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const dir = path.join(__dirname, 'keys');
const { Certificate } = crypto;
const describe = (e) => `${e.name} ${e.code} ${e.message} ${JSON.stringify(e.opensslErrorStack)}`;
// A public key's PEM shows as its key's type and the digest of its DER.
const pem = (b) => {
  const k = crypto.createPublicKey(b);
  const der = k.export({ type: 'spki', format: 'der' });
  const same = k.export({ type: 'spki', format: 'pem' }) === b.toString('latin1');
  return `${k.asymmetricKeyType} ${crypto.createHash('sha256').update(der).digest('hex').slice(0, 16)} ${same}`;
};
const out = (v) => {
  if (!Buffer.isBuffer(v)) return `${typeof v} ${v}`;
  return v.toString('latin1').startsWith('-----BEGIN PUBLIC KEY-----') ? `PEM ${pem(v)}` : `Buffer ${v.toString('hex')}`;
};
const result = (f) => {
  try {
    return out(f());
  } catch (e) {
    return describe(e);
  }
};
const show = (label, f) => print(label, '|', result(f));
// What a failure left on the queue: the error a key that does not parse throws, beyond its own.
const probe = () => crypto.createPrivateKey('-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----');
const clean = result(probe);
const leftover = (label) => {
  const r = result(probe);
  if (r !== clean) print(`${label} then`, '|', r);
};
print('probe', '|', clean);

const len = (n) => (n < 0x80 ? Buffer.from([n]) : n < 0x100 ? Buffer.from([0x81, n]) : Buffer.from([0x82, n >> 8, n & 0xff]));
const tlv = (tag, ...parts) => {
  const c = Buffer.concat(parts);
  return Buffer.concat([Buffer.from([tag]), len(c.length), c]);
};
const seq = (...p) => tlv(0x30, ...p);
const oid = (s) => {
  const a = s.split('.').map(Number);
  const b = [40 * a[0] + a[1]];
  for (let v of a.slice(2)) {
    const enc = [v & 0x7f];
    while ((v = Math.floor(v / 128)) > 0) enc.unshift((v & 0x7f) | 0x80);
    b.push(...enc);
  }
  return tlv(6, Buffer.from(b));
};
const NULL = Buffer.from([5, 0]);
const ia5 = (s) => tlv(0x16, Buffer.from(s, 'latin1'));
const bits = (b, unused = 0) => tlv(3, Buffer.from([unused]), b);
const alg = (o, ...params) => seq(oid(o), ...params);

const key = (f) => crypto.createPrivateKey(fs.readFileSync(path.join(dir, f)));
const rsa = key('rsa.pem');
const p256 = key('p256.pem');
const p384 = key('p384.pem');
const ed25519 = key('ed25519.pem');
const ed448 = key('ed448.pem');
const dsa = key('dsa.pem');
const pss = key('rsa-pss.pem');
const x25519 = key('x25519.pem');
const dh = key('dh.pem');
const size = rsa.asymmetricKeyDetails.modulusLength / 8;
print('pss key', JSON.stringify(pss.asymmetricKeyDetails, (_, v) => (typeof v === 'bigint' ? `${v}n` : v)));

const sha256 = '2.16.840.1.101.3.4.2.1';
const pssParams = (md, salt) =>
  seq(tlv(0xa0, seq(oid(md))), tlv(0xa1, seq(oid('1.2.840.113549.1.1.8'), seq(oid(md)))), tlv(0xa2, tlv(2, Buffer.from([salt]))));
const pssSign = (k, md, salt) => (d) => crypto.sign(md, d, { key: k, padding: crypto.constants.RSA_PKCS1_PSS_PADDING, saltLength: salt });

// spkac signs the PublicKeyAndChallenge of pub and challenge (or pkac) with sign, under algorithm a.
const spkac = ({ k, pub = crypto.createPublicKey(k), a, md, challenge = 'hello', sign = (d) => crypto.sign(md, d, k), pkac, signed, unused = 0, tamper = (s) => s }) => {
  const p = pkac || seq(pub.export({ type: 'spki', format: 'der' }), ia5(challenge));
  return seq(p, a, bits(tamper(sign(signed || p)), unused)).toString('base64');
};
const flip = (s) => Buffer.concat([s.subarray(0, -1), Buffer.from([s[s.length - 1] ^ 1])]);

const cases = {
  'rsa md5': { k: rsa, md: 'md5', a: alg('1.2.840.113549.1.1.4', NULL) },
  'rsa sha1': { k: rsa, md: 'sha1', a: alg('1.2.840.113549.1.1.5', NULL) },
  'rsa sha224': { k: rsa, md: 'sha224', a: alg('1.2.840.113549.1.1.14', NULL) },
  'rsa sha256': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL) },
  'rsa sha384': { k: rsa, md: 'sha384', a: alg('1.2.840.113549.1.1.12', NULL) },
  'rsa sha512': { k: rsa, md: 'sha512', a: alg('1.2.840.113549.1.1.13', NULL) },
  'rsa sha3-256': { k: rsa, md: 'sha3-256', a: alg('2.16.840.1.101.3.4.3.14') },
  'rsa ripemd160': { k: rsa, md: 'ripemd160', a: alg('1.3.36.3.3.1.2', NULL) },
  'rsa oiw sha1': { k: rsa, md: 'sha1', a: alg('1.3.14.3.2.29', NULL) },
  'rsa md4': { k: rsa, md: 'md5', a: alg('1.2.840.113549.1.1.3', NULL) },
  'rsa no params': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11') },
  'rsa other digest': { k: rsa, md: 'sha1', a: alg('1.2.840.113549.1.1.11', NULL) },
  'rsa tampered': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), tamper: flip },
  'rsa short': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), tamper: (s) => s.subarray(1) },
  'rsa zero': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), tamper: (s) => Buffer.alloc(s.length) },
  'rsa unused bits': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), unused: 1 },
  'rsa unknown': { k: rsa, md: 'sha256', a: alg('1.2.3.4', NULL) },
  'rsa ecdsa': { k: rsa, md: 'sha256', a: alg('1.2.840.10045.4.3.2') },
  'rsa dsa': { k: rsa, md: 'sha256', a: alg('2.16.840.1.101.3.4.3.2') },
  'rsa pss': { k: rsa, a: alg('1.2.840.113549.1.1.10', pssParams(sha256, 32)), sign: pssSign(rsa, 'sha256', 32) },
  'rsa pss no params': { k: rsa, a: alg('1.2.840.113549.1.1.10'), sign: pssSign(rsa, 'sha1', 20) },
  'rsa pss default params': { k: rsa, a: alg('1.2.840.113549.1.1.10', seq()), sign: pssSign(rsa, 'sha1', 20) },
  // No salt: a salted signature tampered with is a random block, whose first or last octet fails.
  'rsa pss tampered': { k: rsa, a: alg('1.2.840.113549.1.1.10', pssParams(sha256, 0)), sign: pssSign(rsa, 'sha256', 0), tamper: flip },
  'pss pss': { k: pss, a: alg('1.2.840.113549.1.1.10', pssParams(sha256, 32)), sign: pssSign(pss, 'sha256', 32) },
  'pss pss sha1': { k: pss, a: alg('1.2.840.113549.1.1.10', seq()), sign: pssSign(pss, 'sha256', 20) },
  'pss rsa': { k: pss, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), sign: pssSign(pss, 'sha256', 32) },
  'p256 sha256': { k: p256, md: 'sha256', a: alg('1.2.840.10045.4.3.2') },
  'p256 sha1': { k: p256, md: 'sha1', a: alg('1.2.840.10045.4.1') },
  'p256 sha512': { k: p256, md: 'sha512', a: alg('1.2.840.10045.4.3.4') },
  'p384 sha384': { k: p384, md: 'sha384', a: alg('1.2.840.10045.4.3.3') },
  'p256 recommended': { k: p256, md: 'sha256', a: alg('1.2.840.10045.4.2') },
  'p256 specified': { k: p256, md: 'sha256', a: alg('1.2.840.10045.4.3') },
  'p256 specified sha1': { k: p256, md: 'sha1', a: alg('1.2.840.10045.4.3') },
  'p256 tampered': { k: p256, md: 'sha256', a: alg('1.2.840.10045.4.3.2'), tamper: flip },
  'p256 not der': { k: p256, md: 'sha256', a: alg('1.2.840.10045.4.3.2'), tamper: () => Buffer.from([1, 2, 3]) },
  'p256 rsa': { k: p256, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL) },
  'ed25519': { k: ed25519, a: alg('1.3.101.112') },
  'ed25519 params': { k: ed25519, a: alg('1.3.101.112', NULL) },
  'ed25519 tampered': { k: ed25519, a: alg('1.3.101.112'), tamper: flip },
  'ed25519 short': { k: ed25519, a: alg('1.3.101.112'), tamper: (s) => s.subarray(1) },
  'ed25519 ed448': { k: ed25519, a: alg('1.3.101.113') },
  'ed448': { k: ed448, a: alg('1.3.101.113') },
  'ed448 tampered': { k: ed448, a: alg('1.3.101.113'), tamper: flip },
  'dsa sha256': { k: dsa, md: 'sha256', a: alg('2.16.840.1.101.3.4.3.2') },
  'dsa sha1': { k: dsa, md: 'sha1', a: alg('1.2.840.10040.4.3') },
  'dsa oiw sha1': { k: dsa, md: 'sha1', a: alg('1.3.14.3.2.27') },
  'dsa tampered': { k: dsa, md: 'sha256', a: alg('2.16.840.1.101.3.4.3.2'), tamper: flip },
  'x25519': { pub: crypto.createPublicKey(x25519), a: alg('1.3.101.112'), sign: (d) => crypto.sign(null, d, ed25519) },
  'dh': { pub: crypto.createPublicKey(dh), md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), sign: (d) => crypto.sign('sha256', d, rsa) },
  'challenge empty': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), challenge: '' },
  'challenge latin1': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), challenge: 'caf\xe9 \xff\x80' },
  'challenge nul': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), challenge: 'a\0b' },
  'challenge long': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), challenge: 'x'.repeat(300) },
  'rsa md2': { k: rsa, md: 'md5', a: alg('1.2.840.113549.1.1.2', NULL) },
  'rsa mdc2': { k: rsa, md: 'md5', a: alg('2.5.8.3.100', NULL) },
  'rsa sha0': { k: rsa, md: 'sha1', a: alg('1.3.14.3.2.15', NULL) },
  'dsa sha0': { k: dsa, md: 'sha1', a: alg('1.3.14.3.2.13') },
  'rsa pss null params': { k: rsa, a: alg('1.2.840.113549.1.1.10', NULL), sign: pssSign(rsa, 'sha1', 20) },
  'rsa pss md4': { k: rsa, a: alg('1.2.840.113549.1.1.10', seq(tlv(0xa0, seq(oid('1.2.840.113549.2.4'))))), sign: pssSign(rsa, 'sha1', 20) },
  'rsa pss mgf1 md4': {
    k: rsa,
    a: alg('1.2.840.113549.1.1.10', seq(tlv(0xa1, seq(oid('1.2.840.113549.1.1.8'), seq(oid('1.2.840.113549.2.4')))))),
    sign: pssSign(rsa, 'sha1', 20),
  },
  'rsa pss unknown hash': { k: rsa, a: alg('1.2.840.113549.1.1.10', seq(tlv(0xa0, seq(oid('1.2.3.4'))))), sign: pssSign(rsa, 'sha1', 20) },
  'rsa pss other mgf': { k: rsa, a: alg('1.2.840.113549.1.1.10', seq(tlv(0xa1, seq(oid('1.2.3'), seq(oid(sha256)))))), sign: pssSign(rsa, 'sha1', 20) },
  'rsa pss negative salt': { k: rsa, a: alg('1.2.840.113549.1.1.10', seq(tlv(0xa2, tlv(2, Buffer.from([0xff]))))), sign: pssSign(rsa, 'sha1', 20) },
  'rsa pss trailer': { k: rsa, a: alg('1.2.840.113549.1.1.10', seq(tlv(0xa3, tlv(2, Buffer.from([2]))))), sign: pssSign(rsa, 'sha1', 20) },
  'rsa pss not params': { k: rsa, a: alg('1.2.840.113549.1.1.10', seq(tlv(2, Buffer.from([5])))), sign: pssSign(rsa, 'sha1', 20) },
  'rsa pss salt 0': { k: rsa, a: alg('1.2.840.113549.1.1.10', pssParams(sha256, 0)), sign: pssSign(rsa, 'sha256', 0) },
  'rsa pss other salt': { k: rsa, a: alg('1.2.840.113549.1.1.10', pssParams(sha256, 20)), sign: pssSign(rsa, 'sha256', 32) },
  'rsa pss zeros': { k: rsa, a: alg('1.2.840.113549.1.1.10', pssParams(sha256, 32)), sign: () => Buffer.alloc(size) },
  'rsa pss too large': { k: rsa, a: alg('1.2.840.113549.1.1.10', pssParams(sha256, 32)), sign: () => Buffer.alloc(size, 0xff) },
  'rsa pss too long': { k: rsa, a: alg('1.2.840.113549.1.1.10', pssParams(sha256, 32)), sign: () => Buffer.alloc(size + 1, 1) },
  'pss pss small salt': { k: pss, a: alg('1.2.840.113549.1.1.10', pssParams(sha256, 8)), sign: () => Buffer.alloc(128, 1) },
  'pss pss mgf1 sha1': {
    k: pss,
    a: alg('1.2.840.113549.1.1.10', seq(tlv(0xa0, seq(oid(sha256))), tlv(0xa2, tlv(2, Buffer.from([32]))))),
    sign: pssSign(pss, 'sha256', 32),
  },
  'rsa too large': { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL), tamper: (s) => Buffer.alloc(s.length, 0xff) },
};

// PKCS#1 v1.5 signatures whose blocks fail each of RSA_padding_check_PKCS1_type_1's checks.
const block = (...parts) => {
  const b = Buffer.concat(parts);
  return crypto.privateEncrypt({ key: rsa, padding: crypto.constants.RSA_NO_PADDING }, Buffer.concat([b, Buffer.alloc(size - b.length)]));
};
const ff = (n) => Buffer.alloc(n, 0xff);
const info = (d) => Buffer.concat([Buffer.from('3031300d060960864801650304020105000420', 'hex'), d]);
for (const [name, sig] of Object.entries({
  'not 00': () => block(Buffer.from([1, 1]), ff(size - 2)),
  'not 01': () => block(Buffer.from([0, 2]), ff(size - 2)),
  'fixed header': () => block(Buffer.from([0, 1, 0xff, 0x55])),
  'no null': () => block(Buffer.from([0, 1]), ff(size - 2)),
  'pad count': () => block(Buffer.from([0, 1]), ff(7), Buffer.from([0, 1])),
  'wrong digest info': (d) => block(Buffer.from([0, 1]), ff(size - 3 - 51), Buffer.from([0]), info(crypto.createHash('sha256').update(d).digest()).subarray(0, 50), Buffer.from([0])),
  'right block': (d) => block(Buffer.from([0, 1]), ff(size - 3 - 51), Buffer.from([0]), info(crypto.createHash('sha256').update(d).digest())),
})) {
  cases[`rsa block ${name}`] = { k: rsa, a: alg('1.2.840.113549.1.1.11', NULL), sign: sig };
}

// PublicKeyAndChallenges OpenSSL decodes, but re-encodes as DER before it checks their signature.
const spki = crypto.createPublicKey(rsa).export({ type: 'spki', format: 'der' });
const berIA5 = Buffer.concat([Buffer.from([0x16, 0x81, 5]), Buffer.from('hello')]);
const ber = seq(spki, berIA5);
const der = seq(spki, ia5('hello'));
const indefinite = Buffer.concat([Buffer.from([0x30, 0x80]), spki, ia5('hello'), Buffer.from([0, 0])]);
const cstr = Buffer.concat([Buffer.from([0x36, 0x80]), ia5('hel'), ia5('lo'), Buffer.from([0, 0])]);
const rsa256 = { k: rsa, md: 'sha256', a: alg('1.2.840.113549.1.1.11', NULL) };
Object.assign(cases, {
  'ber signed ber': { ...rsa256, pkac: ber },
  'ber signed der': { ...rsa256, pkac: ber, signed: der },
  'indefinite signed der': { ...rsa256, pkac: indefinite, signed: der },
  'constructed string signed der': { ...rsa256, pkac: seq(spki, cstr), signed: der },
  'utf8 challenge': { ...rsa256, pkac: seq(spki, tlv(0x0c, Buffer.from('hello'))) },
  'no challenge': { ...rsa256, pkac: seq(spki) },
  'bad key': { ...rsa256, pkac: seq(seq(alg('1.2.840.10045.2.1', oid('1.2.840.10045.3.1.7')), bits(Buffer.from([4, 1, 2]))), ia5('hello')) },
  'unknown key': { ...rsa256, pkac: seq(seq(alg('1.2.3.4'), bits(Buffer.from([1]))), ia5('hello')) },
});

for (const [name, c] of Object.entries(cases)) {
  const s = spkac(c);
  show(`${name} verify`, () => Certificate.verifySpkac(Buffer.from(s)));
  leftover(name);
  show(`${name} challenge`, () => Certificate.exportChallenge(s));
  leftover(`${name} challenge`);
  show(`${name} key`, () => Certificate.exportPublicKey(s));
  leftover(`${name} key`);
}

// The base64 OpenSSL's EVP_DecodeBlock takes: whitespace trimmed at the start, what is no base64 at
// the end, and every 4 characters 3 bytes, the DER's trailing bytes ignored.
const s = spkac(rsa256);
const b64 = {
  'newline': `${s}\n`,
  'crlf': `${s}\r\n`,
  'leading spaces': `  \t${s}`,
  'trailing space': `${s} `,
  'trailing dash': `${s}-`,
  'trailing equals': `${s}====`,
  'trailing bytes': `${s}AAAA`,
  'inner newline': `${s.slice(0, 60)}\n${s.slice(60)}`,
  'inner space': `${s.slice(0, 60)} ${s.slice(60)}`,
  'truncated': s.slice(0, -1),
  'non ascii': `${s.slice(0, 8)}\xe9${s.slice(9)}`,
  'zeros': 'AAAA',
  'bang': '!!!!',
  'one': 'A',
  'spaces': '    ',
  'dashes': '----',
};
for (const [name, v] of Object.entries(b64)) {
  show(`b64 ${name} verify`, () => Certificate.verifySpkac(Buffer.from(v, 'latin1')));
  leftover(`b64 ${name}`);
  show(`b64 ${name} challenge`, () => Certificate.exportChallenge(Buffer.from(v, 'latin1')));
  leftover(`b64 ${name} challenge`);
}

// What the methods take, and the class they hang off.
show('string', () => Certificate.verifySpkac(s));
show('hex', () => Certificate.verifySpkac(Buffer.from(s).toString('hex'), 'hex'));
show('base64 of base64', () => Certificate.exportChallenge(Buffer.from(s).toString('base64'), 'base64'));
show('Uint8Array', () => Certificate.verifySpkac(new Uint8Array(Buffer.from(s))));
show('DataView', () => Certificate.verifySpkac(new DataView(new Uint8Array(Buffer.from(s)).buffer)));
show('ArrayBuffer', () => Certificate.verifySpkac(new Uint8Array(Buffer.from(s)).buffer));
show('Float64Array', () => Certificate.exportChallenge(new Float64Array(new Uint8Array([...Buffer.from(s), ...Buffer.alloc(8 - (s.length % 8))]).buffer)));
show('empty string', () => Certificate.verifySpkac(''));
show('empty challenge', () => Certificate.exportChallenge(Buffer.alloc(0)));
show('empty key', () => Certificate.exportPublicKey(new Uint8Array(0)));
show('number', () => Certificate.verifySpkac(1));
show('null', () => Certificate.exportChallenge(null));
show('object', () => Certificate.exportPublicKey({}));
show('no argument', () => Certificate.verifySpkac());
show('bad encoding', () => Certificate.verifySpkac(s, 'nope'));
show('instance', () => new Certificate().exportChallenge(s));
show('call', () => Certificate().verifySpkac(s));
show('instanceof', () => Certificate() instanceof Certificate);
show('shape', () =>
  JSON.stringify([
    typeof Certificate,
    Certificate.name,
    Certificate.length,
    Reflect.ownKeys(Certificate),
    Reflect.ownKeys(Certificate.prototype),
    Certificate.prototype.constructor === Certificate,
    Object.getPrototypeOf(Certificate.prototype) === Object.prototype,
    ['verifySpkac', 'exportPublicKey', 'exportChallenge'].map((m) => [
      Certificate[m] === Certificate.prototype[m],
      Certificate[m].name,
      Certificate[m].length,
      'prototype' in Certificate[m],
      JSON.stringify(Object.getOwnPropertyDescriptor(Certificate, m)),
    ]),
    JSON.stringify(Object.getOwnPropertyDescriptor(crypto, 'Certificate')),
  ]),
);
