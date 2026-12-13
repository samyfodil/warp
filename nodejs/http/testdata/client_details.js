// ClientRequest details: a request's keys and listeners when it has a signal, what _deferToConnect
// returns and the frames it calls the socket in, the stream onSocketNT waits on, the frames of
// 'prefinish' and of a destroyed request's 'error' and 'close', a socket 'error' with no error, the
// Host header of a port object and a symbol path.
const http = require('http');
const net = require('net');
const { PassThrough } = require('stream');
const { PerformanceObserver } = require('perf_hooks');
const { ClientRequest } = http;

process.noDeprecation = true;

const keep = (l) => l.includes('node:_http_') || l.includes('node:events');
const frames = (n = 4) => new Error().stack.split('\n').slice(1).map((l) => l.trim()).filter(keep).slice(0, n)
  .join(' | ');
const mk = (o, cb) => {
  const r = new ClientRequest(o, cb);
  r.on('error', () => {});
  return r;
};
const keys = (o) => Reflect.ownKeys(o).map(String).join(',');
const events = (o) => o.eventNames().map(String).join(',');

{
  const ac = new AbortController();
  ac.abort();
  const r = mk({ createConnection() {}, signal: ac.signal });
  print('aborted signal keys', keys(r));
  print('aborted signal events', events(r));
}
{
  const ac = new AbortController();
  const r = mk({ createConnection() {}, signal: ac.signal, timeout: 5 });
  print('signal keys', keys(r));
  print('signal events', events(r));
  r.destroy();
}
{
  const r = mk({ createConnection() {}, host: 'h.example', port: { valueOf() { return 8080; }, toString() { return '9090'; } } });
  print('port object', r.getHeader('host'));
  r.destroy();
}
for (const path of [Symbol('p'), Symbol('a b')]) {
  try {
    const r = mk({ createConnection() {}, path });
    print('symbol path', typeof r.path);
    r.destroy();
  } catch (e) {
    print('symbol path', e.name, e.code, e.message);
  }
}
{
  const headers = new Proxy({ a: '1' }, {
    ownKeys(t) {
      print('ownKeys', frames(1));
      return Reflect.ownKeys(t);
    },
  });
  mk({ createConnection() {}, headers }).destroy();
}
{
  const s = new net.Socket();
  Object.defineProperty(s, 'writable', { value: true, writable: true, configurable: true });
  s.setNoDelay = function (v) { print('setNoDelay', v, frames()); return this; };
  s.setKeepAlive = function (e, d) { print('setKeepAlive', e, d, frames()); return this; };
  const r = mk({ createConnection: () => s });
  print('defer before socket', r._deferToConnect('setNoDelay', [1]));
  r.once('socket', () => {
    print('defer now', r._deferToConnect('setNoDelay', { length: 1, 0: 2 }));
    print('setSocketKeepAlive', r.setSocketKeepAlive(true, 5));
    s.writable = false;
    print('defer later', r._deferToConnect('setNoDelay', [3]));
    s.emit('connect');
    s.writable = true;
    for (const [m, a] of [['setNoDelay', 1], ['bytesRead', []], ['_pendingData', []], [null, 1]]) {
      try {
        print('defer', m, r._deferToConnect(m, a));
      } catch (e) {
        print('defer', m, e.name, e.message);
      }
    }
    r.destroy();
  });
}
{
  const r = mk({ createConnection() {} });
  r.on('error', (e) => print('onSocket error', e.message, frames()));
  r.on('close', () => print('onSocket close', frames()));
  r.onSocket(null, new Error('boom'));
}
{
  const s = new net.Socket();
  const r = mk({ createConnection: () => s });
  r.once('socket', () => {
    try {
      s.emit('error');
      print('socket error undefined ok');
    } catch (e) {
      print('socket error undefined', e.name, e.message);
    }
    r.destroy();
  });
}
{
  const other = new PassThrough();
  const s = new net.Socket();
  s.destroy = function (e) {
    net.Socket.prototype.destroy.call(this, e);
    return other;
  };
  const r = mk({ createConnection: () => s });
  r.on('error', (e) => print('destroyed error', e.message, frames()));
  r.on('close', () => print('destroyed close', frames()));
  r.destroy();
  setTimeout(() => {
    print('other closes');
    other.destroy();
  }, 50);
}

setTimeout(async () => {
  const urls = [];
  const obs = new PerformanceObserver((list) => {
    for (const e of list.getEntries()) if (e.name === 'HttpClient') urls.push(e.detail.req.url);
  });
  obs.observe({ entryTypes: ['http'] });
  const server = http.createServer((req, res) => {
    print('server url', req.url);
    res.end('ok');
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const { port } = server.address();
  await new Promise((resolve) => {
    const path = { toString() { return '/ts'; }, valueOf() { return '/vo'; } };
    const req = http.request({ host: '127.0.0.1', port, agent: false, path });
    req.on('prefinish', () => print('prefinish', frames()));
    req.on('socket', (s) => {
      s.setTimeout = function (ms) {
        print('socket setTimeout', ms, s.connecting, frames(3));
        return net.Socket.prototype.setTimeout.apply(this, arguments);
      };
      req.setTimeout(1000);
    });
    req.on('response', (res) => {
      res.resume();
      res.on('end', resolve);
    });
    req.end();
  });
  await new Promise((resolve) => setTimeout(resolve, 20));
  obs.disconnect();
  print('perf urls', urls.join(','));
  server.close();
  print('done');
}, 100);
