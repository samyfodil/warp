// Run with NODE_DEBUG=net: the net debug lines of a socket's life, the Socket's (Go) among the
// Server's (JS), in order. The lines are caught on process.stderr.write, without the pid.
const net = require('net');

let lines = [];
let port = -1;
process.stderr.write = (s) => {
  lines.push(String(s).trimEnd().replace(/^NET \d+: /, ''));
  return true;
};
const flush = (label) => {
  print(label, '|', lines.join(' / ').replaceAll(String(port), 'PORT'));
  lines = [];
};
const once = (e, name) => new Promise((r) => e.once(name, (...a) => r(a)));
const wait = async (f) => {
  for (let i = 0; i < 1000 && !f(); i++) await new Promise((r) => setTimeout(r, 2));
};

async function main() {
  const server = net.createServer((c) => {
    c.on('data', (d) => c.write(d));
    c.on('end', () => c.end());
  });
  await new Promise((r) => server.listen(0, '127.0.0.1', r));
  port = server.address().port;
  flush('listen');

  const c = net.connect(port, '127.0.0.1');
  c.write('ping');
  flush('connect');
  await once(c, 'connect');
  flush('connected');
  await once(c, 'data');
  flush('echo');
  c.pause();
  c.resume();
  c.setTimeout(10);
  await once(c, 'timeout');
  c.setTimeout(0);
  flush('timeout');
  c.end();
  await once(c, 'close');
  await wait(() => server._connections === 0);
  flush('closed');

  const d = net.connect(port, '127.0.0.1');
  await once(d, 'connect');
  d.destroy();
  await once(d, 'close');
  await wait(() => server._connections === 0);
  flush('destroy');

  const e = new net.Socket();
  e.on('error', () => {});
  e.resetAndDestroy();
  await once(e, 'close');
  flush('reset fresh');

  await new Promise((r) => server.close(r));
  flush('server close');
}
main();
