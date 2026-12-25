// PKCS#12 files whose bags or MAC take the legacy provider (RC2, RC4, PBES1, MD4 and Whirlpool;
// pfx/gen-legacy.sh made those but legacy.pfx), and one that does not, as createSecureContext loads
// them: the certificate and issuer, or the error.
'use strict';
const tls = require('tls');
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const subject = (b) => b && new crypto.X509Certificate(b).subject.replace(/\n/g, ',');
for (const f of ['server-3des.pfx', 'legacy.pfx', 'rc4.pfx', 'pbes1.pfx', 'md4mac.pfx', 'whirlpoolmac.pfx']) {
  const pfx = fs.readFileSync(path.join(__dirname, 'pfx', f));
  for (const passphrase of ['sesame', 'x']) {
    let r;
    try {
      const c = tls.createSecureContext({ pfx, passphrase }).context;
      r = `ok ${subject(c.getCertificate())} ${subject(c.getIssuer())}`;
    } catch (e) {
      r = `${e.name} ${e.code} ${e.message}`;
    }
    print(f, passphrase, '|', r);
  }
}
