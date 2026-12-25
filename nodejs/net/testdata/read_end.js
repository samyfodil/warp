'use strict';
// A socket whose stream ends while what it read sits unread: libuv stops the handle at the end
// (uv__stream_eof), so the socket, never ended for JS, no longer keeps the program alive. The
// server ends first, so its shutdown is done before the client's end can come: nothing after the
// end touches the handle. A loop the socket still holds runs the unref'd timer.
const net = require('net');

const server = net.createServer((c) => {
  c.on('finish', () => print('server finished writing'));
  c.end();
  server.close();
});
server.listen(0, '127.0.0.1', () => {
  const client = net.connect(server.address().port, '127.0.0.1', () => client.write('unread'));
  client.on('end', () => print('client end'));
  client.on('close', () => print('client close'));
});
setTimeout(() => {
  print('the socket still holds the loop');
  process.exit(1);
}, 2000).unref();
