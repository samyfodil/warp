// A 'data' listener that throws: the exception goes to uncaughtException and the socket keeps reading.
process.on('uncaughtException', (e) => console.log('uncaught', e.message));
const net = require('net');
const srv = net.createServer((s) => {
  s.write('a');
  s.on('data', (d) => {
    if (String(d) === '1') s.write('b');
    else s.end('c');
  });
});
srv.listen(0, () => {
  const c = net.connect(srv.address().port);
  let n = 0;
  c.on('data', (d) => {
    n++;
    console.log('data', String(d));
    if (n === 1) {
      c.write('1');
      throw new Error('boom');
    }
    if (n === 2) c.write('2');
  });
  c.on('end', () => {
    console.log('end');
    c.end();
    srv.close(() => console.log('closed'));
  });
});
