// A server's requests leave nothing behind once done: the sockets, parsers, requests, responses and
// the gzip streams that compressed them are collected after JS drops them. A few of the last may
// still be referenced, so the case counts what is left against a bound far below the requests made.
const http = require('http');
const net = require('net');
const zlib = require('zlib');
const v8 = require('v8');

const body = 'warp '.repeat(2000);
const server = http.createServer((req, res) => {
  res.setHeader('content-encoding', 'gzip');
  const gz = zlib.createGzip();
  gz.pipe(res);
  gz.end(body);
});
server.listen(0, '127.0.0.1', async () => {
  const { port } = server.address();
  for (let i = 0; i < 200; i++) {
    await new Promise((resolve, reject) => {
      http.get({ port, host: '127.0.0.1', agent: false }, (res) => {
        const chunks = [];
        res.pipe(zlib.createGunzip()).on('data', (c) => chunks.push(c)).on('end', () => {
          if (Buffer.concat(chunks).toString() !== body) reject(new Error('body'));
          resolve();
        });
      }).on('error', reject);
    });
  }
  server.close(() => setImmediate(() => {
    const left = (c) => v8.queryObjects(c, { format: 'count' }) < 10;
    print('sockets left', left(net.Socket));
    print('requests left', left(http.IncomingMessage));
    print('responses left', left(http.ServerResponse));
    print('client requests left', left(http.ClientRequest));
    print('gzip left', left(zlib.Gzip));
    print('gunzip left', left(zlib.Gunzip));
  }));
});
