// tls over loopback: a server with a CA-signed certificate, clients that trust the CA or not,
// the peer certificate's fields, the cipher and protocol, ALPN, echo both ways, a self-signed
// server rejected and accepted, and https with a custom CA.
const tls = require('tls');
const https = require('https');
const fs = require('fs');
const path = require('path');

const read = (f) => fs.readFileSync(path.join(__dirname, f));
const ca = read('ca.pem');
const key = read('server.key');
const cert = read('server.pem');

function step(name, fn) {
  return new Promise((resolve) => fn(resolve)).then(() => {}, (e) => print(name, 'failed', e && e.message));
}

async function main() {
  print('rootCertificates', tls.rootCertificates.length > 100, tls.rootCertificates[0].startsWith('-----BEGIN CERTIFICATE-----'));
  print('getCiphers', tls.getCiphers().includes('tls_aes_128_gcm_sha256'), tls.getCiphers().includes('ecdhe-rsa-aes128-gcm-sha256'));

  const server = tls.createServer({ key, cert, ALPNProtocols: ['h2', 'http/1.1'] }, (s) => {
    s.on('data', (d) => s.write('echo:' + d));
    s.on('end', () => s.end());
  });
  server.on('tlsClientError', (e) => print('server tlsClientError', e.code));
  await new Promise((r) => server.listen(0, '127.0.0.1', r));
  const port = server.address().port;

  await step('trusted', (done) => {
    const c = tls.connect({ port, host: '127.0.0.1', servername: 'localhost', ca, ALPNProtocols: ['http/1.1'] }, () => {
      print('secureConnect authorized', c.authorized, c.authorizationError);
      print('protocol', c.getProtocol(), 'alpn', c.alpnProtocol);
      // TLS 1.3 suite preference is OpenSSL's in node and Go's here: both are valid choices.
      const cipher = c.getCipher();
      print('cipher', cipher.name === cipher.standardName, /^TLS_(AES_(128|256)_GCM_SHA(256|384)|CHACHA20_POLY1305_SHA256)$/.test(cipher.name), cipher.version);
      const p = c.getPeerCertificate();
      print('peer subject', JSON.stringify(p.subject), 'issuer', JSON.stringify(p.issuer));
      print('peer san', p.subjectaltname, 'ca', p.ca, 'bits', p.bits, 'curve', p.asn1Curve, p.nistCurve);
      print('peer ext_key_usage', JSON.stringify(p.ext_key_usage));
      print('peer fingerprint256', p.fingerprint256.length, 'raw', Buffer.isBuffer(p.raw));
      const d = c.getPeerCertificate(true);
      print('chain', d.issuerCertificate.subject.CN, d.issuerCertificate.issuerCertificate === d.issuerCertificate);
      print('x509', c.getPeerX509Certificate ? typeof c.getPeerX509Certificate : 'none');
      c.write('hello');
    });
    let got = '';
    c.on('data', (d) => { got += d; if (got === 'echo:hello') c.end(); });
    c.on('end', () => print('client end', got));
    c.on('close', () => { print('client close'); done(); });
    c.on('error', (e) => print('client error', e.code, e.message));
  });

  await step('tls1.2', (done) => {
    const c = tls.connect({ port, host: '127.0.0.1', servername: 'localhost', ca, maxVersion: 'TLSv1.2', ciphers: 'ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-ECDSA-AES128-GCM-SHA256' }, () => {
      const cipher = c.getCipher();
      print('tls1.2', c.getProtocol(), cipher.name, cipher.standardName, cipher.version, c.authorized);
      const ek = c.getEphemeralKeyInfo();
      print('tls1.2 ephemeral', ek.type, ek.name, ek.size);
      c.end();
    });
    c.on('close', done);
    c.on('error', (e) => print('tls1.2 error', e.code, e.message));
  });

  await step('untrusted', (done) => {
    const c = tls.connect({ port, host: '127.0.0.1', servername: 'localhost' });
    c.on('error', (e) => { print('untrusted error', e.code, e.message); done(); });
    c.on('secureConnect', () => { print('untrusted connected?'); c.destroy(); done(); });
  });

  await step('untrusted, not rejected', (done) => {
    const c = tls.connect({ port, host: '127.0.0.1', servername: 'localhost', rejectUnauthorized: false }, () => {
      print('not rejected authorized', c.authorized, c.authorizationError && c.authorizationError.code);
      c.end();
    });
    c.on('close', done);
  });

  await step('hostname', (done) => {
    const c = tls.connect({ port, host: '127.0.0.1', servername: 'wrong.example', ca });
    c.on('error', (e) => { print('hostname error', e.code, e.reason); done(); });
    c.on('secureConnect', () => { print('hostname connected?'); c.destroy(); done(); });
  });

  const self = tls.createServer({ key: read('self.key'), cert: read('self.pem') }, (s) => s.end('bye'));
  await new Promise((r) => self.listen(0, '127.0.0.1', r));
  await step('self-signed', (done) => {
    const c = tls.connect({ port: self.address().port, host: '127.0.0.1', servername: 'self.example' });
    c.on('error', (e) => { print('self-signed error', e.code, e.message); done(); });
  });
  await step('self-signed as ca', (done) => {
    const c = tls.connect({ port: self.address().port, host: '127.0.0.1', servername: 'self.example', ca: read('self.pem') }, () => {
      print('self-signed as ca authorized', c.authorized);
    });
    c.on('data', (d) => print('self-signed data', String(d)));
    c.on('close', done);
  });
  self.close();

  const hs = https.createServer({ key, cert }, (req, res) => {
    res.setHeader('content-type', 'text/plain');
    res.end('hi ' + req.method + ' ' + req.url);
  });
  await new Promise((r) => hs.listen(0, '127.0.0.1', r));
  await step('https', (done) => {
    https.get({ host: '127.0.0.1', port: hs.address().port, path: '/x?y=1', servername: 'localhost', ca }, (res) => {
      let body = '';
      res.on('data', (d) => body += d);
      res.on('end', () => { print('https', res.statusCode, res.headers['content-type'], body); done(); });
    }).on('error', (e) => { print('https error', e.code, e.message); done(); });
  });
  hs.close();
  server.close();
}

main();
