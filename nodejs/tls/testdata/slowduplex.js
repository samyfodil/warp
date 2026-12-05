// The encrypted bytes go to the stream underneath one write at a time, as TLSWrap's EncOut writes
// them: over a duplex that finishes each write late, what the session says meanwhile (the client's
// Finished while its ClientHello is out) waits for that write, as JSStream allows no second one.
// The duplex finishes a write 200 ms after the socket under it wrote it, far longer than the echo
// takes to come back, so the writes after the first are still out when the echo ends the test.
const tls = require('tls');
const net = require('net');
const fs = require('fs');
const path = require('path');
const { Duplex } = require('stream');

const read = (f) => fs.readFileSync(path.join(__dirname, f));
const server = tls.createServer({ key: read('server.key'), cert: read('server.pem') }, (s) => {
  s.on('error', () => {});
  s.pipe(s);
});
server.listen(0, '127.0.0.1', () => {
  const tcp = net.connect(server.address().port, '127.0.0.1');
  tcp.on('error', () => {});
  const duplex = new Duplex({
    read() {},
    write(chunk, enc, cb) {
      tcp.write(chunk, () => setTimeout(cb, 200));
    },
  });
  tcp.on('data', (d) => duplex.push(d));
  const c = tls.connect({ socket: duplex, ca: read('ca.pem'), servername: 'localhost' }, () => {
    print('secureConnect');
    for (const s of ['one', 'two', 'three']) {
      c.write(s, (e) => print('wrote', s, e ? e.code : 'ok'));
    }
  });
  let got = '';
  c.on('data', (d) => {
    got += d;
    if (got === 'onetwothree') {
      print('echoed', got);
      c.destroy();
      tcp.destroy();
      server.close();
    }
  });
  c.on('error', (e) => print('client error', e.code, e.message));
  c.on('close', () => print('client close'));
});
