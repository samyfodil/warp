// net.Socket's surface: the prototype's keys and descriptors, the constructor's own properties and
// option checks, and the state getters through a socket's life: connecting, open, half-closed,
// closed. Server-side events are logged and printed at fixed points, so the order is node's alone.
const net = require('net');
const fs = require('fs');
const { Duplex } = require('stream');

const P = net.Socket.prototype;
for (const k of Reflect.ownKeys(P)) {
  const d = Object.getOwnPropertyDescriptor(P, k);
  const f = d.value ?? d.get;
  print(String(k), typeof d.value === 'function' ? 'fn' : d.get ? 'get' : typeof d.value,
    JSON.stringify(f?.name), f?.length, d.enumerable, d.configurable, d.writable, d.set ? 'set' : '');
}
print('ctor', net.Socket.name, net.Socket.length, Object.getPrototypeOf(P) === Duplex.prototype,
  Object.getPrototypeOf(net.Socket) === Duplex, net.Stream === net.Socket,
  Object.getOwnPropertyNames(net.Socket).join(','));

const val = (v) => (v === null || typeof v !== 'object' && typeof v !== 'function') ? String(v) : typeof v;
// An async id counts every async resource made before, node's own included: shown as > 0 or not.
const symVal = (s, v) => s.description === 'async_id_symbol' && v > 0 ? 'id' : val(v);
const syms = (o) => Object.getOwnPropertySymbols(o).map((s) => `${s.description}=${symVal(s, o[s])}`).join(' ');
const err = (f) => {
  try {
    f();
    return 'ok';
  } catch (e) {
    return `${e.name} ${e.code} ${e.message}`;
  }
};

const s0 = new net.Socket();
print('own', Object.getOwnPropertyNames(s0).join(','));
print('own syms', syms(s0));
print('fresh', s0.readyState, s0.pending, s0.connecting, s0._connecting, s0.bufferSize, s0.bytesRead,
  s0.bytesWritten, s0._handle, JSON.stringify(s0.address()), s0.remoteAddress, s0.remotePort,
  s0.localAddress, s0.localPort, s0.allowHalfOpen, s0.readable, s0.writable, s0.server, s0._server,
  s0._pendingData, JSON.stringify(s0._pendingEncoding), s0.listenerCount('end'));
print('set before connect', s0.setNoDelay() === s0, s0.setKeepAlive(true, 3500) === s0,
  s0.setTimeout(0) === s0, syms(s0));
print('set falsy', s0.setNoDelay(false) === s0, s0.setKeepAlive() === s0, syms(s0));

const s1 = net.Socket({ allowHalfOpen: 1, noDelay: 1, keepAlive: 'y', keepAliveInitialDelay: 2500 });
print('call', s1 instanceof net.Socket, s1.allowHalfOpen, syms(s1));

for (const o of [{ objectMode: true }, { readableObjectMode: 1 }, { writableObjectMode: true },
  { objectMode: false, readableObjectMode: 0 }, { keepAliveInitialDelay: 'x' },
  { keepAliveInitialDelay: -5 }, { keepAliveInitialDelay: NaN }, { blockList: {} },
  { blockList: new net.BlockList() }, { signal: 'x' }, { onread: { buffer: 1, callback() {} } },
  { readable: false }, { pauseOnCreate: true }]) {
  const desc = JSON.stringify(o);
  let s;
  const res = err(() => { s = new net.Socket(o); });
  print('opts', desc, res, JSON.stringify(o), s ? syms(s) : '');
}
print('opts number', err(() => new net.Socket(NaN)));

const file = fs.openSync(`${TMP}/f`, 'w');
print('fd file', err(() => new net.Socket({ fd: file })));
print('fd number', err(() => new net.Socket(file)));
fs.closeSync(file);

const s2 = new net.Socket();
s2.on('error', (e) => print('reset fresh error', e.code, e.message));
s2.on('close', (h) => print('reset fresh close', h, s2.readyState, s2.destroyed));
print('reset fresh', err(() => s2.resetAndDestroy()));

const tick = () => new Promise((r) => setImmediate(r));
const once = (e, name) => new Promise((r) => e.once(name, (...a) => r(a)));
const wait = async (f) => {
  for (let i = 0; i < 1000 && !f(); i++) await new Promise((r) => setTimeout(r, 2));
};

let serverLog = [];
const flush = (label) => {
  print(label, '|', serverLog.join(' / '));
  serverLog = [];
};

async function main() {
  await tick();
  const server = net.createServer();
  const peers = [];
  server.on('connection', (c) => {
    peers.push(c);
    let got = '';
    c.on('data', (d) => { got += d; });
    c.on('end', () => {
      serverLog.push(`end ${JSON.stringify(got)} ${c.readyState}`);
      c.end();
    });
    c.on('error', (e) => serverLog.push(`error ${e.code}`));
    c.on('close', (h) => serverLog.push(`close ${h} ${c.readyState} ${c.bytesRead} ${c.bytesWritten}`));
  });
  await new Promise((r) => server.listen(0, '127.0.0.1', r));
  const { port } = server.address();

  // A socket's life, with a write and an end while it connects.
  const c = new net.Socket();
  print('before', c.readyState, c.pending, c.connecting);
  c.connect(port, '127.0.0.1');
  print('connecting', c.readyState, c.pending, c.connecting, c._connecting, c.remoteAddress,
    JSON.stringify(c.address()), typeof c._handle);
  print('early write', c.write('early'), c.bufferSize, c.writableLength, c.bytesWritten,
    JSON.stringify(c._pendingData), c._pendingEncoding);
  c.write(Buffer.from('+buf'));
  print('second write', c.bufferSize, c.bytesWritten, typeof c._pendingData, c._pendingEncoding);
  await once(c, 'connect');
  print('connected', c.readyState, c.pending, c.connecting, c.remoteAddress, c.remoteFamily,
    c.remotePort === port, typeof c.localPort, c.localAddress, c.localFamily,
    Object.keys(c.address()).join(','), c._pendingData, c.bufferSize);
  const peer = await wait(() => peers.length === 1).then(() => peers[0]);
  print('peer', peer.server === server, peer._server === server, server._connections, peer.readyState,
    peer.remoteAddress, peer.remotePort === c.localPort, peer.localPort === port);
  print('set after connect', c.setNoDelay(true) === c, c.setKeepAlive(true, 1000) === c, syms(c));
  peer.write('hello');
  const [d] = await once(c, 'data');
  print('client data', String(d), c.bytesRead, c.bytesWritten);
  c.setTimeout(15);
  await once(c, 'timeout');
  print('timeout', c.readyState, c.destroyed);
  c.setTimeout(0);
  c.end('bye');
  print('ended', c.readyState, c.writable, c.readable, c.bytesWritten, c.bufferSize);
  c.on('finish', () => print('finish', c.readyState));
  c.on('end', () => print('end', c.readyState));
  const [had] = await once(c, 'close');
  print('close', had, c.readyState, c.destroyed, c._handle, c.bytesRead, c.bytesWritten,
    c.remoteAddress, c.remotePort === port, c.localPort, JSON.stringify(c.address()));
  await wait(() => server._connections === 0);
  flush('server');
  print('write after close', c.write('x', (e) => print('write cb', e?.code)));
  await tick();

  // end() while connecting (the final waits for 'connect'), and destroySoon.
  // Each waits for the server's end of its connection too: the client's events can come before the
  // server accepts, when _connections is still 0.
  const e = net.connect(port, '127.0.0.1');
  const accepted = once(server, 'connection');
  e.end('quick');
  print('quick end', e.readyState, e.pending, e.writableEnded);
  await Promise.all([once(e, 'close'), accepted]);
  await wait(() => server._connections === 0);
  flush('quick');
  const g = net.connect(port, '127.0.0.1');
  await Promise.all([once(g, 'connect'), once(server, 'connection')]);
  g.write('soon');
  g.destroySoon();
  print('destroySoon', g.readyState, g.writable, g.destroyed);
  await once(g, 'close');
  await wait(() => server._connections === 0);
  flush('soon');

  // resetAndDestroy on an open socket: the peer sees a reset.
  const h = net.connect(port, '127.0.0.1');
  await once(h, 'connect');
  await wait(() => server._connections === 1);
  h.on('close', (x) => print('reset close', x, h.readyState));
  print('reset', h.resetAndDestroy() === h, h.destroyed);
  await wait(() => server._connections === 0);
  flush('reset');

  // destroy(err) and destroy() on an open socket.
  const i = net.connect(port, '127.0.0.1');
  await Promise.all([once(i, 'connect'), once(server, 'connection')]);
  i.on('error', (x) => print('destroy error', x.message));
  i.destroy(new Error('boom'));
  print('destroyed', i.destroyed, i.readyState, i._handle === null, i.connecting);
  const [ih] = await once(i, 'close');
  print('destroy close', ih);
  await wait(() => server._connections === 0);
  flush('destroy');

  // A refused connection, with a write queued while it connects.
  const closed = net.createServer();
  await new Promise((r) => closed.listen(0, '127.0.0.1', r));
  const dead = closed.address().port;
  await new Promise((r) => closed.close(r));
  const j = net.connect(dead, '127.0.0.1');
  j.write('lost', (x) => print('refused write cb', x?.code));
  j.on('error', (x) => print('refused error', x.code, x.syscall, x.address, x.port === dead));
  const [jh] = await once(j, 'close');
  print('refused close', jh, j.readyState, j.destroyed, j.connecting);

  // An abort signal while connecting, and one aborted before.
  const ac = new AbortController();
  const k = net.connect({ port, host: '127.0.0.1', signal: ac.signal });
  k.on('error', (x) => print('abort error', x.name, x.code));
  ac.abort();
  const [kh] = await once(k, 'close');
  print('abort close', kh, k._aborted);
  const l = net.connect({ port, host: '127.0.0.1', signal: AbortSignal.abort() });
  l.on('error', (x) => print('aborted error', x.name, x.code));
  const [lh] = await once(l, 'close');
  print('aborted close', lh, l._aborted);
  await wait(() => server._connections === 0);
  flush('abort');

  await new Promise((r) => server.close(r));
  print('done');
}
main();
