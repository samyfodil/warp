// The "net" module itself: its exports in order with their descriptors, names and lengths, the lazy
// BlockList and SocketAddress, _normalizeArgs, _createServerHandle, _setSimultaneousAccepts's one
// warning, createServer's forms, and connect's: port and host, options with a timeout, a path, none,
// and the net.client.socket channel.
const net = require('net');
const path = require('path');
const dc = require('diagnostics_channel');

for (const k of Object.getOwnPropertyNames(net)) {
  const d = Object.getOwnPropertyDescriptor(net, k);
  const f = d.value ?? d.get;
  print(k, d.get ? 'get' : 'value', JSON.stringify(f?.name), f?.length, d.enumerable, d.configurable, d.writable,
    d.set === undefined ? '' : 'set');
}
print('same', net.createConnection === net.connect, net.Stream === net.Socket, net.BlockList === net.BlockList,
  net.SocketAddress === net.SocketAddress, net.BlockList.name, net.SocketAddress.name,
  new net.BlockList() instanceof net.BlockList);
print('isIP', net.isIP('1.2.3.4'), net.isIP('::1'), net.isIP('x'), net.isIPv4('1.2.3.4'), net.isIPv6('::1'));

const norm = (...a) => {
  const n = net._normalizeArgs(a);
  return `${n.length} ${JSON.stringify(n[0])} ${typeof n[1]} ${Object.getOwnPropertySymbols(n).map(String)}`;
};
const cb = () => {};
for (const a of [[], [80], ['80'], ['/tmp/x'], [80, 'h'], [80, 'h', cb], [{ port: 1 }, cb], [cb], [80, cb],
  [-1], [{ path: 'p' }], [null]]) {
  print('normalize', JSON.stringify(a), norm(...a));
}

const h = net._createServerHandle('127.0.0.1', 0, 4);
print('createServerHandle', typeof h, h && h.constructor.name);
h.close();
print('createServerHandle bad', net._createServerHandle('x', 0, 4));

process.on('warning', (w) => print('warning', w.name, w.code, w.message));
print('simultaneous', net._setSimultaneousAccepts(), net._setSimultaneousAccepts({}));

const l = () => {};
for (const a of [[], [l], [{ allowHalfOpen: true }], [{ pauseOnConnect: true }, l]]) {
  const s = net.createServer(...a);
  print('createServer', a.length, s instanceof net.Server, s.listenerCount('connection'), s.allowHalfOpen,
    s.pauseOnConnect);
}

const sub = ({ socket }) => print('channel', socket instanceof net.Socket, socket.connecting);
dc.subscribe('net.client.socket', sub);

print('connect none', (() => {
  try {
    net.connect();
  } catch (e) {
    return `${e.name} ${e.code} ${e.message}`;
  }
})());

const server = net.createServer((c) => c.end('hi'));
server.listen(0, '127.0.0.1', () => {
  const { port } = server.address();
  const forms = [
    () => net.connect(port, '127.0.0.1', function() { print('cb this', this instanceof net.Socket); }),
    () => net.createConnection({ port, host: '127.0.0.1', timeout: 1234 }),
    () => net.connect(String(port), '127.0.0.1'),
  ];
  let left = forms.length;
  for (const [i, f] of forms.entries()) {
    const s = f();
    print('form', i, s instanceof net.Socket, s.connecting, s.timeout);
    s.setEncoding('utf8');
    s.on('data', (d) => print('data', i, d));
    s.on('close', () => {
      if (--left === 0) {
        dc.unsubscribe('net.client.socket', sub);
        const p = net.connect(path.join(TMP, 'missing.sock'));
        p.on('error', (e) => {
          print('path', e.code, e.syscall, e.address === path.join(TMP, 'missing.sock'));
          server.close(() => print('done'));
        });
      }
    });
  }
});
