// Handshakes that fail, and what each end reports: the error's code, library and reason, and
// OpenSSL's message (but its thread's id); the alert a server sends a client whose first bytes are
// not a ClientHello; a TLS client of a server that is not one.
const fs = require('fs');
const net = require('net');
const path = require('path');
const tls = require('tls');

const read = (f) => fs.readFileSync(path.join(__dirname, f));
const p256 = { key: read('p256.key'), cert: read('p256.pem') };
// Go's TLS signs with no brainpool key, and node's client offers no signature algorithm for one.
const brainpool = { key: read('brainpool.key'), cert: read('brainpool.pem') };
const describe = (e) => JSON.stringify([e.code, e.library, e.reason, String(e.message).replace(/^[0-9A-F]{16}:/gm, 'TID:')]);

const handshakes = [
  ['key no signature algorithm takes', brainpool, {}],
  ['key no TLS 1.2 cipher takes', brainpool, { maxVersion: 'TLSv1.2' }],
  ['server too new', { ...p256, minVersion: 'TLSv1.3' }, { maxVersion: 'TLSv1.2' }],
  ['client too new', { ...p256, maxVersion: 'TLSv1.2' }, { minVersion: 'TLSv1.3' }],
  ['no shared cipher', { ...p256, ciphers: 'ECDHE-ECDSA-AES128-GCM-SHA256', maxVersion: 'TLSv1.2' },
    { ciphers: 'ECDHE-ECDSA-AES256-GCM-SHA384', maxVersion: 'TLSv1.2' }],
  ['no application protocol', { ...p256, ALPNProtocols: ['a'] }, { ALPNProtocols: ['b'] }],
  // Under TLS 1.3 the client's handshake is done when the server finds no certificate.
  ['certificate required', { ...p256, requestCert: true, rejectUnauthorized: true }, {}],
  ['certificate required TLS 1.2', { ...p256, requestCert: true, rejectUnauthorized: true }, { maxVersion: 'TLSv1.2' }],
];
// What a client sends first, as text or hex. Of an alert Go's TLS sends before a version is agreed
// only the description shows: its record is TLS 1.0's, where OpenSSL's is TLS 1.2's.
const firsts = [
  ['http request', 'GET / HTTP/1.1\r\nHost: x\r\n\r\n'], ['http post', 'POST / HTTP/1.1\r\n\r\n'],
  ['proxy request', 'CONNECT x:443 HTTP/1.1\r\n\r\n'], ['not tls', 'hello world'],
  ['application data', '170303000568656c6c6f'], ['application data TLS 1.0', '170301000568656c6c6f'],
  ['change cipher spec', '140301000101'], ['heartbeat', '180303000101'], ['alert', '15030300020228'],
  ['oversized record', '16030348ff', true],
];

const cases = [];
for (const [name, so, co] of handshakes) {
  cases.push((done) => {
    const out = [];
    const srv = tls.createServer(so, (s) => s.end('hi'));
    srv.on('tlsClientError', (e) => out.push(`server ${describe(e)}`));
    srv.listen(0, () => {
      const s = tls.connect({ port: srv.address().port, rejectUnauthorized: false, ...co }, () => out.push(`client secure ${s.getProtocol()}`));
      s.on('data', () => {});
      s.on('error', (e) => out.push(`client ${describe(e)}`));
      s.on('close', () => setTimeout(() => {
        srv.close();
        print(name, '|', out.sort().join(' || '));
        done();
      }, 100));
    });
  });
}
for (const [name, data, descriptionOnly] of firsts) {
  cases.push((done) => {
    const out = [];
    const srv = tls.createServer(p256);
    srv.on('tlsClientError', (e) => out.push(`server ${describe(e)}`));
    srv.listen(0, () => {
      const s = net.connect(srv.address().port, () => s.write(/^[0-9a-f]+$/.test(data) ? Buffer.from(data, 'hex') : data));
      s.on('data', (d) => out.push(`client got ${descriptionOnly ? `alert ${d[5]} ${d[6]}` : d.toString('hex')}`));
      s.on('error', (e) => out.push(`client ${e.code}`));
      s.on('close', () => setTimeout(() => {
        srv.close();
        print(name, '|', out.sort().join(' || '));
        done();
      }, 100));
      setTimeout(() => s.destroy(), 500);
    });
  });
}
cases.push((done) => {
  const srv = net.createServer((s) => s.end('HTTP/1.1 400 Bad Request\r\n\r\n'));
  srv.listen(0, () => {
    const s = tls.connect({ port: srv.address().port, rejectUnauthorized: false });
    s.on('error', (e) => print('server not tls |', describe(e)));
    s.on('close', () => {
      srv.close();
      done();
    });
  });
});

const next = () => cases.length && cases.shift()(next);
next();
