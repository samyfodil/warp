// IncomingMessage on a server: the prototype's surface, a request's own properties, the header views
// (headers, headersDistinct, rawHeaders, the trailers') with node's joining rules, the limits
// (maxHeadersCount, joinDuplicateHeaders), the body as a stream, an unread body dumped, and an aborted
// request's events. Requests are written raw, so their bytes are exactly these.
const http = require('http');
const net = require('net');
const { Readable } = require('stream');

const P = http.IncomingMessage.prototype;
for (const k of Reflect.ownKeys(P)) {
  const d = Object.getOwnPropertyDescriptor(P, k);
  const f = d.value ?? d.get;
  print(String(k), typeof d.value === 'function' ? 'fn' : d.get ? 'get' : typeof d.value,
    JSON.stringify(f?.name), f?.length, d.enumerable, d.configurable, d.writable, d.set ? 'set' : '');
}
print('ctor', http.IncomingMessage.name, http.IncomingMessage.length,
  Object.getPrototypeOf(P) === Readable.prototype, Object.getPrototypeOf(http.IncomingMessage) === Readable,
  Object.getOwnPropertyNames(http.IncomingMessage).join(','));

const val = (v) => (v === null || typeof v !== 'object' && typeof v !== 'function') ? String(v) :
  Array.isArray(v) ? JSON.stringify(v) : typeof v;
const syms = (o) => Object.getOwnPropertySymbols(o).map((s) => `${s.description}=${val(o[s])}`).join(' ');
const once = (e, name) => new Promise((r) => e.once(name, (...a) => r(a)));

// raw sends text on a new connection and resolves with what came back once the server closed it.
function raw(port, text) {
  return new Promise((resolve) => {
    const s = net.connect(port, () => s.end(text));
    let out = '';
    s.setEncoding('latin1');
    s.on('data', (d) => { out += d; });
    s.on('close', () => resolve(out.replace(/Date: [^\r]*/g, 'Date: DATE')));
  });
}

let handler;
const server = http.createServer((req, res) => handler(req, res));

async function main() {
  server.listen(0);
  await once(server, 'listening');
  const { port } = server.address();

  // Headers: duplicates joined, dropped or listed by node's table; case kept in rawHeaders.
  handler = (req, res) => {
    print('own', Object.getOwnPropertyNames(req).join(','));
    print('own syms', syms(req));
    print('line', req.method, req.url, req.httpVersion, req.httpVersionMajor, req.httpVersionMinor,
      req.complete, req.upgrade, req.aborted, req.readable, req.statusCode, req.statusMessage,
      req.socket === req.connection, req.client === req.socket, req._consuming, req._dumped,
      req.readableHighWaterMark, req.joinDuplicateHeaders);
    print('raw', JSON.stringify(req.rawHeaders), JSON.stringify(req.rawTrailers));
    print('headers', JSON.stringify(req.headers));
    print('distinct', JSON.stringify(req.headersDistinct));
    print('own syms after', syms(req));
    print('trailers', JSON.stringify(req.trailers), JSON.stringify(req.trailersDistinct));
    const h = req.headers;
    req.headers = { replaced: 'yes' };
    print('headers set', JSON.stringify(req.headers), h === req.headers);
    req.connection = 'conn';
    print('connection set', req.socket, req.connection);
    req.socket = res.socket;
    req.on('data', (d) => print('data', JSON.stringify(String(d))));
    req.on('end', () => {
      print('end', req.complete, req.readableEnded);
      res.end('ok');
    });
  };
  print('response 1', JSON.stringify(await raw(port, [
    'GET /a/b?x=1&y=%20 HTTP/1.1', 'Host: one', 'Host: two', 'X-Dup: 1', 'x-dup: 2',
    'Set-Cookie: a=1', 'set-cookie: b=2', 'Cookie: c=1', 'Cookie: d=2', 'Accept: text/html',
    'Accept: text/plain', 'Content-Type: a', 'Content-Type: b', 'Authorization: x', 'Authorization: y',
    'X-MiXeD-Case: v', 'X-Empty:', 'X-Spaces:   padded   ', 'User-Agent: ua', 'Content-Length: 5',
    'Connection: close', '', 'hello'].join('\r\n'))));

  // A chunked body with trailers.
  handler = (req, res) => {
    const parts = [];
    req.setEncoding('utf8');
    req.on('data', (d) => parts.push(d));
    req.on('end', () => {
      print('chunked', JSON.stringify(parts.join('')), req.complete);
      print('trailers', JSON.stringify(req.rawTrailers), JSON.stringify(req.trailers),
        JSON.stringify(req.trailersDistinct));
      print('own syms trailers', syms(req));
      res.end();
    });
  };
  print('response 2', JSON.stringify(await raw(port, [
    'POST /chunked HTTP/1.1', 'Host: h', 'Transfer-Encoding: chunked', 'Trailer: X-T',
    'Connection: close', '', '5', 'hello', '6', ' world', '0', 'X-T: 1', 'x-t: 2', 'Set-Cookie: t', '', ''].join('\r\n'))));

  // HTTP/1.0, a method of each kind, an absolute URL.
  for (const line of ['HEAD /h HTTP/1.0', 'OPTIONS * HTTP/1.1', 'DELETE http://ex.com/p?q HTTP/1.1',
    'PATCH /p HTTP/1.1', 'PURGE /x HTTP/1.1']) {
    handler = (req, res) => {
      print('method', req.method, req.url, req.httpVersion, req.headers.host, req.complete);
      res.end();
    };
    print('response', line, JSON.stringify(await raw(port, `${line}\r\nHost: m\r\nConnection: close\r\n\r\n`)));
  }

  // An unread body is dumped when the response ends.
  handler = (req, res) => {
    res.on('finish', () => print('finish', req._dumped, req.readableFlowing, req.listenerCount('data')));
    res.on('close', () => print('close', req._dumped, req.readableFlowing, req.listenerCount('data')));
    res.end('early');
    print('dumped', req._dumped, req.readableFlowing, req.listenerCount('data'));
  };
  print('response dump', JSON.stringify(await raw(port, 'POST /d HTTP/1.1\r\nHost: d\r\nContent-Length: 4\r\nConnection: close\r\n\r\nbody')));
  server.close();
  await once(server, 'close');

  // The limits: maxHeadersCount counts pairs; joinDuplicateHeaders joins what would be dropped.
  const limited = http.createServer({ joinDuplicateHeaders: true }, (req, res) => {
    print('limited', JSON.stringify(req.rawHeaders), JSON.stringify(req.headers), req.joinDuplicateHeaders);
    res.end();
  });
  limited.maxHeadersCount = 3;
  limited.listen(0);
  await once(limited, 'listening');
  print('limited response', JSON.stringify(await raw(limited.address().port,
    'GET / HTTP/1.1\r\nHost: a\r\nHost: b\r\nX: 1\r\nX: 2\r\nConnection: close\r\n\r\n')));
  limited.close();
  await once(limited, 'close');

  // A request whose client goes away mid-body: aborted, then close; an error only for a listener.
  const events = [];
  const aborting = http.createServer((req, res) => {
    for (const e of ['data', 'end', 'aborted', 'close', 'error']) {
      req.on(e, (x) => events.push(e === 'error' ? `${e} ${x.code} ${x.message}` : e === 'data' ? `${e} ${x.length}` : e));
    }
    res.on('close', () => events.push('res close ' + res.writableFinished));
    req.on('close', () => setImmediate(() => {
      print('aborting', events.join(', '), req.aborted, req.complete, req.destroyed);
      aborting.close();
    }));
  });
  aborting.listen(0);
  await once(aborting, 'listening');
  const s = net.connect(aborting.address().port);
  await once(s, 'connect');
  s.write('POST / HTTP/1.1\r\nHost: a\r\nContent-Length: 10\r\n\r\nabc');
  await new Promise((r) => setTimeout(r, 50));
  s.destroy();
  await once(aborting, 'close');
}

main();
