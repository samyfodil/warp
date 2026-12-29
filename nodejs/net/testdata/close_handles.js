'use strict';
const net = require('net');
const dgram = require('dgram');

const server = net.createServer();
server.listen(0, '127.0.0.1', () => {
  const pipe = net.createServer();
  pipe.listen(PIPE, () => {
    const udp = dgram.createSocket('udp4');
    udp.bind(0, '127.0.0.1', () => {
      const client = net.connect(PORT, '127.0.0.1', () => {
        client.write(Buffer.alloc(64 << 20));
        print(server.address().port, udp.address().port);
        process.exit(0);
      });
    });
  });
});
