// ServerResponse and OutgoingMessage: the prototypes' surface, a response's own properties, the
// header API (set, get, append, remove, the name lists, setHeaders from a Headers and a Map) and its
// errors, writeHead's forms, and the bytes each kind of response puts on the wire: chunked and fixed
// length, trailers, HEAD, 204 and 304, HTTP/1.0, keep-alive, informational responses, flushHeaders,
// strictContentLength, writes after end, and the order of the events and callbacks.
const http = require('http');
const net = require('net');
const Stream = require('stream');

for (const [name, C] of [['OutgoingMessage', http.OutgoingMessage], ['ServerResponse', http.ServerResponse]]) {
  const P = C.prototype;
  for (const k of Reflect.ownKeys(P)) {
    const d = Object.getOwnPropertyDescriptor(P, k);
    const f = d.value ?? d.get;
    print(name, String(k), typeof d.value === 'function' ? 'fn' : d.get ? 'get' : typeof d.value,
      JSON.stringify(f?.name), f?.length, d.enumerable, d.configurable, d.writable, d.set ? 'set' : '');
  }
  print('ctor', C.name, C.length, Object.getOwnPropertyNames(C).join(','));
}
print('chain', Object.getPrototypeOf(http.OutgoingMessage.prototype) === Stream.prototype,
  Object.getPrototypeOf(http.ServerResponse.prototype) === http.OutgoingMessage.prototype);

const val = (v) => (v === null || typeof v !== 'object' && typeof v !== 'function') ? String(v) :
  Array.isArray(v) ? JSON.stringify(v) : typeof v;
const syms = (o) => Object.getOwnPropertySymbols(o).map((s) => `${s.description}=${val(o[s])}`).join(' ');
const err = (f) => {
  try {
    const r = f();
    return 'ok ' + val(r);
  } catch (e) {
    return `${e.name} ${e.code} ${e.message}`;
  }
};
const once = (e, name) => new Promise((r) => e.once(name, (...a) => r(a)));
const header = (res) => JSON.stringify(res._header?.replace(/Date: [^\r]*/g, 'Date: DATE'));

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
const GET = (path, more = '') => `GET ${path} HTTP/1.1\r\nHost: h\r\n${more}Connection: close\r\n\r\n`;

async function run(label, request, h) {
  handler = h;
  print(label, JSON.stringify(await raw(server.address().port, request)));
}

async function main() {
  server.listen(0);
  await once(server, 'listening');

  await run('headers api', GET('/'), (req, res) => {
    print('own', Object.getOwnPropertyNames(res).join(','));
    print('own syms', syms(res));
    print('fresh', res.statusCode, res.statusMessage, res.headersSent, res.writable, res.finished,
      res.writableEnded, res.writableFinished, res.writableLength, res.writableHighWaterMark,
      res.writableCorked, res.writableNeedDrain, res.writableObjectMode, res.destroyed, res.closed,
      res.errored, res.sendDate, res.chunkedEncoding, res.shouldKeepAlive, res.useChunkedEncodingByDefault,
      res.socket === res.connection, res.socket === req.socket, res.req === req, res._header, res._headers === undefined);
    print('set', err(() => res.setHeader('X-Num', 42)), err(() => res.setHeader('X-Arr', ['a', 'b'])),
      err(() => res.setHeader('Set-Cookie', ['c=1', 'd=2'])), err(() => res.setHeader('x-lower', 'l')));
    print('get', val(res.getHeader('x-num')), val(res.getHeader('X-ARR')), val(res.getHeader('missing')),
      res.hasHeader('X-Lower'), res.hasHeader('nope'));
    const all = res.getHeaders();
    print('getHeaders', Object.getPrototypeOf(all), JSON.stringify(all));
    print('names', JSON.stringify(res.getHeaderNames()), JSON.stringify(res.getRawHeaderNames()));
    print('append', err(() => res.appendHeader('X-Lower', 'm')), err(() => res.appendHeader('X-New', ['p', 'q'])),
      val(res.getHeader('x-lower')), val(res.getHeader('x-new')));
    res.removeHeader('X-NUM');
    print('removed', res.hasHeader('x-num'), JSON.stringify(res.getHeaderNames()));
    res.setHeaders(new Headers({ 'X-From-Headers': '1', 'Set-Cookie': 'e=5' }));
    res.setHeaders(new Map([['X-From-Map', 'm'], ['X-Num-Map', 7]]));
    print('setHeaders', JSON.stringify(res.getHeaders()));
    print('errors', err(() => res.setHeader('bad name', 'x')), err(() => res.setHeader('', 'x')),
      err(() => res.setHeader('X', undefined)), err(() => res.setHeader('X', 'a\nb')),
      err(() => res.getHeader(1)), err(() => res.removeHeader(1)), err(() => res.setHeaders('s')),
      err(() => res.appendHeader('bad name', 'x')), err(() => res.setHeader('X', 'okÿ')));
    print('_headers', JSON.stringify(res._headers), JSON.stringify(res._headerNames));
    res.writeHead(201, 'Made', { 'X-Head': 'h' });
    print('after writeHead', res.statusCode, res.statusMessage, res.headersSent, header(res));
    print('sent errors', err(() => res.setHeader('X-Late', '1')), err(() => res.removeHeader('x-head')),
      err(() => res.writeHead(200)), err(() => res.appendHeader('X-Late', '1')));
    res.end();
  });

  for (const [label, args] of [
    ['writeHead obj', [200, { 'Content-Type': 'text/plain', 'X-Multi': ['1', '2'] }]],
    ['writeHead reason', [404, 'Gone Fishing']],
    ['writeHead pairs', [200, [['A', '1'], ['B', '2'], ['A', '3']]]],
    ['writeHead flat', [200, ['A', '1', 'B', '2', 'A', '3']]],
    ['writeHead odd flat', [200, ['A', '1', 'B']]],
    ['writeHead bad code', [99]],
    ['writeHead big code', [1000]],
    ['writeHead float code', [200.5]],
    ['writeHead bad reason', [200, 'bad\nreason']],
    ['writeHead unknown code', [599]],
  ]) {
    await run(label, GET('/'), (req, res) => {
      res.setHeader('X-Pre', 'p');
      const r = err(() => res.writeHead(...args));
      print(label + ' result', r, res.statusCode, JSON.stringify(res.statusMessage));
      if (!res.headersSent) {
        res.statusCode = 200;
        res.statusMessage = undefined;
      }
      res.end('body');
    });
  }

  await run('chunked', GET('/'), (req, res) => {
    print('write', res.write('one,'), res.chunkedEncoding, res.write(Buffer.from('two,')),
      res.write(new Uint8Array([51]), () => print('write cb')), res.writableLength);
    res.addTrailers({ 'X-Trailer': 'done' });
    res.end(() => print('end cb', res.writableFinished));
    print('ended', res.writableEnded, res.writableFinished, res.finished);
  });
  await run('trailer without chunked', GET('/'), (req, res) => {
    res.setHeader('Content-Length', 2);
    print('trailers', err(() => res.addTrailers({ 'X-T': '1' })), err(() => res.addTrailers({ 'bad name': 'x' })),
      err(() => res.addTrailers({ 'X-T': 'a\nb' })));
    res.end('ok');
  });
  await run('content-length', GET('/'), (req, res) => {
    res.setHeader('Content-Length', '6');
    res.write('abc');
    res.end('def');
  });
  await run('end only', GET('/'), (req, res) => res.end(Buffer.from('buffered')));
  await run('latin1 end', GET('/'), (req, res) => res.end('café', 'latin1'));
  await run('utf8 length', GET('/'), (req, res) => res.end('café ☃'));
  await run('head', 'HEAD / HTTP/1.1\r\nHost: h\r\nConnection: close\r\n\r\n', (req, res) => {
    print('head write', res.write('ignored'), res._hasBody);
    res.end('also ignored');
  });
  await run('204', GET('/'), (req, res) => {
    res.statusCode = 204;
    print('204 write', err(() => res.write('x')), res._hasBody);
    res.end();
  });
  await run('304', GET('/'), (req, res) => {
    res.writeHead(304, { ETag: '"e"' });
    res.end();
  });
  await run('http 1.0', 'GET / HTTP/1.0\r\nHost: h\r\n\r\n', (req, res) => {
    res.write('a');
    res.end('b');
  });
  await run('http 1.0 keep-alive', 'GET / HTTP/1.0\r\nHost: h\r\nConnection: keep-alive\r\n\r\n', (req, res) => {
    res.end('ka');
    setTimeout(() => res.socket?.destroy(), 20);
  });
  await run('keep-alive', 'GET / HTTP/1.1\r\nHost: h\r\n\r\n', (req, res) => {
    res.end('ka11');
    print('ka', res.shouldKeepAlive, res._last);
    setTimeout(() => res.socket?.destroy(), 20);
  });
  await run('connection close set', 'GET / HTTP/1.1\r\nHost: h\r\n\r\n', (req, res) => {
    res.setHeader('Connection', 'close');
    res.end('closing');
  });
  await run('no date', GET('/'), (req, res) => {
    res.sendDate = false;
    res.end();
  });
  await run('date set', GET('/'), (req, res) => {
    res.setHeader('Date', 'mine');
    res.end();
  });
  await run('informational', GET('/', 'Expect: 100-continue\r\n'), (req, res) => {
    res.writeProcessing(() => print('processing cb'));
    res.writeEarlyHints({ link: ['</a.css>; rel=preload', '</b.js>; rel=preload'], 'x-hint': 'h' }, () => print('hints cb'));
    res.end('after hints');
  });
  await run('flushHeaders', GET('/'), (req, res) => {
    res.setHeader('X-F', 'f');
    res.flushHeaders();
    print('flushed', res.headersSent, header(res));
    res.end('later');
  });
  await run('strict length', GET('/'), (req, res) => {
    res.strictContentLength = true;
    res.setHeader('Content-Length', 3);
    print('strict', err(() => res.write('toolong')));
    res.on('error', (e) => print('strict error', e.code, e.message));
    print('strict end', err(() => res.end('abc')));
    res.destroy();
  });
  await run('after end', GET('/'), (req, res) => {
    const events = [];
    for (const e of ['prefinish', 'finish', 'close', 'error']) res.on(e, (x) => events.push(e + (x ? ' ' + x.code : '')));
    res.end('done', () => events.push('end cb'));
    res.write('late', (e) => events.push('write cb ' + e?.code));
    print('end twice', err(() => res.end()));
    res.on('close', () => setImmediate(() => print('events', events.join(', '))));
  });
  await run('cork', GET('/'), (req, res) => {
    res.cork();
    res.write('a');
    res.write('b');
    print('corked', res.writableCorked, res.writableLength);
    res.uncork();
    print('uncorked', res.writableCorked);
    res.end();
  });
  await run('destroy', GET('/'), (req, res) => {
    res.on('close', () => print('destroyed', res.destroyed, res.writableFinished, res.closed));
    res.destroy();
  });
  await run('statusMessage set', GET('/'), (req, res) => {
    res.statusCode = 418;
    res.statusMessage = 'Short And Stout';
    res.end();
  });
  server.close();
  await once(server, 'close');

  // An OutgoingMessage of its own: the header API without a socket.
  const o = new http.OutgoingMessage();
  print('outgoing own', Object.getOwnPropertyNames(o).join(','));
  print('outgoing syms', syms(o));
  o.setHeader('A', '1');
  print('outgoing', JSON.stringify(o.getHeaders()), o.headersSent, err(() => o._implicitHeader()),
    err(() => o.write('x')), err(() => o.pipe()));
}

main();
