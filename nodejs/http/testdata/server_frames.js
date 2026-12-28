// _http_server's frames, as node's stack traces show them: the errors the server's constructor and
// ServerResponse's methods throw, and the frames around what they call: listeners of the server's
// events, a response's and a socket's.
const http = require('http');
const net = require('net');
const EE = require('events');
const srv = require('_http_server');

process.noDeprecation = true;

const keep = (l) => l.includes('node:_http_') || l.includes('node:events') || l.includes('node:internal/assert');
const frames = () => new Error().stack.split('\n').slice(1).map((l) => l.trim()).filter(keep).join(' | ');
const stack = (e) => e.stack.split('\n').slice(1).map((l) => l.trim()).map((l) => keep(l) ? l : 'user')
  .slice(0, 4).join(' | ');
const err = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message.split('\n')[0], '|', stack(e));
  }
};

print('exports', Object.keys(srv).join(','));
print('Server', http.Server.name, http.Server.length, Object.getOwnPropertyNames(http.Server.prototype).join(','));
print('ServerResponse', http.ServerResponse.name, http.ServerResponse.length,
  Object.getOwnPropertyNames(http.ServerResponse.prototype).join(','));
for (const k of ['close', 'closeAllConnections', 'closeIdleConnections', 'setTimeout']) {
  print(k, JSON.stringify(http.Server.prototype[k].name), http.Server.prototype[k].length);
}
for (const k of ['_finish', 'assignSocket', 'detachSocket', 'writeContinue', 'writeProcessing', 'writeEarlyHints',
  '_implicitHeader', 'writeHead', 'writeHeader']) {
  print(k, JSON.stringify(http.ServerResponse.prototype[k].name), http.ServerResponse.prototype[k].length);
}
print('proto', http.ServerResponse.prototype.statusCode, http.ServerResponse.prototype.statusMessage,
  Object.getPrototypeOf(http.ServerResponse) === http.OutgoingMessage, Object.getPrototypeOf(http.Server) === net.Server);
print('status codes', Object.keys(http.STATUS_CODES).length, http.STATUS_CODES[418], http.STATUS_CODES[509]);
print('dispose', typeof http.Server.prototype[Symbol.asyncDispose], http.Server.prototype[Symbol.asyncDispose].name);

for (const [label, o] of [['maxHeaderSize', { maxHeaderSize: -1 }], ['insecure', { insecureHTTPParser: 1 }],
  ['requestTimeout', { requestTimeout: -1 }], ['headersTimeout', { headersTimeout: -1 }],
  ['range', { headersTimeout: 10, requestTimeout: 5 }], ['keepAlive', { keepAliveTimeout: -1 }],
  ['interval', { connectionsCheckingInterval: -1 }], ['host', { requireHostHeader: 1 }],
  ['join', { joinDuplicateHeaders: 1 }], ['reject', { rejectNonStandardBodyWrites: 1 }], ['options', 5]]) {
  err('server ' + label, () => new http.Server(o));
}
const plain = new http.Server();
print('server own', Object.getOwnPropertyNames(plain).join(','));
print('server options', plain.requestTimeout, plain.headersTimeout, plain.keepAliveTimeout,
  plain.connectionsCheckingInterval, plain.requireHostHeader, plain.rejectNonStandardBodyWrites, plain.timeout,
  plain.maxHeadersCount, plain.maxRequestsPerSocket, plain.httpAllowHalfOpen, plain.maxHeaderSize,
  plain.insecureHTTPParser, plain.joinDuplicateHeaders);
print('server symbols', Object.getOwnPropertySymbols(plain).map(String).join(','));
print('createServer', http.createServer() instanceof http.Server, http.Server() instanceof http.Server);
print('setTimeout', plain.setTimeout(5) === plain, plain.timeout, plain.listenerCount('timeout'));
plain.setTimeout(6, () => {});
print('setTimeout cb', plain.timeout, plain.listenerCount('timeout'));
print('close', plain.close() === plain);
print('closeAll', plain.closeAllConnections(), plain.closeIdleConnections());

const fakeReq = (o) => ({ method: 'GET', httpVersionMajor: 1, httpVersionMinor: 1, headers: {}, ...o });
const sr = new http.ServerResponse(fakeReq());
print('response own', Object.getOwnPropertyNames(sr).join(','));
print('response symbols', Object.getOwnPropertySymbols(sr).map(String).join(','));
print('response fields', sr.sendDate, sr._sent100, sr._expect_continue, sr._hasBody, sr.statusCode, sr.statusMessage,
  sr.shouldKeepAlive, sr.useChunkedEncodingByDefault);
const head = new http.ServerResponse(fakeReq({ method: 'HEAD' }));
print('HEAD', head._hasBody);
const old = new http.ServerResponse(fakeReq({ httpVersionMinor: 0, headers: { te: 'chunked' } }));
print('1.0', old.useChunkedEncodingByDefault, old.shouldKeepAlive);
const old2 = new http.ServerResponse(fakeReq({ httpVersionMajor: 0, httpVersionMinor: 9 }));
print('0.9', old2.useChunkedEncodingByDefault, old2.shouldKeepAlive);
err('no req', () => new http.ServerResponse());
err('call', () => { const o = {}; http.ServerResponse.call(o, fakeReq()); return Object.keys(o).length; });

const w = new http.ServerResponse(fakeReq());
err('writeHead code', () => w.writeHead(99));
err('writeHead code str', () => w.writeHead('abc'));
err('writeHead big', () => w.writeHead(1000));
err('writeHead char', () => w.writeHead(200, 'a\nb'));
err('implicit', () => new http.OutgoingMessage()._implicitHeader());
w.setHeader('X-A', '1');
err('writeHead odd', () => w.writeHead(200, ['a']));
err('writeHead args', () => w.writeHead(200, 'OK', ['a', 'b', 'c']));
err('writeHead ok', () => {
  w.writeHead(201, { 'X-B': '2' });
  return w.statusCode + ' ' + w.statusMessage + ' ' + JSON.stringify(w.getHeaders());
});
const w2 = new http.ServerResponse(fakeReq());
err('writeHead array', () => {
  w2.setHeader('x-c', '1');
  w2.writeHead(202, 'Custom', ['x-c', '3', 'x-d', '4']);
  return w2.statusMessage + ' ' + w2._header.replace(/\r\n/g, '|').replace(/Date: [^|]*/, 'Date: D');
});
const w3 = new http.ServerResponse(fakeReq());
err('writeHead status only', () => {
  w3.writeHead(404);
  return w3.statusMessage + ' ' + w3._header.replace(/\r\n/g, '|').replace(/Date: [^|]*/, 'Date: D');
});
for (const code of [100, 102, 204, 304, 199]) {
  const x = new http.ServerResponse(fakeReq());
  x.writeHead(code, 'x');
  print('hasBody', code, x._hasBody);
}
const w4 = new http.ServerResponse(fakeReq());
w4._expect_continue = true;
w4.writeHead(200);
print('expect', w4.shouldKeepAlive);
err('writeHead weird', () => {
  const x = new http.ServerResponse(fakeReq());
  x.statusMessage = 5;
  x.writeHead(200);
  return x._header.split('\r\n')[0];
});
err('writeEarlyHints object', () => w.writeEarlyHints());
err('writeEarlyHints link', () => new http.ServerResponse(fakeReq()).writeEarlyHints({ link: 5 }));
err('writeEarlyHints none', () => new http.ServerResponse(fakeReq()).writeEarlyHints({ a: 1 }));
err('writeEarlyHints empty', () => new http.ServerResponse(fakeReq()).writeEarlyHints({ link: [] }));
err('assign no socket', () => w.assignSocket());
err('detach no socket', () => w.detachSocket({ _httpMessage: null }));

class Req extends http.IncomingMessage {}
const server = http.createServer({ IncomingMessage: Req, requestTimeout: 0, keepAliveTimeout: 0 });
let handler;
server.on('request', (req, res) => handler(req, res));
server.on('clientError', (e, socket) => { print('clientError', e.code, frames()); socket.destroy(); });
server.on('connection', (socket) => print('connection', frames()));
server.on('dropRequest', (req, socket) => print('dropRequest', frames()));
server.on('checkContinue', (req, res) => { print('checkContinue', frames()); res.writeContinue(); res.end('c'); });
server.on('checkExpectation', (req, res) => { print('checkExpectation', frames()); res.writeHead(417); res.end(); });
server.on('upgrade', (req, socket, headBuf) => { print('upgrade', String(headBuf), frames()); socket.end(); });
server.on('connect', (req, socket, headBuf) => { print('connect', String(headBuf), frames()); socket.end(); });
server.on('close', () => print('server close', frames()));

const exchange = (port, text, opts = {}) => new Promise((resolve) => {
  const s = net.connect(port, () => { s.write(text); if (opts.end) s.end(); });
  let got = '';
  s.on('data', (d) => { got += d; if (opts.after && got.includes(opts.after)) s.end(); });
  s.on('close', () => resolve(got));
  if (opts.timeout) setTimeout(() => s.destroy(), opts.timeout);
});
const clean = (s) => s.replace(/Date: [^\r]*/g, 'Date: D').replace(/\r\n/g, '|');

server.listen(0, async () => {
  const port = server.address().port;
  print('listening', server.listenerCount('listening'));

  handler = (req, res) => {
    print('request', frames());
    res.on('socket', (s) => print('res socket event', frames()));
    res.on('finish', () => print('finish', frames()));
    res.on('close', () => print('res close', frames()));
    err('assign twice', () => res.assignSocket(res.socket));
    res.setTimeout(1000, () => {});
    res.writeProcessing(() => print('processing cb', frames()));
    res.writeEarlyHints({ link: '</a.css>; rel=preload', 'x-a': 1 }, () => print('hints cb', frames()));
    res.writeContinue(() => print('continue cb', frames()));
    res.writeHead(200, { 'X-One': '1' });
    err('writeHead twice', () => res.writeHead(200));
    res.end('ok');
  };
  print('plain', clean(await exchange(port, 'GET / HTTP/1.1\r\nHost: h\r\nConnection: close\r\n\r\n')));

  handler = (req, res) => { res.end('x'); };
  print('no host', clean(await exchange(port, 'GET / HTTP/1.1\r\n\r\n')));
  print('http10', clean(await exchange(port, 'GET / HTTP/1.0\r\n\r\n')));
  print('expect', clean(await exchange(port, 'POST / HTTP/1.1\r\nHost: h\r\nExpect: 100-continue\r\nContent-Length: 0\r\nConnection: close\r\n\r\n')));
  print('expectation', clean(await exchange(port, 'POST / HTTP/1.1\r\nHost: h\r\nExpect: nope\r\nContent-Length: 0\r\nConnection: close\r\n\r\n')));

  server.removeAllListeners('checkContinue');
  server.removeAllListeners('checkExpectation');
  print('expect auto', clean(await exchange(port, 'POST / HTTP/1.1\r\nHost: h\r\nExpect: 100-continue\r\nContent-Length: 0\r\nConnection: close\r\n\r\n')));
  print('expectation auto', clean(await exchange(port, 'POST / HTTP/1.1\r\nHost: h\r\nExpect: nope\r\nContent-Length: 0\r\nConnection: close\r\n\r\n')));

  print('upgrade', clean(await exchange(port, 'GET / HTTP/1.1\r\nHost: h\r\nConnection: Upgrade\r\nUpgrade: x\r\n\r\nbody')));
  print('connect', clean(await exchange(port, 'CONNECT h:1 HTTP/1.1\r\nHost: h\r\n\r\nbody')));
  server.removeAllListeners('connect');
  print('connect none', clean(await exchange(port, 'CONNECT h:1 HTTP/1.1\r\nHost: h\r\n\r\n')));
  server.removeAllListeners('upgrade');
  print('upgrade none', clean(await exchange(port, 'GET / HTTP/1.1\r\nHost: h\r\nConnection: Upgrade\r\nUpgrade: x\r\n\r\n', { end: true })));
  print('PRI', clean(await exchange(port, 'PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n')));
  print('bad', clean(await exchange(port, 'BAD\r\n\r\n')));
  print('too large', clean(await exchange(port, 'GET / HTTP/1.1\r\nHost: h\r\nX: ' + 'a'.repeat(20000) + '\r\n\r\n')));

  server.maxRequestsPerSocket = 1;
  handler = (req, res) => { print('limit', res.maxRequestsOnConnectionReached); res.end('x'); };
  print('limit', clean(await exchange(port, 'GET / HTTP/1.1\r\nHost: h\r\n\r\nGET / HTTP/1.1\r\nHost: h\r\n\r\n', { after: '503' })));
  server.maxRequestsPerSocket = 0;

  server.timeout = 50;
  server.on('timeout', (s) => print('server timeout', frames()));
  handler = (req, res) => { res.on('timeout', () => print('res timeout', frames())); };
  print('timeout', clean(await exchange(port, 'GET / HTTP/1.1\r\nHost: h\r\n\r\n', { timeout: 200 })));
  server.removeAllListeners('timeout');
  print('timeout destroy', clean(await exchange(port, 'GET / HTTP/1.1\r\nHost: h\r\n\r\n', { timeout: 300 })));
  server.timeout = 0;

  // The late end comes once the abort was seen, not on a timer: a loop held up past the timer
  // (a loaded machine) would end the response before the poll phase sees the close, in node too.
  await new Promise((resolve) => {
    handler = (req, res) => {
      res.on('close', () => print('abort close', frames()));
      req.on('aborted', () => print('aborted', frames()));
      req.on('close', () => { print('req close', frames()); res.end('late'); resolve(); });
    };
    const s = net.connect(port, () => { s.write('GET / HTTP/1.1\r\nHost: h\r\n\r\n'); setTimeout(() => s.destroy(), 20); });
  });

  handler = (req, res) => {
    req.on('end', () => print('pipelined end', frames()));
    res.end(req.url);
  };
  print('pipelined', clean(await exchange(port, 'GET /1 HTTP/1.1\r\nHost: h\r\n\r\nGET /2 HTTP/1.1\r\nHost: h\r\nConnection: close\r\n\r\n')));

  server.keepAliveTimeout = 30;
  handler = (req, res) => res.end('k');
  print('keepalive', clean(await exchange(port, 'GET / HTTP/1.1\r\nHost: h\r\n\r\n', { timeout: 300 })));

  handler = (req, res) => { req.resume(); res.end('x'); };
  server.requestTimeout = 100;
  server.headersTimeout = 50;
  server.connectionsCheckingInterval = 10;
  server.emit('listening');
  print('slow headers', clean(await exchange(port, 'GET / HTTP/1.1\r\nHost: h\r\n', { timeout: 400 })));

  const rej = new http.Server();
  const fakeRes = (o) => ({ headersSent: false, writableEnded: false, getHeaderNames: () => ['a', 'b'],
    removeHeader: (n) => print('rej remove', n, frames()), end: (m) => print('rej end', m, frames()),
    destroy: () => print('rej destroy', frames()), ...o });
  rej[EE.captureRejectionSymbol](new Error('e'), 'request', {}, fakeRes());
  rej[EE.captureRejectionSymbol](new Error('e'), 'request', {}, fakeRes({ headersSent: true }));
  rej[EE.captureRejectionSymbol](new Error('e'), 'request', {}, fakeRes({ writableEnded: true }));
  print('rej other', typeof rej[EE.captureRejectionSymbol], rej[EE.captureRejectionSymbol].name,
    rej[EE.captureRejectionSymbol].length);

  const extra = new http.Server({ highWaterMark: 1 });
  extra.close();
  extra.listen(0, () => {
    extra.on('close', () => print('extra close'));
    extra.close();
  });

  server.close();
  print('closed', server.listening);
  await server[Symbol.asyncDispose]().then(() => print('dispose ok'), (e) => print('dispose err', e.code));
});
