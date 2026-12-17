// tls's API outside the sockets: the exports and their shapes, getCACertificates,
// convertALPNProtocols, checkServerIdentity, SecureContext and createSecureContext's option checks
// (internal/tls/secure-context), and _tls_common's translatePeerCertificate. Each error shows the
// frames node's lib gives it.
'use strict';
const tls = require('tls');
const util = require('util');
const fs = require('fs');
const path = require('path');
const common = require('_tls_common');

const read = (f) => fs.readFileSync(path.join(__dirname, f));
// The V8 of node 23 names a method call on a function "Function" (at Function.byteLength); V8 14,
// whose stack traces warp's engine has, names it by the function's name (at Buffer.byteLength).
const v8Name = (l) => l.replace(/^Function\.(?=\w+ \(node:buffer:)/, 'Buffer.');
// frames are a stack's frames up to the first of this file's.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('tls_api.js')) break;
    out.push(v8Name(l.slice(3)));
  }
  return out.join(' | ');
};
const describe = (e) => [e?.name, e?.code, JSON.stringify(e?.message),
  JSON.stringify(String(e?.stack).split('\n    at ')[0]), frames(e)].join(' | ');
const kind = (f) => {
  if (typeof f !== 'function') return typeof f;
  return `function ${JSON.stringify(f.name)} ${f.length} ${Object.hasOwn(f, 'prototype') ? 'prototype' : 'no-prototype'}`;
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  return `${'value' in d ? 'data' : 'accessor'}${d.writable ? ' w' : ''}${d.enumerable ? ' e' : ''}${d.configurable ? ' c' : ''}`;
};
const show = (v) => {
  if (typeof v === 'function') return kind(v);
  if (v instanceof Error) return describe(v);
  if (Buffer.isBuffer(v)) return `Buffer<${v.toString('hex')}>`;
  return util.inspect(v, { depth: 4, breakLength: Infinity });
};
const step = (label, f) => {
  try {
    print(label, 'ok', show(f()));
  } catch (e) {
    print(label, 'threw', describe(e));
  }
};
const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name} ${w.code} ${JSON.stringify(w.message)} | ${frames(w)}`));

print('exports', Reflect.ownKeys(tls).map((k) => `${String(k)}: ${desc(tls, k)} ${kind(desc(tls, k) === 'accessor e' ? undefined : tls[k])}`).join(', '));
print('defaults', tls.CLIENT_RENEG_LIMIT, tls.CLIENT_RENEG_WINDOW, tls.DEFAULT_ECDH_CURVE, tls.DEFAULT_MIN_VERSION,
  tls.DEFAULT_MAX_VERSION, typeof tls.DEFAULT_CIPHERS, tls.DEFAULT_CIPHERS.includes('TLS_AES_256_GCM_SHA384'));
print('_tls_common', Reflect.ownKeys(common).map((k) => `${String(k)}: ${kind(common[k])}`).join(', '));
print('same', tls.SecureContext === common.SecureContext, tls.createSecureContext === common.createSecureContext,
  tls.TLSSocket === require('_tls_wrap').TLSSocket);
print('getCiphers', tls.getCiphers() === tls.getCiphers(), tls.getCiphers().includes('tls_aes_128_gcm_sha256'),
  tls.getCiphers().every((c) => c === c.toLowerCase()), new Set(tls.getCiphers()).size === tls.getCiphers().length);
print('rootCertificates', Object.isFrozen(tls.rootCertificates), tls.rootCertificates === tls.rootCertificates,
  tls.rootCertificates.length > 100);

step('ca default', () => {
  const d = tls.getCACertificates();
  return [Object.isFrozen(d), d === tls.getCACertificates('default'), d.length === tls.rootCertificates.length];
});
step('ca bundled', () => tls.getCACertificates('bundled') === tls.rootCertificates);
step('ca system', () => {
  const s = tls.getCACertificates('system');
  return [Array.isArray(s), Object.isFrozen(s), s === tls.getCACertificates('system')];
});
step('ca extra', () => {
  const e = tls.getCACertificates('extra');
  return [e, Object.isFrozen(e)];
});
step('ca bad type', () => tls.getCACertificates('nope'));
step('ca not string', () => tls.getCACertificates(1));
step('ca null', () => tls.getCACertificates(null));

const alpn = (label, protocols, out = {}) => step(label, () => {
  const r = tls.convertALPNProtocols(protocols, out);
  return [r, out];
});
alpn('alpn array', ['h2', 'http/1.1']);
alpn('alpn empty', []);
alpn('alpn utf8', ['é']);
alpn('alpn uint8', new Uint8Array([2, 104, 50]));
alpn('alpn dataview', new DataView(new Uint8Array([9, 9, 2, 104, 50, 9]).buffer, 2, 3));
alpn('alpn int16', new Int16Array([1, 2]));
alpn('alpn string', 'h2');
alpn('alpn too long', ['h2', 'x'.repeat(256)]);
alpn('alpn not string', ['h2', 5]);
alpn('alpn out undefined', ['h2'], undefined);
step('alpn out null', () => tls.convertALPNProtocols(['h2'], null));
step('alpn uint8 out null', () => tls.convertALPNProtocols(new Uint8Array([1, 97]), null));
step('alpn view out null', () => tls.convertALPNProtocols(new DataView(new ArrayBuffer(2)), null));
step('alpn negative length', () => tls.convertALPNProtocols(new Proxy(['h2'], { get: (t, k) => (k === 'length' ? -1 : t[k]) }), {}));
step('alpn own reduce', () => {
  const p = ['h2'];
  p.reduce = () => 'x';
  return tls.convertALPNProtocols(p, {});
});
step('alpn own reduce count', () => {
  let seen;
  const p = ['h2'];
  p.reduce = (cb, init) => { seen = [cb.name, cb.length, Object.hasOwn(cb, 'prototype'), cb(init, 'ab', 0)]; return 3; };
  const out = {};
  tls.convertALPNProtocols(p, out);
  return [seen, out.ALPNProtocols];
});

const identity = (label, host, cert) => step(label, () => {
  const e = tls.checkServerIdentity(host, cert);
  return e === undefined ? 'valid' : [describe(e), e.reason, e.host, e.cert === cert];
});
identity('cn', 'a.com', { subject: { CN: 'a.com' } });
identity('cn mismatch', 'b.com', { subject: { CN: 'a.com' } });
identity('cn array', 'b.com', { subject: { CN: ['a.com', 'b.com'] } });
identity('cn array mismatch', 'c.com', { subject: { CN: ['a.com', 'b.com'] } });
identity('cn wildcard', 'x.a.com', { subject: { CN: '*.a.com' } });
identity('cn wildcard apex', 'a.com', { subject: { CN: '*.a.com' } });
identity('cn wildcard deep', 'x.y.a.com', { subject: { CN: '*.a.com' } });
identity('cn wildcard two labels', 'x.com', { subject: { CN: '*.com' } });
identity('cn partial wildcard', 'foo.a.com', { subject: { CN: 'f*o.a.com' } });
identity('cn partial wildcard short', 'fo.a.com', { subject: { CN: 'f*o.a.com' } });
identity('cn two wildcards', 'xay.a.com', { subject: { CN: 'x*a*y.a.com' } });
identity('cn idn wildcard', 'xn--x.a.com', { subject: { CN: 'xn--*.a.com' } });
identity('cn uppercase host', 'A.COM', { subject: { CN: 'a.com' } });
identity('cn uppercase pattern', 'a.com', { subject: { CN: 'A.Com' } });
identity('cn trailing dot', 'a.com.', { subject: { CN: 'a.com' } });
identity('cn pattern trailing dot', 'a.com', { subject: { CN: 'a.com.' } });
identity('cn empty label', 'a.com', { subject: { CN: 'a..com' } });
identity('cn non-ascii', 'é.com', { subject: { CN: 'é.com' } });
identity('cn empty', 'a.com', { subject: { CN: '' } });
identity('dns', 'b.com', { subject: { CN: 'a.com' }, subjectaltname: 'DNS:a.com, DNS:b.com' });
identity('dns not cn', 'a.com', { subject: { CN: 'a.com' }, subjectaltname: 'DNS:b.com' });
identity('dns wildcard', 'x.b.com', { subjectaltname: 'DNS:*.b.com' });
identity('dns uri only', 'a.com', { subject: { CN: 'a.com' }, subjectaltname: 'URI:http://a.com' });
identity('ip', '127.0.0.1', { subjectaltname: 'DNS:a.com, IP Address:127.0.0.1' });
identity('ip mismatch', '10.0.0.1', { subjectaltname: 'IP Address:127.0.0.1, IP Address:::1' });
identity('ip6 canonical', '0:0:0:0:0:0:0:1', { subjectaltname: 'IP Address:::1' });
identity('ip not in cn', '127.0.0.1', { subject: { CN: '127.0.0.1' } });
identity('quoted', 'a,b.com', { subjectaltname: 'DNS:"a\\u002cb.com", DNS:c.com' });
identity('quoted second', 'c.com', { subjectaltname: 'DNS:"a\\u002cb.com", DNS:c.com' });
identity('quoted bad', 'a.com', { subjectaltname: 'DNS:"a.com' });
identity('no names', 'a.com', {});
identity('no names subject', 'a.com', { subject: {} });
identity('number host', 5, { subject: { CN: '5' } });
identity('null cert', 'a.com', null);
identity('symbol host', Symbol('h'), {});
identity('empty host', '', { subject: { CN: 'a' } });
identity('cn number', 'a.com', { subject: { CN: 5 } });
identity('cn array number', 'a.com', { subject: { CN: ['b.com', 5] } });
identity('cn symbol', 'a.com', { subject: { CN: Symbol('cn') } });
identity('cn own replace', 'a.com', { subject: { CN: { replace: () => 'A.COM' } } });
identity('cn own replace chain', 'b.com', { subject: { CN: { replace: () => ({ replace: () => ({ split: () => ['b', 'com'] }) }) } } });
identity('altnames number', 'a.com', { subjectaltname: 5 });
identity('altnames array', 'a.com', { subjectaltname: ['DNS:a.com'] });
identity('altnames object', 'b.com', { subjectaltname: { includes: () => false, split: () => ['DNS:a.com'] } });
identity('altnames object quoted', 'b.com', { subjectaltname: { includes: () => true, length: 0 } });
identity('ip invalid', '127.0.0.1', { subjectaltname: 'IP Address:999.1.1.1' });
step('cn reads', () => {
  let n = 0;
  const cert = { subject: { get CN() { n++; return 'a.com'; } } };
  const e = tls.checkServerIdentity('b.com', cert);
  return [n, e.reason];
});
step('subject reads', () => {
  let n = 0;
  const cert = { get subject() { n++; return { CN: 'a.com' }; }, get subjectaltname() { n += 10; return undefined; } };
  return [n, tls.checkServerIdentity('a.com', cert), n];
});

step('SecureContext call', () => {
  const c = tls.SecureContext();
  return [c instanceof tls.SecureContext, Reflect.ownKeys(c), c.context.constructor.name];
});
step('SecureContext new', () => Reflect.ownKeys(new tls.SecureContext()));
step('SecureContext method', () => new tls.SecureContext('TLSv1_2_method').context.constructor.name);
step('SecureContext method min conflict', () => new tls.SecureContext('TLSv1_2_method', 0, 'TLSv1.2'));
step('SecureContext method max conflict', () => new tls.SecureContext('TLSv1_2_method', 0, undefined, 'TLSv1.3'));
step('SecureContext bad min', () => new tls.SecureContext(undefined, 0, 'TLSv0'));
step('SecureContext bad max', () => new tls.SecureContext(undefined, 0, undefined, 'SSLv3'));
step('SecureContext null min', () => Reflect.ownKeys(new tls.SecureContext(undefined, 0, null)));
step('SecureContext options float', () => new tls.SecureContext(undefined, 1.5));
step('SecureContext options string', () => new tls.SecureContext(undefined, '1'));
step('SecureContext options', () => Reflect.ownKeys(new tls.SecureContext(undefined, 4)));

const ctx = (label, options) => step(label, () => {
  const c = tls.createSecureContext(options);
  return [c instanceof tls.SecureContext, Reflect.ownKeys(c)];
});
const key = read('server.key');
const cert = read('server.pem');
const ca = read('ca.pem');
ctx('ctx none', undefined);
ctx('ctx empty', {});
ctx('ctx null', null);
ctx('ctx number', 5);
ctx('ctx string', 'x');
ctx('ctx key cert ca', { key, cert, ca });
ctx('ctx arrays', { key: [key], cert: [cert], ca: [ca] });
ctx('ctx key object', { key: [{ pem: key }], cert });
ctx('ctx honorCipherOrder', { honorCipherOrder: true });
ctx('ctx honorCipherOrder symbol', { honorCipherOrder: true, secureOptions: Symbol('o') });
ctx('ctx honorCipherOrder string', { honorCipherOrder: true, secureOptions: '1' });
ctx('ctx ca bad pem', { ca: 'not a pem' });
ctx('ctx cert bad pem', { cert: 'not a pem' });
ctx('ctx key bad pem', { key: 'not a pem' });
ctx('ctx pfx bad', { pfx: 'x' });
ctx('ctx pfx array bad', { pfx: [{ buf: 'x', passphrase: 'p' }] });
ctx('ctx crl bad', { crl: 'not a crl' });
ctx('ctx dhparam bad', { dhparam: 'not dh' });
ctx('ctx ecdhCurve bad', { ecdhCurve: 'nope' });
ctx('ctx sigalgs bad', { sigalgs: 'nope' });
ctx('ctx ciphers bad', { ciphers: 'nope' });
ctx('ctx min max', { minVersion: 'TLSv1.3', maxVersion: 'TLSv1.3' });
ctx('ctx bad min', { minVersion: 'TLSv1.4' });
ctx('ctx protocol conflict', { secureProtocol: 'TLSv1_2_method', maxVersion: 'TLSv1.2' });
ctx('ctx secureOptions', { secureOptions: -1.5 });
ctx('ctx ciphers number', { ciphers: 5 });
ctx('ctx ciphers empty list', { ciphers: ':' });
ctx('ctx ciphers suites', { ciphers: 'TLS_AES_128_GCM_SHA256' });
ctx('ctx ciphers null', { ciphers: null });
ctx('ctx ca number', { ca: 5 });
ctx('ctx ca array number', { ca: [ca, 5] });
ctx('ctx cert number', { cert: [5] });
ctx('ctx key number', { key: 5 });
ctx('ctx key object number', { key: [{ pem: 5 }] });
ctx('ctx passphrase number', { key, passphrase: 5 });
ctx('ctx key passphrase number', { key: [{ pem: key, passphrase: 5 }] });
ctx('ctx sigalgs empty', { sigalgs: '' });
ctx('ctx sigalgs number', { sigalgs: 5 });
ctx('ctx identifier no engine', { privateKeyIdentifier: 'k' });
ctx('ctx identifier and key', { privateKeyIdentifier: 'k', privateKeyEngine: 'e', key });
ctx('ctx identifier number', { privateKeyIdentifier: 5, privateKeyEngine: 'e' });
ctx('ctx engine number', { privateKeyIdentifier: 'k', privateKeyEngine: 5 });
ctx('ctx ecdhCurve number', { ecdhCurve: 5 });
ctx('ctx ecdhCurve null', { ecdhCurve: null });
ctx('ctx dhparam number', { dhparam: 5 });
ctx('ctx crl number', { crl: 5 });
ctx('ctx crl array number', { crl: [5] });
ctx('ctx sessionIdContext number', { sessionIdContext: 5 });
ctx('ctx sessionIdContext', { sessionIdContext: 'abc' });
ctx('ctx clientCertEngine number', { clientCertEngine: 5 });
ctx('ctx ticketKeys string', { ticketKeys: 'x' });
ctx('ctx ticketKeys short', { ticketKeys: Buffer.alloc(10) });
ctx('ctx ticketKeys', { ticketKeys: Buffer.alloc(48) });
ctx('ctx sessionTimeout negative', { sessionTimeout: -1 });
ctx('ctx sessionTimeout string', { sessionTimeout: '1' });
ctx('ctx sessionTimeout', { sessionTimeout: 300 });

step('translate null', () => common.translatePeerCertificate(null));
step('translate undefined', () => common.translatePeerCertificate(undefined));
step('translate plain', () => common.translatePeerCertificate({ subject: { CN: 'a' } }));
step('translate infoAccess', () => common.translatePeerCertificate({
  infoAccess: 'OCSP - URI:http://o.example\nCA Issuers - URI:"http://i.example/\\u0041"\nOCSP - URI:http://p.example',
}));
step('translate issuer', () => {
  const root = { subject: { CN: 'root' }, infoAccess: 'OCSP - URI:http://r' };
  root.issuerCertificate = root;
  const leaf = { subject: { CN: 'leaf' }, issuerCertificate: root };
  const out = common.translatePeerCertificate(leaf);
  return [out === leaf, out.issuerCertificate === root, root.issuerCertificate === root, root.infoAccess];
});
step('translate infoAccess number', () => common.translatePeerCertificate({ infoAccess: 5 }));
step('translate bad json', () => common.translatePeerCertificate({ infoAccess: 'OCSP - URI:"bad' }));
step('translate no colon', () => common.translatePeerCertificate({ infoAccess: 'nothing here\nk:v\n:\nx' }));
step('translate own replace', () => {
  let seen;
  const c = common.translatePeerCertificate({ infoAccess: { replace: (re, cb) => { seen = [String(re), cb.name, cb.length, Object.hasOwn(cb, 'prototype'), cb('all', 'k', '"\\u0041"')]; return 'r'; } } });
  return [seen, c];
});

// SecureContext's certificates as OpenSSL keeps them: a slot per key type, the issuer node finds
// for getIssuer, the CA store addRootCerts swaps, PKCS#12 files, encrypted keys, DH parameters and
// signature algorithm lists.
const crypto = require('crypto');
const subject = (b) => b && new crypto.X509Certificate(b).subject.replace(/\n/g, ',');
const p = (f) => read(path.join('pfx', f));
const serverPem = read('server.pem');
const serverKey = read('server.key');
const selfPem = read('self.pem');
const selfKey = read('self.key');
const native = () => tls.createSecureContext().context;
const certs = (label, opts) => step(label, () => {
  const c = tls.createSecureContext(opts).context;
  return [subject(c.getCertificate()), subject(c.getIssuer())];
});
const withKeys = (label, f) => step(label, () => {
  try {
    return f();
  } catch (e) {
    return [describe(e), Object.keys(e), e.opensslErrorStack];
  }
});

step('slots two types', () => {
  const c = native();
  c.setCert(serverPem); c.setKey(serverKey); c.setCert(selfPem); c.setKey(selfKey);
  return [subject(c.getCertificate()), subject(c.getIssuer())];
});
step('slots other type key', () => { const c = native(); c.setCert(selfPem); c.setKey(serverKey); return subject(c.getCertificate()); });
step('slots key then other cert', () => { const c = native(); c.setKey(selfKey); c.setCert(ca); return subject(c.getCertificate()); });
step('slots mismatch', () => { const c = native(); c.setCert(ca); c.setKey(selfKey); });
step('slots unset', () => [native().getCertificate(), native().getIssuer()]);
certs('issuer from ca', { ca, cert: serverPem, key: serverKey });
certs('issuer from chain', { cert: Buffer.concat([serverPem, ca]), key: serverKey });
certs('issuer roots', { cert: serverPem, key: serverKey });
certs('issuer self', { ca: selfPem, cert: selfPem, key: selfKey });
certs('issuer chain order', { cert: Buffer.concat([serverPem, selfPem, ca]), key: serverKey });
certs('issuer ca bad first', { ca: '-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n' + ca, cert: serverPem, key: serverKey });
certs('issuer ca after key', { ca: Buffer.concat([serverKey, ca]), cert: serverPem, key: serverKey });
certs('issuer trusted ca', { ca: p('ca-trusted.pem'), cert: serverPem, key: serverKey });
certs('trusted cert', { ca, cert: p('server-trusted.pem'), key: serverKey });
certs('trusted chain skipped', { cert: Buffer.concat([serverPem, p('ca-trusted.pem')]), key: serverKey });
step('store swap', () => {
  const c = native();
  c.addCACert(ca); c.setCert(serverPem);
  const a = subject(c.getIssuer());
  // Adding to the store after this crashes node 23: it keeps the store addRootCerts freed.
  c.addRootCerts(); c.setCert(serverPem);
  return [a, subject(c.getIssuer())];
});
withKeys('cert bad chain', () => tls.createSecureContext({ cert: serverPem + '-----BEGIN CERTIFICATE-----\nMAA=\n-----END CERTIFICATE-----\n' }));
withKeys('cert bad first', () => tls.createSecureContext({ cert: '-----BEGIN CERTIFICATE-----\nAgEF\n-----END CERTIFICATE-----\n' }));
ctx('crl cert pem', { crl: ca });

certs('pfx default', { pfx: p('server.pfx'), passphrase: 'sesame' });
certs('pfx default wrong', { pfx: p('server.pfx'), passphrase: 'nope' });
certs('pfx default none', { pfx: p('server.pfx') });
certs('pfx default empty', { pfx: p('server.pfx'), passphrase: '' });
certs('pfx 3des', { pfx: p('server-3des.pfx'), passphrase: 'sesame' });
certs('pfx 3des wrong', { pfx: p('server-3des.pfx'), passphrase: 'x' });
certs('pfx 2des', { pfx: p('pbe2des.pfx'), passphrase: 'sesame' });
certs('pfx empty none', { pfx: p('server-empty.pfx') });
certs('pfx empty given', { pfx: p('server-empty.pfx'), passphrase: 'x' });
certs('pfx plain none', { pfx: p('server-plain.pfx') });
certs('pfx plain given', { pfx: p('server-plain.pfx'), passphrase: 'x' });
certs('pfx cert only', { pfx: p('cert-only.pfx'), passphrase: 'sesame' });
certs('pfx utf8 pass', { pfx: p('utf8pass.pfx'), passphrase: 'sésame' });
certs('pfx utf8 pass latin1', { pfx: p('utf8pass.pfx'), passphrase: Buffer.from('sésame', 'latin1') });
certs('pfx self', { pfx: p('self.pfx'), passphrase: 'sesame' });
certs('pfx array', { pfx: [{ buf: p('server.pfx'), passphrase: 'sesame' }] });
certs('pfx array outer pass', { pfx: [p('server.pfx')], passphrase: 'sesame' });
certs('pfx array two', { pfx: [{ buf: p('server-plain.pfx') }, { buf: p('self.pfx'), passphrase: 'sesame' }] });
certs('pfx and cert', { pfx: p('server.pfx'), passphrase: 'sesame', cert: selfPem, key: selfKey });
certs('pfx string', { pfx: p('server-plain.pfx').toString('latin1') });
for (const f of ['nomac-pass.pfx', 'legacy.pfx', 'md5mac.pfx', 'mixed.pfx']) {
  certs(`pfx ${f} none`, { pfx: p(f) });
  certs(`pfx ${f} sesame`, { pfx: p(f), passphrase: 'sesame' });
  certs(`pfx ${f} x`, { pfx: p(f), passphrase: 'x' });
}
for (const b of [[], [0x30], [0x30, 0x03, 0x02, 0x01, 0x03], [0x30, 0x80, 0, 0], [0x30, 0x05, 0x02], [0x04, 0x01, 0x00],
  [0x30, 0x00], [0x30, 0x03, 0x02, 0x01, 0x05], [0x30, 0x06, 0x02, 0x01, 0x03, 0x30, 0x01, 0x00],
  [0x30, 0x84, 0xff, 0xff, 0xff, 0xff], [0x30, 0x82, 0x01], [0x30, 0x81, 0x05, 1, 2, 3, 4, 5], [0x02, 0x01, 0x03]]) {
  certs(`pfx garbage ${Buffer.from(b).toString('hex')}`, { pfx: Buffer.from(b) });
}
{
  const f = p('server.pfx');
  certs('pfx truncated', { pfx: f.subarray(0, 100) });
  certs('pfx trailing', { pfx: Buffer.concat([f, Buffer.from([0])]), passphrase: 'sesame' });
  const mac = Buffer.from(f);
  mac[mac.length - 5] ^= 1;
  certs('pfx mac flipped', { pfx: mac, passphrase: 'sesame' });
  const content = Buffer.from(f);
  content[300] ^= 1;
  certs('pfx content flipped', { pfx: content, passphrase: 'sesame' });
}
step('pkcs12 no args', () => native().loadPKCS12());
step('pkcs12 number', () => native().loadPKCS12(5));
step('pkcs12 pass number', () => native().loadPKCS12(p('server.pfx'), 5));
step('pkcs12 pass string', () => native().loadPKCS12(p('server.pfx'), 'sesame'));
step('pkcs12 pass undefined', () => native().loadPKCS12(p('server-plain.pfx'), undefined));
step('pkcs12 pass nul', () => { const c = native(); c.loadPKCS12(p('server.pfx'), Buffer.from('sesame\0junk')); return subject(c.getCertificate()); });
step('pkcs12 pass empty', () => { const c = native(); c.loadPKCS12(p('server-empty.pfx'), Buffer.alloc(0)); return subject(c.getIssuer()); });
step('pkcs12 failed keeps none', () => {
  const c = native();
  c.setCert(selfPem);
  try { c.loadPKCS12(p('server.pfx'), Buffer.from('nope')); } catch {}
  return [c.getCertificate(), c.getIssuer()];
});

for (const [label, key, passphrase] of [['scrypt', 'key-scrypt.pem', 'sesame'], ['scrypt wrong', 'key-scrypt.pem', 'x'],
  ['scrypt none', 'key-scrypt.pem', undefined], ['pkcs12 pbe', 'key-p12pbe.pem', 'sesame'], ['pkcs12 pbe wrong', 'key-p12pbe.pem', 'x'],
  ['sha512 prf', 'key-sha512.pem', 'sesame'], ['sha512 prf wrong', 'key-sha512.pem', 'x']]) {
  certs(`key ${label}`, { key: [{ pem: p(key), passphrase }], cert: serverPem });
}

const pemDER = (b) => Buffer.from(String(b).replace(/-----[^-]+-----|\s/g, ''), 'base64');
const derLength = (n) => (n < 128 ? [n] : n < 256 ? [0x81, n] : [0x82, n >> 8, n & 255]);
// tlv is the header length and the end of the DER element at i.
const tlv = (b, i) => {
  if (!(b[i + 1] & 0x80)) return [2, i + 2 + b[i + 1]];
  const k = b[i + 1] & 0x7f;
  return [2 + k, i + 2 + k + b.subarray(i + 2, i + 2 + k).reduce((a, x) => a * 256 + x, 0)];
};
// withLength are PKCS#3 parameters with dh1024's prime and generator, then extra.
const withLength = (der, extra) => {
  const start = tlv(der, 0)[0];
  const end = tlv(der, tlv(der, start)[1])[1];
  const body = Buffer.concat([der.subarray(start, end), Buffer.from(extra)]);
  return Buffer.concat([Buffer.from([0x30, ...derLength(body.length)]), body]);
};
const lines64 = (der) => der.toString('base64').match(/.{1,64}/g).join('\n');
const block = (type, body, header = '') => `-----BEGIN ${type}-----\n${header}${body}\n-----END ${type}-----\n`;
const pemOf = (type, der) => block(type, lines64(der));
const dh = (label, v) => step(label, () => native().setDHParam(v));
for (const f of ['dh512.pem', 'dh1024.pem', 'dh1536x.pem', 'dh2048x.pem']) dh(`dh ${f}`, p(f));
dh('dh true', true);
dh('dh false', false);
dh('dh string', 'x');
dh('dh empty', '');
dh('dh empty buffer', Buffer.alloc(0));
dh('dh cert', ca);
dh('dh 1024 then 512', p('dh1024.pem').toString() + p('dh512.pem').toString());
dh('dh 512 then 1024', p('dh512.pem').toString() + p('dh1024.pem').toString());
dh('dh x942 as pkcs3', p('dh2048x.pem').toString().replace(/X9\.42 DH/g, 'DH'));
dh('dh pkcs3 as x942', p('dh1024.pem').toString().replace(/DH PARAMETERS/g, 'X9.42 DH PARAMETERS'));
for (const [label, extra] of [['none', []], ['100', [2, 1, 100]], ['159', [2, 1, 159]], ['160', [2, 1, 160]],
  ['200', [2, 2, 0, 200]], ['zero', [2, 1, 0]], ['empty', [2, 0]], ['two', [2, 1, 1, 2, 1, 1]],
  ['minus one', [2, 1, 0xff]], ['minus two', [2, 1, 0xfe]], ['padded', [2, 2, 0, 1]], ['nine bytes', [2, 9, 1, 0, 0, 0, 0, 0, 0, 0, 0]],
  ['int32 max', [2, 4, 0x7f, 0xff, 0xff, 0xff]], ['int32 over', [2, 5, 0, 0x80, 0, 0, 0]], ['octet', [4, 1, 100]]]) {
  dh(`dh length ${label}`, pemOf('DH PARAMETERS', withLength(pemDER(p('dh1024.pem')), extra)));
}

for (const s of ['RSA+SHA256', 'rsa+sha256', 'RSA+sha256', 'SHA256+RSA', 'RSA-PSS+SHA256', 'PSS+SHA384', 'ECDSA+SHA256',
  'ECDSA+SHA224', 'ECDSA+SHA1', 'DSA+SHA256', 'RSA+SHA1', 'RSA+SHA224', 'RSA+MD5', 'RSA+SHA512-256', 'ECDSA+SHA3-256',
  'ed25519', 'ed448', 'ED25519', 'rsa_pss_rsae_sha256', 'rsa_pss_pss_sha256', 'rsa_pkcs1_sha256', 'rsa_pkcs1_sha224',
  'rsa_pkcs1_sha1', 'ecdsa_secp256r1_sha256', 'ecdsa_sha224', 'ecdsa_sha1', 'dsa_sha256', 'ecdsa_brainpoolP256r1_sha256',
  'rsa_pkcs1_md5_sha1', 'RSA+SHA256:RSA+SHA256', 'RSA+SHA256:rsa_pkcs1_sha256', 'RSA-PSS+SHA256:rsa_pss_rsae_sha256',
  'RSA-PSS+SHA256:rsa_pss_pss_sha256', ' RSA+SHA256 : ed25519 ', 'RSA+SHA256:', ':RSA+SHA256', 'RSA+', '+SHA256',
  'RSA+SHA256+X', 'RSA+RSA', 'SHA256+SHA384', 'RSA+sha-256', 'RSA+SHA256\t', 'RSA+SHA2-256', 'RSA+sha256WithRSAEncryption',
  'RSA+RSA-SHA256', 'RSA+id-sha256', 'gostr34102012_256a', 'x'.repeat(39), 'x'.repeat(40), `${'RSA-PSS+SHA256'.padEnd(38, ' ')}x`,
  'RSA+SHA256:'.repeat(60) + 'ed25519', 'ecdsa+sha256', 'Ecdsa+SHA256', 'RSA+ SHA256', 'RSA +SHA256', 'RSA+SHA256\0junk',
  '\0', 'ed25519:ed448:ECDSA+SHA256:ECDSA+SHA384:ECDSA+SHA512:RSA-PSS+SHA256:RSA+SHA256:DSA+SHA1']) {
  ctx(`sigalgs ${JSON.stringify(s).slice(0, 60)}`, { sigalgs: s });
}

// OpenSSL's PEM reader: lines, headers, base64, encrypted blocks, and the errors node throws, with
// opensslErrorStack.
const certDER = pemDER(serverPem);
const body = lines64(certDER);
// server.pem's certificate encrypted the old PEM way (EVP_BytesToKey with MD5, IV of 7s), with an
// empty passphrase but "aes wrong pass"'s "x".
const encrypted = JSON.parse(p('encrypted.json'));
const encHeader = 'Proc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,00112233445566778899AABBCCDDEEFF\n\n';
const withAux = (aux) => block('TRUSTED CERTIFICATE', lines64(Buffer.concat([certDER, Buffer.from(aux)])));
for (const [label, cert] of [
  ['ok', block('CERTIFICATE', body)],
  ['blank before end', block('CERTIFICATE', `${body}\n`)],
  ['blank inside', block('CERTIFICATE', body.replace(/\n/, '\n\n'))],
  ['two blanks', block('CERTIFICATE', body, 'Foo: bar\n\n\n')],
  ['header', block('CERTIFICATE', body, 'Foo: bar\n\n')],
  ['header no blank', block('CERTIFICATE', body, 'Foo: bar\n')],
  ['proc type 5', block('CERTIFICATE', body, 'Proc-Type: 5,ENCRYPTED\n\n')],
  ['not encrypted', block('CERTIFICATE', body, 'Proc-Type: 4,SIGNED\n\n')],
  ['encrypted junk', block('CERTIFICATE', body, 'Proc-Type: 4,ENCRYPTED junk\n\n')],
  ['encryptedx', block('CERTIFICATE', body, 'Proc-Type: 4,ENCRYPTEDX\n\n')],
  ['no dek info', block('CERTIFICATE', body, 'Proc-Type: 4,ENCRYPTED\nFoo: bar\n\n')],
  ['unknown cipher', block('CERTIFICATE', body, 'Proc-Type: 4,ENCRYPTED\nDEK-Info: FOO-CBC,00\n\n')],
  ['cipher no iv', block('CERTIFICATE', body, 'Proc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC\n\n')],
  ['cipher space iv', block('CERTIFICATE', body, 'Proc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC 00\n\n')],
  ['bad iv', block('CERTIFICATE', body, 'Proc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,XY\n\n')],
  ['short iv', block('CERTIFICATE', body, 'Proc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,0011\n\n')],
  ['aes', encrypted.aes],
  ['aes lowercase', encrypted['aes lowercase']],
  ['aes alias', encrypted['aes alias']],
  ['aes wrong pass', encrypted['aes wrong pass']],
  ['aes not encrypted data', block('CERTIFICATE', body, encHeader)],
  ['des3', encrypted.des3],
  ['des ede', encrypted['des ede']],
  ['des legacy', block('CERTIFICATE', body, 'Proc-Type: 4,ENCRYPTED\nDEK-Info: DES-CBC,0011223344556677\n\n')],
  ['bad base64', block('CERTIFICATE', body.replace(/^(.{10})./, '$1!'))],
  ['padding inside', block('CERTIFICATE', body.replace(/^(.{10})./, '$1='))],
  ['dash inside', block('CERTIFICATE', body.replace(/^(.{10})./, '$1-'))],
  ['crlf', block('CERTIFICATE', body).replace(/\n/g, '\r\n')],
  ['trailing spaces', block('CERTIFICATE', body).replace(/\n/g, '  \t\n')],
  ['leading spaces', block('CERTIFICATE', body.replace(/^/gm, '  '))],
  ['bom', `﻿${block('CERTIFICATE', body)}`],
  ['bom second line', `x\n﻿${block('CERTIFICATE', body)}`],
  ['high byte', block('CERTIFICATE', body.replace(/\n/, 'é\n'))],
  ['nul', block('CERTIFICATE', body.replace(/^(.{10})/, '$1\0'))],
  ['end mismatch', block('CERTIFICATE', body).replace('END CERTIFICATE', 'END X509 CRL')],
  ['no end', `-----BEGIN CERTIFICATE-----\n${body}\n`],
  ['end trailing', block('CERTIFICATE', body).replace('-----END CERTIFICATE-----', '-----END CERTIFICATE-----x')],
  ['begin no tail', `-----BEGIN CERTIFICATE\n${body}\n-----END CERTIFICATE-----\n`],
  ['begin trailing', block('CERTIFICATE', body).replace('-----BEGIN CERTIFICATE-----', '-----BEGIN CERTIFICATE-----x')],
  ['garbage before', `hello\nworld\n${block('CERTIFICATE', body)}`],
  ['one line', block('CERTIFICATE', certDER.toString('base64'))],
  ['ragged lines', block('CERTIFICATE', certDER.toString('base64').match(/.{1,50}/g).join('\n'))],
  ['long line after blank', block('CERTIFICATE', certDER.toString('base64').match(/.{1,80}/g).join('\n'), encHeader)],
  ['short line after blank', block('CERTIFICATE', certDER.toString('base64').match(/.{1,50}/g).join('\n'), encHeader)],
  ['x509 certificate', block('X509 CERTIFICATE', body)],
  ['trusted empty aux', withAux([0x30, 0])],
  ['trusted aux', withAux([0x30, 12, 0x30, 10, 6, 8, 0x2b, 6, 1, 5, 5, 7, 3, 1])],
  ['trusted bad aux', withAux([2, 1, 5])],
  ['trusted bad aux oid', withAux([0x30, 5, 0x30, 3, 6, 1, 0x80])],
  ['trusted aux too long', withAux([0x30, 9])],
  ['key block first', block('PRIVATE KEY', 'AAAA') + block('CERTIFICATE', body)],
  ['bad block first', block('FOO', 'A!AA') + block('CERTIFICATE', body)],
  ['empty block first', block('FOO', '') + block('CERTIFICATE', body)],
  ['truncated der', block('CERTIFICATE', lines64(certDER.subarray(0, certDER.length - 10)))],
  ['huge length', block('CERTIFICATE', lines64(Buffer.from([0x30, 0x84, 0xff, 0xff, 0xff, 0xff, 0])))],
  ['long form length', block('CERTIFICATE', lines64(Buffer.from([0x30, 0x89, 1, 0, 0, 0, 0, 0, 0, 0, 0])))],
  ['wrong inner tag', block('CERTIFICATE', lines64(Buffer.from([0x30, 3, 2, 1, 5])))],
  ['extra bad', block('CERTIFICATE', body) + block('CERTIFICATE', 'A!AA')],
  ['extra blank', block('CERTIFICATE', body) + block('CERTIFICATE', `${body}\n`)],
  ['extra trusted', block('CERTIFICATE', body) + block('TRUSTED CERTIFICATE', body)],
  ['extra garbage after', `${block('CERTIFICATE', body)}garbage\n`],
  ['extra truncated', block('CERTIFICATE', body) + block('CERTIFICATE', lines64(certDER.subarray(0, 40)))],
]) {
  withKeys(`pem ${label}`, () => {
    const c = native();
    c.setCert(cert);
    return subject(c.getCertificate());
  });
}
certs('pem ca bad block first', { cert: serverPem, key: serverKey, ca: block('FOO', 'A!AA') + ca });
certs('pem ca then blank', { cert: serverPem, key: serverKey, ca: ca + block('CERTIFICATE', `${body}\n`) });
certs('pem ca encrypted', { cert: serverPem, key: serverKey, ca: ca.toString().replace('-----\n', `-----\n${encHeader}`) });
ctx('pem crl blank', { crl: block('X509 CRL', 'MAA=\n') });
dh('dh blank before end', block('DH PARAMETERS', `${lines64(pemDER(p('dh1024.pem')))}\n`));
dh('dh header', block('DH PARAMETERS', lines64(pemDER(p('dh1024.pem'))), 'Foo: bar\n\n'));
withKeys('pem key blank before end', () => {
  native().setKey(String(serverKey).replace('\n-----END', '\n\n-----END'));
  return 'ok';
});

// setKey reads a key as PEM_read_bio_PrivateKey: OpenSSL's decoders on each block in turn, then
// its legacy reader on the first block named for a key. The keys are node's exports of server.key
// and of an RSA and an Ed25519 key.
const keys = JSON.parse(p('keys.json'));
const keyDER = (name) => Buffer.from(keys[name], 'base64');
const keyBody = lines64(keyDER('ec pkcs8'));
const keyPem = block('PRIVATE KEY', keyBody);
const patched = (b, f) => {
  const c = Buffer.from(b);
  f(c);
  return c;
};
const ecSec1 = keyDER('ec sec1');
const ecParams = ecSec1.subarray(39, 51);
const p256 = Buffer.from([0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07]);
const otherCurve = (b) => patched(b, (c) => { c[c.indexOf(p256) + 7] = 0x55; });
const scryptDER = pemDER(p('key-scrypt.pem'));
const epki = keyDER('ec pkcs8 aes');
const junk = (bytes) => Buffer.from(bytes);
for (const [label, key, passphrase] of [
  ['garbage first', block('PRIVATE KEY', 'AAAA') + keyPem],
  ['bad base64 first', block('PRIVATE KEY', 'A!AA') + keyPem],
  ['blank first', block('PRIVATE KEY', `${keyBody}\n`) + keyPem],
  ['short header', block('PRIVATE KEY', keyBody, 'Foo: bar\n\n')],
  ['long header', block('PRIVATE KEY', keyBody, 'Foo: barbaz\n\n')],
  ['cert first', String(serverPem) + keyPem],
  ['crlf', keyPem.replace(/\n/g, '\r\n')],
  ['no end', keyPem.replace(/-----END[^\n]*\n/, '')],
  ['dh params first', String(p('dh1024.pem')) + keyPem],
  ['other block first', block('FOO', 'AAAA') + keyPem],
  ['unknown cipher first', block('PRIVATE KEY', keyBody, 'Proc-Type: 4,ENCRYPTED\nDEK-Info: FOO,00\n\n') + keyPem],
  ['public key', block('PUBLIC KEY', lines64(Buffer.concat([
    Buffer.from('3059301306072a8648ce3d020106082a8648ce3d030107', 'hex'), ecSec1.subarray(53)])))],
  ['der', keyDER('ec pkcs8')],
  ['empty', ''],
  ['traditional', keys['ec trad aes'], 'sesame'],
  ['traditional none', keys['ec trad aes']],
  ['traditional wrong', keys['ec trad aes'], 'x'],
  ['traditional long passphrase', keys['ec trad aes'], 'x'.repeat(1100)],
  ['epki', block('ENCRYPTED PRIVATE KEY', lines64(epki)), 'sesame'],
  ['epki none', block('ENCRYPTED PRIVATE KEY', lines64(epki))],
  ['epki 1024 passphrase', block('ENCRYPTED PRIVATE KEY', lines64(epki)), 'x'.repeat(1024)],
  ['epki long passphrase', block('ENCRYPTED PRIVATE KEY', lines64(epki)), 'x'.repeat(1025)],
  ['epki in ec name', block('EC PRIVATE KEY', lines64(epki)), 'sesame'],
  ['epki in plain name', block('PRIVATE KEY', lines64(epki)), 'sesame'],
  ['unknown pbe', block('ENCRYPTED PRIVATE KEY', lines64(patched(scryptDER, (c) => { c[15] = 0x0e; }))), 'sesame'],
  ['pbe md5 des', block('ENCRYPTED PRIVATE KEY', lines64(patched(scryptDER, (c) => { c[15] = 0x03; }))), 'sesame'],
  ['unknown kdf', block('ENCRYPTED PRIVATE KEY', lines64(patched(scryptDER, (c) => { c[30] = 0x0c; }))), 'sesame'],
  ['junk ec', block('EC PRIVATE KEY', lines64(junk([0x30, 3, 4, 1, 0])))],
  ['junk ec version', block('EC PRIVATE KEY', lines64(junk([0x30, 6, 2, 1, 7, 4, 1, 0])))],
  ['junk rsa', block('RSA PRIVATE KEY', lines64(junk([0x30, 3, 2, 1, 0])))],
  ['junk dsa', block('DSA PRIVATE KEY', lines64(junk([0x30, 3, 2, 1, 0])))],
  ['junk pkcs8', block('PRIVATE KEY', lines64(junk([0x30, 3, 2, 1, 0])))],
  ['junk epki', block('ENCRYPTED PRIVATE KEY', lines64(junk([0x30, 3, 2, 1, 0]))), 'sesame'],
  ['junk then junk', block('PRIVATE KEY', 'AAAA') + block('PRIVATE KEY', lines64(junk([0x30, 3, 2, 1, 0])))],
  ['unknown algorithm', block('PRIVATE KEY', lines64(patched(keyDER('ec pkcs8'), (c) => { c[16] = 0x09; })))],
  ['pkcs8 off curve', block('PRIVATE KEY', lines64(patched(keyDER('ec pkcs8'), (c) => { c[c.length - 1] ^= 1; })))],
  ['pkcs8 other curve', block('PRIVATE KEY', lines64(otherCurve(keyDER('ec pkcs8'))))],
  ['sec1 other curve', block('EC PRIVATE KEY', lines64(otherCurve(ecSec1)))],
  ['sec1 off curve', block('EC PRIVATE KEY', lines64(patched(ecSec1, (c) => { c[c.length - 1] ^= 1; })))],
  ['sec1 compressed', block('EC PRIVATE KEY', lines64(Buffer.concat([junk([0x30, 0x57]), ecSec1.subarray(2, 51),
    junk([0xa1, 0x24, 0x03, 0x22, 0x00, 0x02 | (ecSec1[ecSec1.length - 1] & 1)]), ecSec1.subarray(57, 89)])))],
  ['sec1 no public key', block('EC PRIVATE KEY', lines64(Buffer.concat([junk([0x30, 0x31]), ecSec1.subarray(2, 51)])))],
  ['sec1 no parameters', block('EC PRIVATE KEY', lines64(Buffer.concat([junk([0x30, 0x25]), ecSec1.subarray(2, 39)])))],
  ['sec1 zero', block('EC PRIVATE KEY', lines64(Buffer.concat([junk([0x30, 0x31, 2, 1, 1, 4, 0x20]), Buffer.alloc(32), ecParams])))],
  ['sec1 short', block('EC PRIVATE KEY', lines64(Buffer.concat([junk([0x30, 0x13, 2, 1, 1, 4, 2, 1, 2]), ecParams])))],
]) {
  withKeys(`key ${label}`, () => {
    native().setKey(key, passphrase);
    return 'ok';
  });
}
for (const name of ['PRIVATE KEY', 'RSA PRIVATE KEY', 'EC PRIVATE KEY', 'DSA PRIVATE KEY', 'ANY PRIVATE KEY',
  'ENCRYPTED PRIVATE KEY', 'ec PRIVATE KEY', 'Rsa PRIVATE KEY']) {
  for (const der of ['ec pkcs8', 'ec sec1', 'rsa pkcs8', 'rsa pkcs1', 'ed pkcs8']) {
    withKeys(`key ${der} as ${name}`, () => {
      native().setKey(block(name, lines64(keyDER(der))));
      return 'ok';
    });
  }
}

print('warnings', warnings.join(' || '));
