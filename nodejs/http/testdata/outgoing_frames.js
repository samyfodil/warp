// _http_outgoing's frames, as node's stack traces show them: the errors its methods and validators
// throw, the frames around the calls it makes of the socket, of listeners and of a message's own
// methods, and the functions it makes per call (the 'socket' listeners, uncork's callback).
const http = require('http');
const net = require('net');
const EE = require('events');
const outgoing = require('_http_outgoing');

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
const sym = (o, d) => Object.getOwnPropertySymbols(o).find((s) => s.description === d);

print('exports', Object.keys(outgoing).join(','));
for (const k of ['validateHeaderName', 'validateHeaderValue', 'parseUniqueHeadersOption']) {
  const f = outgoing[k];
  print(k, JSON.stringify(f.name), f.length, Object.getOwnPropertyNames(f).join(','),
    typeof f.withoutStackTrace, JSON.stringify(f.withoutStackTrace?.name), f.withoutStackTrace?.length);
}
print('symbols', String(outgoing.kHighWaterMark), String(outgoing.kUniqueHeaders));
print('unique', [...outgoing.parseUniqueHeadersOption(['A', 'b-C'])].join(','),
  outgoing.parseUniqueHeadersOption('x'), outgoing.parseUniqueHeadersOption(undefined));

err('validateHeaderName', () => outgoing.validateHeaderName('bad name'));
err('validateHeaderName label', () => outgoing.validateHeaderName('', 'Label'));
err('validateHeaderValue', () => outgoing.validateHeaderValue('x', undefined));
err('validateHeaderValue char', () => outgoing.validateHeaderValue('x', 'a\rb'));
err('withoutStackTrace', () => outgoing.validateHeaderName.withoutStackTrace('bad name'));
err('validators ok', () => [outgoing.validateHeaderName('ok'), outgoing.validateHeaderValue('ok', 1)].join(','));

const o = new http.OutgoingMessage();
err('setHeader name', () => o.setHeader('bad name', 'x'));
err('setHeader value', () => o.setHeader('X', undefined));
err('setHeader char', () => o.setHeader('X', 'a\nb'));
err('appendHeader name', () => o.appendHeader('bad name', 'x'));
err('appendHeader value', () => o.appendHeader('X', undefined));
err('getHeader', () => o.getHeader(1));
err('hasHeader', () => o.hasHeader(1));
err('removeHeader', () => o.removeHeader(1));
err('setHeaders', () => o.setHeaders('s'));
err('setHeaders null entry', () => o.setHeaders({ keys() {}, get() {}, *[Symbol.iterator]() { yield null; } }));
err('setHeaders bad name', () => o.setHeaders({
  keys() {}, get() {},
  [Symbol.iterator]() {
    let i = 0;
    return {
      next: () => ({ done: i > 1, value: [['X-A', '1'], ['bad name', '2']][i++] }),
      return: () => { print('iterator return', frames()); return {}; },
    };
  },
}));
class M extends Map {
  [Symbol.iterator]() {
    print('setHeaders iterator', frames());
    const it = super[Symbol.iterator]();
    return { next: () => { print('setHeaders next', frames()); return it.next(); } };
  }
}
o.setHeaders(new M([['X-M', 'm']]));
print('setHeaders map', JSON.stringify(o.getHeaders()));
err('_implicitHeader', () => o._implicitHeader());
err('write', () => o.write('x'));
err('end', () => o.end('x'));
err('write null', () => o.write(null));
err('write number', () => o.write(1));
err('addTrailers name', () => o.addTrailers({ 'bad name': 'x' }));
err('addTrailers char', () => o.addTrailers({ X: 'a\nb' }));
err('addTrailers each char', () => o.addTrailers({ X: ['ok', 'a\nb'] }));
err('addTrailers null', () => o.addTrailers(null));
err('_headers', () => {
  const h = new http.OutgoingMessage();
  h.getHeaders = () => { print('_headers getter', frames()); return {}; };
  return JSON.stringify(h._headers);
});

const s = new http.OutgoingMessage();
s.strictContentLength = true;
s._contentLength = 3;
s.hasHeader = (n) => { print('strict hasHeader', n, frames()); return false; };
err('strict write', () => s.write('ab'));
s._header = 'H\r\n';
err('strict end', () => s.end());

const t = new http.OutgoingMessage();
t.setTimeout(5, () => {});
t.destroy(new Error('d'));
for (const l of t.listeners('socket')) print('socket listener', JSON.stringify(l.name), l.length);
t.cork();
t.socket = {
  cork() { print('socket cork', frames()); },
  uncork() { print('socket uncork', frames()); },
  setTimeout(ms) { print('socket setTimeout', ms, frames()); },
  destroy(e) { print('socket destroy', e.message, frames()); },
};
t.emit('socket', t.socket);
t.socket = null;
const old = t[sym(t, 'kSocket')];
print('socket swapped', old);

const u = new http.OutgoingMessage();
u.cork();
u[sym(u, 'kChunkedBuffer')].push('x', 'latin1', null);
err('uncork assert', () => u.uncork());
const v = new http.OutgoingMessage();
v.chunkedEncoding = true;
v.cork();
v[sym(v, 'kChunkedBuffer')].push('ab', 'latin1', (e) => print('chunk cb', e, frames()));
v[sym(v, 'kChunkedLength')] = 2;
v.uncork();
print('uncorked', JSON.stringify(v.outputData.map((d) => [String(d.data), d.encoding, typeof d.callback])),
  v.outputSize, v[sym(v, 'kChunkedLength')], v[sym(v, 'kChunkedBuffer')].length);
const done = v.outputData.at(-1).callback;
print('uncork callback', JSON.stringify(done.name), done.length);
done('E');
const w = new http.OutgoingMessage();
w.cork();
w[sym(w, 'kChunkedBuffer')].push('x', 'latin1', null);
w.chunkedEncoding = true;
err('uncork no callbacks', () => w.uncork());

const r = new http.OutgoingMessage();
r.destroy = function (e) { print('rejection', e.message, frames()); };
r[EE.captureRejectionSymbol](new Error('rej'), 'ev');
err('pipe', () => new http.OutgoingMessage().pipe());

let handler;
const server = http.createServer((req, res) => handler(req, res));
function get(more = '') {
  return new Promise((resolve) => {
    const c = net.connect(server.address().port, () => c.end(`GET / HTTP/1.1\r\nHost: h\r\n${more}Connection: close\r\n\r\n`));
    c.resume();
    c.on('close', resolve);
  });
}
function watch(res) {
  const sock = res.socket;
  for (const m of ['cork', 'uncork', 'write']) {
    const f = sock[m];
    sock[m] = function (...a) {
      print('net', m, frames());
      return f.apply(this, a);
    };
  }
}

server.listen(0, async () => {
  handler = (req, res) => {
    watch(res);
    res.on('prefinish', () => print('prefinish', frames()));
    res.on('finish', () => print('finish', frames()));
    res.write('a');
    res.end('b', () => {
      print('end cb', frames());
      res.end(() => {});
      res.end((e) => print('end again', e.code, frames()));
      res.write('late', (e) => print('late cb', e.code, frames(), '|', stack(e)));
      res.on('error', (e) => print('late error', e.code, frames()));
    });
  };
  await get();
  handler = (req, res) => {
    watch(res);
    res.setHeader('Content-Length', 2);
    res.flushHeaders();
    res.end('ok');
  };
  await get();
  handler = (req, res) => {
    watch(res);
    res.on('error', (e) => print('strict error', e.code));
    res.strictContentLength = true;
    res.setHeader('Content-Length', 5);
    err('strict mismatch', () => res.end('abc'));
    res.destroy();
  };
  await get();
  handler = (req, res) => {
    res.writeHead(200, [['X-A', ['1', '2']], ['Content-Disposition', 'attachment; filename="é"']]);
    print('header', JSON.stringify(res._header.replace(/Date: [^\r]*/g, 'Date: DATE')));
    err('writeHead bad', () => res.writeHead(200, { 'bad name': 'x' }));
    res.end();
  };
  await get();
  handler = (req, res) => {
    err('writeHead bad name', () => res.writeHead(200, { 'bad name': 'x' }));
    err('writeHead bad value', () => res.writeHead(200, [['X', 'a\nb']]));
    err('writeHead bad array value', () => res.writeHead(200, { X: ['ok', 'a\nb'] }));
    res.statusCode = 200;
    res.end();
  };
  await get();
  server.close();
});
