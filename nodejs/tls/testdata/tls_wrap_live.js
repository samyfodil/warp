// _tls_wrap over loopback, driven by live sessions: both sides' keylog events, OCSP stapling (the
// server's OCSPRequest and its answers, the client's OCSPResponse), custom SNICallbacks (a
// context, an error, a second call), client certificates verified, unverified and rejected, the
// client's sessions and their resumption, keying material and the certificates in both forms, a
// renegotiation, and TLSSockets over a connected net.Socket, a connecting one, a raw server-side
// connection and one destroyed before its first read; the peer chain getPeerX509Certificate uses up.
'use strict';
const tls = require('tls');
const net = require('net');
const fs = require('fs');
const path = require('path');

const read = (f) => fs.readFileSync(path.join(__dirname, f));
const key = read('server.key');
const cert = read('server.pem');
const ca = read('ca.pem');
const selfKey = read('self.key');
const selfCert = read('self.pem');

// frames are a stack's frames up to the first of this file's.
const frames = (e, n = Infinity) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('tls_wrap_live.js') || out.length >= n) break;
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const describe = (e, n) => [e?.name, e?.code, JSON.stringify(e?.message), frames(e, n)].join(' | ');
const once = (emitter, event) => new Promise((resolve) => emitter.once(event, (...args) => resolve(args)));
const listen = (s) => new Promise((resolve) => s.listen(0, '127.0.0.1', () => resolve(s.address().port)));
const client = (port, opts) => tls.connect({ port, host: '127.0.0.1', ca, servername: 'localhost', ...opts });
// done is a client's close, after it ended and read what was left.
const done = (c) => new Promise((resolve) => {
  c.resume();
  c.on('error', () => {});
  c.on('close', resolve);
  c.end();
});

async function main() {
  // Keylog lines, the server's with their socket.
  {
    const s = tls.createServer({ key, cert }, (sock) => sock.end());
    const server = [];
    s.on('keylog', (line, sock) => server.push(`${sock instanceof tls.TLSSocket} ${line.toString().split(' ')[0]}`));
    const port = await listen(s);
    const c = client(port);
    const lines = [];
    c.on('keylog', (line) => lines.push(`${Buffer.isBuffer(line)} ${line.toString().split(' ')[0]}`));
    await once(c, 'secureConnect');
    await done(c);
    print('keylog client', lines.includes('true CLIENT_TRAFFIC_SECRET_0'), lines.includes('true SERVER_HANDSHAKE_TRAFFIC_SECRET'));
    print('keylog server', server.includes('true SERVER_TRAFFIC_SECRET_0'));
    s.close();
  }

  // OCSP stapling: the server's OCSPRequest with its certificate and issuer, the response the
  // client asked for; an OCSPRequest answered with an error, or twice.
  {
    const s = tls.createServer({ key, cert, ca });
    s.on('OCSPRequest', (certificate, issuer, cb) => {
      print('OCSPRequest', Buffer.isBuffer(certificate), Buffer.isBuffer(issuer), typeof cb);
      cb(null, Buffer.from('staple'));
    });
    s.on('secureConnection', (sock) => sock.end());
    const port = await listen(s);
    const c = client(port, { requestOCSP: true });
    const [response] = await once(c, 'OCSPResponse');
    print('OCSPResponse', response.toString());
    await done(c);
    s.close();

    for (const [label, answer] of [['error', (cb) => cb(new Error('ocsp failed'))],
      ['twice', (cb) => { cb(null, null); cb(null, null); }]]) {
      const s2 = tls.createServer({ key, cert });
      s2.on('OCSPRequest', (certificate, issuer, cb) => answer(cb));
      const errors = once(s2, 'tlsClientError');
      const port2 = await listen(s2);
      const c2 = client(port2, { requestOCSP: true });
      c2.on('error', () => {});
      const [e, sock] = await errors;
      print('OCSPRequest', label, describe(e, 1), sock instanceof tls.TLSSocket);
      c2.destroy();
      s2.close();
    }
  }

  // SNICallbacks: a context of their own, an error, a second call.
  {
    const seen = [];
    const s = tls.createServer({
      key, cert,
      SNICallback: (name, cb) => {
        seen.push(name);
        cb(null, tls.createSecureContext({ key, cert }));
      },
    }, (sock) => {
      print('SNI secureConnection', sock.servername, sock.authorized);
      sock.end();
    });
    const port = await listen(s);
    const c = client(port, { servername: 'sni.test', rejectUnauthorized: false });
    await once(c, 'secureConnect');
    await done(c);
    print('SNI seen', seen);
    s.close();

    for (const [label, sni] of [['error', (name, cb) => cb(new Error('no context'))],
      ['twice', (name, cb) => { cb(null, undefined); cb(null, undefined); }]]) {
      const s2 = tls.createServer({ key, cert, SNICallback: sni });
      const errors = once(s2, 'tlsClientError');
      const port2 = await listen(s2);
      const c2 = client(port2, { servername: 'sni.test' });
      c2.on('error', () => {});
      const [e] = await errors;
      print('SNICallback', label, describe(e, 1));
      c2.destroy();
      s2.close();
    }
  }

  // Client certificates: verified by the server's CA, not verified and kept, not verified and
  // rejected (a hang-up for the server).
  for (const [label, opts] of [['trusted', { ca: [selfCert], rejectUnauthorized: false }],
    ['untrusted', { ca: [ca], rejectUnauthorized: false }], ['rejected', { ca: [ca], rejectUnauthorized: true }]]) {
    const s = tls.createServer({ key, cert, requestCert: true, ...opts }, (sock) => {
      print('client cert', label, sock.authorized, sock.authorizationError, sock.getPeerCertificate().subject?.CN);
      sock.end();
    });
    const errors = [];
    s.on('tlsClientError', (e) => errors.push(describe(e, 1)));
    const port = await listen(s);
    const c = client(port, { key: selfKey, cert: selfCert });
    c.on('error', () => {});
    await once(c, 'close');
    if (errors.length) print('client cert', label, errors.join(' || '));
    s.close();
  }

  // The client's sessions, resumed on the server and on one with its ticket keys.
  {
    const s = tls.createServer({ key, cert }, (sock) => sock.end('x'));
    const port = await listen(s);
    const c = client(port);
    const sessions = [];
    c.on('session', (session) => sessions.push(session));
    await once(c, 'secureConnect');
    const first = [c.isSessionReused(), Buffer.isBuffer(c.getSession())];
    await done(c);
    print('sessions', first, sessions.length > 0, sessions.every(Buffer.isBuffer));
    const c2 = client(port, { session: sessions[sessions.length - 1] });
    await once(c2, 'secureConnect');
    print('resumed', c2.isSessionReused());
    await done(c2);
    const s2 = tls.createServer({ key, cert, ticketKeys: s.getTicketKeys() }, (sock) => sock.end());
    const port2 = await listen(s2);
    const c3 = client(port2, { session: sessions[sessions.length - 1] });
    await once(c3, 'secureConnect');
    print('resumed by ticket keys', c3.isSessionReused());
    await done(c3);
    // A server without those keys refuses the session: a full handshake, whose session is not the one
    // offered, though no ticket came. A server's socket has its session too.
    let serverSession;
    const s3 = tls.createServer({ key, cert, secureOptions: require('crypto').constants.SSL_OP_NO_TICKET }, (sock) => {
      serverSession = Buffer.isBuffer(sock.getSession());
      sock.end();
    });
    const port3 = await listen(s3);
    const offered = sessions[sessions.length - 1];
    const c4 = client(port3, { session: offered });
    await once(c4, 'secureConnect');
    const own = c4.getSession();
    print('refused', c4.isSessionReused(), Buffer.isBuffer(own), own.equals(offered));
    await done(c4);
    print('server session', serverSession);
    s3.close();
    s.close();
    s2.close();
  }

  // Keying material, both sides' certificates in both forms, a renegotiation.
  {
    let serverSide;
    const s = tls.createServer({ key, cert }, (sock) => {
      serverSide = [sock.getCertificate().subject.CN, sock.getX509Certificate().subject.split('\n').join(','),
        sock.getPeerCertificate().subject, sock.getPeerX509Certificate()];
      sock.end();
    });
    const port = await listen(s);
    const c = client(port);
    await once(c, 'secureConnect');
    print('keying material', c.exportKeyingMaterial(32, 'label').length,
      c.exportKeyingMaterial(16, 'label', Buffer.from('context')).length);
    print('client certificates', JSON.stringify(c.getCertificate()), c.getX509Certificate(),
      c.getPeerCertificate().subject.CN, c.getPeerX509Certificate().issuer.split('\n').join(','),
      c.getPeerCertificate(true).issuerCertificate?.subject?.CN);
    let renegotiated;
    const result = c.renegotiate({}, (e) => { renegotiated = e; });
    await new Promise((resolve) => setImmediate(resolve));
    print('renegotiate', result, describe(renegotiated, 1));
    await done(c);
    print('server certificates', serverSide);
    s.close();
  }

  // getPeerX509Certificate uses up the session's peer chain: its issuers are the chain's by position,
  // and the calls after it see no peer certificate on a client.
  {
    const s = tls.createServer({ key, cert: Buffer.concat([cert, ca]) }, (sock) => sock.end());
    const port = await listen(s);
    const c = client(port);
    await once(c, 'secureConnect');
    const x = c.getPeerX509Certificate();
    print('peer chain', x.subject.split('\n').join(','), x.issuerCertificate?.subject.split('\n').join(','),
      x.issuerCertificate?.issuerCertificate, c.getPeerX509Certificate(), JSON.stringify(c.getPeerCertificate()),
      JSON.stringify(c.getPeerCertificate(true)), c.authorized);
    await done(c);
    s.close();
  }

  // TLSSockets over a connected net.Socket, a connecting one, a raw server-side connection, and one
  // destroyed before its first read.
  {
    const raw = net.createServer((sock) => {
      const t = new tls.TLSSocket(sock, { isServer: true, secureContext: tls.createSecureContext({ key, cert }) });
      t.on('secure', () => {
        print('raw secure', t.servername, t.alpnProtocol, t._controlReleased);
        t.end();
      });
    });
    const port = await listen(raw);
    const connected = net.connect(port, '127.0.0.1');
    await once(connected, 'connect');
    const c = client(port, { socket: connected });
    print('over connected', c._parent === connected, c.connecting);
    await once(c, 'secureConnect');
    await done(c);

    const connecting = net.connect(port, '127.0.0.1');
    const c2 = client(port, { socket: connecting });
    const events = [];
    print('over connecting', c2._parent === connecting, c2.connecting);
    c2.on('connect', () => events.push(`connect ${c2.connecting}`));
    await once(c2, 'secureConnect');
    events.push('secureConnect');
    print('over connecting events', events);
    await done(c2);

    const c3 = client(port);
    c3.destroy();
    await once(c3, 'close');
    print('destroyed at once', c3.destroyed, c3._handle, c3.ssl);
    raw.close();
  }
}
main();
