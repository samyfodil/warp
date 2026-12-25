// _tls_wrap's API: TLSSocket's and Server's shapes and own properties, the TLSWrap method proxies,
// and the option and argument checks of TLSSocket, Server, connect and their methods, each error
// with the frames node's lib gives it; then over loopback the errors and events _tls_wrap makes
// itself: a handshake timeout, a hang-up before the handshake, a client whose server closes, SNI
// contexts, the ALPN callback and the servername warning.
'use strict';
const tls = require('tls');
const net = require('net');
const util = require('util');
const fs = require('fs');
const path = require('path');
const EventEmitter = require('events');
const { Duplex } = require('stream');

const read = (f) => fs.readFileSync(path.join(__dirname, f));
const key = read('server.key');
const cert = read('server.pem');
const ca = read('ca.pem');

// frames are a stack's frames up to the first of this file's.
const frames = (e, n = Infinity) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('tls_wrap.js') || out.length >= n) break;
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const describe = (e, n) => [e?.name, e?.code, JSON.stringify(e?.message),
  JSON.stringify(String(e?.stack).split('\n    at ')[0]), frames(e, n)].join(' | ');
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
  if (Buffer.isBuffer(v)) return `Buffer<${v.length}>`;
  return util.inspect(v, { depth: 1, breakLength: Infinity });
};
const step = (label, f) => {
  try {
    print(label, 'ok', show(f()));
  } catch (e) {
    print(label, 'threw', describe(e));
  }
};
const keys = (o) => Reflect.ownKeys(o).map(String).join(', ');
const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name} ${w.code} ${JSON.stringify(w.message)} | ${frames(w)}`));

const shape = (o) => Reflect.ownKeys(o).map((k) => `${String(k)}: ${desc(o, k)} ${kind(o[k])}`).join(', ');
print('TLSSocket', kind(tls.TLSSocket), Object.getPrototypeOf(tls.TLSSocket) === net.Socket,
  Object.getPrototypeOf(tls.TLSSocket.prototype) === net.Socket.prototype, desc(tls.TLSSocket, 'prototype'));
print('TLSSocket.prototype', shape(tls.TLSSocket.prototype));
print('Server', kind(tls.Server), Object.getPrototypeOf(tls.Server) === net.Server,
  Object.getPrototypeOf(tls.Server.prototype) === net.Server.prototype, desc(tls.Server, 'prototype'));
print('Server.prototype', shape(tls.Server.prototype));
print('createServer connect', kind(tls.createServer), kind(tls.connect));
print('wrap exports', keys(require('_tls_wrap')));

// A socket with no stream under it, as tls.connect makes one before connecting it.
const bare = new tls.TLSSocket();
print('bare keys', keys(bare));
print('bare state', bare.encrypted, bare.secureConnecting, bare.connecting, bare.servername, bare.alpnProtocol,
  bare.authorized, bare.authorizationError, bare._tlsOptions && keys(bare._tlsOptions), bare.ssl === bare._handle);
const wrapProto = Object.getPrototypeOf(bare._handle);
print('TLSWrap proxies', ['ref', 'unref', 'open', 'bind', 'listen', 'connect', 'bind6', 'connect6', 'getsockname',
  'getpeername', 'setNoDelay', 'setKeepAlive', 'setSimultaneousAccepts', 'setBlocking', 'setPendingInstances',
  'close'].map((k) => `${k}: ${desc(wrapProto, k)} ${kind(wrapProto[k])}`).join(', '));
print('bare handle', keys(bare._handle).split(', ').filter((k) => !k.startsWith('Symbol')).join(', '),
  bare._handle._parentWrap, bare._handle._parent && bare._handle._parent.constructor.name);
print('bare listeners', bare.listenerCount('close'), bare.listenerCount('newListener'), bare.listenerCount('error'),
  bare.listeners('error')[0] === bare._tlsError);
step('bare getPeerCertificate', () => bare.getPeerCertificate());
step('bare getCertificate', () => typeof bare.getCertificate());
step('bare getPeerX509Certificate', () => bare.getPeerX509Certificate());
step('bare getCipher', () => bare.getCipher());
step('bare getProtocol', () => bare.getProtocol());
step('bare isSessionReused', () => bare.isSessionReused());
step('bare getSession', () => bare.getSession());
step('bare setServername 5', () => bare.setServername(5));
step('bare setServername', () => bare.setServername('example.com'));
step('bare exportKeyingMaterial a', () => bare.exportKeyingMaterial('a'));
step('bare exportKeyingMaterial label', () => bare.exportKeyingMaterial(10, 5));
step('bare exportKeyingMaterial context', () => bare.exportKeyingMaterial(10, 'l', 5));
step('bare exportKeyingMaterial state', () => bare.exportKeyingMaterial(10, 'l'));
step('bare setMaxSendFragment x', () => bare.setMaxSendFragment('x'));
step('bare renegotiate 5', () => bare.renegotiate(5));
step('bare renegotiate cb', () => bare.renegotiate({}, 5));
step('bare setKeyCert bad', () => bare.setKeyCert({ key: 5 }));
step('bare disableRenegotiation', () => bare.disableRenegotiation());
step('bare _tlsError', () => bare._tlsError(new Error('x')));
step('bare _releaseControl', () => [bare._releaseControl(), bare._releaseControl(), bare.listenerCount('error')]);
step('bare _tlsError released', () => bare._tlsError(new Error('y')).message);
bare.destroy();
step('destroyed getPeerCertificate', () => bare.getPeerCertificate());
step('destroyed getCipher', () => bare.getCipher());
step('destroyed getPeerX509Certificate', () => bare.getPeerX509Certificate());
step('destroyed ssl', () => [bare.ssl === null, bare._handle]);

const socketThrow = (label, opts) => step(label, () => new tls.TLSSocket(null, opts));
socketThrow('socket enableTrace', { enableTrace: 1 });
socketThrow('socket ALPNProtocols long', { ALPNProtocols: ['x'.repeat(300)] });
socketThrow('socket secureContext', { secureContext: {} });
socketThrow('socket credentials', { credentials: { context: 5 } });
socketThrow('socket createSecureContext', { key: 5 });
socketThrow('socket ALPNCallback', { isServer: true, ALPNCallback: 5 });
socketThrow('socket SNICallback', { isServer: true, SNICallback: 5 });
step('server socket setServername', () => new tls.TLSSocket(null, { isServer: true }).setServername('x'));
step('socket ALPNProtocols', () => new tls.TLSSocket(null, { ALPNProtocols: ['h2', 'http/1.1'] })._tlsOptions.ALPNProtocols);
step('socket options copied', () => {
  const opts = { isServer: true, requestCert: 1, rejectUnauthorized: 0 };
  const s = new tls.TLSSocket(null, opts);
  return [s._tlsOptions !== opts, s._requestCert, s._rejectUnauthorized, keys(s._tlsOptions)];
});
step('socket handshakeTimeout', () => {
  const s = new tls.TLSSocket(null, { handshakeTimeout: 1000 });
  return [s.timeout, s.listenerCount('timeout')];
});

const serverThrow = (label, ...args) => step(label, () => tls.createServer(...args));
serverThrow('server options 5', 5);
step('Server without new', () => tls.Server(5));
serverThrow('server ALPNCallback with protocols', { ALPNCallback: () => {}, ALPNProtocols: ['h2'] });
serverThrow('server handshakeTimeout', { handshakeTimeout: 'x' });
serverThrow('server SNICallback', { SNICallback: 5 });
serverThrow('server pskCallback', { pskCallback: 5 });
serverThrow('server pskIdentityHint', { pskIdentityHint: 5 });
serverThrow('server key', { key: 5 });
const server = tls.createServer({ key, cert });
print('server keys', keys(server));
print('server fields', server.requestCert, server.rejectUnauthorized, server.honorCipherOrder, server.sessionIdContext.length,
  server.secureOptions, server.ALPNCallback, server._contexts.length);
step('server setSecureContext 5', () => server.setSecureContext(5));
step('server setTicketKeys 5', () => server.setTicketKeys(5));
step('server setTicketKeys short', () => server.setTicketKeys(Buffer.alloc(10)));
step('server getTicketKeys', () => server.getTicketKeys().length);
step('server _getServerData', () => server._getServerData().ticketKeys.length);
step('server _setServerData', () => server._setServerData({ ticketKeys: '00'.repeat(48) }));
step('server _setServerData short', () => server._setServerData({ ticketKeys: 'zz' }));
step('server addContext empty', () => server.addContext(''));
step('server addContext bad', () => server.addContext('a.com', { key: 5 }));
step('server addContext', () => {
  server.addContext('*.a-b.com', { key, cert });
  server.addContext('x.[y].com', tls.createSecureContext({ key, cert }));
  return server._contexts.map(([re, c]) => `${re.source} ${c.constructor.name}`);
});
step('server setOptions', () => {
  server.setOptions({ requestCert: true, ALPNProtocols: ['h2'] });
  return [server.requestCert, server.rejectUnauthorized, server.ALPNProtocols];
});
step('server rejection', () => kind(server[EventEmitter.captureRejectionSymbol]));
const server2 = tls.createServer({ key, cert, sessionTimeout: 10, ticketKeys: Buffer.alloc(48), ALPNProtocols: ['h2'],
  honorCipherOrder: false, secureOptions: 0, handshakeTimeout: 500, sessionIdContext: 'abc', pskIdentityHint: 'hint' });
print('server2 keys', keys(server2));
print('server2 fields', server2.sessionTimeout, server2.ticketKeys.length, server2.ALPNProtocols, server2.honorCipherOrder,
  server2.secureOptions, server2.sessionIdContext);

const connectThrow = (label, ...args) => step(label, () => tls.connect(...args));
connectThrow('connect checkServerIdentity', { checkServerIdentity: 5 });
connectThrow('connect minDHSize', { minDHSize: 0 });
connectThrow('connect minDHSize x', { minDHSize: 'x' });
connectThrow('connect key', { key: 5 });
const duplex = () => new Duplex({ read() {}, write(c, e, cb) { cb(); } });
connectThrow('connect servername 5', { socket: duplex(), servername: 5 });
step('connect over duplex', () => {
  const s = tls.connect({ socket: duplex(), servername: 'example.com', ALPNProtocols: ['h2'] });
  const out = [s.connecting, s._parent === undefined, s._controlReleased, s.listenerCount('secure'), s.listenerCount('end'),
    keys(s).split(', ').filter((k) => !k.startsWith('_') && !k.startsWith('Symbol')).join(' ')];
  s.destroy();
  return out;
});
step('connect ip servername', () => {
  const s = tls.connect({ socket: duplex(), servername: '127.0.0.1' });
  s.destroy();
  return s.servername;
});
step('connect ip servername again', () => {
  const s = tls.connect({ socket: duplex(), servername: '::1' });
  s.destroy();
  return warnings.length;
});

const once = (emitter, event) => new Promise((resolve) => emitter.once(event, (...args) => resolve(args)));
const listen = (s) => new Promise((resolve) => s.listen(0, '127.0.0.1', () => resolve(s.address().port)));

async function main() {
  // The server's handshake timer, and a client that hangs up before its handshake.
  {
    const s = tls.createServer({ key, cert, handshakeTimeout: 50 });
    const port = await listen(s);
    const errors = [];
    s.on('tlsClientError', (e, sock) => errors.push(`${describe(e, 1)} | ${sock instanceof tls.TLSSocket}`));
    const raw = net.connect(port, '127.0.0.1');
    await once(s, 'tlsClientError');
    raw.destroy();
    const raw2 = net.connect(port, '127.0.0.1', () => raw2.end());
    await once(s, 'tlsClientError');
    print('server errors', errors.join(' || '));
    s.close();
  }
  // A client whose server closes before the handshake.
  {
    const s = net.createServer((c) => c.end());
    const port = await listen(s);
    const c = tls.connect({ port, host: '127.0.0.1', localAddress: '127.0.0.1' });
    const [e] = await once(c, 'error');
    print('client error', describe(e, 1), e.path, e.host, e.port === port, e.localAddress, c._hadError);
    s.close();
  }
  // SNI contexts, the servername the server sees, and the ALPN callback.
  {
    const s = tls.createServer({
      key, cert,
      ALPNCallback: ({ servername, protocols }) => {
        print('ALPNCallback', servername, protocols);
        return protocols[1];
      },
    });
    s.addContext('sni.test', { key, cert });
    const accepted = new Promise((resolve) => s.on('secureConnection', (sock) => {
      sock.on('error', () => {});
      resolve(`server ${sock.servername} ${sock.alpnProtocol} ${sock.authorized} ${sock.secureConnecting}`);
      sock.end();
    }));
    const port = await listen(s);
    const c = tls.connect({ port, host: '127.0.0.1', servername: 'sni.test', ALPNProtocols: ['a', 'b'],
      rejectUnauthorized: false });
    await once(c, 'secureConnect');
    const client = `client ${c.alpnProtocol} ${c.authorized} ${c.authorizationError} ${c.secureConnecting}`;
    print('sni', await accepted, '||', client);
    c.destroy();
    s.close();
  }
  // A client that rejects the server's certificate: the error checkServerIdentity returns.
  {
    const s = tls.createServer({ key, cert }, (sock) => sock.on('error', () => {}).end());
    s.on('tlsClientError', () => {});
    const port = await listen(s);
    const c = tls.connect({ port, host: '127.0.0.1', servername: 'wrong.test', ca });
    const [e] = await once(c, 'error');
    print('identity error', e.code, e.reason, e.host, frames(e, 1));
    s.close();
  }
  print('warnings', warnings.join(' || '));
}
main();
