// querystring against node: parse and stringify over node's own test tables' kinds of input,
// custom separators, maxKeys, custom codecs, escape / unescape / unescapeBuffer, replaced module
// methods (node calls them through the module), and the module's shape.
const qs = require('querystring');
const show = (v) => JSON.stringify(v, (k, x) => typeof x === 'bigint' ? `${x}n` : x);
print(Object.keys(qs).join(), qs.encode === qs.stringify, qs.decode === qs.parse);
for (const k of Object.keys(qs)) print(k, qs[k].name, qs[k].length, 'prototype' in qs[k], Reflect.ownKeys(qs[k]).join());
const parses = ['', 'a', 'a=', '=a', 'a=b', 'a=b&c=d', 'a=1&a=2&a=3', '&&a=b&&', 'a=b=c', 'a%20b=c%20d', 'a+b=c+d', 'a%2Bb=%26',
  '%E2%82%AC=%F0%9F%98%80', 'bad=%E2%82', 'bad=%zz', 'x=%', 'x=%4', 'x=%41', '__proto__=1', 'constructor=2&hasOwnProperty=3',
  'a[]=1&a[]=2', 'a=b;c=d', 'é=ü', '%=%', 'a=%2', '?a=b', 'a&b&c', 'a=1&&b=2', 'a==b', '+', '%2', 'a=%c3%a9'];
for (const s of parses) print('parse', show(s), show(qs.parse(s)), Object.getPrototypeOf(qs.parse(s)));
for (const [s, sep, eq] of [['a:b;c:d', ';', ':'], ['a=>b<>c=>d', '<>', '=>'], ['a=b&c=d', '', ''], ['a1b2c', 2, 1], ['a==b&&c==d', '&&', '=='], ['a=b&c', {toString: () => '&'}, null]]) {
  print('parse sep', show([s, String(sep), String(eq)]), show(qs.parse(s, sep, eq)));
}
for (const maxKeys of [undefined, 0, 1, 2, -1, 2.5, '1', NaN]) print('maxKeys', String(maxKeys), show(qs.parse('a=1&b=2&c=3&d=4', null, null, { maxKeys })));
print('custom decode', show(qs.parse('a=%41&b=c+d', null, null, { decodeURIComponent: (s) => `<${s}>` })));
print('throwing decode', show(qs.parse('a=%41&b=%zz', null, null, { decodeURIComponent: () => { throw new Error('x'); } })));
for (const v of ['a', 1, 1e21, -0, NaN, Infinity, true, 10n, null, undefined, {}, [1, 2], () => 1, Symbol.iterator]) {
  try { print('stringify', show(qs.stringify({ k: v }))); } catch (e) { print('stringify throws', e.message); }
}
print(qs.stringify({ a: [1, 'x y', ''], b: [], c: 'é€😀', 'k ey': '!\'()*-._~' }), qs.stringify({ a: 1, b: 2 }, ';', ':'), qs.stringify({ a: [] , b: 1}));
print(qs.stringify('str'), show(qs.stringify(null)), qs.stringify([1, 2]), qs.stringify({ a: 1 }, '', ''));
print('custom encode', qs.stringify({ a: 'x y', b: [1, 2] }, null, null, { encodeURIComponent: (s) => `[${s}]` }));
for (const s of ['abc', 'a b', 'é', '😀', '!\'()*-._~', 'a&b=c', 10, {}, null, [1, 2], true]) print('escape', show(s), qs.escape(s));
try { qs.escape('\ud800'); } catch (e) { print('escape lone', e.name, e.code, e.message); }
try { qs.escape(Symbol('s')); } catch (e) { print('escape symbol', e.message); }
for (const s of ['a%20b', 'a+b', '%E2%82%AC', '%E2%82', '%zz', '%', 'abc%4', '%%41']) print('unescape', show(s), show(qs.unescape(s)), show(qs.unescape(s, true)), show([...qs.unescapeBuffer(s, true)]));
print('unescapeBuffer', qs.unescapeBuffer('%41%42c').constructor.name, qs.unescapeBuffer('abc').length, show([...qs.unescapeBuffer('é€')]));
try { qs.unescapeBuffer(123); } catch (e) { print(e.code, e.message); }
const origEscape = qs.escape, origUnescape = qs.unescape;
qs.escape = (s) => `{${s}}`;
print('replaced escape', qs.stringify({ a: 'b', n: 5 }));
qs.escape = origEscape;
qs.unescape = (s) => s.toUpperCase();
print('replaced unescape', show(qs.parse('a=b%20c&d=e')));
qs.unescape = origUnescape;
qs.unescapeBuffer = () => Buffer.from('replaced');
print('replaced unescapeBuffer', qs.unescape('%zz'));
