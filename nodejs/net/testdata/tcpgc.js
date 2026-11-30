// Closed connections leave nothing behind: once JS drops them, their sockets and handles are
// collected, server side and client side. A few of the last may still be referenced (node keeps
// one), so the case counts what is left against a bound far below the connections made.
const net = require('net');
const v8 = require('v8');

const server = net.createServer((s) => s.end('x'));
server.listen(0, '127.0.0.1', async () => {
  const { port } = server.address();
  for (let i = 0; i < 200; i++) {
    await new Promise((resolve, reject) => {
      const c = net.connect(port, '127.0.0.1');
      c.on('data', () => {});
      c.on('close', resolve);
      c.on('error', reject);
    });
  }
  server.close(() => setImmediate(() => {
    print('sockets left', v8.queryObjects(net.Socket, { format: 'count' }) < 10);
    print('servers left', v8.queryObjects(net.Server, { format: 'count' }));
  }));
});
