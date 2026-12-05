// A TLS write finishes once the stream underneath has written what it became, with that write's
// error: over a JS duplex whose write fails after the handshake, the TLS socket's write fails.
const tls = require('tls');
const net = require('net');
const fs = require('fs');
const path = require('path');
const { Duplex } = require('stream');

const read = (f) => fs.readFileSync(path.join(__dirname, f));
// The server reads its socket, which ends however the client's close reaches it: node's server sends
// its session tickets after the client's Finished, and the client closes with them unread (a reset).
const server = tls.createServer({ key: read('server.key'), cert: read('server.pem') }, (s) => {
  s.on('error', () => {});
  s.resume();
});
server.listen(0, '127.0.0.1', () => {
  const tcp = net.connect(server.address().port, '127.0.0.1');
  let fail = false;
  const duplex = new Duplex({
    read() {},
    write(chunk, enc, cb) {
      if (fail) {
        const e = new Error('boom');
        e.code = 'ECONNRESET';
        cb(e);
        return;
      }
      tcp.write(chunk, cb);
    },
  });
  tcp.on('data', (d) => duplex.push(d));
  duplex.on('error', (e) => print('duplex error', e.message));
  const c = tls.connect({ socket: duplex, ca: read('ca.pem'), servername: 'localhost' }, () => {
    print('secureConnect');
    c.write('one', (e) => {
      print('write one', e ? e.code : 'ok');
      fail = true;
      c.write('two', (e) => {
        print('write two', e ? `${e.code} ${e.message}` : 'ok');
        tcp.destroy();
        server.close();
      });
    });
  });
  c.on('error', (e) => print('client error', e.code, e.message));
  c.on('close', () => print('client close'));
});
