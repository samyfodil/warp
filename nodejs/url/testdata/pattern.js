// URLPattern: the URL Pattern Standard's tests (urlpattern.json is WPT's urlpatterntestdata.json, as
// node v23.11.1 vendors it), then the shape and errors of node's class.
const util = require('util');
const { URLPattern } = require('url');
const data = require('./urlpattern.json');

const show = (v) => JSON.stringify(v, (k, x) => (x === undefined ? '<undefined>' : x));
const err = (e) => `${e.name} ${e.code} ${e.message}`;
const components = ['protocol', 'username', 'password', 'hostname', 'port', 'pathname', 'search', 'hash'];

data.forEach((entry, i) => {
  let p;
  try {
    p = new URLPattern(...entry.pattern);
  } catch (e) {
    print(i, 'new', err(e));
    return;
  }
  print(i, 'new', show(components.map((c) => p[c])), p.hasRegExpGroups);
  if (!entry.inputs) return;
  try {
    print(i, 'test', p.test(...entry.inputs));
  } catch (e) {
    print(i, 'test', err(e));
  }
  try {
    print(i, 'exec', show(p.exec(...entry.inputs)));
  } catch (e) {
    print(i, 'exec', err(e));
  }
});

print('== shape');
print(URLPattern.name, URLPattern.length, typeof URLPattern, String(URLPattern));
print(Object.getOwnPropertyNames(URLPattern.prototype).join());
for (const k of Object.getOwnPropertyNames(URLPattern.prototype)) {
  const d = Object.getOwnPropertyDescriptor(URLPattern.prototype, k);
  const f = d.value || d.get;
  print(k, typeof d.value, typeof d.get, d.set, d.enumerable, d.configurable, d.writable, JSON.stringify(f.name), f.length);
}
const d = Object.getOwnPropertyDescriptor(URLPattern, 'prototype');
print(d.writable, d.enumerable, d.configurable);
const p = new URLPattern({ pathname: '/books/:id' });
print(util.inspect(p), Object.prototype.toString.call(p), Object.keys(p).length, p instanceof URLPattern);
class Sub extends URLPattern {}
const s = new Sub('https://example.com/:x');
print(s.pathname, s instanceof URLPattern, util.inspect(s), s.test('https://example.com/y'));

print('== errors');
const tryit = (label, fn) => {
  try { print(label, show(fn())); } catch (e) { print(label, 'throws', err(e)); }
};
tryit('call', () => URLPattern());
tryit('undefined', () => new URLPattern(undefined));
tryit('null', () => new URLPattern(null));
tryit('number', () => new URLPattern(5));
tryit('function', () => new URLPattern(function () {}).pathname);
tryit('array', () => new URLPattern([]).pathname);
tryit('no args', () => new URLPattern().pathname);
tryit('string base undefined', () => new URLPattern('https://x', undefined));
tryit('obj base string', () => new URLPattern({}, 'https://x'));
tryit('string no protocol', () => new URLPattern('/books'));
tryit('string base', () => new URLPattern('/books/:id', 'https://example.com').pathname);
tryit('options not object', () => new URLPattern({}, 'https://x', 1));
tryit('options {}', () => new URLPattern({}, {}));
tryit('ignoreCase string', () => new URLPattern({}, { ignoreCase: 'yes' }));
tryit('ignoreCase', () => new URLPattern({ pathname: '/ABC' }, { ignoreCase: true }).test({ pathname: '/abc' }));
tryit('bad regexp', () => new URLPattern({ pathname: '/(a[)' }));
tryit('getter receiver', () => Object.getOwnPropertyDescriptor(URLPattern.prototype, 'pathname').get.call({}));
tryit('exec receiver', () => URLPattern.prototype.exec.call({}));
tryit('test receiver', () => URLPattern.prototype.test.call(5));
tryit('exec number', () => p.exec(5));
tryit('exec base number', () => p.exec('https://x', 5));
tryit('exec init base', () => p.exec({}, 'https://x'));
tryit('test init base', () => p.test({}, 'https://x'));
tryit('exec no args', () => p.exec());
tryit('exec undefined', () => p.exec(undefined));
tryit('getter throws', () => new URLPattern({ get pathname() { throw new Error('boom'); } }));
tryit('exec getter throws', () => p.exec({ get hash() { throw new Error('boom2'); } }));
tryit('non-string members', () => new URLPattern({ pathname: 5, hash: {} }).pathname);

print('== results');
const r = new URLPattern({ pathname: '/:__proto__/:a/:b?' }).exec({ pathname: '/x/y' });
print(show(r), Object.getPrototypeOf(r) === Object.prototype, Object.getPrototypeOf(Object.getPrototypeOf(r)) === Object.prototype,
  Object.getPrototypeOf(r.pathname) === Object.prototype, Object.getPrototypeOf(r.pathname.groups) === Object.prototype,
  Object.keys(r.pathname.groups).join(), Array.isArray(r.inputs));
for (const n of [1, 2, 3, 6, 13, 14, 15, 20, 30, 60]) {
  const names = Array.from({ length: n }, (_, i) => 'g' + i);
  const pat = new URLPattern({ pathname: '/' + names.map((x) => ':' + x).join('/') });
  print(n, Object.keys(pat.exec({ pathname: '/' + names.map((_, i) => i).join('/') }).pathname.groups).join(' '));
}
const mixed = new URLPattern('https://:sub.example.com/:a(\\d+)/*/:long_name_here/(x|y)?#:frag');
print(show(mixed.exec('https://w.example.com/12/q/r/s/x#f')), mixed.hasRegExpGroups);
print(show(new URLPattern({ pathname: '/*' }).exec({ pathname: '/𐀀\uDC00' })));
print(show(new URLPattern({ pathname: '/\uD800' }).pathname));
print(show(new URLPattern({ pathname: '/:a\u{F0000}b' }).exec({ pathname: '/x' })));
print(show(new URLPattern({ pathname: '/:a\u{2FFFF}' }).pathname));
print(show(new URLPattern({ search: 'a\\?' }).search), show(new URLPattern({ search: '\\?a' }).search));
print(show(new URLPattern({ protocol: 'HTTP', hostname: 'EXAMPLE.com', pathname: '/Foo Bar/%41', port: '80' })));
print(show(['protocol', 'hostname', 'port', 'pathname'].map((c) => new URLPattern({ protocol: 'HTTP', hostname: 'EXAMPLE.com', pathname: '/Foo Bar/%41', port: '80' })[c])));
print(show(new URLPattern('https://example.com/books/:id').exec('/books/7', 'https://example.com')));
print(show(new URLPattern({ pathname: '/a', baseURL: 'https://example.com/x/y' }).exec({ pathname: 'a', baseURL: 'https://example.com/' })));
