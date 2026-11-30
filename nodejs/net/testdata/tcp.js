// net: servers and sockets over loopback — echo, half-close, a write larger than the socket's
// buffers, many connections, errors (refused, address in use), timeouts, destroy, address().
const net = require('net');
const steps = [];
const log = (...a) => steps.push(a.join(' '));

function echoServer(opts) {
  return net.createServer(opts, (s) => {
    s.on('data', (d) => s.write(d));
    s.on('end', () => s.end());
  });
}

async function run() {
  // Echo, with address info and byte counts.
  await new Promise((done) => {
    const srv = echoServer();
    srv.listen(0, '127.0.0.1', () => {
      const a = srv.address();
      log('listen', a.address, a.family, typeof a.port, srv.listening);
      const c = net.connect({ port: a.port, host: '127.0.0.1' });
      c.setEncoding('utf8');
      let got = '';
      c.on('connect', () => {
        log('connect', c.remoteAddress, c.remoteFamily, c.remotePort === a.port, c.localAddress, c.readyState);
        c.write('hello ');
        c.end('world');
      });
      c.on('data', (d) => { got += d; });
      c.on('end', () => log('echo', got));
      c.on('close', (hadError) => {
        log('close', hadError, c.bytesRead, c.bytesWritten, c.destroyed);
        srv.close(done);
      });
    });
  });

  // allowHalfOpen: the server keeps writing after the client ends.
  await new Promise((done) => {
    const srv = net.createServer({ allowHalfOpen: true }, (s) => {
      s.on('end', () => { log('server saw end'); s.end('after end'); });
      s.resume();
    });
    srv.listen(0, '127.0.0.1', () => {
      const c = net.connect(srv.address().port, '127.0.0.1', () => c.end());
      let got = '';
      c.on('data', (d) => { got += d; });
      c.on('close', () => { log('half-open got', got); srv.close(done); });
    });
  });

  // A large write is queued and drains; the bytes arrive whole and in order.
  await new Promise((done) => {
    const size = 8 * 1024 * 1024;
    const payload = Buffer.alloc(size);
    for (let i = 0; i < size; i++) payload[i] = i & 0xff;
    const srv = net.createServer((s) => {
      const parts = [];
      s.on('data', (d) => parts.push(d));
      s.on('end', () => {
        const all = Buffer.concat(parts);
        log('large', all.length, all.equals(payload));
        s.end();
      });
    });
    srv.listen(0, '127.0.0.1', () => {
      const c = net.connect(srv.address().port, '127.0.0.1');
      const flushed = c.write(payload, () => log('large write callback'));
      log('large write returned', flushed);
      c.on('drain', () => log('drain'));
      c.end();
      c.on('close', () => srv.close(done));
    });
  });

  // Many connections at once.
  await new Promise((done) => {
    const srv = echoServer();
    srv.listen(0, '127.0.0.1', () => {
      const n = 50;
      let ok = 0;
      for (let i = 0; i < n; i++) {
        const c = net.connect(srv.address().port, '127.0.0.1');
        let got = '';
        c.on('data', (d) => { got += d; });
        c.on('end', () => {
          if (got === 'msg' + i) ok++;
          if (ok === n) { log('concurrent', ok); srv.close(done); }
        });
        c.end('msg' + i);
      }
    });
  });

  // Errors: a refused connect and an address in use.
  await new Promise((done) => {
    const probe = net.createServer().listen(0, '127.0.0.1', () => {
      const port = probe.address().port;
      probe.close(() => {
        const c = net.connect(port, '127.0.0.1');
        c.on('error', (e) => log('refused', e.code, e.syscall, e.address, e.port === port));
        c.on('close', (hadError) => { log('refused close', hadError); done(); });
      });
    });
  });
  await new Promise((done) => {
    const a = net.createServer().listen(0, '127.0.0.1', () => {
      const b = net.createServer();
      b.on('error', (e) => { log('in use', e.code, e.syscall); a.close(done); });
      b.listen(a.address().port, '127.0.0.1');
    });
  });

  // An idle socket times out; destroy with an error.
  await new Promise((done) => {
    const srv = net.createServer((s) => s.on('error', () => {}));
    srv.listen(0, '127.0.0.1', () => {
      const c = net.connect(srv.address().port, '127.0.0.1');
      c.setTimeout(30, () => {
        log('timeout', c.timeout);
        c.destroy(new Error('gone'));
      });
      c.on('error', (e) => log('destroy error', e.message));
      c.on('close', (hadError) => { log('destroyed', hadError); srv.close(done); });
    });
  });

  // localhost through dns.lookup; setNoDelay / setKeepAlive / ref / unref return the socket.
  await new Promise((done) => {
    const srv = echoServer();
    srv.listen(0, () => {
      const c = net.connect(srv.address().port, 'localhost', () => {
        log('localhost', net.isIP(c.remoteAddress) !== 0, c.setNoDelay(true) === c, c.setKeepAlive(true, 1000) === c,
          c.unref() === c, c.ref() === c);
        c.end();
      });
      c.resume();
      c.on('close', () => srv.close(done));
    });
  });

  log('isIP', net.isIP('1.2.3.4'), net.isIP('::1'), net.isIP('x'), net.isIPv4('1.2.3.4'), net.isIPv6('fe80::1%eth0'));
  print(steps.join('\n'));
}
run();
