// globalThis.crypto, the Web Crypto API's Crypto: getRandomValues, randomUUID and subtle.digest.
const nodeCrypto = require('crypto');
print('global', typeof crypto, Object.prototype.toString.call(crypto), crypto === nodeCrypto.webcrypto,
  crypto.subtle === nodeCrypto.subtle, Object.prototype.toString.call(crypto.subtle), Object.keys(globalThis).includes('crypto'));
const a = new Uint32Array(4);
print('getRandomValues', crypto.getRandomValues(a) === a, nodeCrypto.getRandomValues(new Uint8Array(3)).length);
print('randomUUID', /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(crypto.randomUUID()));
try {
  crypto.getRandomValues.call({}, new Uint8Array(1));
} catch (e) {
  print('this', e.name, e.code, e.message);
}
try {
  crypto.getRandomValues(new Float64Array(1));
} catch (e) {
  print('float', e.name, e.message, e instanceof Error);
}

const hex = (ab) => Buffer.from(ab).toString('hex');
(async () => {
  for (const alg of ['SHA-1', 'SHA-256', 'SHA-384', 'SHA-512', 'sha-256', { name: 'SHA-256' }]) {
    const d = await crypto.subtle.digest(alg, new Uint8Array(Buffer.from('abc')));
    print('digest', JSON.stringify(alg), d instanceof ArrayBuffer, hex(d));
  }
  print('digest buffer', hex(await crypto.subtle.digest('SHA-256', Buffer.from('abc'))),
    hex(await crypto.subtle.digest('SHA-1', new ArrayBuffer(0))), hex(await crypto.subtle.digest('SHA-1', new DataView(new ArrayBuffer(2)))));
  for (const [alg, data] of [['MD5', Buffer.from('x')], ['SHA-256', 'string']]) {
    try {
      await crypto.subtle.digest(alg, data);
      print('digest accepted', alg);
    } catch (e) {
      print('digest', alg, e.name, e.message);
    }
  }
  print('done');
})();
