// ClientRequest: the class and its prototype, the constructor's option checks and the fields it
// leaves, the request line and Host header, and the events of exchanges over loopback: responses,
// keep-alive reuse, 1xx, HEAD and 304, abort and destroy, timeouts, upgrade and CONNECT, errors.
const http = require('http');
const net = require('net');
const { ClientRequest, Agent } = http;

process.noDeprecation = true;

const mk = (...a) => {
  const r = new ClientRequest(...a);
  r.on('error', () => {});
  return r;
};
const sym = (o) => Object.getOwnPropertySymbols(o).map((s) => s.description).join(',');
const err = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message.split('\n')[0]);
  }
};

print('class', ClientRequest.name, ClientRequest.length, Object.getPrototypeOf(ClientRequest) === http.OutgoingMessage,
  Object.getPrototypeOf(ClientRequest.prototype) === http.OutgoingMessage.prototype);
print('prototype', Object.keys(ClientRequest.prototype).join(','));
for (const k of Object.keys(ClientRequest.prototype)) {
  const f = ClientRequest.prototype[k];
  print(' ', k, f.name, f.length, Object.getOwnPropertyDescriptor(ClientRequest.prototype, k).enumerable);
}

// construction errors
err('agent', () => mk({ agent: {} }));
err('path', () => mk({ path: '/a b' }));
err('protocol', () => mk({ protocol: 'https:' }));
err('method type', () => mk({ method: 1 }));
err('method token', () => mk({ method: 'GE T' }));
err('hostname', () => mk({ hostname: 1 }));
err('host', () => mk({ host: {} }));
err('maxHeaderSize', () => mk({ maxHeaderSize: -1 }));
err('insecureHTTPParser', () => mk({ insecureHTTPParser: 1 }));
err('joinDuplicateHeaders', () => mk({ joinDuplicateHeaders: 'x' }));
err('timeout', () => mk({ timeout: 'x' }));
err('url', () => mk('http://[bad'));
err('expect sent', () => {
  const r = mk({ createConnection() {}, headers: { expect: '100-continue' } });
  r.destroy();
  return r._header.split('\r\n').length;
});

function dummy(opts) {
  const r = mk({ createConnection() {}, ...opts });
  r.destroy();
  return r;
}

// the fields
{
  const r = dummy({ method: 'post', path: '/p?q=1' });
  print('keys', Object.keys(r).join(','));
  print('symbols', sym(r));
  print('fields', r.method, r.path, r.host, r.protocol, r.agent, r.aborted, r.res, r.parser, r.maxHeadersCount,
    r.reusedSocket, r._ended, r.useChunkedEncodingByDefault, r._last, r.shouldKeepAlive, r.timeout,
    r.maxHeaderSize, r.insecureHTTPParser, r.joinDuplicateHeaders, r.socketPath, r.upgradeOrConnect,
    r.timeoutCb, r._removedConnection, r._removedContLen, r._removedTE);
  const t = dummy({ timeout: 1500, socketPath: '/x', maxHeaderSize: 100, insecureHTTPParser: true,
    joinDuplicateHeaders: true, setDefaultHeaders: false });
  print('keys timeout', Object.keys(t).join(','));
  print('fields timeout', t.timeout, t.socketPath, t.maxHeaderSize, t.insecureHTTPParser, t.joinDuplicateHeaders,
    t._removedConnection, t._removedContLen, t._removedTE, t.getHeader('host'));
}

// request line and Host header
{
  const show = (label, o) => {
    const r = mk({ createConnection() {}, ...o });
    r.destroy();
    print(label, JSON.stringify(r.getHeader('host')), JSON.stringify(r.getHeader('authorization')),
      JSON.stringify(r.getHeaders()), r._header && r._header.split('\r\n')[0]);
  };
  show('plain', {});
  show('port', { host: 'example.com', port: 8080 });
  show('default port', { host: 'example.com', port: 80, defaultPort: 80 });
  show('ipv6', { host: '::1', port: 81 });
  show('ipv6 bracket', { host: '[::1]', port: 81 });
  show('hostname', { hostname: 'h.example', host: 'ignored' });
  show('no host header', { setHost: false });
  show('no default headers', { setDefaultHeaders: false, host: 'x' });
  show('auth', { auth: 'user:pass' });
  show('header host', { headers: { Host: 'custom' } });
  show('headers', { headers: { 'X-A': 'b', 'x-c': ['d', 'e'] }, host: 'x' });
  show('array headers', { headers: [['A', 'b'], ['C', 'd']], host: 'x' });
  show('expect', { headers: { Expect: '100-continue' }, host: 'x', method: 'POST', path: '/e' });
  show('unique', { uniqueHeaders: ['x-u'], headers: { 'x-u': ['1', '2'] }, host: 'x' });
}
{
  const r = mk('http://user:pw@example.com:81/a/b?c=d#e', { createConnection() {} });
  r.destroy();
  print('url string', r.method, r.path, r.host, JSON.stringify(r.getHeaders()));
  const u = mk(new URL('http://example.org/x'), { method: 'PUT', createConnection() {} });
  u.destroy();
  print('URL object', u.method, u.path, u.host, JSON.stringify(u.getHeaders()));
  let got;
  const f = mk({ createConnection() {} }, (res) => { got = res; });
  f.destroy();
  print('cb', f.listenerCount('response'), got);
  const g = mk({ createConnection() {}, method: 'DELETE' });
  g.destroy();
  print('chunked default', g.useChunkedEncodingByDefault, dummy({ method: 'PATCH' }).useChunkedEncodingByDefault);
}
{
  const keep = new Agent({ keepAlive: true });
  const inf = new Agent({ keepAlive: false, maxSockets: Infinity });
  const fin = new Agent({ keepAlive: false, maxSockets: 2 });
  for (const [label, a] of [['keepAlive', keep], ['infinite', inf], ['finite', fin]]) {
    const r = mk({ agent: a, createConnection() {} });
    r.destroy();
    print('agent', label, r._last, r.shouldKeepAlive, r.agent === a);
    a.destroy();
  }
  const r = mk({ agent: false, createConnection() {} });
  r.destroy();
  print('agent false', r.agent instanceof Agent, r.agent === http.globalAgent, r._last, r.shouldKeepAlive);
}

function listen(handler) {
  return new Promise((resolve) => {
    const s = http.createServer(handler);
    s.listen(0, '127.0.0.1', () => resolve(s));
  });
}
const arrived = new (require('events'))();
const arrive = (fn) => arrived.once('hang', () => setImmediate(fn));
const collect = (res) => new Promise((resolve) => {
  const chunks = [];
  res.on('data', (d) => chunks.push(d));
  res.on('end', () => resolve(Buffer.concat(chunks).toString()));
});
const request = (opts, body, extra) => new Promise((resolve) => {
  const events = [];
  const req = http.request(opts, async (res) => {
    events.push('response ' + res.statusCode);
    const text = await collect(res);
    events.push('end');
    resolve({ req, res, text, events });
  });
  for (const e of ['socket', 'finish', 'close', 'error', 'timeout', 'abort', 'continue', 'information', 'upgrade', 'connect']) {
    req.on(e, (a) => events.push(e + (e === 'error' ? ' ' + a.message : e === 'information' ? ' ' + a.statusCode : '')));
  }
  req.on('error', () => resolve({ req, events }));
  req.on('close', () => setImmediate(() => resolve({ req, events })));
  extra?.(req);
  req.end(body);
});

(async () => {
  const seen = [];
  const server = await listen((req, res) => {
    const chunks = [];
    req.on('data', (d) => chunks.push(d));
    req.on('end', () => {
      const body = Buffer.concat(chunks).toString();
      seen.push(req.method + ' ' + req.url);
      switch (req.url) {
        case '/hello':
          res.setHeader('X-S', 'v');
          res.end('hello ' + req.method + ' ' + body + ' ' + req.headers.connection);
          break;
        case '/head':
          res.setHeader('Content-Length', 5);
          res.end();
          break;
        case '/304':
          res.statusCode = 304;
          res.end();
          break;
        case '/info':
          res.writeProcessing();
          res.writeEarlyHints({ link: '</a.css>; rel=preload' });
          res.end('after info');
          break;
        case '/hang':
          arrived.emit('hang');
          break;
        case '/slow':
          res.write('part');
          break;
        case '/close':
          req.socket.destroy();
          break;
        case '/trailers':
          res.setHeader('Trailer', 'X-T');
          res.write('t');
          res.addTrailers({ 'X-T': '1' });
          res.end();
          break;
        default:
          res.statusCode = 404;
          res.end('none');
      }
    });
  });
  server.on('upgrade', (req, socket) => {
    socket.write('HTTP/1.1 101 Switching Protocols\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\nhead');
    socket.on('data', (d) => socket.write('echo ' + d));
    setTimeout(() => socket.destroy(), 100);
    socket.on('error', () => {});
  });
  server.on('connect', (req, socket) => {
    socket.write('HTTP/1.1 200 Connection Established\r\n\r\ntunnel');
    socket.on('data', (d) => socket.write('echo ' + d));
    setTimeout(() => socket.destroy(), 100);
    socket.on('error', () => {});
  });
  server.on('checkContinue', (req, res) => {
    res.writeContinue();
    req.on('data', () => {});
    req.on('end', () => res.end('continued'));
  });
  const { port } = server.address();
  const base = { host: '127.0.0.1', port };

  let r = await request({ ...base, path: '/hello', agent: false });
  print('GET', r.events.join('|'), JSON.stringify(r.text), r.res.headers['x-s'], r.req.res === r.res, r.res.req === r.req,
    r.req.reusedSocket, r.req.destroyed, r.req.finished, r.req.socket === r.res.socket, r.req._ended);
  print('GET keys', Object.keys(r.req).join(','));

  r = await request({ ...base, path: '/hello', method: 'POST', agent: false }, 'body');
  print('POST', r.events.join('|'), JSON.stringify(r.text));

  r = await request({ ...base, path: '/head', method: 'HEAD', agent: false });
  print('HEAD', r.events.join('|'), JSON.stringify(r.text), r.res.complete);

  r = await request({ ...base, path: '/304', agent: false });
  print('304', r.events.join('|'), r.res.complete);

  r = await request({ ...base, path: '/info', agent: false });
  print('info', r.events.join('|'), JSON.stringify(r.text));

  r = await request({ ...base, path: '/trailers', agent: false });
  print('trailers', r.events.join('|'), JSON.stringify(r.res.trailers));

  r = await request({ ...base, path: '/continue', method: 'POST', agent: false, headers: { Expect: '100-continue' } }, 'x');
  print('continue', r.events.join('|'), JSON.stringify(r.text));

  r = await request({ ...base, path: '/missing', agent: false });
  print('404', r.events.join('|'), JSON.stringify(r.text));

  // no response listener: the body is dumped
  await new Promise((resolve) => {
    const req = http.get({ ...base, path: '/hello', agent: false }, () => {});
    req.on('close', () => { print('no reader closed', req.res.complete, req.res._dumped); resolve(); });
  });

  // keep-alive agent: the socket is reused
  {
    const agent = new Agent({ keepAlive: true, maxSockets: 1 });
    const ids = [];
    const out = [];
    for (let i = 0; i < 3; i++) {
      const r = await request({ ...base, path: '/hello', agent });
      ids.push(r.req.socket);
      out.push(r.req.reusedSocket + ':' + r.req.shouldKeepAlive + ':' + r.events.join('|'));
    }
    print('keepalive', out.join(' / '));
    print('same socket', ids[0] === ids[1], ids[1] === ids[2], Object.keys(agent.freeSockets).length);
    await new Promise((resolve) => setImmediate(resolve));
    agent.destroy();
  }
  {
    const agent = new Agent({ keepAlive: true, maxSockets: 1 });
    const a = request({ ...base, path: '/hello', agent });
    const b = request({ ...base, path: '/hello', agent, method: 'POST' }, 'second');
    const [x, y] = await Promise.all([a, b]);
    print('queued', x.text, '|', y.text, x.req.socket === y.req.socket);
    agent.destroy();
  }

  // abort and destroy
  r = await request({ ...base, path: '/hang', agent: false }, undefined, (req) => {
    arrive(() => req.abort());
  });
  print('abort', r.events.join('|'), r.req.aborted, r.req.destroyed);
  r = await request({ ...base, path: '/hang', agent: false }, undefined, (req) => {
    arrive(() => print('destroy returns req', req.destroy(new Error('boom')) === req));
  });
  print('destroy', r.events.join('|'));
  r = await request({ ...base, path: '/hang', agent: false }, undefined, (req) => {
    arrive(() => { req.destroy(); print('destroy twice', req.destroy() === req); });
  });
  print('destroy plain', r.events.join('|'));
  {
    const req = http.get({ path: '/hang', createConnection: () => new net.Socket() });
    req.on('error', () => {});
    req.destroy();
    await new Promise((resolve) => req.on('close', resolve));
    print('destroy before socket', req.destroyed, req.socket);
  }
  {
    const ac = new AbortController();
    r = await request({ ...base, path: '/hang', agent: false, signal: ac.signal }, undefined, (req) => {
      arrive(() => ac.abort());
    });
    print('signal', r.events.join('|'));
  }
  r = await request({ ...base, path: '/close', agent: false });
  print('hang up', r.events.join('|'));
  r = await request({ ...base, path: '/slow', agent: false }, undefined, (req) => {
    req.on('response', (res) => { res.on('data', () => setImmediate(() => res.socket.destroy())); res.on('aborted', () => print('res aborted')); res.on('error', (e) => print('res error', e.message, e.code)); });
  });
  print('response cut', r.events.join('|'));

  // timeouts
  r = await request({ ...base, path: '/hang', agent: false, timeout: 30 }, undefined, (req) => {
    req.on('timeout', () => { print('timeout fired', req.timeout); req.destroy(); });
  });
  print('timeout option', r.events.join('|'));
  r = await request({ ...base, path: '/hang', agent: false }, undefined, (req) => {
    print('setTimeout returns', req.setTimeout(30, () => { print('setTimeout cb'); req.destroy(); }) === req);
  });
  print('setTimeout', r.events.join('|'));
  {
    const req = http.get({ ...base, path: '/hello', agent: false }, (res) => res.resume());
    req.setTimeout(5000);
    req.setTimeout(0);
    req.clearTimeout();
    await new Promise((resolve) => req.on('close', resolve));
    print('timeout cleared', req.listenerCount('timeout'));
  }
  r = await request({ ...base, path: '/hello', agent: false }, undefined, (req) => {
    req.on('socket', (s) => {
      print('socket timeout events', typeof s.timeout);
    });
    req.setNoDelay(true);
    req.setSocketKeepAlive(true, 1000);
    req.setTimeout(1000);
  });
  print('socket options', r.events.join('|'));
  {
    const done = request({ ...base, path: '/hello', agent: false });
    const req = (await done).req;
    print('setTimeout after end', req.setTimeout(10) === req);
  }

  // upgrade and CONNECT
  await new Promise((resolve) => {
    const req = http.request({ ...base, headers: { Connection: 'Upgrade', Upgrade: 'x' }, agent: false });
    req.on('upgrade', (res, socket, head) => {
      print('upgrade', res.statusCode, head.toString(), req.upgradeOrConnect, req.res === res);
      socket.on('data', (d) => { print('upgrade data', d.toString()); socket.destroy(); });
      socket.write('ping');
    });
    req.on('close', () => { print('upgrade close', req.destroyed); resolve(); });
    req.end();
  });
  await new Promise((resolve) => {
    const req = http.request({ ...base, method: 'CONNECT', path: 'a:1', agent: false });
    req.on('connect', (res, socket, head) => {
      print('connect', res.statusCode, head.toString(), req.upgradeOrConnect);
      socket.on('data', (d) => { print('connect data', d.toString()); socket.destroy(); });
      socket.write('hello');
    });
    req.on('close', resolve);
    req.end();
  });
  await new Promise((resolve) => {
    const req = http.request({ ...base, headers: { Connection: 'Upgrade', Upgrade: 'x' }, agent: false });
    req.on('response', () => print('unexpected response'));
    req.on('close', () => { print('upgrade unhandled closes', req.destroyed); resolve(); });
    req.on('error', (e) => print('upgrade unhandled error', e.message));
    req.end();
    server.removeAllListeners('upgrade');
    server.on('upgrade', (rq, socket) => {
      socket.write('HTTP/1.1 101 Switching Protocols\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n');
      setTimeout(() => socket.destroy(), 100);
    });
  });

  // createConnection and errors
  r = await request({ path: '/hello', agent: null, createConnection: () => net.connect(port, '127.0.0.1') });
  print('createConnection', r.events.join('|'), JSON.stringify(r.text));
  r = await request({ path: '/hello', createConnection: (o, cb) => { setImmediate(() => cb(null, net.connect(port, '127.0.0.1'))); } });
  print('createConnection cb', r.events.join('|'));
  r = await request({ path: '/hello', createConnection: (o, cb) => { cb(new Error('no conn')); } });
  print('createConnection error', r.events.join('|'));
  r = await request({ path: '/hello', createConnection: () => { throw new Error('thrown'); } });
  print('createConnection throws', r.events.join('|'));
  r = await request({ host: '127.0.0.1', port: 1, path: '/', agent: false });
  print('refused', r.events.join('|'));
  r = await request({ ...base, path: '/hello', agent: false, socketPath: '/nonexistent/sock' });
  print('socketPath', r.events.join('|'));

  // a response the parser rejects
  {
    const bad = net.createServer((s) => { s.on('data', () => { s.end('garbage\r\n\r\n'); setTimeout(() => s.destroy(), 20); }); s.on('error', () => {}); });
    await new Promise((resolve) => bad.listen(0, '127.0.0.1', resolve));
    r = await request({ host: '127.0.0.1', port: bad.address().port, path: '/', agent: false });
    print('bad response', r.events.join('|'));
    bad.close();
  }
  // a second response on one connection
  {
    const dbl = net.createServer((s) => {
      s.on('data', () => { s.write('HTTP/1.1 200 OK\r\nContent-Length: 1\r\n\r\nxHTTP/1.1 200 OK\r\nContent-Length: 1\r\n\r\ny'); setTimeout(() => s.destroy(), 20); });
      s.on('error', () => {});
    });
    await new Promise((resolve) => dbl.listen(0, '127.0.0.1', resolve));
    r = await request({ host: '127.0.0.1', port: dbl.address().port, path: '/', agent: false });
    print('double response', r.events.join('|'), JSON.stringify(r.text));
    dbl.close();
  }

  // the server's request ledger
  print('server saw', seen.length, seen.slice(0, 4).join(','));
  server.close();
  server.closeAllConnections();
  http.globalAgent.destroy();
  print('done');
})().catch((e) => print('failed', e.stack));
