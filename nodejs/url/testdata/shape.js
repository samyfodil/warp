'use strict';
const util = require('util');
const url = require('url');
// cwdless hides the working directory in a file URL, and the drive a path without one resolves
// against on Windows.
const cwdURL = url.pathToFileURL(process.cwd()).href;
const cwdless = (href) => href.replace(cwdURL, 'file://<cwd>').replace(/^file:\/\/\/[A-Za-z]:/, 'file:///<drive>:');
const { Blob, resolveObjectURL } = require('buffer');

function show(label, f) {
  try {
    const v = f();
    print(label, typeof v === 'string' ? JSON.stringify(v) : util.inspect(v));
  } catch (e) {
    print(label, 'throws', e && e.name, e && e.code, JSON.stringify(e && e.message),
      e && 'input' in e ? JSON.stringify(e.input) : '', e && 'base' in e ? JSON.stringify(e.base) : '');
  }
}

function describe(name, o) {
  const keys = Reflect.ownKeys(o);
  print(name, keys.map(String).join(','));
  for (const k of keys) {
    const d = Object.getOwnPropertyDescriptor(o, k);
    const fn = (f) => f === undefined ? '-' :
      `${JSON.stringify(f.name)}/${f.length}/${Object.hasOwn(f, 'prototype') ? 'proto' : 'noproto'}`;
    if ('value' in d) {
      const v = typeof d.value === 'function' ? fn(d.value) : typeof d.value === 'object' ? typeof d.value : JSON.stringify(d.value);
      print(' ', String(k), 'data', v, d.writable, d.enumerable, d.configurable);
    } else {
      print(' ', String(k), 'accessor', fn(d.get), fn(d.set), d.enumerable, d.configurable);
    }
  }
}

describe('URL', URL);
describe('URL.prototype', URL.prototype);
describe('URLSearchParams', URLSearchParams);
describe('URLSearchParams.prototype', URLSearchParams.prototype);
const iterProto = Object.getPrototypeOf(new URLSearchParams('a=1').keys());
describe('iterator proto', iterProto);
print(Object.getPrototypeOf(iterProto) === Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())));
print(URLSearchParams.prototype[Symbol.iterator] === URLSearchParams.prototype.entries);
print(url.URL === URL, url.URLSearchParams === URLSearchParams);
// URLPattern (the URL Pattern Standard) has its own case.
const { URLPattern, ...urlExceptPattern } = url;
describe('url', urlExceptPattern);

// constructors and brand checks
show('URL()', () => URL('http://x'));
show('USP()', () => URLSearchParams());
show('new URL()', () => new URL());
show('new USP.keys', () => new (new URLSearchParams().keys)());
show('new toString', () => new URL.prototype.toString());
for (const k of Reflect.ownKeys(URL.prototype)) {
  const d = Object.getOwnPropertyDescriptor(URL.prototype, k);
  if (d.get) show(`get ${String(k)} on {}`, () => d.get.call({}));
  if (d.get) show(`get ${String(k)} on proto obj`, () => d.get.call(Object.create(URL.prototype)));
  if (d.set) show(`set ${String(k)} on {}`, () => d.set.call({}, 'x'));
  if (typeof d.value === 'function' && k !== 'constructor') show(`${String(k)} on {}`, () => d.value.call({}));
}
for (const k of Reflect.ownKeys(URLSearchParams.prototype)) {
  const d = Object.getOwnPropertyDescriptor(URLSearchParams.prototype, k);
  if (d.get) show(`usp get ${String(k)} on {}`, () => d.get.call({}));
  if (typeof d.value === 'function' && k !== 'constructor') show(`usp ${String(k)} on {}`, () => d.value.call({}, 'a', 'b'));
  if (typeof d.value === 'function' && k !== 'constructor') show(`usp ${String(k)} on null`, () => d.value.call(null, 'a', 'b'));
}
show('iter next on {}', () => iterProto.next.call({}));
show('iter inspect on {}', () => iterProto[util.inspect.custom].call({}));
show('usp inspect on {}', () => URLSearchParams.prototype[util.inspect.custom].call({}));

// parsing
for (const [i, b] of [
  ['https://a:b@x.com:8080/p/../q?q=1#h'], ['/rel', 'http://h/a/b'], ['nope'], ['nope', 'also nope'],
  ['http://[::1]:80/'], ['file:///C:/x'], ['blob:https://x.com/uuid'], ['blob:ftp://x/y'], ['data:text/plain,hi'],
  ['HTTP://EXAMPLE.com/%7e'], ['http://ex ample.com'], ['http://xn--nxasmq6b.com'], ['http://\u00e9.com/\u00e9?\u00e9#\u00e9'],
  ['ws://x:443/'], ['wss://x:443'], ['ftp://x:21'], ['http://x:65536'], ['http://x/\ud800'], [{ toString() { return 'http://obj/'; } }],
  ['http://x?', undefined], ['http://x#', undefined], ['javascript:alert(1)'], ['mailto:a@b'], ['http://1.2.3/'],
]) {
  show(`new URL(${JSON.stringify(String(i))}, ${JSON.stringify(b)})`, () => {
    const u = b === undefined ? new URL(i) : new URL(i, b);
    return [u.href, u.origin, u.protocol, u.username, u.password, u.host, u.hostname, u.port, u.pathname, u.search, u.hash];
  });
  show(` parse`, () => { const u = URL.parse(i, b); return u && u.href; });
  show(` canParse`, () => b === undefined ? URL.canParse(i) : URL.canParse(i, b));
}
show('URL.parse()', () => URL.parse());
show('URL.canParse()', () => URL.canParse());
show('URL.parse undefined base', () => URL.parse('/x', undefined));
show('canParse undefined base', () => URL.canParse('/x', undefined));
show('canParse with base', () => URL.canParse('/x', 'http://h'));
show('new URL(sym)', () => new URL(Symbol('s')));

// setters
const sets = {
  protocol: ['ftp', 'https:', 'file', 'bad proto', 'ws'],
  username: ['us er', '', '\u00e9'],
  password: ['pa:ss', ''],
  host: ['y.com:99', 'z', '[::2]:1', 'bad host', ''],
  hostname: ['q.org', 'a:b', ''],
  port: ['81', '', 'abc', '99999', '443', '12abc'],
  pathname: ['/a b/c', 'rel', '', '/\u00e9'],
  search: ['?x=1', 'y=2', '', '?', '\ud800'],
  hash: ['#f', 'g', '', '#'],
};
for (const [k, vals] of Object.entries(sets)) {
  for (const v of vals) {
    show(`set ${k}=${JSON.stringify(v)}`, () => { const u = new URL('https://u:p@x.com:8080/p?q=1#h'); u[k] = v; return u.href; });
  }
}
show('set href bad', () => { const u = new URL('http://x'); u.href = 'nope'; return u.href; });
show('set href good', () => { const u = new URL('http://x'); u.href = 'https://y/?a=b'; return [u.href, u.searchParams.get('a')]; });
show('file setters', () => { const u = new URL('file:///x'); u.host = 'h'; u.port = '1'; u.username = 'a'; return u.href; });

// searchParams linkage
{
  const u = new URL('http://x/?a=1&b=2#h');
  const sp = u.searchParams;
  print(sp === u.searchParams, sp.size, String(sp));
  sp.append('c', '3 4');
  print(u.href, u.search);
  sp.delete('a');
  print(u.href);
  u.search = '?z=9';
  print(sp.get('z'), sp.size, u.href);
  u.hash = 'k';
  print(String(sp), u.href);
  sp.delete('z');
  print(JSON.stringify(u.href), JSON.stringify(u.search));
  u.href = 'http://y/?m=n';
  print(sp.get('m'), String(sp));
  sp.sort();
  print(JSON.stringify(u), String(u), u + '', u.toJSON());
  sp.set('m', 'o');
  print(u.toString());
}

// URLSearchParams construction
for (const init of [
  undefined, null, '', '?', '?a=1&a=2&b', 'a=1&&b=2&', '=x&y=', '%zz=%41%42&+plus+=a+b', '%E9=%C3%A9', 'a=%', '\ud800=\udc00',
  [['a', '1'], ['b', '2']], [new Set(['x', 'y'])], { a: 1, b: [2, 3], [Symbol('s')]: 1 }, new URLSearchParams('k=v'),
  new Map([['m', 'n']]), 123, true, { '\ud800': '1', '\ufffd': '2' }, function f() {},
]) {
  show(`usp ${util.inspect(init)}`, () => { const sp = new URLSearchParams(init); return [String(sp), [...sp]]; });
}
show('usp bad tuple', () => new URLSearchParams([['a']]));
show('usp bad tuple 3', () => new URLSearchParams([['a', 'b', 'c']]));
show('usp null tuple', () => new URLSearchParams([null]));
show('usp num tuple', () => new URLSearchParams([1]));
show('usp iter 3', () => new URLSearchParams([new Set([1, 2, 3])]));
show('usp bad iterator', () => new URLSearchParams({ [Symbol.iterator]: 1 }));
show('usp throwing toString', () => new URLSearchParams({ a: { toString() { throw new Error('boom'); } } }));
show('usp non-enumerable', () => String(new URLSearchParams(Object.defineProperty({ x: 1 }, 'h', { value: 2 }))));
show('usp proxy', () => String(new URLSearchParams(new Proxy({ a: 1 }, {}))));
show('usp getter record', () => String(new URLSearchParams({ get a() { return 'g'; } })));

// methods
{
  const sp = new URLSearchParams('a=1&b=2&a=3&c=4');
  show('get', () => [sp.get('a'), sp.get('z'), sp.getAll('a'), sp.getAll('z'), sp.has('a'), sp.has('a', '3'), sp.has('a', '9'), sp.has('z')]);
  show('get()', () => sp.get());
  show('getAll()', () => sp.getAll());
  show('has()', () => sp.has());
  show('delete()', () => sp.delete());
  show('append(1)', () => sp.append('x'));
  show('set(1)', () => sp.set('x'));
  show('has undefined value', () => sp.has('a', undefined));
  show('delete value', () => { const s = new URLSearchParams(sp); s.delete('a', '1'); return String(s); });
  show('delete undefined value', () => { const s = new URLSearchParams(sp); s.delete('a', undefined); return String(s); });
  show('set', () => { const s = new URLSearchParams(sp); s.set('a', 'x'); s.set('new', 'y'); return String(s); });
  show('append', () => { const s = new URLSearchParams(); s.append('a b', 'c&d=e'); s.append('\u00e9', '\ud83d\ude00'); s.append('*-._', '~!\'()'); return String(s); });
  show('foreach bad', () => sp.forEach(1));
  show('foreach', () => { const out = []; sp.forEach(function (v, k, o) { out.push(k, v, o === sp, this && this.t); }, { t: 1 }); return out; });
  show('foreach mutate', () => { const s = new URLSearchParams('a=1&b=2'); const out = []; s.forEach((v, k) => { out.push(k); if (k === 'a') s.append('c', '3'); }); return out; });
  show('keys/values/entries', () => [[...sp.keys()], [...sp.values()], [...sp.entries()], [...sp]]);
  show('iter mutate', () => { const s = new URLSearchParams('a=1&b=2&c=3'); const out = []; for (const [k] of s) { out.push(k); if (k === 'a') s.delete('b'); } return out; });
  show('iter result', () => { const it = new URLSearchParams('a=1').entries(); return [it.next(), it.next(), it.next()]; });
  show('size', () => new URLSearchParams('a&b&c').size);
}
// sort, both algorithms, stability, UTF-16 order
{
  const small = new URLSearchParams('z=1&a=2&\ud83d\ude00=3&\uffff=4&a=5&b=6&A=7');
  small.sort();
  print('sort small', [...small.keys()].map((k) => k.codePointAt(0).toString(16)).join(','), [...small.values()].join(','));
  const big = new URLSearchParams();
  for (let i = 0; i < 130; i++) big.append(String.fromCharCode(97 + ((i * 7) % 26)) + (i % 3 ? '\ud83d\ude00' : '\uffff'), String(i));
  big.sort();
  print('sort big', [...big].map(([k, v]) => `${k.charCodeAt(0)}.${k.charCodeAt(1)}:${v}`).join(' '));
}

// inspect
{
  const u = new URL('https://a:b@x.com:8080/p?q=1&r=2#h');
  print(util.inspect(u));
  print(util.inspect(u, { showHidden: true }));
  print(util.inspect(u, { depth: -1 }));
  print(util.inspect({ u }, { depth: 0 }));
  print(util.inspect(u.searchParams));
  print(util.inspect(new URLSearchParams()));
  print(util.inspect(new URLSearchParams('a=' + 'x'.repeat(80) + '&b=2')));
  print(util.inspect({ sp: u.searchParams }, { depth: 0 }));
  print(util.inspect(u.searchParams.keys()), util.inspect(u.searchParams.values()), util.inspect(u.searchParams.entries()));
  const it = u.searchParams.entries();
  it.next();
  print(util.inspect(it));
  print(util.inspect(new URLSearchParams('a=' + 'y'.repeat(80) + '&b=2').entries()));
  print(util.inspect({ it }, { depth: 0 }));
  print(util.inspect(u.searchParams, { colors: true }));
  class MyURL extends URL { extra = 1; }
  const m = new MyURL('http://m/');
  print(util.inspect(m), m instanceof URL, m.href, JSON.stringify(Object.keys(m)));
  class MyParams extends URLSearchParams {}
  print(util.inspect(new MyParams('a=b')));
  print(Object.prototype.toString.call(u), Object.prototype.toString.call(u.searchParams), Object.prototype.toString.call(it));
  print(JSON.stringify(Object.keys(u)), JSON.stringify({ u }));
}

// cloning
show('clone URL', () => structuredClone(new URL('http://x')));
show('clone USP', () => structuredClone(new URLSearchParams('a=b')));

// object URLs
{
  const blob = new Blob(['hello'], { type: 'text/plain' });
  const id = URL.createObjectURL(blob);
  print(/^blob:nodedata:[0-9a-f-]{36}$/.test(id));
  const back = resolveObjectURL(id);
  print(back instanceof Blob, back && back.size, back && back.type);
  URL.revokeObjectURL(id);
  print(resolveObjectURL(id));
  show('createObjectURL bad', () => URL.createObjectURL('x'));
  show('revokeObjectURL()', () => URL.revokeObjectURL());
  show('revokeObjectURL junk', () => URL.revokeObjectURL('junk'));
}

// helpers
for (const p of ['file:///a/b%20c', 'file:///a%2fb', 'file:///a%2Fb', 'file://host/a', 'http://x/a', 'file:///%E9', 'file:///C:/x', 'file:///a%5cb']) {
  show(`fileURLToPath ${p}`, () => url.fileURLToPath(p));
  show(`fileURLToPath URL ${p}`, () => url.fileURLToPath(new URL(p)));
  show(`fileURLToPath win ${p}`, () => url.fileURLToPath(p, { windows: true }));
}
show('fileURLToPath 1', () => url.fileURLToPath(1));
show('fileURLToPath urlish', () => url.fileURLToPath({ href: 'file:///x', protocol: 'file:', hostname: '', pathname: '/x%20y' }));
show('fileURLToPath legacy', () => url.fileURLToPath(url.parse('file:///x')));
show('fileURLToPath unc', () => url.fileURLToPath('file://srv/share/x', { windows: true }));
show('fileURLToPath xn', () => url.fileURLToPath('file://xn--nxasmq6b/x', { windows: true }));
show('fileURLToPath rel win', () => url.fileURLToPath('file:///x', { windows: true }));
for (const p of ['/a/b', '/a/b/', 'rel/x', '/a b#c?d%e\n\t\r\\', '/\u00e9', '/a/../b', '']) {
  show(`pathToFileURL ${JSON.stringify(p)}`, () => cwdless(url.pathToFileURL(p).href));
}
for (const p of ['C:\\a\\b', 'C:\\a\\b\\', 'C:/a/b', '\\\\srv\\share\\x', '\\\\?\\UNC\\srv\\share\\x', '\\\\srv', '\\\\\\x', 'c:\\a b%#']) {
  show(`pathToFileURL win ${JSON.stringify(p)}`, () => url.pathToFileURL(p, { windows: true }).href);
}
show('pathToFileURL 1', () => url.pathToFileURL(1));
show('urlToHttpOptions', () => url.urlToHttpOptions(new URL('http://us%20er:p%40ss@[::1]:81/p?q#h')));
show('urlToHttpOptions plain', () => url.urlToHttpOptions(new URL('https://x/')));
show('urlToHttpOptions obj', () => url.urlToHttpOptions(Object.assign(new URL('https://x/'), { custom: 1 })));
for (const d of ['xn--nxasmq6b.com', 'ñ.com', 'EXAMPLE.com', 'a b', '', '[::1]', 'xn--', '\ud800.com']) {
  show(`domainToASCII ${JSON.stringify(d)}`, () => url.domainToASCII(d));
  show(`domainToUnicode ${JSON.stringify(d)}`, () => url.domainToUnicode(d));
}
show('domainToASCII()', () => url.domainToASCII());
show('domainToUnicode()', () => url.domainToUnicode());
