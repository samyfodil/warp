// _http_client's frames, as node's stack traces show them: the errors the constructor and the
// request's methods throw, the frames around the calls it makes of its socket, its parser and
// listeners, and under the listeners it puts on sockets and responses.
const http = require('http');
const net = require('net');

process.noDeprecation = true;

const keep = (l) => l.includes('node:_http_') || l.includes('node:events') || l.includes('node:internal/assert') ||
  l.includes('node:internal/util') || l.includes('node:net');
const frames = (n = 3) => new Error().stack.split('\n').slice(1).map((l) => l.trim()).filter(keep).slice(0, n).join(' | ');
const stack = (e) => e.stack.split('\n').slice(1).map((l) => l.trim()).map((l) => keep(l) ? l : 'user')
  .slice(0, 5).join(' | ');
const err = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message.split('\n')[0], '|', stack(e));
  }
};
const { ClientRequest } = http;
const quiet = (r) => { r.on('error', () => {}); return r; };

err('agent', () => new ClientRequest({ agent: {} }));
err('path', () => new ClientRequest({ path: '/a b' }));
err('protocol', () => new ClientRequest({ protocol: 'https:' }));
err('method type', () => new ClientRequest({ method: 1 }));
err('method token', () => new ClientRequest({ method: 'GE T' }));
err('hostname', () => new ClientRequest({ hostname: 1 }));
err('host', () => new ClientRequest({ host: {} }));
err('maxHeaderSize', () => new ClientRequest({ maxHeaderSize: -1 }));
err('insecureHTTPParser', () => new ClientRequest({ insecureHTTPParser: 1 }));
err('joinDuplicateHeaders', () => new ClientRequest({ joinDuplicateHeaders: 'x' }));
err('timeout', () => new ClientRequest({ timeout: 'x' }));
err('url', () => new ClientRequest('http://[bad'));
err('header name', () => new ClientRequest({ headers: { 'bad name': 'x' }, createConnection() {} }));
err('header value', () => new ClientRequest({ headers: { x: undefined }, createConnection() {} }));
err('options getter', () => new ClientRequest({ createConnection() {}, get timeout() { print('timeout getter', frames()); return undefined; } }));
err('expect', () => {
  const r = quiet(new ClientRequest({ createConnection() {}, headers: { expect: '100-continue' } }));
  r.destroy();
  return r._header.length;
});
err('implicit', () => {
  const r = quiet(new ClientRequest({ createConnection() {} }));
  r._header = 'x';
  r._implicitHeader();
});
err('agent addRequest', () => new ClientRequest({
  agent: { addRequest() { print('addRequest', frames()); throw new Error('stop'); } },
}));
err('createConnection', () => quiet(new ClientRequest({
  createConnection(o, cb) { print('createConnection', frames()); cb(null, null); },
})).destroy());
{
  const r = quiet(new ClientRequest({ createConnection(o, cb) { throw new Error('thrown'); } }));
  r.on('error', (e) => print('createConnection error', e.message, frames()));
}
{
  const r = quiet(new ClientRequest({ createConnection() { return new net.Socket(); }, timeout: 5 }));
  r.once('socket', (s) => {
    print('socket listener', frames(4));
    r.on('timeout', () => print('timeout', frames(4)));
    s.emit('timeout');
    r.destroy();
  });
}

(async () => {
  let handler;
  const server = http.createServer((req, res) => handler(req, res));
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const { port } = server.address();
  const go = (opts, body, setup) => new Promise((resolve) => {
    const req = http.request({ host: '127.0.0.1', port, agent: false, ...opts });
    req.on('error', (e) => { print('error', e.message, frames()); });
    req.on('close', () => { print('close', frames()); resolve(req); });
    req.on('finish', () => print('finish', frames(2)));
    req.on('socket', () => print('socket', frames()));
    setup?.(req);
    req.end(body);
  });

  handler = (req, res) => res.end('ok');
  await go({ path: '/' }, undefined, (req) => {
    req.on('response', (res) => {
      print('response', frames(5));
      res.on('data', () => print('data', frames()));
      res.on('end', () => print('end', frames()));
    });
  });
  handler = (req, res) => { res.writeProcessing(); res.end('ok'); };
  await go({ path: '/' }, undefined, (req) => {
    req.on('information', () => print('information', frames()));
    req.on('response', (res) => res.resume());
  });
  handler = (req, res) => { res.statusCode = 100; res.end(); };
  handler = (req, res) => req.socket.destroy();
  await go({ path: '/' });
  handler = () => {};
  const t = await go({ path: '/' }, undefined, (req) => {
    req.on('socket', (s) => s.once('connect', () => setImmediate(() => {
      s.setTimeout = function (ms, cb) { print('socket setTimeout', ms, frames()); return net.Socket.prototype.setTimeout.call(this, ms, cb); };
      req.setTimeout(10);
      s.on('timeout', () => print('timeout listener', frames(1)));
      s.on('timeout', () => req.destroy());
    })));
  });
  const keepAgent = new http.Agent({ keepAlive: true });
  handler = (req, res) => res.end('ok');
  for (let i = 0; i < 2; i++) {
    await go({ path: '/', agent: keepAgent }, undefined, (req) => {
      req.on('response', (res) => { res.on('end', () => print('keepalive end', frames(4))); res.resume(); });
      req.on('socket', (s) => {
        if (i === 0) {
          const on = s.removeListener;
          s.removeListener = function (ev, fn) { if (ev === 'close') print('removeListener', ev, frames(4)); return on.call(this, ev, fn); };
        }
      });
    });
  }
  keepAgent.destroy();
  {
    const req = http.request({ host: '127.0.0.1', port, agent: false, headers: { Connection: 'Upgrade', Upgrade: 'x' } });
    server.once('upgrade', (rq, socket) => socket.end('HTTP/1.1 101 Switching Protocols\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n'));
    await new Promise((resolve) => {
      req.on('upgrade', (res, socket) => { print('upgrade', frames()); socket.destroy(); });
      req.on('close', () => { print('upgrade close', frames()); resolve(); });
      req.end();
    });
  }
  print('methods', (() => {
    const r = quiet(new ClientRequest({ createConnection() { return new net.Socket(); } }));
    r.destroy();
    const out = [];
    for (const f of [() => r.setNoDelay(true), () => r.setSocketKeepAlive(true, 1), () => r.setTimeout(1), () => r.clearTimeout()]) out.push(String(f() === undefined));
    return out.join(',');
  })());
  server.close();
  server.closeAllConnections();
  print('done');
})().catch((e) => print('failed', e.stack));
