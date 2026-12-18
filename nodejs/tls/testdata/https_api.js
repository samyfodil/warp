// https: the module's shape, Server and Agent made every way with their errors' frames, getName and
// what its reads and conversions throw, the agent's session cache, request and get with bad
// arguments, and over loopback requests whose agent reuses its cached TLS session, a URL request, a
// broken handshake as the server's clientError, and the server closed by Symbol.asyncDispose.
'use strict';
const https = require('https');
const http = require('http');
const tls = require('tls');
const net = require('net');
const fs = require('fs');
const path = require('path');

const read = (f) => fs.readFileSync(path.join(__dirname, f));
const key = read('server.key');
const cert = read('server.pem');
const ca = read('ca.pem');

// frames are a stack's frames from the first that is not this file's to the next that is.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('https_api.js')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const show = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, JSON.stringify(e.message), frames(e));
  }
};
const fnInfo = (f) => `${f.name}/${f.length}/${typeof f.prototype}/${Object.getOwnPropertyNames(f).join(',')}`;

print('keys', Object.keys(https));
for (const k of Object.keys(https)) {
  if (typeof https[k] === 'function') print(k, fnInfo(https[k]));
}
print('Server chain', Object.getPrototypeOf(https.Server.prototype) === tls.Server.prototype,
  Object.getPrototypeOf(https.Server) === tls.Server);
print('Server.prototype', Reflect.ownKeys(https.Server.prototype).map(String));
for (const k of ['closeAllConnections', 'closeIdleConnections', 'setTimeout']) {
  print(k, https.Server.prototype[k] === http.Server.prototype[k]);
}
print('close', fnInfo(https.Server.prototype.close));
const dispose = https.Server.prototype[Symbol.asyncDispose];
print('asyncDispose', JSON.stringify(dispose.name), dispose.length, 'prototype' in dispose,
  Object.getPrototypeOf(dispose) === Object.getPrototypeOf(async function() {}));
print('Agent chain', Object.getPrototypeOf(https.Agent.prototype) === http.Agent.prototype,
  Object.getPrototypeOf(https.Agent) === http.Agent);
print('Agent.prototype', Object.getOwnPropertyNames(https.Agent.prototype));
for (const k of Object.getOwnPropertyNames(https.Agent.prototype)) {
  if (k !== 'constructor') print('Agent.' + k, fnInfo(https.Agent.prototype[k]));
}
const g = https.globalAgent;
print('globalAgent', g instanceof https.Agent, g.defaultPort, g.protocol, g.maxCachedSessions,
  JSON.stringify(g._sessionCache), g.keepAlive, g.scheduling, JSON.stringify(g.options));

const s1 = https.createServer();
const onError = s1.listeners('tlsClientError')[0];
print('server', s1.timeout, s1.maxHeadersCount, s1.httpAllowHalfOpen, s1.listenerCount('request'),
  s1.listenerCount('listening'), onError.name, onError.length, typeof onError.prototype,
  onError === https.createServer().listeners('tlsClientError')[0], Buffer.from(s1.ALPNProtocols).toString('hex'));
print('ALPN given', Buffer.from(https.createServer({ ALPNProtocols: ['h2'] }).ALPNProtocols).toString('hex'));
const s3 = https.Server(() => {});
print('Server()', s3 instanceof https.Server, s3.listenerCount('request'));
show('options 5', () => https.createServer(5));
show('options []', () => new https.Server([]));
show('listener 5', () => https.createServer({}, 5));
show('maxHeaderSize', () => https.createServer({ maxHeaderSize: 'x' }));
show('ALPN both', () => https.Server({ ALPNCallback() {}, ALPNProtocols: ['h2'] }));
show('ALPN getter', () => https.createServer({ get ALPNProtocols() { throw new Error('alpn'); } }));
show('options spread getter', () => https.createServer({ get x() { throw new Error('spread'); } }));

const a = new https.Agent({ maxCachedSessions: 2 });
print('agents', a.maxCachedSessions, https.Agent({}).maxCachedSessions, new https.Agent().maxCachedSessions,
  https.Agent() instanceof https.Agent);
print('getName', a.getName());
print('getName all', a.getName({
  host: 'h', port: 1, ca: 'C', cert: ['X', 'Y'], clientCertEngine: 'e', ciphers: 'c', key: 'k', pfx: 'p',
  rejectUnauthorized: false, servername: 's', minVersion: 'a', maxVersion: 'b', secureProtocol: 'sp', crl: 'r',
  honorCipherOrder: 0, ecdhCurve: 'ec', dhparam: 'dh', secureOptions: 5n, sessionIdContext: 'id',
  sigalgs: ['x', 'y'], privateKeyIdentifier: 'pi', privateKeyEngine: 'pe',
}));
print('getName servername', a.getName({ host: 'h', servername: 'h' }), a.getName({ host: 'h', servername: 's' }));
let reads = 0;
show('getName getter', () => a.getName({ get ca() { reads++; return reads > 1 ? 'second' : 'first'; } }));
show('getName getter throws', () => a.getName({ get cert() { throw new Error('cert'); } }));
show('getName getter throws late', () => {
  let n = 0;
  return a.getName({ get key() { if (n++) throw new Error('key'); return 'k'; } });
});
show('getName toString', () => a.getName({ ca: { toString() { throw new Error('toString'); } } }));
show('getName symbol', () => a.getName({ rejectUnauthorized: Symbol('s') }));
show('getName toJSON', () => a.getName({ sigalgs: { toJSON() { throw new Error('toJSON'); } } }));

a._cacheSession('k1', 's1');
a._cacheSession('k2', 's2');
a._cacheSession('k3', 's3');
print('cache', JSON.stringify(a._sessionCache), a._getSession('k1'), a._getSession('k3'));
a._cacheSession('k3', 's3b');
a._evictSession('k2');
a._evictSession('none');
print('cache after', JSON.stringify(a._sessionCache));
const a0 = new https.Agent({ maxCachedSessions: 0 });
a0._cacheSession('k', 's');
print('cache 0', JSON.stringify(a0._sessionCache));
const big = new https.Agent({ maxCachedSessions: { valueOf() { return 1; } } });
big._cacheSession('x', 1);
big._cacheSession('y', 2);
print('cache valueOf', JSON.stringify(big._sessionCache));
show('getSession no cache', () => https.Agent.prototype._getSession.call({}, 'k'));
show('cacheSession no cache', () => https.Agent.prototype._cacheSession.call({}, 'k', 's'));
show('evictSession no cache', () => https.Agent.prototype._evictSession.call({}, 'k'));
{
  const spread = { get x() { throw new Error('spread'); } };
  show('createConnection host spread', () => a.createConnection(443, spread));
  show('createConnection options spread', () => a.createConnection(443, 'h', spread));
  a._cacheSession('cached', Buffer.from('s'));
  show('createConnection session spread', () => a.createConnection({ _agentKey: 'cached', get x() { throw new Error('session spread'); } }));
  a._evictSession('cached');
}

show('request bad URL', () => https.request('nope'));
show('get bad URL', () => https.get('nope'));
show('request bad agent', () => https.request({ agent: 5 }));
show('request http URL', () => https.request('http://127.0.0.1:1/'));

async function live() {
  const server = https.createServer({ key, cert }, (req, res) => {
    res.end(`${req.method} ${req.url} ${req.socket.isSessionReused()}`);
  });
  const clientErrors = [];
  server.on('clientError', (e, socket) => {
    clientErrors.push(`${e.code} ${socket instanceof tls.TLSSocket}`);
    socket.destroy();
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const port = server.address().port;
  const agent = new https.Agent({ ca, maxCachedSessions: 5 });
  const body = (res, resolve) => {
    let text = '';
    res.setEncoding('utf8');
    res.on('data', (d) => text += d);
    res.on('end', () => resolve(`${res.statusCode} ${text}`));
  };
  const fetch = (opts) => new Promise((resolve, reject) => {
    https.get({ host: '127.0.0.1', port, servername: 'localhost', agent, path: '/x', ...opts },
      (res) => body(res, resolve)).on('error', reject);
  });
  print('first', await fetch());
  const names = agent._sessionCache.list;
  print('cached', names.length, names.every((n) => n.startsWith(`127.0.0.1:${port}:`)),
    Buffer.isBuffer(agent._sessionCache.map[names[0]]));
  print('second', await fetch({ path: '/y' }));
  print('URL', await new Promise((resolve, reject) => {
    https.get(`https://127.0.0.1:${port}/u?q=1`, { ca, servername: 'localhost' }, (res) => body(res, resolve))
      .on('error', reject);
  }));
  await new Promise((resolve) => {
    const s = net.connect(port, '127.0.0.1', () => s.end('not a handshake\r\n\r\n'));
    s.on('error', () => {});
    s.on('close', resolve);
  });
  print('clientErrors', clientErrors);
  agent.destroy();
  https.globalAgent.destroy();
  const disposed = server[Symbol.asyncDispose]();
  print('disposed', disposed instanceof Promise, await disposed, server.listening);
}
live();
