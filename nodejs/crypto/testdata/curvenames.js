// The names node finds an EC curve by, as written: EC_curve_nist2nid's, then OBJ_sn2nid's; a JWK's
// crv is checked first against the names JWK gives curves.
const crypto = require('crypto');
const t = (l, f) => {
  try {
    print(l, f());
  } catch (e) {
    print(l, 'throws', e.name, e.code, e.message);
  }
};
for (const c of ['P-256', 'p-256', 'prime256v1', 'PRIME256V1', 'secp256r1', 'secp384r1', 'SECP384R1', 'P-384', 'p-384',
  'P-521', 'secp521r1', 'nope']) {
  t('gen ' + c, () => crypto.generateKeyPairSync('ec', { namedCurve: c }).publicKey.asymmetricKeyDetails.namedCurve);
}
const jwk = crypto.generateKeyPairSync('ec', { namedCurve: 'P-256' }).publicKey.export({ format: 'jwk' });
for (const crv of ['P-256', 'p-256', 'prime256v1', 'secp256r1']) {
  t('jwk ' + crv, () => crypto.createPublicKey({ key: { ...jwk, crv }, format: 'jwk' }).asymmetricKeyDetails.namedCurve);
}
