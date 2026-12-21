// Parsing keys as node's KeyObjectData does, through OpenSSL: PEM and DER of each type, valid,
// malformed and of another type, encrypted ones with and without their passphrase, and what an error
// left queued does to them. Each case prints the key (its type and a digest of its public half) or
// the error.
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const raw = (n) => fs.readFileSync(path.join(__dirname, 'keys', n));
const text = (n) => raw(n).toString();
const describe = (e) => `${e.name} ${e.code} ${e.message} ${JSON.stringify(e.opensslErrorStack)}`;
const digest = (k) => crypto.createHash('sha256').update((k.type === 'private' ? crypto.createPublicKey(k) : k).export({ format: 'der', type: 'spki' })).digest('hex').slice(0, 8);
const show = (label, f) => {
  crypto.randomBytes(1);
  let r;
  try {
    const k = f();
    r = `ok ${k.type} ${k.asymmetricKeyType} ${digest(k)}`;
  } catch (e) {
    r = describe(e);
  }
  print(label, '|', r);
};
const leak = () => {
  try {
    crypto.createDiffieHellman(100);
  } catch {}
};
const wrap = (label, body) => {
  const b64 = body.toString('base64');
  return `-----BEGIN ${label}-----\n${b64 ? b64.match(/.{1,64}/g).join('\n') + '\n' : ''}-----END ${label}-----\n`;
};

const rsa = crypto.createPrivateKey(text('rsa.pem'));
const p256 = crypto.createPrivateKey(text('p256.pem'));
const ed = crypto.createPrivateKey(text('ed25519.pem'));
const der = (k, type) => k.export({ format: 'der', type });
const pub = (k, type) => crypto.createPublicKey(k).export({ format: 'der', type });

const valid = {
  'rsa pkcs8': der(rsa, 'pkcs8'),
  'rsa pkcs1': der(rsa, 'pkcs1'),
  'rsa spki': pub(rsa, 'spki'),
  'rsa pkcs1 public': pub(rsa, 'pkcs1'),
  'p256 pkcs8': der(p256, 'pkcs8'),
  'p256 sec1': der(p256, 'sec1'),
  'p256 spki': pub(p256, 'spki'),
  'ed25519 pkcs8': der(ed, 'pkcs8'),
  'ed25519 spki': pub(ed, 'spki'),
};
const garbage = {
  empty: Buffer.alloc(0),
  text: Buffer.from('garbage'),
  zero: Buffer.alloc(1),
  'seq empty': Buffer.from('3000', 'hex'),
  'seq short': Buffer.from('3005020100', 'hex'),
  'seq long length': Buffer.from('3082ffff00', 'hex'),
  int: Buffer.from('020100', 'hex'),
  'seq of int 0': Buffer.from('3003020100', 'hex'),
  'seq of int 1': Buffer.from('3003020101', 'hex'),
  'seq of null': Buffer.from('30020500', 'hex'),
  indefinite: Buffer.from('30800201000000', 'hex'),
};
const inputs = { ...valid, ...garbage };
for (const n of ['rsa pkcs8', 'rsa pkcs1', 'rsa pkcs1 public', 'p256 sec1', 'p256 spki', 'ed25519 pkcs8']) {
  const d = valid[n];
  inputs[`${n} truncated`] = d.subarray(0, d.length - 1);
  inputs[`${n} half`] = d.subarray(0, d.length >> 1);
  inputs[`${n} trailing`] = Buffer.concat([d, Buffer.from('00', 'hex')]);
  inputs[`${n} trailing junk`] = Buffer.concat([d, Buffer.from('garbage')]);
}

for (const [n, d] of Object.entries(inputs)) {
  for (const type of ['pkcs8', 'pkcs1', 'sec1']) {
    show(`der private ${type} ${n}`, () => crypto.createPrivateKey({ key: d, format: 'der', type }));
  }
  for (const type of ['spki', 'pkcs1', 'pkcs8', 'sec1']) {
    show(`der public ${type} ${n}`, () => crypto.createPublicKey({ key: d, format: 'der', type }));
  }
}

const pems = {};
for (const f of ['rsa.pem', 'rsa-pkcs1.pem', 'rsa-pub.pem', 'p256.pem', 'p256-sec1.pem', 'ed25519.pem', 'x25519.pem', 'cert.pem']) {
  pems[f] = text(f);
}
Object.assign(pems, {
  empty: '',
  text: 'garbage',
  'no body': '-----BEGIN PUBLIC KEY-----\n-----END PUBLIC KEY-----\n',
  'bad base64': '-----BEGIN PUBLIC KEY-----\n!!!!\n-----END PUBLIC KEY-----\n',
  'short base64': '-----BEGIN PUBLIC KEY-----\nAAA\n-----END PUBLIC KEY-----\n',
  'label mismatch': text('rsa.pem').replace('END PRIVATE KEY', 'END PUBLIC KEY'),
  'no end': text('rsa.pem').replace(/-----END PRIVATE KEY-----\n/, ''),
  'unknown label': text('rsa.pem').replace(/PRIVATE KEY/g, 'FOO KEY'),
  'text before': 'some text\n' + text('rsa.pem'),
  'crlf': text('p256.pem').replace(/\n/g, '\r\n'),
  'no final newline': text('p256.pem').trimEnd(),
  'cert then key': text('cert.pem') + text('p256.pem'),
  'key then cert': text('p256.pem') + text('cert.pem'),
  'public then private': text('rsa-pub.pem') + text('p256.pem'),
  'lowercase rsa label': wrap('rsa PRIVATE KEY', valid['rsa pkcs1']),
});
for (const label of ['PUBLIC KEY', 'RSA PUBLIC KEY', 'CERTIFICATE', 'PRIVATE KEY', 'RSA PRIVATE KEY', 'EC PRIVATE KEY', 'DSA PRIVATE KEY', 'ENCRYPTED PRIVATE KEY']) {
  for (const g of ['text', 'seq empty', 'seq of int 0', 'empty']) {
    pems[`${label} of ${g}`] = wrap(label, garbage[g]);
  }
  for (const v of ['rsa pkcs8', 'rsa pkcs1', 'rsa spki', 'rsa pkcs1 public', 'p256 sec1']) {
    pems[`${label} of ${v}`] = wrap(label, valid[v]);
  }
}
for (const [n, p] of Object.entries(pems)) {
  show(`pem private ${n}`, () => crypto.createPrivateKey(p));
  show(`pem public ${n}`, () => crypto.createPublicKey(p));
}

const encrypted = ['rsa-enc.pem', 'rsa-pkcs1-enc.pem', 'p256-sec1-enc.pem', 'ed25519-enc.pem'];
for (const f of encrypted) {
  const key = text(f);
  for (const [n, passphrase] of [['none', undefined], ['right', 'pass'], ['wrong', 'nope'], ['empty', ''], ['buffer', Buffer.from('pass')], ['long', 'x'.repeat(1025)]]) {
    show(`encrypted ${f} ${n}`, () => crypto.createPrivateKey({ key, passphrase }));
    show(`encrypted public ${f} ${n}`, () => crypto.createPublicKey({ key, passphrase }));
  }
}
const encDer = raw('p256-enc.der');
for (const [n, passphrase] of [['none', undefined], ['right', 'pass'], ['wrong', 'nope']]) {
  show(`encrypted der ${n}`, () => crypto.createPrivateKey({ key: encDer, format: 'der', type: 'pkcs8', passphrase }));
  show(`encrypted der public ${n}`, () => crypto.createPublicKey({ key: encDer, format: 'der', type: 'pkcs8', passphrase }));
}
show('encrypted der truncated', () => crypto.createPrivateKey({ key: encDer.subarray(0, 40), format: 'der', type: 'pkcs8', passphrase: 'pass' }));
// d2i_PrivateKey_bio reads pkcs1 and sec1 with no passphrase callback.
for (const type of ['pkcs1', 'sec1']) {
  show(`encrypted der as ${type}`, () => crypto.createPrivateKey({ key: encDer, format: 'der', type }));
  show(`encrypted der as ${type} with passphrase`, () => crypto.createPrivateKey({ key: encDer, format: 'der', type, passphrase: 'pass' }));
  show(`encrypted der public as ${type}`, () => crypto.createPublicKey({ key: encDer, format: 'der', type }));
}
show('passphrase on a plain key', () => crypto.createPrivateKey({ key: text('p256.pem'), passphrase: 'pass' }));
show('passphrase on plain der', () => crypto.createPrivateKey({ key: valid['p256 pkcs8'], format: 'der', type: 'pkcs8', passphrase: 'pass' }));

// An error left queued: a private key's parse fails on it, a public key's does not.
for (const [n, f] of [
  ['pem private', () => crypto.createPrivateKey(text('p256.pem'))],
  ['pem public', () => crypto.createPublicKey(text('rsa-pub.pem'))],
  ['pem public of private', () => crypto.createPublicKey(text('p256.pem'))],
  ['pem garbage', () => crypto.createPrivateKey('garbage')],
  ['pem public garbage', () => crypto.createPublicKey(wrap('PUBLIC KEY', garbage.text))],
  ['der pkcs8', () => crypto.createPrivateKey({ key: valid['p256 pkcs8'], format: 'der', type: 'pkcs8' })],
  ['der pkcs8 garbage', () => crypto.createPrivateKey({ key: garbage.text, format: 'der', type: 'pkcs8' })],
  ['der sec1', () => crypto.createPrivateKey({ key: valid['p256 sec1'], format: 'der', type: 'sec1' })],
  ['der spki', () => crypto.createPublicKey({ key: valid['p256 spki'], format: 'der', type: 'spki' })],
  ['der spki garbage', () => crypto.createPublicKey({ key: garbage.text, format: 'der', type: 'spki' })],
  ['der pkcs1 public', () => crypto.createPublicKey({ key: valid['rsa pkcs1 public'], format: 'der', type: 'pkcs1' })],
  ['encrypted no passphrase', () => crypto.createPrivateKey(text('rsa-enc.pem'))],
  ['encrypted right', () => crypto.createPrivateKey({ key: text('rsa-enc.pem'), passphrase: 'pass' })],
]) {
  show(`leftover ${n}`, () => {
    leak();
    return f();
  });
}

// More errors left queued than the queue holds by the parse's own, which come and go: the oldest
// are lost.
for (const times of [4, 7, 15]) {
  for (const [n, f] of [
    ['pem private', () => crypto.createPrivateKey(text('p256.pem'))],
    ['pem rsa pkcs1', () => crypto.createPrivateKey(text('rsa-pkcs1.pem'))],
    ['pem public RSA PUBLIC KEY of text', () => crypto.createPublicKey(pems['RSA PUBLIC KEY of text'])],
    ['pem public of private', () => crypto.createPublicKey(text('p256.pem'))],
    ['der pkcs8', () => crypto.createPrivateKey({ key: valid['p256 pkcs8'], format: 'der', type: 'pkcs8' })],
    ['der sec1', () => crypto.createPrivateKey({ key: valid['p256 sec1'], format: 'der', type: 'sec1' })],
    ['der pkcs1', () => crypto.createPrivateKey({ key: valid['rsa pkcs1'], format: 'der', type: 'pkcs1' })],
    ['encrypted der', () => crypto.createPrivateKey({ key: encDer, format: 'der', type: 'pkcs8', passphrase: 'pass' })],
    ['encrypted der as sec1', () => crypto.createPrivateKey({ key: encDer, format: 'der', type: 'sec1' })],
  ]) {
    show(`leftover x${times} ${n}`, () => {
      for (let i = 0; i < times; i++) leak();
      return f();
    });
  }
}
