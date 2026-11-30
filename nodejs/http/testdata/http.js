// http over loopback: request bodies, chunked responses with trailers, many headers, a keep-alive
// agent, HEAD and 204, 100-continue, a malformed request answered 400, an upgrade.
const http = require('http');
const net = require('net');
const log = [];

const server = http.createServer((req, res) => {
  const chunks = [];
  req.on('data', (d) => chunks.push(d));
  req.on('end', () => {
    const body = Buffer.concat(chunks).toString();
    switch (req.url) {
      case '/echo':
        res.writeHead(201, { 'Content-Type': 'text/plain', 'X-Len': String(body.length) });
        res.end(`${req.method} ${req.httpVersion} ${req.headers['x-a']} ${body}`);
        break;
      case '/chunked':
        res.setHeader('Trailer', 'X-Sum');
        res.write('part1,');
        res.write('part2');
        res.addTrailers({ 'X-Sum': '42' });
        res.end();
        break;
      case '/many': {
        const n = Object.keys(req.headers).filter((k) => k.startsWith('x-h')).length;
        res.end('headers ' + n + ' ' + req.headers['x-h39']);
        break;
      }
      case '/head':
        res.setHeader('Content-Length', 5);
        res.end(req.method === 'HEAD' ? undefined : 'hello');
        break;
      case '/nocontent':
        res.writeHead(204);
        res.end();
        break;
      default:
        res.statusCode = 404;
        res.end('nope');
    }
  });
});
server.on('checkContinue', (req, res) => {
  log.push('checkContinue');
  res.writeContinue();
  server.emit('request', req, res);
});
server.on('clientError', (err, socket) => {
  log.push('clientError ' + err.code);
  socket.end('HTTP/1.1 400 Bad Request\r\nConnection: close\r\n\r\n');
});
server.on('upgrade', (req, socket, head) => {
  log.push('upgrade ' + req.headers.upgrade + ' head=' + head.length);
  socket.end('HTTP/1.1 101 Switching Protocols\r\nUpgrade: test\r\nConnection: Upgrade\r\n\r\nhi');
});

function get(opts, body) {
  return new Promise((resolve, reject) => {
    const req = http.request(opts, (res) => {
      const chunks = [];
      res.on('data', (d) => chunks.push(d));
      res.on('end', () => resolve({ res, body: Buffer.concat(chunks).toString() }));
    });
    req.on('error', reject);
    req.end(body);
  });
}

server.listen(0, '127.0.0.1', async () => {
  const port = server.address().port;
  const base = { host: '127.0.0.1', port };
  let r = await get({ ...base, method: 'POST', path: '/echo', headers: { 'X-A': 'v' } }, 'data!');
  log.push(`echo ${r.res.statusCode} ${r.res.statusMessage} ${r.res.headers['content-type']} ${r.res.headers['x-len']} ${r.body}`);
  r = await get({ ...base, path: '/chunked' });
  log.push(`chunked ${r.res.headers['transfer-encoding']} ${r.body} trailer=${r.res.trailers['x-sum']}`);
  const many = {};
  for (let i = 0; i < 40; i++) many['X-H' + i] = 'v' + i;
  r = await get({ ...base, path: '/many', headers: many });
  log.push(r.body);
  r = await get({ ...base, method: 'HEAD', path: '/head' });
  log.push(`head ${r.res.headers['content-length']} [${r.body}]`);
  r = await get({ ...base, path: '/nocontent' });
  log.push(`204 [${r.body}]`);
  r = await get({ ...base, path: '/missing' });
  log.push(`${r.res.statusCode} ${r.body}`);
  r = await get({ ...base, method: 'POST', path: '/echo', headers: { Expect: '100-continue' } }, 'after continue');
  log.push(r.body);

  const agent = new http.Agent({ keepAlive: true, maxSockets: 1 });
  const sockets = new Set();
  for (let i = 0; i < 3; i++) {
    const { res } = await get({ ...base, path: '/echo', method: 'POST', agent }, String(i));
    sockets.add(res.socket);
  }
  log.push('keep-alive sockets ' + sockets.size);
  agent.destroy();

  await new Promise((resolve) => {
    const c = net.connect(port, '127.0.0.1', () => c.write('GARBAGE\r\n\r\n'));
    let got = '';
    c.on('data', (d) => { got += d; });
    c.on('close', () => { log.push('bad request -> ' + got.split('\r\n')[0]); resolve(); });
  });

  await new Promise((resolve) => {
    const req = http.request({ ...base, path: '/up', headers: { Connection: 'Upgrade', Upgrade: 'test' } });
    req.on('upgrade', (res, socket, head) => {
      log.push(`client upgrade ${res.statusCode} ${res.headers.upgrade} head=${head.toString()}`);
      socket.destroy();
      resolve();
    });
    req.end();
  });

  server.close(() => print(log.join('\n')));
});
