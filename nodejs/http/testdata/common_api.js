// _http_common and _http_incoming as modules: their exports, the header checks on every kind of
// value, the parser pool and freeParser, the parser's prototype, an IncomingMessage made by hand,
// and _addHeaderLine / _addHeaderLineDistinct on names node knows, does not know, and odd values.
const common = require('_http_common');
const incoming = require('_http_incoming');
const http = require('http');
const { Readable } = require('stream');

const val = (v) => (v === null || typeof v !== 'object' && typeof v !== 'function') ? String(v) :
  Array.isArray(v) ? JSON.stringify(v) : typeof v === 'function' ? `fn ${v.name}/${v.length}` : JSON.stringify(v);
const err = (f) => {
  try {
    return 'ok ' + val(f());
  } catch (e) {
    return `${e.name}: ${e.message}`;
  }
};

for (const [name, m] of [['_http_common', common], ['_http_incoming', incoming]]) {
  for (const k of Reflect.ownKeys(m)) {
    const d = Object.getOwnPropertyDescriptor(m, k);
    const v = d.value;
    print(name, String(k), v instanceof RegExp ? `${v.source} ${v.flags}` : typeof v === 'symbol' ? v.description : val(v),
      d.enumerable, d.writable, d.configurable);
  }
}
print('methods', common.methods.length, common.methods.join() === http.METHODS.join(), common.CRLF === '\r\n');

const token = common._checkIsHttpToken;
const bad = common._checkInvalidHeaderChar;
for (const v of ['Content-Type', 'x', '', 'a b', 'a:b', 'é', '^_`|~!#$%&\'*+.-09azAZ', 'Ā', 'a\tb', 'a\x7f',
  'okÿ', 'okĀ', '\ud800', '😀', 'a\r\nb', 'a\x00b', 42, undefined, null, true, { toString() { return 'Tok'; } },
  ['a', 'b'], 1.5]) {
  print('check', JSON.stringify(v), err(() => token(v)), err(() => bad(v)));
}
print('check symbol', err(() => token(Symbol('s'))), err(() => bad(Symbol('s'))));

const { parsers, HTTPParser } = common;
print('parsers', parsers.constructor.name, parsers.name, parsers.max, parsers.list.length, val(parsers.ctor));
print('parser proto', Object.getOwnPropertyNames(HTTPParser.prototype).join());
const p = parsers.alloc();
print('parser', p instanceof HTTPParser, Object.keys(p).join(), p.maxHeaderPairs, p._url === '', p[1]?.name, p[2]?.name,
  p[3]?.name, p[4]?.name, p[0], p[5], p[6]);
p.initialize(HTTPParser.REQUEST, {});
p.socket = { parser: p };
p.incoming = 'in';
p._headers.push('X', '1');
const req = { parser: p };
common.freeParser(p, req, p.socket);
print('freed', parsers.list.length, parsers.list[parsers.list.length - 1] === p, p.socket, p.incoming, p._headers.length,
  req.parser);
print('free nothing', err(() => common.freeParser(null, null, null)), err(() => common.freeParser(undefined, {}, 0)));

const e = new Error('x');
e.reason = 'Bad thing';
common.prepareError(e, { getCurrentBuffer: () => Buffer.from('cur') }, null);
print('prepareError', e.message, String(e.rawPacket));
const e2 = { reason: 5 };
common.prepareError(e2, null, 'raw');
print('prepareError 2', e2.message, e2.rawPacket);
print('isLenient', common.isLenient(), common.isLenient());

const { IncomingMessage, readStart, readStop } = incoming;
print('incoming', IncomingMessage === http.IncomingMessage, err(() => IncomingMessage()));
const m = new IncomingMessage();
print('own', Object.getOwnPropertyNames(m).join());
print('fields', m.socket, m.client, m.url === '', m.method, m.complete, m.readableHighWaterMark, m._readableState.readingMore);
const fake = { readableHighWaterMark: 7, _paused: false, readable: true, resumed: 0, paused: 0,
  resume() { this.resumed++; }, pause() { this.paused++; } };
const m2 = new IncomingMessage(fake);
print('with socket', m2.readableHighWaterMark, m2.socket === fake, m2.connection === fake);
readStart(fake);
fake._paused = true;
readStart(fake);
readStop(fake);
readStart(null);
readStop(undefined);
print('read start stop', fake.resumed, fake.paused);
class Sub extends IncomingMessage {}
const s = new Sub(fake);
print('subclass', s instanceof Readable, s.socket === fake, Object.getPrototypeOf(s) === Sub.prototype);

const dest = {};
const add = (f, v, d = dest, self = m) => err(() => self._addHeaderLine(f, v, d));
for (const [f, v] of [['Host', 'a'], ['host', 'b'], ['HOST', 'c'], ['ETag', '1'], ['Etag', '2'], ['Accept', 'x'],
  ['ACCEPT', 'y'], ['Cookie', 'c1'], ['cookie', 'c2'], ['Set-Cookie', 's1'], ['SET-COOKIE', 's2'], ['X-Custom', 'p'],
  ['x-custom', 'q'], ['Ünï', 'u'], ['ÜNÏ', 'v'], ['Date', 7], ['date', { toString() { return 'D'; } }],
  ['Content-Length', '5'], ['content-length', '6']]) {
  print('add', f, add(f, v));
}
print('dest', JSON.stringify(dest));
m.joinDuplicateHeaders = true;
const dj = {};
for (const [f, v] of [['Host', 'a'], ['Host', 'b'], ['Authorization', 'x'], ['authorization', 'y']]) add(f, v, dj);
print('joined', JSON.stringify(dj));
print('odd fields', add(5, 'n', {}), add(null, 'n', {}), add(undefined, 'n', {}), add({ toLowerCase: () => 'Host' }, 'o', {}),
  add({ toLowerCase: () => 'via-object' }, 'o', {}), add({}, 'o', {}), add(Symbol('s'), 'o', {}));
print('odd dest', add('Host', 'a', null), add('X', 'a', undefined), add('Set-Cookie', 'a', { 'set-cookie': 'str' }),
  add('X', 'a', { x: 1 }), add('X', 'b', { x: 'one' }));
const dd = {};
const addd = (f, v, d = dd) => err(() => m._addHeaderLineDistinct(f, v, d));
for (const [f, v] of [['Host', 'a'], ['HOST', 'b'], ['X-A', '1'], ['x-a', '2'], ['Ünï', 'u']]) addd(f, v);
print('distinct', JSON.stringify(dd), addd(5, 'n', {}), addd(null, 'n', {}), addd('X', 'n', null),
  addd({ toLowerCase: () => 'objkey' }, 'o', {}));

const h = new IncomingMessage();
h._addHeaderLines(['Host', 'a', 'X', '1', 'X', '2', 'Set-Cookie', 'c'], 6);
print('lines', JSON.stringify(h.rawHeaders), JSON.stringify(h.headers), JSON.stringify(h.headersDistinct));
h._addHeaderLines(['Y', '3'], 2);
print('lines again', JSON.stringify(h.rawHeaders), JSON.stringify(h.headers));
h.complete = true;
h._addHeaderLines(['T', '1', 'T', '2'], 4);
print('trailers', JSON.stringify(h.rawTrailers), JSON.stringify(h.trailers), JSON.stringify(h.trailersDistinct));
h._addHeaderLines(['T2', 'x'], 2);
print('trailers again', JSON.stringify(h.trailers));
h._addHeaderLines([], 0);
h._addHeaderLines(null, 0);
print('empty lines', JSON.stringify(h.rawTrailers));
const over = new IncomingMessage();
over._addHeaderLine = function(f, v, d) { d[f + '!'] = v; };
over._addHeaderLines(['A', '1'], 2);
print('override', JSON.stringify(over.headers));
print('getter on null', err(() => Object.getOwnPropertyDescriptor(IncomingMessage.prototype, 'headers').get.call(null)),
  err(() => Object.getOwnPropertyDescriptor(IncomingMessage.prototype, 'connection').get.call(undefined)));
print('setTimeout no socket', err(() => new IncomingMessage().setTimeout(5)));
const d1 = new IncomingMessage();
d1.on('data', () => {});
d1._dump();
d1._dump();
print('dump', d1._dumped, d1.listenerCount('data'), d1.readableFlowing);
