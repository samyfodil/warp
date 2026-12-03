// net over a Unix-domain socket (on Windows, a named pipe): a server on a path, a client, echo, the
// path as address().
const net = require('net');
const path = require('path');
const fs = require('fs');
fs.mkdirSync(TMP, { recursive: true });
const sock = process.platform === 'win32' ? path.join('\\\\?\\pipe', TMP, 's') : path.join(TMP, 's.sock');
const log = [];
const srv = net.createServer((s) => {
  s.on('data', (d) => s.end('echo:' + d));
});
srv.listen(sock, () => {
  log.push('address is path ' + (srv.address() === sock));
  const c = net.connect(sock, () => {
    log.push('connected');
    c.write('ping');
  });
  let got = '';
  c.on('data', (d) => { got += d; });
  c.on('close', () => {
    log.push('got ' + got);
    srv.close(() => {
      log.push('closed, exists ' + fs.existsSync(sock));
      const c2 = net.connect(sock);
      c2.on('error', (e) => { log.push('after close ' + e.code + ' ' + e.syscall); print(log.join('\n')); });
    });
  });
});
