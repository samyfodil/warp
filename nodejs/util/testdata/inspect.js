// util.inspect over every kind of value node formats specially, with its options, compared with
// node's own output.
const util = require('util');
const { inspect } = util;
const show = (v, opts) => print(opts === undefined ? inspect(v) : inspect(v, opts));
// A thrown or constructed error's stack names the engine's frames; drop them, keep the header.
const noFrames = (s) => s.split('\n').filter((l) => !/^\s+at /.test(l)).join('\n');

print('--- primitives');
for (const v of [0, -0, 1.5, -1e21, NaN, Infinity, -Infinity, 10n, -(2n ** 70n), true, false,
  undefined, null, Symbol('desc'), Symbol(), Symbol.iterator, Symbol.for('reg')]) show(v);
show(1234567.891, { numericSeparator: true });
show(-1234567n, { numericSeparator: true });

print('--- strings');
for (const s of ['', 'a', "it's", 'say "hi"', 'both \' and "', 'all \' " `', 'all \' " ${x}',
  'tab\there\nnew', '\x00\x01\x7f\x9f', 'back\\slash', 'é ü 中文 😀', 'lone \ud800 surrogate',
  'lone \udc00 low']) show(s);
show('x'.repeat(30), { maxStringLength: 10 });
show({ text: 'first line of text\nsecond line of the same text\nthird line, a bit longer than that' });
show(['a string that is long enough to wrap the line when it is combined with more words', 'b']);
show('a'.repeat(200));

print('--- arrays');
show([]);
show([1, 2, 3]);
show(['a', 'b']);
show([1, , 3]);
show(new Array(5));
show([, , 1, , , 2, ,]);
const withExtra = [1, 2];
withExtra.foo = 'bar';
withExtra[-1] = 'neg';
show(withExtra);
const onlyExtra = [];
onlyExtra.x = 1;
show(onlyExtra);
show(Array.from({ length: 120 }, (_, i) => i));
show(Array.from({ length: 26 }, (_, i) => String.fromCharCode(97 + i).repeat(i % 5 + 1)));
show(Array.from({ length: 30 }, (_, i) => i * 37 % 1000));
show(Array.from({ length: 12 }, (_, i) => 'item number ' + i));
show([[1, [2, [3, [4, [5]]]]]]);
show([{ a: 1, b: { c: { d: 1 } } }]);
show(Array.from({ length: 8 }, (_, i) => ({ id: i })));
show([1, 2, 3], { maxArrayLength: 2 });
show([1, 2, 3], { maxArrayLength: 0 });
const sparseLong = [];
sparseLong[150] = 1;
show(sparseLong);
class MyArray extends Array {}
show(MyArray.from([1, 2]));
show(Object.setPrototypeOf([1, 2], null));

print('--- objects');
show({});
show({ a: 1, b: 'two', c: [3], d: { e: null } });
show({ a: { b: { c: { d: { e: 1 } } } } });
show({ 'a-b': 1, 1: 2, valid_id: 3, $dollar: 4, 'with space': 5, '': 6, __proto__x: 7 });
show({ ['__proto__']: 1 });
show({ [Symbol('sym')]: 1, [Symbol()]: 2, [Symbol.iterator]: 3, plain: 4 });
const hidden = { visible: 1 };
Object.defineProperty(hidden, 'hidden', { value: 2, enumerable: false });
Object.defineProperty(hidden, Symbol('hiddenSym'), { value: 3, enumerable: false });
show(hidden);
show(hidden, { showHidden: true });
show({ longPropertyNameNumberOne: 'value one', longPropertyNameNumberTwo: 'value two', three: 3 });
show({ a: 1, b: 2, c: 3, d: 4, e: 5, f: 6, g: 7, h: 8, i: 9, j: 10, k: 11, l: 12, m: 13, n: 14, o: 15, p: 16, q: 17, r: 18 });
show({ outer: { inner: { list: [1, 2, 3], name: 'nested object with a longish string value' } } });
show(Object.create(null));
const nullProto = Object.create(null);
nullProto.a = 1;
show(nullProto);
show(Object.create(Object.create(null)));
show({ [Symbol.toStringTag]: 'Tagged' });
const tagged = {};
Object.defineProperty(tagged, Symbol.toStringTag, { value: 'Hidden' });
tagged.x = 1;
show(tagged);
show({ undef: undefined, fn() {}, arrow: () => 1 });

print('--- circular');
const circ = { name: 'root' };
circ.self = circ;
show(circ);
const a = { name: 'a' };
const b = { name: 'b', a };
a.b = b;
a.list = [a, b];
show(a);
const arr = [1];
arr.push(arr);
show(arr);
const m = new Map();
m.set('me', m);
show(m);
const two = { x: {}, y: {} };
two.x.y = two.y;
two.y.x = two.x;
show(two);

print('--- classes');
class Foo {
  constructor() {
    this.x = 1;
  }
}
class Bar extends Foo {}
class Empty {}
class WithTag {
  get [Symbol.toStringTag]() {
    return 'Custom';
  }
}
show(new Foo());
show(new Bar());
show(new Empty());
show(new WithTag());
show(Object.create(Foo.prototype));
show(Object.create(Object.create(Foo.prototype)));
show({ inst: new Foo(), cls: Foo });
function OldStyle() {
  this.v = 1;
}
show(new OldStyle());
show(new (class {})());

print('--- functions');
show(function named() {});
show(function () {});
show(() => {});
show(async function asyncFn() {});
show(function* gen() {});
show(async function* agen() {});
show(async () => {});
show(Math.max);
show(function f() {}.bind(null));
show(Foo);
show(Bar);
show(class {});
show(class extends Foo {});
const withProps = function withProps() {};
withProps.prop = 1;
show(withProps);
const nullFn = function nullFn() {};
Object.setPrototypeOf(nullFn, null);
show(nullFn);
show([function inArray() {}, class InArray {}]);

print('--- getters and setters');
const acc = {
  get g() { return 1; },
  set s(v) {},
  get gs() { return 'str'; },
  set gs(v) {},
  get obj() { return { deep: true }; },
  get thrower() { throw new Error('nope'); },
  get nul() { return null; },
};
show(acc);
show(acc, { getters: true });
show(acc, { getters: 'get' });
show(acc, { getters: 'set' });

print('--- errors');
const e1 = new Error('boom');
e1.stack = 'Error: boom\n    at fn (file.js:1:2)\n    at other (file.js:3:4)';
show(e1);
e1.code = 'E_CODE';
e1.extra = { n: 1 };
show(e1);
show({ nested: e1 });
const e2 = new TypeError('bad type');
e2.stack = 'TypeError: bad type';
show(e2);
const e3 = new RangeError('no stack');
e3.stack = '';
show(e3);
const e4 = new Error('named');
e4.name = 'CustomName';
e4.stack = 'CustomName: named\n    at x (y.js:1:1)';
show(e4);
class MyError extends Error {}
const e5 = new MyError('mine');
e5.stack = 'Error: mine\n    at z (z.js:1:1)';
show(e5);
const e6 = new Error('with cause', { cause: 'the cause' });
e6.stack = 'Error: with cause\n    at w (w.js:1:1)';
show(e6);
const agg = new AggregateError([new Error('one')], 'many');
agg.stack = 'AggregateError: many\n    at q (q.js:1:1)';
agg.errors[0].stack = 'Error: one\n    at r (r.js:1:1)';
show(agg);
print(noFrames(inspect(new Error('real stack'))));
print(noFrames(inspect(new SyntaxError('syntax'))));
try {
  throw new TypeError('thrown');
} catch (err) {
  print(noFrames(inspect(err)));
}
const nullErr = new Error('null proto');
nullErr.stack = 'Error: null proto\n    at n (n.js:1:1)';
Object.setPrototypeOf(nullErr, null);
show(nullErr);

print('--- dates and regexps');
show(new Date(0));
show(new Date(1700000000123));
show(new Date(NaN));
const dated = new Date(0);
dated.prop = 1;
show(dated);
show(/ab+c/gi);
show(new RegExp('a/b', 'y'));
const re = /x/;
re.extra = true;
show(re);
show(Object.setPrototypeOf(/y/, null));

print('--- maps and sets');
show(new Map());
show(new Map([['a', 1], [{ k: 1 }, [2]], [NaN, undefined]]));
show(new Set());
show(new Set([1, 'two', { three: 3 }]));
show(new Map([[1, new Map([[2, new Map([[3, new Map([[4, 5]])]])]])]]));
const bigSet = new Set(Array.from({ length: 105 }, (_, i) => i));
show(bigSet);
const mapExtra = new Map([[1, 2]]);
mapExtra.extra = true;
show(mapExtra);
class MyMap extends Map {}
show(new MyMap([[1, 2]]));
const key = { k: 1 };
const wm = new WeakMap([[key, 'v']]);
const ws = new WeakSet([key]);
show(wm);
show(ws);
show(wm, { showHidden: true });
show(ws, { showHidden: true });
const src = new Map([[1, 'a'], [2, 'b'], [3, 'c']]);
show(src.entries());
show(src.keys());
show(src.values());
const partial = src.entries();
partial.next();
show(partial);
const done = src.keys();
[...done];
show(done);
const set = new Set(['x', 'y']);
show(set.values());
show(set.entries());
show(src[Symbol.iterator]());

print('--- promises');
show(Promise.resolve(1));
show(Promise.resolve({ a: [1, 2] }));
show(new Promise(() => {}));
show(Promise.reject(42).catch(() => {}));
const rej2 = Promise.reject('reason');
rej2.catch(() => {});
show(rej2);
const pWithProp = Promise.resolve(2);
pWithProp.label = 'x';
show(pWithProp);
show((async () => 5)());

print('--- typed arrays and buffers');
show(new Uint8Array([1, 2, 3]));
show(new Float64Array([1.5, -0, NaN]));
show(new BigInt64Array([1n, -2n]));
show(new Int16Array(0));
show(new Uint16Array(120));
show(new Uint8Array(2), { showHidden: true });
const taExtra = new Int8Array(2);
taExtra.p = 1;
show(taExtra);
show(new ArrayBuffer(4));
show(new Uint8Array([1, 2, 3, 4, 5]).buffer);
show(new ArrayBuffer(120));
show(new DataView(new ArrayBuffer(3), 1));
show(new SharedArrayBuffer(2));
show(Buffer.from('wa'));
show(Buffer.alloc(0));
show(Buffer.alloc(60, 1));
const bufExtra = Buffer.from('ab');
bufExtra.tag = 'x';
show(bufExtra);
show({ buf: Buffer.from([255, 0]) });

print('--- boxed primitives');
show(new Number(3));
show(new Number(-0));
show(new String('abc'));
const boxedStr = new String('ab');
boxedStr.extra = 1;
show(boxedStr);
show(new Boolean(false));
show(Object(Symbol('boxed')));
show(Object(5n));
class MyNumber extends Number {}
show(new MyNumber(7));

print('--- proxies');
const target = { t: 1 };
const handler = { get: () => 'trapped' };
show(new Proxy(target, handler));
show(new Proxy(target, handler), { showProxy: true });
show(new Proxy([1, 2], {}));
show(new Proxy(function pf() {}, {}));
const { proxy: revokedProxy, revoke } = Proxy.revocable({}, {});
revoke();
show(revokedProxy);
show(new Proxy(new Proxy({}, {}), {}), { showProxy: true });
show({ nested: new Proxy({ n: 1 }, {}) }, { showProxy: true, depth: 0 });

print('--- arguments');
(function () {
  show(arguments);
})(1, 'two');
(function () {
  show(arguments);
})();

print('--- custom inspect');
const custom = { [inspect.custom]: () => 'CUSTOM' };
show(custom);
show({ wrapped: custom });
show({ [inspect.custom]: () => ({ replaced: true }) });
show({ [inspect.custom]: (depth, options, insp) => `depth=${depth} compact=${options.compact} same=${insp === inspect}` });
show({ nested: { [inspect.custom]: (depth) => `depth=${depth}` } });
show({ a: { [inspect.custom]: () => 'line one\nline two' } });
show({ [inspect.custom]() { return this; }, x: 1 });
show(custom, { customInspect: false });
const legacyInspect = { inspect() { return 'legacy'; } };
show(legacyInspect);

print('--- options');
const deep = { l1: { l2: { l3: { l4: { l5: {} } } } }, arr: [[[[['deep']]]]] };
show(deep, { depth: 0 });
show(deep, { depth: 1 });
show(deep, { depth: null });
show(deep, { depth: Infinity });
show(deep, { depth: -1 });
show({ a: 1, b: [1, 2, { c: 3 }] }, { compact: false });
show({ a: 1, b: [1, 2, { c: 3 }] }, { compact: true });
show({ a: 1, b: [1, 2, { c: 3 }] }, { compact: 1 });
show({ a: { b: { c: {} } } }, { compact: 0 });
show({ a: 'x'.repeat(30), b: 'y'.repeat(30), c: 'z'.repeat(30) }, { compact: true });
show({ a: 'x'.repeat(30), b: 'y'.repeat(30) }, { breakLength: Infinity });
show({ a: 1, b: 2 }, { breakLength: 5 });
show({ c: 1, a: 2, b: { z: 1, y: 2 } }, { sorted: true });
show(new Map([['b', 1], ['a', 2]]), { sorted: true });
show(new Set(['b', 'a']), { sorted: true });
show({ c: 1, a: 2, b: 3 }, { sorted: (x, y) => (x < y ? 1 : -1) });
show([1, 'a', { b: null, u: undefined }, Symbol('s'), 1n, true, new Date(0), /r/], { colors: true });
show(new Map([[1, 'x']]), { colors: true });
show(e1, { colors: true });
show({ a: 1 }, false);
print(inspect({ a: { b: { c: {} } } }, false, 0));
print(inspect({ a: { b: { c: { d: {} } } } }, false, null));
print(inspect({ a: 1 }, false, 2, true));
show({ arr: new Array(200).fill(0) }, { maxArrayLength: 3 });
show('abcdef', { maxStringLength: 3 });
show(['abc'], { maxStringLength: null });
show({ k: 1 }, { unknownOption: 1 });
show(null, { stylize: (s) => `<${s}>` });
print(typeof inspect.defaultOptions, inspect.defaultOptions.depth, inspect.defaultOptions.breakLength);
print(inspect.custom === Symbol.for('nodejs.util.inspect.custom'));
print(JSON.stringify(Object.keys(inspect.colors).slice(0, 5)), inspect.styles.number);
print(util.stripVTControlCharacters('\u001b[31mred\u001b[39m'));

print('--- format');
print(util.format('%s|%s|%s|%s|%s|%s', 'str', 42, 42n, -0, null, undefined));
print(util.format('%s', { a: { b: { c: 1 } } }));
print(util.format('%s', [1, [2, [3]]]));
print(util.format('%s', new Error('in format').message));
print(util.format('%s', { toString() { return 'custom toString'; } }));
print(util.format('%s', Symbol('sym')));
print(util.format('%s', new Date(0).getTime()));
print(util.format('%s', class A {}));
print(util.format('%s', function fn() {}));
print(util.format('%d|%d|%d|%d|%d|%d', 42, '42', 1.5, 7n, Symbol('x'), {}));
print(util.format('%i|%i|%i|%i|%i', 42.9, '0x10', -3.9, 9n, Symbol('x')));
print(util.format('%f|%f|%f|%f', 1.5, '2.25abc', 'x', Symbol('y')));
print(util.format('%j|%j|%j', { a: [1, 'b'] }, 'str', undefined));
const circJ = {};
circJ.c = circJ;
print(util.format('%j', circJ));
print(util.format('%o', { a: [1, 2], f() {} }));
print(util.format('%O', { a: { b: { c: { d: 1 } } } }));
print(util.format('%o', [1, 2, 3]));
print(util.format('%c%s', 'color: red', 'styled'));
print(util.format('100%% sure %s', 'yes'));
print(util.format('%x %s', 'a'));
print(util.format('%s'));
print(util.format('%s %s', 'only one'));
print(util.format('no specifiers', 'extra', 1, { a: 1 }, ['x']));
print(util.format(1, 2, '3'));
print(util.format({ a: 1 }, 'b'));
print(util.format());
print(util.format(''));
print(util.format('%'));
print(util.format('a%'));
print(util.format('%s%', 'x'));
print(util.format('%d', 1234567), util.formatWithOptions({ numericSeparator: true }, '%d', 1234567));
print(util.formatWithOptions({ compact: false }, { a: 1 }));
print(util.formatWithOptions({ colors: true }, 'x %O', 1));
try {
  util.formatWithOptions(null, 'x');
} catch (err) {
  print(err.name, err.code, err.message);
}
print(util.format('%s', 'a\nb'), util.format('a\nb', 'c\nd'));
