// Run with NODE_DEBUG=net: the net debug lines of a socket's life, the Socket's (Go) among the
// Server's (JS), in order. The lines are caught on process.stderr.write, without the pid.
const net = require('net');

let lines = [];
let port = -1;
process.stderr.write = (s) => {
  lines.push(String(s).trimEnd().replace(/^NET \d+: /, ''));
  return true;
};
// The client's afterConnect and the server's onconnection run in one turn, in the order the poller
// reports them, which varies by platform: each prints as a unit, onconnection's first. A flush that
// holds both ends with them.
const canon = (ls) => {
  const a = ls.indexOf('afterConnect'), o = ls.indexOf('onconnection');
  return a >= 0 && o > a ? [...ls.slice(0, a), ...ls.slice(o), ...ls.slice(a, o)] : ls;
};
const flush = (label) => {
  print(label, '|', canon(lines).join(' / ').replaceAll(String(port), 'PORT'));
  lines = [];
};
const once = (e, name) => new Promise((r) => e.once(name, (...a) => r(a)));
// connected waits for both ends of a connection to the server.
const connected = (s) => Promise.all([once(s, 'connect'), once(server, 'connection')]);
let server;
const wait = async (f) => {
  for (let i = 0; i < 1000 && !f(); i++) await new Promise((r) => setTimeout(r, 2));
};

async function main() {
  server = net.createServer((c) => {
    c.on('data', (d) => c.write(d));
    c.on('end', () => server.allowHalfOpen || c.end());
  });
  await new Promise((r) => server.listen(0, '127.0.0.1', r));
  port = server.address().port;
  flush('listen');

  const c = net.connect(port, '127.0.0.1');
  c.write('ping');
  flush('connect');
  await connected(c);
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

  // The server keeps its end of d half-open, so the destroy prints the client's lines alone: where
  // the client's close callback falls among the server's handling of the end varies by platform (on
  // Windows it runs after).
  server.allowHalfOpen = true;
  const d = net.connect(port, '127.0.0.1');
  const [, [sd]] = await connected(d);
  flush('destroy connected');
  const ended = once(sd, 'end');
  d.destroy();
  await Promise.all([once(d, 'close'), ended]);
  flush('destroy');
  sd.end();
  await once(sd, 'close');
  await wait(() => server._connections === 0);
  flush('destroy server');

  const e = new net.Socket();
  e.on('error', () => {});
  e.resetAndDestroy();
  await once(e, 'close');
  flush('reset fresh');

  await new Promise((r) => server.close(r));
  flush('server close');
}
main();
