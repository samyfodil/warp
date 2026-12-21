// publicDecrypt is RSA verify-recover (RSA_public_decrypt under the provider): the paddings it
// refuses before the key operation, then the public operation's checks of the data and the
// PKCS#1 type 1 block, each failure with what OpenSSL raised.
const crypto = require('crypto');
const fs = require('fs');

const priv = crypto.createPrivateKey(fs.readFileSync('keys/rsa.pem'));
const pub = crypto.createPublicKey(priv);
const size = pub.asymmetricKeyDetails.modulusLength / 8;
const n = Buffer.from(pub.export({ format: 'jwk' }).n, 'base64url');
const { RSA_NO_PADDING, RSA_PKCS1_PADDING, RSA_PKCS1_OAEP_PADDING, RSA_PKCS1_PSS_PADDING, RSA_X931_PADDING } =
  crypto.constants;

const show = (name, f) => {
  try {
    print(name, '|', f().toString('hex'));
  } catch (e) {
    print(name, '| throw', e.name, e.code, e.message, JSON.stringify(e.opensslErrorStack), e.library, e.reason);
  }
};
// raw is the block whose public operation gives em.
const raw = (em) => crypto.privateDecrypt({ key: priv, padding: RSA_NO_PADDING }, em);
const block = (...parts) => {
  const b = Buffer.concat(parts.map((p) => Buffer.from(p)));
  return Buffer.concat([Buffer.alloc(size - b.length), b]);
};
const ff = (k) => Buffer.alloc(k, 0xff);

const signed = crypto.privateEncrypt(priv, Buffer.from('hello'));
show('round trip', () => crypto.publicDecrypt(pub, signed));
show('by private', () => crypto.publicDecrypt(priv, signed));
show('no padding', () => crypto.publicDecrypt({ key: pub, padding: RSA_NO_PADDING }, signed));
show('empty data', () => crypto.publicDecrypt({ key: pub, padding: RSA_PKCS1_PADDING }, Buffer.alloc(0)));
show('zero', () => crypto.publicDecrypt(pub, Buffer.alloc(size)));
show('zero no padding', () => crypto.publicDecrypt({ key: pub, padding: RSA_NO_PADDING }, Buffer.alloc(size)));
show('one byte', () => crypto.publicDecrypt(pub, Buffer.from([1])));
show('one byte no padding', () => crypto.publicDecrypt({ key: pub, padding: RSA_NO_PADDING }, Buffer.from([1])));
show('short', () => crypto.publicDecrypt(pub, signed.subarray(1)));
show('long', () => crypto.publicDecrypt(pub, Buffer.concat([signed, Buffer.alloc(1)])));
show('long zero', () => crypto.publicDecrypt(pub, Buffer.concat([Buffer.alloc(1), signed])));
show('modulus', () => crypto.publicDecrypt(pub, n));
show('above modulus', () => crypto.publicDecrypt(pub, ff(size)));
show('modulus no padding', () => crypto.publicDecrypt({ key: pub, padding: RSA_NO_PADDING }, n));
for (const [name, padding] of [['oaep', RSA_PKCS1_OAEP_PADDING], ['pss', RSA_PKCS1_PSS_PADDING],
  ['x931', RSA_X931_PADDING], ['2', 2], ['99', 99]]) {
  show(`padding ${name}`, () => crypto.publicDecrypt({ key: pub, padding }, signed));
  show(`padding ${name} long`, () => crypto.publicDecrypt({ key: pub, padding }, ff(size + 1)));
}

const blocks = {
  good: block([0, 1], ff(size - 8), [0], 'hello'),
  'empty message': block([0, 1], ff(size - 3), [0]),
  'first byte': block([1, 1], ff(size - 8), [0], 'hello'),
  'block type 2': block([0, 2], ff(size - 8), [0], 'hello'),
  'no zero': block([0, 1], ff(size - 2)),
  'bad pad byte': block([0, 1], ff(4), [0xfe], ff(size - 13), [0], 'hello'),
  'short pad': block([0, 1], ff(7), [0], 'x'.repeat(size - 10)),
  'eight pad': block([0, 1], ff(8), [0], 'x'.repeat(size - 11)),
  'zero pad': block([0, 1, 0], 'x'.repeat(size - 3)),
};
for (const [name, em] of Object.entries(blocks)) show(`block ${name}`, () => crypto.publicDecrypt(pub, raw(em)));

const then = () => crypto.createPublicKey('x');
show('then', () => {
  try {
    crypto.publicDecrypt(pub, Buffer.alloc(size));
  } catch {}
  return then();
});
