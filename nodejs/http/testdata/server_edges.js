// _http_server's edges: the frames of the socket methods a connection overrides and of the calls a
// response's pending data and its 'finish' make, node's comparisons and string conversions, the order
// node reads in, and the fields of the responses a server makes.
const http = require('http');
const net = require('net');
const EE = require('events');
const dc = require('diagnostics_channel');
const { PerformanceObserver } = require('perf_hooks');

process.noDeprecation = true;

const own = (l) => l.includes('node:_http_server');
const frames = () => new Error().stack.split('\n').slice(1).map((l) => l.trim()).filter(own).join(' | ');
const stack = (e) => e.stack.split('\n').slice(1).map((l) => l.trim()).filter(own).join(' | ');
const err = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message.split('\n')[0], '|', stack(e));
  }
};
const fakeReq = (o) => ({ method: 'GET', httpVersionMajor: 1, httpVersionMinor: 1, headers: {}, ...o });
const keys = (o) => Object.keys(o).join(',') + ' ' + Object.getOwnPropertySymbols(o).map(String).join(',');

const sm = new http.ServerResponse(fakeReq());
sm.statusMessage = { toString() { return 'T'; }, valueOf() { return 'V'; } };
sm.writeHead(200);
print('status line', sm._header.split('\r\n')[0]);
err('writeHead symbol', () => new http.ServerResponse(fakeReq()).writeHead(Symbol('s')));
err('writeHead valueOf', () => new http.ServerResponse(fakeReq())
  .writeHead({ valueOf() { print('valueOf', frames()); return 201; } }).statusCode);

const grow = new http.ServerResponse(fakeReq());
grow.setHeader('x-a', '1');
const growing = ['x-b', '2'];
grow.removeHeader = function removeHeader(k) {
  if (growing.length < 4) growing.push('x-c', '3');
  return http.ServerResponse.prototype.removeHeader.call(this, k);
};
grow.writeHead(200, growing);
print('grow', grow.getHeaderNames().join(','), JSON.stringify(growing));

let reads = 0;
new http.ServerResponse(fakeReq()).writeEarlyHints({ get link() { reads++; return '</a>; rel=preload'; } });
print('link reads', reads);

err('Server call', () => http.Server(5));
err('Server call this', () => http.Server.call({}, 5));
function Legacy(options) { http.Server.call(this, options); }
Object.setPrototypeOf(Legacy.prototype, http.Server.prototype);
err('Server legacy', () => new Legacy(5));
err('Server legacy store', () => new Legacy({ maxHeaderSize: -1 }));
const legacy = new Legacy();
print('legacy', legacy instanceof http.Server, legacy.listenerCount('connection'), legacy.requestTimeout);
const opts = { get highWaterMark() { print('options read', frames()); return 1; } };
new http.ServerResponse(fakeReq(), opts);
http.ServerResponse.call(Object.create(http.ServerResponse.prototype), fakeReq(), opts);

const exchange = (port, text) => new Promise((resolve) => {
  const s = net.connect(port, () => s.write(text));
  let got = '';
  s.on('data', (d) => { got += d; });
  s.on('close', () => resolve(got));
});
const clean = (s) => s.replace(/Date: [^\r]*/g, 'Date: D').replace(/\r\n/g, '|');
const listen = (server) => new Promise((resolve) => server.listen(0, () => resolve(server.address().port)));

(async () => {
  const server = http.createServer();
  let handler;
  server.on('request', (req, res) => handler(req, res));
  const port = await listen(server);
  const get = 'GET / HTTP/1.1\r\nHost: h\r\nConnection: close\r\n\r\n';

  handler = (req, res) => {
    print('born keys', keys(res));
    res.end('x');
  };
  print('born', clean(await exchange(port, get)));

  handler = (req, res) => {
    const s = req.socket;
    for (const [m, ev] of [['on', 'data'], ['addListener', 'x'], ['prependListener', 'x']]) {
      try {
        s[m](ev, 5);
      } catch (e) {
        print(m, 'bad', e.code, '|', stack(e));
      }
    }
    err('setEncoding', () => s.setEncoding('utf8'));
    s.on('removeListener', (ev) => { if (ev === 'pause') print('unconsume', frames()); });
    s.on('data', () => {});
    res.end('x');
  };
  print('socket methods', clean(await exchange(port, get)));

  handler = (req, res) => {
    const s = req.socket;
    s._paused = true;
    s.resume = function resume() {
      print('pending resume', frames());
      delete s.resume;
      return s.resume();
    };
    res._onPendingData(0);
    req.on('newListener', (ev, fn) => { if (ev === 'end') print('clear', fn.name, frames()); });
    res.end('x');
  };
  print('pending', clean(await exchange(port, get)));

  handler = (req, res) => {
    let reads = 0;
    res.setHeader('x-a', '1');
    res.getHeaderNames = () => ({ 0: 'x-a', get length() { reads++; return '1'; } });
    server[EE.captureRejectionSymbol](new Error('r'), 'request', req, res);
    print('rejection reads', reads, res.statusCode, res.hasHeader('x-a'));
  };
  print('rejection', clean(await exchange(port, get)));

  const created = (m) => print('created', keys(m.response));
  dc.subscribe('http.server.response.created', created);
  handler = (req, res) => {
    print('created handler', keys(res));
    res.end('x');
  };
  print('channel', clean(await exchange(port, get)));
  dc.unsubscribe('http.server.response.created', created);

  const entries = [];
  const obs = new PerformanceObserver((list) => {
    for (const e of list.getEntries()) {
      entries.push([e.name, e.entryType, e.detail.req.method, e.detail.req.url, e.detail.res.statusCode,
        e.detail.res.statusMessage, Object.keys(e.detail.res.headers)].join(' '));
    }
  });
  obs.observe({ entryTypes: ['http'] });
  handler = (req, res) => {
    print('observed', keys(res));
    res.setHeader('x-a', '1');
    res.end('x');
  };
  print('observer', clean(await exchange(port, 'GET /o HTTP/1.1\r\nHost: h\r\nConnection: close\r\n\r\n')));
  await new Promise((resolve) => setTimeout(resolve, 50));
  obs.disconnect();
  print('entries', entries.join(' ; '));

  class Sub extends http.ServerResponse {
    constructor(req, options) {
      super(req, options);
      print('sub constructed', options.highWaterMark > 0, options.rejectNonStandardBodyWrites);
      sub.keepAliveTimeout = 1234;
      sub.maxRequestsPerSocket = 7;
    }
  }
  const sub = http.createServer({ ServerResponse: Sub }, (req, res) => {
    print('sub fields', res instanceof Sub, res._keepAliveTimeout, res._maxRequestsPerSocket, keys(res));
    res.end('s');
  });
  const subPort = await listen(sub);
  print('sub', clean(await exchange(subPort, get)));
  sub.close();

  const coerce = http.createServer((req, res) => { print('coerce request', req.method); res.end('r'); });
  coerce.listenerCount = function listenerCount(ev) {
    const n = EE.prototype.listenerCount.call(this, ev);
    return ['upgrade', 'connect', 'checkContinue', 'checkExpectation'].includes(ev) ? String(n) : n;
  };
  coerce.on('checkContinue', (req, res) => { print('coerce checkContinue'); res.end('c'); });
  coerce.on('checkExpectation', (req, res) => { print('coerce checkExpectation'); res.end('e'); });
  coerce.on('upgrade', (req, socket) => { print('coerce upgrade'); socket.end(); });
  coerce.on('connect', (req, socket) => { print('coerce connect'); socket.end(); });
  const cPort = await listen(coerce);
  print('coerce continue', clean(await exchange(cPort,
    'POST / HTTP/1.1\r\nHost: h\r\nExpect: 100-continue\r\nContent-Length: 0\r\nConnection: close\r\n\r\n')));
  print('coerce expectation', clean(await exchange(cPort,
    'POST / HTTP/1.1\r\nHost: h\r\nExpect: nope\r\nContent-Length: 0\r\nConnection: close\r\n\r\n')));
  print('coerce upgrade', clean(await exchange(cPort,
    'GET / HTTP/1.1\r\nHost: h\r\nConnection: Upgrade\r\nUpgrade: x\r\n\r\n')));
  print('coerce connect', clean(await exchange(cPort, 'CONNECT h:1 HTTP/1.1\r\nHost: h\r\n\r\n')));
  coerce.close();

  server.on('clientError', (e, socket) => {
    const ls = socket.listeners('error');
    print('clientError listeners', ls.map((f) => f.name).join(','), ls.map((f) => typeof f.prototype).join(','));
    socket.destroy();
  });
  print('bad', clean(await exchange(port, 'BAD\r\n\r\n')));
  server.close();
})();
