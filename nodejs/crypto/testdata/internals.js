// node's lib/internal/crypto/{hashnames,keys,util,x509}, as node's lib takes them: each module's
// exports, what each does with good and bad arguments, and the frames of what it throws. Under node
// it runs with --expose-internals (the test hands warp the modules).
'use strict';
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');
const { inspect } = require('util');
const mods = globalThis.cryptoInternals ??
  Object.fromEntries(['hashnames', 'keys', 'util', 'x509'].map((n) => [n, require(`internal/crypto/${n}`)]));
const { hashnames: normalizeHashName, keys, util, x509 } = mods;
const pem = (f) => fs.readFileSync(path.join(__dirname, 'keys', f), 'latin1');

const describe = (v) => {
  if (typeof v === 'function') return `function ${v.name} ${v.length}${v.prototype ? ' proto' : ''}`;
  if (typeof v === 'symbol') return `symbol ${v.description}`;
  if (v && typeof v === 'object') return `object ${inspect(v, { depth: 1, breakLength: Infinity })}`;
  return `${typeof v} ${String(v)}`;
};
// show is a value as the lines compare it: an object by its constructor and own enumerable fields.
const show = (v) => {
  if (Buffer.isBuffer(v)) return `Buffer ${v.toString('hex')}`;
  if (ArrayBuffer.isView(v)) return `${v.constructor.name} ${Buffer.from(v.buffer, v.byteOffset, v.byteLength).toString('hex')}`;
  if (v instanceof ArrayBuffer) return `ArrayBuffer ${Buffer.from(v).toString('hex')}`;
  if (v && typeof v === 'object') {
    const name = Object.getPrototypeOf(v) === null ? 'null' : v.constructor && v.constructor.name;
    return `${name} {${Object.keys(v).map((k) => `${k}: ${show(v[k])}`).join(', ')}}`;
  }
  if (typeof v === 'bigint') return `${v}n`;
  return typeof v === 'string' ? JSON.stringify(v) : String(v);
};
// frames are an error's frames in node's crypto modules.
const frames = (e) => String(e && e.stack).split('\n').map((l) => l.trim())
  .filter((l) => l.startsWith('at ') && l.includes('node:internal/crypto/')).join(' | ');
const t = (label, f) => {
  try {
    print(label, show(f()));
  } catch (e) {
    print(label, 'threw', e && e.name, e && e.code, e && e.message);
    const fr = frames(e);
    if (fr) print('  ', fr);
  }
};
const at = async (label, f) => {
  try {
    print(label, show(await f()));
  } catch (e) {
    print(label, 'rejected', e && e.name, e && e.code, e && e.message, e && e.cause ? `cause ${e.cause.message}` : '');
    const fr = frames(e);
    if (fr) print('  ', fr);
  }
};

for (const [name, m] of Object.entries(mods)) {
  print(name, typeof m);
  for (const k of Reflect.ownKeys(m)) print('  ', String(k), describe(m[k]));
}

// hashnames
for (const name of ['sha1', 'sha256', 'SHA-384', 'sha512', 'RS512', 'PS1', 'RSA-OAEP', 'RSA-OAEP-256', 'HS256',
  'sha224', 'md5', 'SHA256', 'constructor', '__proto__', 'hasOwnProperty']) {
  print('hash', name, [undefined, 1, 2, 3, 4, 5, 6, 7, '2'].map((c) => String(c === undefined ?
    normalizeHashName(name) : normalizeHashName(name, c))).join(' '));
}
t('hash object name', () => normalizeHashName({ toString() { return 'SHA-1'; } }, 6));
t('hash symbol', () => normalizeHashName(Symbol('x')));
t('hash util same', () => util.normalizeHashName === normalizeHashName);

// keys
for (const k of ['createSecretKey', 'createPublicKey', 'createPrivateKey', 'KeyObject']) {
  print('keys same', k, keys[k] === crypto[k]);
}
print('keys CryptoKey', keys.CryptoKey === globalThis.CryptoKey, keys.CryptoKey === crypto.webcrypto.CryptoKey);
print('keys classes', [keys.SecretKeyObject, keys.PublicKeyObject, keys.PrivateKeyObject]
  .map((c) => `${c.name}<${Object.getPrototypeOf(c).name}`).join(' '));
print('keys InternalCryptoKey', Object.getPrototypeOf(keys.InternalCryptoKey.prototype) === keys.CryptoKey.prototype,
  Object.getPrototypeOf(keys.InternalCryptoKey) === keys.CryptoKey);
const secret = crypto.createSecretKey(Buffer.from('0123456789abcdef'));
const priv = crypto.createPrivateKey(pem('rsa.pem'));
const pub = crypto.createPublicKey(priv);
for (const v of [secret, priv, pub, {}, null, undefined, 'x']) {
  print('keys is', v && v.type, keys.isKeyObject(v), keys.isCryptoKey(v));
}
const encodings = [
  [{ format: 'pem' }],
  [{}],
  [{ format: 'der', type: 'spki' }],
  [{ format: 'der' }],
  [{ format: 'jwk' }],
  [{ format: 'nope' }],
  [{ format: 'pem', type: 'pkcs1' }, 'rsa', 'publicKeyEncoding'],
  [{ format: 'pem', type: 'pkcs1' }, 'ec', 'publicKeyEncoding'],
  [{ format: 'der', type: 'pkcs8' }, 'rsa'],
  [{ format: 'der', type: 'sec1' }, 'ec'],
  [{ format: 'pem', type: 'sec1' }, 'rsa'],
  [{ format: 'pem' }, 'rsa'],
  [{ format: 'pem', type: 'spki' }, 'rsa', 'publicKeyEncoding'],
  [{ format: 'pem', type: 'pkcs8' }, 'rsa', 'publicKeyEncoding'],
  ['pem'],
  [null],
];
for (const [enc, keyType, objName] of encodings) {
  t(`parsePublic ${inspect(enc)} ${keyType} ${objName}`, () => keys.parsePublicKeyEncoding(enc, keyType, objName));
}
const privEncodings = [
  [{ format: 'pem', type: 'pkcs8', cipher: 'aes-256-cbc', passphrase: 'top secret' }, 'rsa', 'privateKeyEncoding'],
  [{ format: 'der', type: 'pkcs1', cipher: 'aes-256-cbc', passphrase: 'x' }, 'rsa', 'privateKeyEncoding'],
  [{ format: 'der', type: 'sec1', cipher: 'aes-256-cbc', passphrase: 'x' }, 'ec', 'privateKeyEncoding'],
  [{ format: 'pem', type: 'pkcs8', passphrase: 'x' }, 'rsa', 'privateKeyEncoding'],
  [{ format: 'pem', type: 'pkcs8', cipher: 7 }, 'rsa', 'privateKeyEncoding'],
  [{ format: 'pem', type: 'pkcs8', cipher: 'aes-256-cbc', passphrase: 7 }, 'rsa', 'privateKeyEncoding'],
  [{ format: 'pem', type: 'pkcs8', cipher: 'aes-256-cbc' }, 'rsa'],
  [{ format: 'pem', passphrase: 'abcd', encoding: 'hex' }],
  [{ format: 'pem', passphrase: 5 }],
  [{ format: 'pem', type: 'spki' }],
  [{ format: 'der', type: 'pkcs1' }],
];
for (const [enc, keyType, objName] of privEncodings) {
  t(`parsePrivate ${inspect(enc)} ${keyType} ${objName}`, () => keys.parsePrivateKeyEncoding(enc, keyType, objName));
}
t('parseKeyEncoding isPublic', () => keys.parseKeyEncoding({ format: 'pem', type: 'pkcs1', passphrase: 'p' }, undefined, true));
t('parseKeyEncoding output public', () => keys.parseKeyEncoding({ format: 'der', type: 'spki' }, 'rsa', true, 'x'));
// handleName is a result by its class, or the KeyObject secret's handle as such: the handle's class
// is the binding's.
const handleName = (v) => {
  if (v === secret[util.kHandle]) return 'handle of secret';
  return v && typeof v === 'object' && !Buffer.isBuffer(v) && v.constructor ? v.constructor.name : show(v);
};
for (const [label, key, enc, bufferOnly] of [
  ['string', 'abc'], ['hex', 'abcd', 'hex'], ['buffer', Buffer.from('ab')], ['view', new Uint16Array([1])],
  ['arraybuffer', new Uint8Array([1, 2]).buffer], ['secret', secret], ['secret bufferOnly', secret, undefined, true],
  ['private', priv], ['number', 5], ['number bufferOnly', 5, undefined, true],
]) {
  t(`prepareSecretKey ${label}`, () => handleName(keys.prepareSecretKey(key, enc, bufferOnly)));
}
const prepared = (v) => (v && v.constructor === Object ? show({ ...v, data: v.data && v.data.length }) : handleName(v));
for (const [label, key] of [
  ['pem', pem('rsa.pem')], ['pub pem', pem('rsa-pub.pem')], ['buffer', Buffer.from(pem('rsa.pem'))],
  ['object', { key: pem('rsa.pem'), passphrase: 'p' }], ['der', { key: Buffer.from('30', 'hex'), format: 'der', type: 'pkcs8' }],
  ['jwk', { key: secret.export({ format: 'jwk' }), format: 'jwk' }],
  ['private', priv], ['public', pub], ['secret', secret], ['number', 1], ['empty object', {}],
]) {
  t(`preparePrivateKey ${label}`, () => prepared(keys.preparePrivateKey(key)));
  t(`preparePublicOrPrivateKey ${label}`, () => prepared(keys.preparePublicOrPrivateKey(key)));
}

// util
print('util symbols', util.kHandle !== util.kKeyObject, typeof util.kHandle, typeof util.kKeyObject);
print('util handle', typeof secret[util.kHandle], secret[util.kHandle] === keys.prepareSecretKey(secret));
for (const [label, buf, name, enc] of [
  ['string', 'abc', 'data'], ['buffer enc', 'abc', 'data', 'buffer'], ['hex', 'abcd', 'data', 'hex'],
  ['view', new Uint8Array([1, 2]), 'data'], ['dataview', new DataView(new ArrayBuffer(2)), 'data'],
  ['arraybuffer', new ArrayBuffer(1), 'data'], ['shared', new SharedArrayBuffer(1), 'data'],
  ['number', 5, 'data'], ['object', {}, 'key.passphrase'],
]) {
  t(`getArrayBufferOrView ${label}`, () => util.getArrayBufferOrView(buf, name, enc));
}
{
  const ab = new ArrayBuffer(8);
  print('getDataViewOrTypedArrayBuffer', util.getDataViewOrTypedArrayBuffer(new DataView(ab, 2)) === ab,
    util.getDataViewOrTypedArrayBuffer(new Uint8Array(ab, 1)) === ab);
}
for (const f of ['getCiphers', 'getHashes', 'getCurves']) {
  const a = util[f]();
  print(f, Array.isArray(a), a.length > 0, a === util[f](), a.join() === crypto[f]().join(), new Set(a).size === a.length);
}
t('toBuf string', () => util.toBuf('ab'));
t('toBuf buffer enc', () => util.toBuf('ab', 'buffer'));
t('toBuf hex', () => util.toBuf('abcd', 'hex'));
t('toBuf other', () => util.toBuf(5));
print('kNamedCurveAliases', inspect(util.kNamedCurveAliases));
for (const [alg, op] of [
  ['sha-256', 'digest'], ['SHA-1', 'digest'], [{ name: 'sha-512' }, 'digest'], ['md5', 'digest'],
  [{ name: 'hmac', hash: 'sha-384' }, 'importKey'], [{ name: 'HMAC', hash: { name: 'SHA-256' }, length: 512 }, 'generateKey'],
  [{ name: 'AES-GCM', iv: new Uint8Array([1, 2, 3]), additionalData: new DataView(new Uint8Array([9]).buffer) }, 'encrypt'],
  [{ name: 'aes-cbc', iv: new Uint8Array([4, 5]).buffer }, 'decrypt'],
  [{ name: 'RSA-OAEP', label: new Uint8Array([7]) }, 'encrypt'],
  [{ name: 'PBKDF2', hash: 'SHA-256', salt: new Uint8Array([1]), iterations: 2 }, 'deriveBits'],
  [{ name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array(0), info: new Uint8Array([2]) }, 'deriveBits'],
  [{ name: 'ECDSA', hash: 'SHA-256' }, 'sign'], [{ name: 'ECDSA', namedCurve: 'P-256' }, 'generateKey'],
  [{ name: 'RSA-PSS', saltLength: 32 }, 'sign'], [{ name: 'Ed25519' }, 'verify'], ['AES-KW', 'wrapKey'],
  [{ name: 'AES-CTR', length: 128 }, 'get key length'], [{ name: 'HMAC' }, 'importKey'],
  ['nope', 'digest'], [5, 'digest'], [{}, 'digest'], [{ name: 'SHA-256' }, 'nope'], [{ name: 'AES-GCM' }, 'encrypt'],
  [{ name: 'HMAC', hash: 'md5' }, 'importKey'],
]) {
  t(`normalizeAlgorithm ${inspect(alg, { breakLength: Infinity })} ${op}`, () => util.normalizeAlgorithm(alg, op));
}
t('hasAnyNotIn', () => [util.hasAnyNotIn(['a', 'b'], ['a']), util.hasAnyNotIn(new Set(['a']), ['a', 'b']),
  util.hasAnyNotIn([], [])].join());
t('hasAnyNotIn not iterable', () => util.hasAnyNotIn(5, []));
for (const [label, v] of [['string', 'ab'], ['buffer', Buffer.from('a')], ['arraybuffer', new ArrayBuffer(1)],
  ['view', new Float32Array(1)], ['number', 1], ['null', null]]) {
  t(`validateByteSource ${label}`, () => util.validateByteSource(v, 'salt'));
}
for (const [label, ops, usages] of [['undefined', undefined], ['ops', ['sign', 'verify', 'nope'], new Set(['sign'])],
  ['dup', ['sign', 'sign']], ['mismatch', ['sign'], new Set(['verify'])], ['not array', 'sign'],
  ['unknown only', ['x', 'y']]]) {
  t(`validateKeyOps ${label}`, () => util.validateKeyOps(ops, usages));
}
t('validateMaxBufferLength ok', () => util.validateMaxBufferLength({ byteLength: 2 ** 31 - 1 }, 'data'));
t('validateMaxBufferLength big', () => util.validateMaxBufferLength({ byteLength: 2 ** 31 }, 'data'));
t('validateMaxBufferLength null', () => util.validateMaxBufferLength(null, 'data'));
for (const a of [[1, 0, 1], [0, 0, 0, 0, 0, 1], [1, 0, 0, 0, 0], [255, 255, 255, 255], [], [0x80, 0, 0, 0]]) {
  t(`bigInt ${a}`, () => `${util.bigIntArrayToUnsignedInt(new Uint8Array(a))} ${util.bigIntArrayToUnsignedBigInt(new Uint8Array(a))}n`);
}
for (const n of ['SHA-1', 'SHA-256', 'SHA-384', 'SHA-512', 'sha-256', 'MD5', undefined]) {
  print('sizes', n, util.getBlockSize(n), util.getDigestSizeInBytes(n));
}
t('getStringOption', () => [util.getStringOption({ a: 'x' }, 'a'), util.getStringOption({ a: null }, 'a'),
  util.getStringOption(undefined, 'a'), util.getStringOption({}, 'a'), util.getStringOption(0, 'a')].map(String).join());
t('getStringOption bad', () => util.getStringOption({ a: 1 }, 'a'));
t('getUsagesUnion', () => util.getUsagesUnion(new Set(['sign', 'verify']), 'verify', 'encrypt', 'sign').join());
t('getUsagesUnion none', () => util.getUsagesUnion(new Set()).length);
t('setEngine id', () => util.setEngine(5));
t('setEngine flags', () => util.setEngine('x', 'f'));
t('getCachedHashId nope', () => util.getCachedHashId('nope'));
t('getHashCache', () => `${Object.getPrototypeOf(util.getHashCache())} ${util.getHashCache() === util.getHashCache()}`);

// x509
print('x509 same', x509.X509Certificate === crypto.X509Certificate);
print('x509 internal', Object.getPrototypeOf(x509.InternalX509Certificate) === x509.X509Certificate,
  Object.getPrototypeOf(x509.InternalX509Certificate.prototype) === x509.X509Certificate.prototype);
const cert = new crypto.X509Certificate(pem('cert.pem'));
for (const v of [cert, {}, Object.create(cert)]) t('isX509Certificate', () => x509.isX509Certificate(v));
t('isX509Certificate null', () => x509.isX509Certificate(null));
const X = x509.X509Certificate;
print('x509 class', describe(X), describe(x509.InternalX509Certificate), describe(x509.isX509Certificate));
print('x509 proto', Reflect.ownKeys(X.prototype).map(String).join(','));
print('x509 internal proto', Reflect.ownKeys(x509.InternalX509Certificate.prototype).map(String).join(','));
print('x509 own', Reflect.ownKeys(cert).map(String).join(','), Object.keys(cert).length);
const ic = new x509.InternalX509Certificate();
print('x509 internal new', Reflect.ownKeys(ic).map(String).join(','), ic[util.kHandle], ic instanceof X, ic.constructor === X);
class SubCert extends X {}
const sub = new SubCert(pem('cert.pem'));
print('x509 subclass', Object.getPrototypeOf(sub) === SubCert.prototype, sub.subject === cert.subject);
for (const [label, arg] of [
  ['number', 5], ['object', {}], ['bad', 'nope'], ['view', new Uint8Array([1])], ['buffer', Buffer.from(pem('cert.pem'))],
]) {
  t(`X509Certificate ${label}`, () => new X(arg).subject);
}
t('X509Certificate call', () => X(pem('cert.pem')));
const getters = ['subject', 'subjectAltName', 'issuer', 'issuerCertificate', 'infoAccess', 'validFrom', 'validTo',
  'validFromDate', 'validToDate', 'fingerprint', 'fingerprint256', 'fingerprint512', 'keyUsage', 'serialNumber', 'raw',
  'publicKey', 'ca'];
const [kState] = Object.getOwnPropertySymbols(cert);
const withState = (state) => Object.assign(Object.create(X.prototype), { [kState]: state });
for (const g of getters) {
  t(`x509 ${g}`, () => {
    const v = cert[g];
    return `${v && typeof v === 'object' ? v.constructor.name : show(v)} ${v === cert[g]}`;
  });
  t(`x509 ${g} bare`, () => Object.getOwnPropertyDescriptor(X.prototype, g).get.call(Object.create(X.prototype)));
  t(`x509 ${g} no handle`, () => withState(new Map())[g]);
  t(`x509 ${g} state`, () => withState({ get: (k) => `state ${k}` })[g]);
}
for (const [label, f] of [
  ['toString', () => cert.toString() === pem('cert.pem')],
  ['toString state', () => withState({ get: (k) => `state ${k}` }).toString()],
  ['toString bare', () => X.prototype.toString.call(Object.create(X.prototype))],
  ['toJSON', () => cert.toJSON() === cert.toString()],
  ['toJSON own', () => ({ toString() { return 'mine'; }, __proto__: cert }).toJSON()],
  ['checkHost', () => cert.checkHost('example.com')],
  ['checkHost name', () => cert.checkHost(5)],
  ['checkHost options null', () => cert.checkHost('a', null)],
  ['checkHost options string', () => cert.checkHost('a', 'x')],
  ['checkHost subject', () => cert.checkHost('a', { subject: 5 })],
  ['checkHost subject bad', () => cert.checkHost('a', { subject: 'bad' })],
  ['checkHost subject always', () => cert.checkHost('a', { subject: 'always' })],
  ['checkHost subject never', () => cert.checkHost('a', { subject: 'never' })],
  ['checkHost wildcards', () => cert.checkHost('a', { wildcards: 'x' })],
  ['checkHost partialWildcards', () => cert.checkHost('a', { partialWildcards: 1 })],
  ['checkHost multiLabelWildcards', () => cert.checkHost('a', { multiLabelWildcards: null })],
  ['checkHost singleLabelSubdomains', () => cert.checkHost('a', { singleLabelSubdomains: {} })],
  ['checkHost options getter', () => cert.checkHost('a', { get subject() { throw new Error('getter'); } })],
  ['checkHost bare', () => X.prototype.checkHost.call(Object.create(X.prototype), 'a')],
  ['checkEmail', () => cert.checkEmail('a@b.c')],
  ['checkEmail email', () => cert.checkEmail(1)],
  ['checkEmail options', () => cert.checkEmail('a@b.c', { wildcards: 1 })],
  ['checkIP', () => cert.checkIP('127.0.0.1')],
  ['checkIP ip', () => cert.checkIP(1)],
  ['checkIP options', () => cert.checkIP('1.1.1.1', { subject: 'bad' })],
  ['checkIssued self', () => cert.checkIssued(cert)],
  ['checkIssued object', () => cert.checkIssued({})],
  ['checkIssued null', () => cert.checkIssued(null)],
  ['checkPrivateKey', () => cert.checkPrivateKey(priv)],
  ['checkPrivateKey secret', () => cert.checkPrivateKey(secret)],
  ['checkPrivateKey public', () => cert.checkPrivateKey(pub)],
  ['checkPrivateKey object', () => cert.checkPrivateKey({})],
  ['checkPrivateKey null', () => cert.checkPrivateKey(null)],
  ['verify', () => cert.verify(cert.publicKey)],
  ['verify private', () => cert.verify(priv)],
  ['verify string', () => cert.verify('x')],
  ['inspect', () => inspect(cert)],
  ['inspect nested', () => inspect({ a: { b: cert } }, { depth: 0 })],
  ['inspect custom negative', () => cert[inspect.custom](-1, {}) === cert],
  ['inspect custom', () => cert[inspect.custom](1, { depth: 0, breakLength: Infinity })],
  ['inspect custom null', () => cert[inspect.custom](1, null)],
  ['inspect custom bare', () => cert[inspect.custom].call(Object.create(X.prototype), 1, {})],
  ['toLegacyObject', () => Object.keys(cert.toLegacyObject()).join(',')],
  ['toLegacyObject bare', () => X.prototype.toLegacyObject.call({})],
]) {
  t(`x509 ${label}`, f);
}

(async () => {
  await at('jobPromise throws', () => util.jobPromise(() => { throw new Error('no job'); }));
  await at('jobPromise ok', () => util.jobPromise(() => ({ run() { this.ondone(undefined, 'done'); } })));
  await at('jobPromise err', () => util.jobPromise(() => ({ run() { this.ondone(new Error('failed'), 'x'); } })));
  await at('jobPromise this', () => util.jobPromise(() => {
    const job = { run() { this.ondone(undefined, `${this === job} ${typeof this.ondone} ${this.ondone.name}`); } };
    return job;
  }));
  for (const [label, args] of [
    ['raw', [{ name: 'PBKDF2' }, 'raw', Buffer.from('pw'), false, ['deriveBits']]],
    ['extractable', [{ name: 'HKDF' }, 'raw', Buffer.from('pw'), true, ['deriveBits']]],
    ['usages', [{ name: 'HKDF' }, 'raw', Buffer.from('pw'), false, ['sign']]],
    ['format', [{ name: 'HKDF' }, 'jwk', Buffer.from('pw'), false, ['deriveBits']]],
    ['empty', [{ name: 'PBKDF2' }, 'raw', Buffer.alloc(0), false, ['deriveKey']]],
  ]) {
    await at(`importGenericSecretKey ${label}`, async () => {
      const k = await keys.importGenericSecretKey(...args);
      return `${k.constructor.name} ${k.type} ${k.extractable} ${k.algorithm.name} ${k.usages}`;
    });
  }
})();
