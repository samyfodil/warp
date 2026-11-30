// dgram over loopback: bind, send and receive with rinfo, a connected socket, send callbacks,
// socket options, address(), close.
const dgram = require('dgram');
const log = [];
const a = dgram.createSocket('udp4');
const b = dgram.createSocket('udp4');
a.on('listening', () => log.push('a listening ' + a.address().address + ' ' + a.address().family));
a.bind(0, '127.0.0.1', () => {
  b.bind(0, '127.0.0.1', () => {
    const pa = a.address().port, pb = b.address().port;
    let n = 0;
    a.on('message', (msg, rinfo) => {
      log.push(`a got ${msg} from ${rinfo.address} ${rinfo.family} ${rinfo.port === pb} size ${rinfo.size}`);
      if (++n === 3) next();
    });
    b.send('one', pa, '127.0.0.1', (err, bytes) => log.push(`send cb ${err} ${bytes}`));
    b.send(Buffer.from('two'), pa, '127.0.0.1');
    b.send(['thr', 'ee'], pa, '127.0.0.1');
    function next() {
      b.connect(pa, '127.0.0.1', () => {
        log.push('connected ' + (b.remoteAddress().port === pa));
        a.once('message', (msg) => {
          log.push('a got connected ' + msg);
          a.setTTL(10);
          a.setBroadcast(true);
          a.setMulticastTTL(2);
          a.setMulticastLoopback(true);
          log.push('recvBuf ' + (a.getRecvBufferSize() > 0) + ' sendBuf ' + (a.getSendBufferSize() > 0));
          a.send('empty', 1, '127.0.0.1', () => {});
          b.disconnect();
          let closed = 0;
          const done = () => { if (++closed === 2) print(log.join('\n')); };
          a.close(() => { log.push('a closed'); done(); });
          b.close(() => { log.push('b closed'); done(); });
        });
        b.send('hi');
      });
    }
  });
});
