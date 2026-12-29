'use strict';
// A read that meets the reset of a connection whose peer closed: the server writes once the client
// is gone, the client's system answers with a reset, and the server reads only then. Windows gives
// that read WSAECONNABORTED, which libuv's TCP read reports as ECONNRESET (src/win/tcp.c).
const net = require('net');

let peer;
let gone = false;
const late = () => {
  if (peer && gone) peer.write('late', () => setTimeout(() => peer.resume(), 100));
};
const server = net.createServer((s) => {
  peer = s;
  s.pause();
  s.on('error', (e) => print('server error', e.code, e.syscall));
  s.on('end', () => print('server end'));
  s.on('close', () => print('server close'));
  server.close();
  late();
});
server.listen(0, '127.0.0.1', () => {
  const client = net.connect(server.address().port, '127.0.0.1', () => client.destroy());
  client.on('close', () => {
    gone = true;
    late();
  });
});
