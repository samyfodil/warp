// The legacy url API (url.parse, format, resolve, resolveObject, Url). legacy.json holds the tables
// of node's own tests of it (test/parallel/test-url-{parse-format,format,relative}.js at v23.11.1).
const util = require('util');
const url = require('url');
const data = require('./legacy.json');

const show = (v) => typeof v === 'string' ? JSON.stringify(v) : util.inspect(v, { depth: 6 });
const shown = (e) => `${e && e.name} ${e && e.code} ${e && e.message}${e && e.input !== undefined ? ' input=' + JSON.stringify(e.input) : ''}`;
const tryit = (label, fn) => {
  try { print(label, show(fn())); } catch (e) { print(label, 'throws', shown(e)); }
};
process.on('warning', (w) => print('warning', w.name, w.code, w.message));

for (const u of Object.keys(data.parseTests)) {
  tryit(`parse ${JSON.stringify(u)}`, () => url.parse(u));
  tryit('spaced', () => util.isDeepStrictEqual(url.parse(`     \t  ${u}\n\t`), url.parse(u)));
  tryit('format(table)', () => url.format(data.parseTests[u]));
}
for (const u of Object.keys(data.formatTests)) {
  const o = { ...data.formatTests[u] };
  delete o.href;
  tryit(`format ${JSON.stringify(u)}`, () => url.format(u));
  tryit('format obj', () => url.format(o));
}
for (const [from, path] of data.relativeTests) {
  tryit(`resolve ${from} ${path}`, () => url.resolve(from, path));
  tryit('resolveObject', () => url.resolveObject(url.parse(from), path));
}
for (const [to, from, result] of data.relativeTests2) {
  tryit(`resolve ${from} ${to}`, () => url.resolve(from, to));
  tryit('resolveObject', () => url.resolveObject(url.parse(from), to));
  tryit('format result', () => url.format(result));
}
for (const u of ['/foo/bar?baz=quux#frag', 'http://example.com', '/example', '/example?query=value',
  'http://x/?a=1&a=2&b&=c&d=&__proto__=x']) {
  tryit(`parse query ${u}`, () => url.parse(u, true));
}

print(Object.keys(url).join());
for (const k of ['Url', 'parse', 'resolve', 'resolveObject', 'format', 'pathToFileURL']) {
  print(k, url[k].name, url[k].length);
}
print(Object.getOwnPropertyNames(url.Url.prototype).join());
for (const k of Object.getOwnPropertyNames(url.Url.prototype)) {
  const d = Object.getOwnPropertyDescriptor(url.Url.prototype, k);
  print(k, typeof d.value, d.value.name, d.value.length, d.writable, d.enumerable, d.configurable);
}
tryit('Url()', () => url.Url());
tryit('new Url', () => new url.Url());
tryit('keys', () => Object.keys(new url.Url()).join());
for (const bad of [undefined, null, 1, 0, {}, [], true, false, Symbol('s'), () => {}]) {
  tryit(`parse ${typeof bad}`, () => url.parse(bad));
  tryit(`format ${typeof bad}`, () => url.format(bad));
}
tryit('format empty', () => url.format(''));
tryit('format {}', () => url.format({}));
tryit('URIError', () => url.parse('http://%E0%A4%A@fail'));
tryit('null char', () => url.parse('http://[127.0.0.1\x00c8763]:8000/'));
tryit('soft hyphen', () => url.parse('http://\u00AD/bad.com/'));
{
  const BAD_CHARS = '#%/:?@[\\]^|';
  let bad = 0, n = 0;
  for (let i = 0x80; i < 0x110000; i++) {
    const cp = String.fromCodePoint(i);
    for (const c of BAD_CHARS) {
      if (cp.normalize('NFKD').includes(c)) {
        n++;
        try { url.parse(`http://fail${cp}fail.com/`); } catch (e) { if (e.code === 'ERR_INVALID_URL') bad++; }
      }
    }
  }
  print('badIDNA', n, bad);
}
for (const u of ['https://evil.com:.example.com', 'git+ssh://git@github.com:npm/npm']) {
  tryit(`invalid port ${u}`, () => url.parse(u));
}

const inputs = [
  'http://user:pw@Host.COM:8080/p/a/t/h?query=string#hash',
  '  \u00a0\ufeffhttp://x.com/a b\u00a0 ',
  'HTTP://ÉXAMPLE.com/ü?é#ö',
  'http://[::1]:3000/x',
  'http://[fe80::1%25en0]/',
  'http://a@b@c/',
  'http://a@b?@c',
  'mailto:someone@example.com',
  'javascript:alert(1)',
  'file:///etc/passwd',
  'file:/etc/x',
  'file:c:/x',
  '//host/path?x=1',
  '/p?x=1&x=2&y',
  '?x=y',
  '#frag',
  'x',
  '',
  '   ',
  'http://x.com\\a\\b?c\\d#e\\f',
  'http://x.com:/',
  'http://' + 'a'.repeat(260) + '.com/',
  'http://\ud800.com/',
  'http://x.com/\ud800?\udc00#\ud83d',
  'http://xn--nxasmq6b.com/',
  'http://ex%41mple.com/',
  'https://exa\tm\nple.com/p\ta\rth',
  'ws://x.com',
  'gopher://x/y',
  'xmpp:user@host',
  'HTTP:\\\\Host\\p',
  'http:x.com',
  'http:/x.com',
  'http:///x.com',
  'http://x.com/%zz',
  "http://x.com/'\"<>`{|}^",
  'http://ÿ.com/',
  'http://İ.com/',
  'HTTP://[::FFFF:1.2.3.4]:80',
];
for (const u of inputs) {
  for (const [q, s] of [[false, false], [true, false], [false, true], [true, true]]) {
    tryit(`parse ${JSON.stringify(u)} ${q} ${s}`, () => url.parse(u, q, s));
  }
  tryit('format(parse)', () => url.format(url.parse(u)));
}
const objs = [
  { protocol: 'http', host: 'x.com', pathname: '/a', query: { b: [1, 2], c: 'd e' } },
  { protocol: 'http:', hostname: 'x.com', port: 8080, pathname: 'a#b?c', search: 'q=1#2', hash: 'h' },
  { protocol: 'https', hostname: '::1', port: '443' },
  { protocol: 'file', pathname: '/x' },
  { protocol: 'file' },
  { protocol: 'mailto', pathname: 'a@b.c' },
  { protocol: 'xmpp', slashes: true, host: 'h', pathname: 'p' },
  { auth: 'us er:p@ss\u00e9', host: 'h', protocol: 'ftp' },
  { query: 'string-query' },
  { search: '', query: { a: 1 } },
  { query: null, search: null },
  { protocol: 5 },
  { protocol: 'http', hostname: 5 },
  { protocol: 'http', host: 7 },
  { pathname: 7, search: 8, hash: 9, protocol: 'http', host: 'x' },
  { auth: 5, host: 'h' },
  { protocol: { toString() { return 'ts'; }, valueOf() { return 'vo:'; }, charCodeAt() { return 58; } }, host: 'h' },
  { hash: '#already', search: '?already', pathname: '/', host: 'h' },
  Object.assign(Object.create({ host: 'inherited' }), { pathname: '/own' }),
  new String('http://x.com/str'),
];
for (const o of objs) tryit(`format ${util.inspect(o)}`, () => url.format(o));
const whatwg = new URL('http://user:pw@xn--1ca.com:81/p?q=1#h');
for (const opts of [undefined, {}, { fragment: false }, { unicode: true }, { search: false }, { auth: false }, 1, null, 'x']) {
  tryit(`format URL ${util.inspect(opts)}`, () => url.format(whatwg, opts));
}
const pairs = [
  ['http://a/b/c/d;p?q', '../../../g'],
  ['http://a/b/c/d;p?q', '//g/h'],
  ['mailto:local1@domain1', 'local2@domain2'],
  ['mailto:local1@domain1', '?x'],
  ['http://x.com/a/b', ''],
  ['http://x.com/a/b', '#h'],
  ['http://x.com', 'https:y.com/z'],
  ['http://x.com', 'foo:bar'],
  ['http://u@x.com/a', '//y.com'],
  ['/a/b/c', '../../../../x'],
  ['a/b/c', '../../../../x'],
  ['', 'x'],
  ['http://x.com/a/', '.'],
  ['http://x.com/a/', '..'],
  ['file:///a/b', 'c'],
  ['file:', 'x/y'],
  ['http://nodejs.org/', 'jAvascript:alert(1);a=\x27@white-listed.com\x27'],
];
for (const [a, b] of pairs) {
  tryit(`resolve ${a} ${b}`, () => url.resolve(a, b));
  tryit(`resolveObject ${a} ${b}`, () => url.resolveObject(a, b));
}
tryit('resolveObject falsy source', () => url.resolveObject('', 'x'));
tryit('resolveObject obj', () => url.resolveObject('http://x.com/a/b', { pathname: '../c', search: '?s', href: 'z' }));
tryit('resolveObject obj2', () => url.resolveObject('mailto:a@b', { protocol: 'mailto:', host: 'h@i', search: '?q', href: 'z' }));
tryit('parse Url', () => { const u = url.parse('http://x'); return url.parse(u) === u; });
const u = url.parse('http://x.com/a?b#c');
u.parseHost = function() { print('own parseHost', this.host); this.hostname = 'patched'; };
tryit('reparse', () => u.parse('http://y.com:9/z'));
const saved = url.Url.prototype.format;
url.Url.prototype.format = function() { return 'patched format'; };
tryit('patched format', () => url.parse('http://x.com/'));
tryit('patched resolve', () => url.resolve('http://x.com/', 'y'));
url.Url.prototype.format = saved;
tryit('frozen this', () => url.Url.prototype.parse.call(Object.freeze(new url.Url()), 'http://x.com/'));
tryit('plain this', () => url.Url.prototype.parse.call({}, 'http://x.com:1/a?b#c'));
tryit('plain parseHost', () => { const o = { host: 'a.b:12' }; url.Url.prototype.parseHost.call(o); return o; });
tryit('pathToFileURL', () => url.pathToFileURL(5));
tryit('pathToFileURL ok', () => url.pathToFileURL('/a b#?').href.replace(/^file:\/\/\/[A-Za-z]:/, 'file:///<drive>:'));
tryit('inspect', () => util.inspect(url.parse('http://x.com/?a=1', true)));
// What node's C++ throws (new URL, the file-URL helpers) is a plain TypeError with a code; what its
// JS throws (url.parse) names the code in its stack and toString.
for (const f of [() => new URL('bad'), () => new URL('/x', 'bad'), () => url.parse('http://[127.0.0.1\x00c8763]:8000/'),
  () => { const u = new URL('http://x'); u.href = 'bad'; }, () => url.format(new URL('http://x'), 5)]) {
  try { f(); } catch (e) { print(e.stack.split('\n')[0], '|', e.code, Object.keys(e).join(), String(e)); }
}
print(Object.prototype.toString.call(new URL('http://x')), Object.prototype.toString.call(url.parse('x')));
