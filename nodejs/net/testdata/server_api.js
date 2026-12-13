// net.Server's surface: the prototype's keys and descriptors, the constructor's own properties and
// option checks, listen's argument forms and errors, address, getConnections, close, the options
// that reach accepted sockets, maxConnections and blockList drops, an abort signal, ref/unref,
// Symbol.asyncDispose and captureRejections.
const net = require('net');
const fs = require('fs');
const path = require('path');
const { EventEmitter } = require('events');

const P = net.Server.prototype;
for (const k of Reflect.ownKeys(P)) {
  const d = Object.getOwnPropertyDescriptor(P, k);
  const f = d.value ?? d.get;
  print(String(k), typeof d.value === 'function' ? 'fn' : d.get ? 'get' : typeof d.value,
    JSON.stringify(f?.name), f?.length, d.enumerable, d.configurable, d.writable, d.set ? 'set' : '');
}
print('ctor', net.Server.name, net.Server.length, Object.getPrototypeOf(P) === EventEmitter.prototype,
  Object.getPrototypeOf(net.Server) === EventEmitter, Object.getOwnPropertyNames(net.Server).join(','));
print('helpers', net._createServerHandle.name, net._createServerHandle.length, net._normalizeArgs.name,
  net._normalizeArgs.length, net.createServer.name, net.createServer.length);

const val = (v) => (v === null || typeof v !== 'object' && typeof v !== 'function') ? String(v) : typeof v;
const own = (o) => Reflect.ownKeys(o).map((k) => `${String(k)}=${val(o[k])}`).join(' ');
const err = (f) => {
  try {
    const v = f();
    return `ok ${val(v)}`;
  } catch (e) {
    return `${e.name} ${e.code} ${e.message}`;
  }
};

print('own', own(new net.Server()));
const fn = () => {};
const s1 = net.Server(fn);
print('call', s1 instanceof net.Server, s1.listenerCount('connection'), s1.listeners('connection')[0] === fn);
print('both', net.createServer({ allowHalfOpen: 1 }, fn).listenerCount('connection'));
for (const o of [{ allowHalfOpen: 'y', pauseOnConnect: 1, noDelay: 1, keepAlive: 'x',
  keepAliveInitialDelay: 2500, highWaterMark: 10 }, { keepAliveInitialDelay: -1 },
{ highWaterMark: -1 }, { keepAliveInitialDelay: 'x' }, { highWaterMark: '1' }, { blockList: {} },
{ blockList: new net.BlockList() }, null, undefined]) {
  let s;
  const res = err(() => { s = new net.Server(o); });
  print('opts', JSON.stringify(o), res, s ? own(s) : '', JSON.stringify(o));
}
for (const o of ['x', 1, true]) print('bad', JSON.stringify(o), err(() => new net.Server(o)));

print('normalize', JSON.stringify(net._normalizeArgs([])), JSON.stringify(net._normalizeArgs([80, 'h', fn])),
  JSON.stringify(net._normalizeArgs(['/p', 1])), JSON.stringify(net._normalizeArgs(['80'])),
  JSON.stringify(net._normalizeArgs([{ port: 1 }, 'x'])), net._normalizeArgs([fn])[1] === fn,
  Object.getOwnPropertySymbols(net._normalizeArgs([])).map(String).join());

const once = (e, name) => new Promise((r) => e.once(name, (...a) => r(a)));
const tick = () => new Promise((r) => setImmediate(r));
const listen = (s, ...a) => new Promise((r, j) => {
  s.once('error', j);
  s.listen(...a, () => { s.off('error', j); r(); });
});
const close = (s) => new Promise((r) => s.close(r));
const addr = (s) => {
  const a = s.address();
  return typeof a === 'string' ? a : a && `${a.address} ${a.family} ${typeof a.port}`;
};

async function main() {
  // listen's forms.
  const s = new net.Server();
  print('before', s.listening, s.address(), s._connectionKey);
  await listen(s, 0, '127.0.0.1');
  print('port host', s.listening, addr(s), s._connectionKey.replace(/\d+$/, 'PORT'), typeof s._handle,
    s[Object.getOwnPropertySymbols(s).find((x) => x.description === 'async_id_symbol')] > 0);
  print('again', err(() => s.listen(0)));
  await close(s);
  print('closed', s.listening, s.address(), s._handle);
  for (const a of [[{ port: 0, host: '127.0.0.1' }], [{ port: undefined, host: 'localhost' }],
    ['0', '127.0.0.1', 5], [0, '127.0.0.1', 5], [{ port: 0, host: '127.0.0.1', backlog: 3, exclusive: true }],
    [{ port: 0, host: '127.0.0.1', ipv6Only: false }]]) {
    const t = new net.Server();
    await listen(t, ...a);
    // localhost is 127.0.0.1 or ::1, as the host's resolver orders them.
    const at = addr(t);
    print('form', JSON.stringify(a), a[0].host === 'localhost' ? at.replace(/^(127\.0\.0\.1 IPv4|::1 IPv6) /, 'loopback ') : at);
    await close(t);
  }
  // On Windows a pipe is a named pipe, its name no file.
  const win = process.platform === 'win32';
  const pipeName = (n) => win ? path.join('\\\\?\\pipe', TMP, n) : path.join(TMP, n);
  const pipe = pipeName('srv.sock');
  const u = new net.Server();
  await listen(u, pipe);
  print('pipe', addr(u) === pipe, u._pipeName === pipe, u._connectionKey === `-1:${pipe}:-1`);
  await close(u);
  const v = new net.Server();
  await listen(v, { path: pipeName('srv2.sock'), readableAll: true, writableAll: true });
  print('pipe modes', win ? '-' : (fs.statSync(pipeName('srv2.sock')).mode & 0o777).toString(8));
  await close(v);
  for (const a of [[-1], [65536], [{}], [{ host: 'h' }], [{ port: true }], [{ port: {} }],
    [{ path: '\0abstract', readableAll: true }], [{ path: 1 }]]) {
    const t = new net.Server();
    print('listen err', JSON.stringify(a), err(() => t.listen(...a)), t.listening);
  }
  const busy = new net.Server();
  await listen(busy, 0, '127.0.0.1');
  const dup = new net.Server();
  dup.listen(busy.address().port, '127.0.0.1');
  const [e] = await once(dup, 'error');
  print('in use', e.code, e.syscall, e.address, e.port === busy.address().port, dup.listening);
  const handleSrv = new net.Server();
  await listen(handleSrv, busy._handle === null ? {} : { _handle: busy._handle });
  print('handle', handleSrv.listening, addr(handleSrv) === addr(busy));
  handleSrv._handle = null;
  await close(busy);

  // close and getConnections.
  const c = new net.Server();
  c.close((x) => print('close not running', x.code, x.message));
  await once(c, 'close');
  await tick();
  print('close again', err(() => c.close()));
  const g = new net.Server();
  g.getConnections((x, n) => print('getConnections', x, n));
  print('getConnections returns', g.getConnections(() => {}) === g);
  await tick();
  print('getConnections no cb', err(() => g.getConnections()));
  print('ref unref', g.unref() === g, g._unref, g.ref() === g, g._unref);

  // What reaches the accepted sockets.
  const opts = net.createServer({ allowHalfOpen: true, pauseOnConnect: true, noDelay: true,
    keepAlive: true, keepAliveInitialDelay: 3000, highWaterMark: 1024 });
  await listen(opts, 0, '127.0.0.1');
  const client = net.connect(opts.address().port, '127.0.0.1');
  const [sock] = await once(opts, 'connection');
  const sy = (o, d) => o[Object.getOwnPropertySymbols(o).find((x) => x.description === d)];
  print('accepted', sock.allowHalfOpen, sock.isPaused(), sock.readableFlowing,
    sock.readableHighWaterMark, sock.writableHighWaterMark, sy(sock, 'kSetNoDelay'),
    sy(sock, 'kSetKeepAlive'), sy(sock, 'kSetKeepAliveInitialDelay'), sock.server === opts,
    sock._server === opts, opts._connections);
  let count;
  opts.getConnections((x, n) => { count = n; });
  await tick();
  print('count', count);
  client.destroy();
  sock.destroy();
  await once(sock, 'close');
  print('after close', opts._connections);
  await close(opts);

  // maxConnections and blockList drop connections.
  const m = net.createServer();
  m.maxConnections = 0;
  const drops = [];
  m.on('drop', (d) => drops.push(d && `${d.localAddress} ${d.localFamily} ${d.remoteAddress} ${d.remoteFamily} ${typeof d.localPort} ${typeof d.remotePort} ${Object.getPrototypeOf(d)}`));
  await listen(m, 0, '127.0.0.1');
  const dc = net.connect(m.address().port, '127.0.0.1');
  dc.on('error', () => {});
  await once(dc, 'close');
  print('maxConnections', drops.join(' | '), m._connections);
  await close(m);
  const bl = new net.BlockList();
  bl.addAddress('127.0.0.1');
  const b = net.createServer({ blockList: bl });
  let conns = 0;
  b.on('connection', () => conns++);
  await listen(b, 0, '127.0.0.1');
  const bc = net.connect(b.address().port, '127.0.0.1');
  bc.on('error', () => {});
  await once(bc, 'close');
  print('blockList', conns, b._connections);
  await close(b);

  // An abort signal closes the server; one already aborted closes it at once.
  const ac = new AbortController();
  const a = net.createServer();
  await listen(a, { port: 0, host: '127.0.0.1', signal: ac.signal });
  a.on('close', () => print('aborted close', a.listening));
  ac.abort();
  await tick();
  const pre = net.createServer();
  pre.on('close', () => print('pre-aborted close'));
  pre.listen({ port: 0, host: '127.0.0.1', signal: AbortSignal.abort() });
  print('pre-aborted listening', pre.listening);
  await tick();
  print('bad signal', err(() => net.createServer().listen({ port: 0, signal: 'x' })));

  // Symbol.asyncDispose, and captureRejections.
  const d = net.createServer();
  print('dispose idle', await d[Symbol.asyncDispose]());
  await listen(d, 0, '127.0.0.1');
  const disposed = d[Symbol.asyncDispose]();
  print('dispose', disposed instanceof Promise, await disposed, d.listening);
  // A Server takes no captureRejections option (EventEmitter.call(this) gets none): the default.
  EventEmitter.captureRejections = true;
  const r = net.createServer();
  EventEmitter.captureRejections = false;
  r.on('connection', async (sock) => {
    sock.on('error', (x) => print('sock error', x.message));
    throw new Error('rejected');
  });
  await listen(r, 0, '127.0.0.1');
  const rc = net.connect(r.address().port, '127.0.0.1');
  rc.on('error', () => {});
  await once(rc, 'close');
  await new Promise((res) => setTimeout(res, 10));
  print('captureRejections', r._connections);
  r.on('error', (x) => print('server error', x.message));
  r[EventEmitter.captureRejectionSymbol](new Error('direct'), 'listening');
  await close(r);
  print('done');
}
main();
