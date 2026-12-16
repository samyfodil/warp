// internal/util/inspect, node's lib/internal/util/inspect.js: every export's shape, and every place
// inspect, format and their helpers run JavaScript the caller gave them (options' getters and
// conversions, custom inspectors, stylize, constructors' names and Symbol.hasInstance, getters,
// toStringTag, iterators, proxies' traps, errors' fields, %s's toString and %j's toJSON), with
// what each sees and the node frames of what is thrown there. Under node it runs with
// --expose-internals; warp's test hands it the module.
const ins = globalThis.internalInspect ?? require('internal/util/inspect');
const util = require('util');
const { inspect, format, formatWithOptions } = ins;
Error.stackTraceLimit = 50;
// The V8 of node 23 names a method call on a function "Function" (at Function.set) and a generator
// method's step "Generator.next"; V8 14, whose stack traces warp's engine has, names them by the
// function's name.
const v8Name = (l) =>
  l
    .replace(/^Function\.(?=(?:get|set) \(node:internal\/util\/inspect:)/, 'inspect.')
    .replace(/^Function\.(?=ErrorPrepareStackTrace \(node:internal\/errors:)/, 'Error.')
    .replace(/^Function\.(?=get \()/, 'f.')
    .replace(/^Generator\.next \(<anonymous>\)/, '[Symbol.iterator].next (<anonymous>)');
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = v8Name(l.slice(3));
    if (/^(show|main|run|t) /.test(l) || /node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
    out.push(l.includes('node:') || l.includes('<anonymous>') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const t = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', typeof v === 'string' ? JSON.stringify(v.split(process.cwd()).join('<cwd>')) : String(v));
  } catch (e) {
    print(label, head(e), '|', e && e.code, '|', frames(e));
  }
};
const where = () => frames(new Error());
const boom = (what) => {
  throw new Error(what);
};
const isCtor = (f) => {
  try {
    Reflect.construct(String, [], f);
    return true;
  } catch {
    return false;
  }
};
const shape = (f) => {
  let s = `${typeof f} ${f.name} ${f.length} own:${Reflect.ownKeys(f).map(String).join('/')} ctor:${isCtor(f)}`;
  if (f.prototype) s += ` proto:${Reflect.ownKeys(f.prototype).map(String).join('/')}`;
  return s;
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const v = (x) => (typeof x === 'function' ? 'fn:' + x.name : x !== null && typeof x === 'object' ? 'object' : String(x));
  return Object.keys(d).map((x) => `${x}=${v(d[x])}`).join(',');
};

print('--- exports');
print(Object.keys(ins).join(','));
for (const k of Object.keys(ins)) {
  const v = ins[k];
  print(k, typeof v === 'function' ? shape(v) : typeof v);
}
print('inspect own', Reflect.ownKeys(inspect).map(String).join(','));
for (const k of ['custom', 'defaultOptions', 'colors', 'styles']) print('inspect.' + k, desc(inspect, k));
print('defaultOptions', JSON.stringify(ins.inspectDefaultOptions), Object.isSealed(ins.inspectDefaultOptions),
  ins.inspectDefaultOptions === inspect.defaultOptions);
print('colors proto', Object.getPrototypeOf(inspect.colors), Object.keys(inspect.colors).join(','));
print('colors hidden', Reflect.ownKeys(inspect.colors).filter((k) => !Object.keys(inspect.colors).includes(k)).join(','));
print('alias', desc(inspect.colors, 'grey'), inspect.colors.grey === inspect.colors.gray);
print('styles', Object.getPrototypeOf(inspect.styles), JSON.stringify(inspect.styles));
print('util', util.inspect === inspect, util.format === format, util.formatWithOptions === formatWithOptions,
  util.stripVTControlCharacters === ins.stripVTControlCharacters);

print('--- the helpers');
for (const s of ['abc', '\x1b[31mred\x1b[39m', '中文', 'é', '​zero', '😀', 'a\x00b', '\u{1F468}‍\u{1F469}', 'ｱｲ', '\x9b1mX']) {
  print(JSON.stringify(s), ins.getStringWidth(s), ins.getStringWidth(s, false), JSON.stringify(ins.stripVTControlCharacters(s)));
}
for (const c of [0, 0x1f, 0x20, 0x7f, 0x9f, 0xa0, 0x300, 0x36f, 0x200b, 0x2010, 0xfe0f, 0xe0100, 0x41]) print('zw', c.toString(16), ins.isZeroWidthCodePoint(c));
t('getStringWidth(5)', () => ins.getStringWidth(5));
t('getStringWidth(5,false)', () => ins.getStringWidth(5, false));
t('stripVT(1)', () => ins.stripVTControlCharacters(1));
t('stripVT obj', () => ins.stripVTControlCharacters({ toString: () => boom('ts') }));
print('isr', JSON.stringify(ins.identicalSequenceRange(['a', 'b', 'c', 'd', 'e', 'f'], ['x', 'b', 'c', 'd', 'e', 'f'])));
print('isr', JSON.stringify(ins.identicalSequenceRange(['a', 'b', 'c'], ['a', 'b', 'c'])));
print('isr', JSON.stringify(ins.identicalSequenceRange(['q', 'a', 'b', 'c', 'd', 'z'], ['a', 'b', 'c', 'd', 'e'])));
t('isr undefined', () => ins.identicalSequenceRange(undefined, []));
t('isr getter', () => ins.identicalSequenceRange({ get length() { return boom('len'); } }, []));

print('--- inspect options');
t('opts ownKeys', () => inspect(1, new Proxy({}, { ownKeys: () => boom('ownKeys') })));
t('opts getter', () => inspect(1, { get depth() { return boom('depth get'); } }));
t('opts proxy get', () => inspect(1, new Proxy({ depth: 1, colors: 1 }, { get: (o, k) => boom('get ' + String(k)) })));
t('legacy', () => inspect({ a: { b: { c: { d: 1 } } } }, false, 0, false));
t('legacy depth', () => inspect({ a: { b: { c: { d: 1 } } } }, true, 5));
t('legacy undefined', () => inspect({ a: { b: { c: { d: 1 } } } }, undefined, undefined, true));
t('depth valueOf', () => inspect({ a: {} }, { depth: { valueOf: () => boom('depth valueOf') } }));
{
  let n = 0;
  t('depth valueOf count', () => inspect({ a: { b: { c: {} } }, d: [1, { e: 1 }] }, { depth: { valueOf() { n++; return 1; } } }));
  print('valueOf calls', n);
}
t('depth string', () => inspect({ a: { b: { c: {} } } }, { depth: '1' }));
t('depth null', () => inspect({ a: { b: { c: { d: { e: {} } } } } }, { depth: null }));
t('depth -1', () => inspect({ a: 1 }, { depth: -1 }));
t('depth Infinity', () => inspect([[[[[[1]]]]]], { depth: Infinity }));
t('maxArrayLength valueOf', () => inspect([1, 2, 3], { maxArrayLength: { valueOf: () => boom('mal') } }));
t('maxArrayLength 1n', () => inspect([1, 2, 3], { maxArrayLength: 1n }));
t('maxArrayLength set', () => inspect(new Set([1, 2, 3]), { maxArrayLength: 1 }));
t('maxArrayLength map', () => inspect(new Map([[1, 2], [3, 4]]), { maxArrayLength: 0 }));
t('maxArrayLength null', () => inspect(Array(130).fill(0), { maxArrayLength: null }).length);
t('maxArrayLength -1', () => inspect([1, 2], { maxArrayLength: -1 }));
t('maxArrayLength str', () => inspect([1, 2, 3], { maxArrayLength: '2' }));
t('maxStringLength valueOf', () => inspect('abcdef', { maxStringLength: { valueOf: () => boom('msl') } }));
t('maxStringLength 2', () => inspect('abcdef', { maxStringLength: 2 }));
t('maxStringLength null', () => inspect('abcdef', { maxStringLength: null }));
t('maxStringLength pair', () => inspect('a\u{1F600}b', { maxStringLength: 2 }));
t('breakLength valueOf', () => inspect({ a: 1 }, { breakLength: { valueOf: () => boom('bl') } }));
t('breakLength 10', () => inspect({ alpha: 1, beta: 2, gamma: 3 }, { breakLength: 10 }));
t('breakLength Infinity', () => inspect({ a: 'x'.repeat(100), b: ['y'.repeat(50)] }, { breakLength: Infinity }));
t('compact x', () => inspect({ a: { b: 1 } }, { compact: 'x' }));
t('compact false', () => inspect({ a: { b: 1 }, c: [1, 2] }, { compact: false }));
t('compact true', () => inspect({ a: { b: 1 }, c: [1, 2], d: 'x'.repeat(90) }, { compact: true }));
t('compact 1', () => inspect({ a: { b: { c: 1 } } }, { compact: 1 }));
t('compact true long', () => inspect({ key: 'v'.repeat(70), other: 'w'.repeat(10) }, { compact: true }));
t('sorted throws', () => inspect({ b: 1, a: 2 }, { sorted: () => boom('cmp') }));
t('sorted 1', () => inspect({ b: 1, a: 2 }, { sorted: 1 }));
t('sorted fn', () => inspect({ b: 1, a: 2, c: 3 }, { sorted: (x, y) => (x < y ? 1 : -1) }));
t('sorted array', () => inspect(Object.assign([3, 1], { b: 1, a: 2 }), { sorted: true }));
t('sorted set', () => inspect(new Set(['b', 'a']), { sorted: true }));
t('sorted map', () => inspect(new Map([['b', 1], ['a', 2]]), { sorted: true }));
t('getters throw', () => inspect({ get x() { return boom('gx'); } }, { getters: true }));
t('getters frames', () => inspect({ get x() { return where(); } }, { getters: true }));
t('getters get', () => inspect({ get x() { return 1; }, get y() { return 2; }, set y(v) {} }, { getters: 'get' }));
t('getters set', () => inspect({ get x() { return 1; }, get y() { return { z: 2 }; }, set y(v) {} }, { getters: 'set' }));
t('getters null', () => inspect({ get x() { return null; } }, { getters: true }));
t('getters obj', () => inspect({ get x() { return { a: [1] }; } }, { getters: true }));
t('getters str', () => inspect({ get x() { return 'q'; } }, { getters: true }));
t('getters other', () => inspect({ get x() { return 1; } }, { getters: 'other' }));
t('setter only', () => inspect({ set x(v) {} }));
t('stylize', () => inspect({ a: 1, b: 'x', c: [null, undefined] }, { stylize: (s, k) => `<${k}:${s}>` }));
t('stylize throws', () => inspect({ a: 1 }, { stylize: () => boom('stylize') }));
t('stylize frames', () => inspect([1], { stylize: (s) => where() }));
t('colors', () => inspect({ a: 1, b: 'x', c: null, d: undefined, e: Symbol('s'), f: 1n, g: new Date(0), h: /x/, i: true, j: [] }, { colors: true }));
t('colors nested', () => inspect({ k: { l: { m: { n: 1 } } }, f() {}, s: new Set([1]) }, { colors: true }));
{
  const saved = inspect.styles.number;
  inspect.styles.number = 'red';
  t('styles changed', () => inspect([1, 'a'], { colors: true }));
  inspect.styles.number = 'nope';
  t('styles unknown color', () => inspect([1], { colors: true }));
  inspect.styles.number = saved;
  const red = Object.getOwnPropertyDescriptor(inspect.colors, 'yellow');
  Object.defineProperty(inspect.colors, 'yellow', { get: () => boom('yellow'), configurable: true });
  t('colors getter', () => inspect(1, { colors: true }));
  Object.defineProperty(inspect.colors, 'yellow', red);
  const styles = inspect.styles;
  inspect.styles = { __proto__: null, number: 'green' };
  t('styles replaced', () => inspect([1, 'a'], { colors: true }));
  inspect.styles = styles;
  inspect.colors.grey = [1, 2];
  print('alias set', inspect.colors.gray);
  inspect.colors.grey = [90, 39];
}
t('defaultOptions 5', () => { inspect.defaultOptions = 5; });
t('defaultOptions null', () => { inspect.defaultOptions = null; });
t('defaultOptions nope', () => { inspect.defaultOptions = { nope: 1 }; });
t('defaultOptions getter', () => { inspect.defaultOptions = { get depth() { return boom('dep'); } }; });
{
  inspect.defaultOptions = { depth: 0 };
  t('defaultOptions depth 0', () => inspect({ a: { b: 1 } }));
  t('defaultOptions depth 0 format', () => format('%s %O', { a: { b: 1 } }, { a: { b: 1 } }));
  inspect.defaultOptions = { depth: 2 };
  ins.inspectDefaultOptions.breakLength = 20;
  t('defaultOptions breakLength', () => inspect({ alpha: 1, beta: 2, gamma: 3 }));
  ins.inspectDefaultOptions.breakLength = 80;
}
t('customInspect false', () => inspect({ [inspect.custom]: () => 'no' }, { customInspect: false }));
t('showProxy', () => inspect(new Proxy({ a: 1 }, { get: () => 2 }), { showProxy: true }));
t('showProxy nested', () => inspect(new Proxy(new Proxy([1], {}), {}), { showProxy: true, depth: 0 }));
t('showProxy revoked', () => { const p = Proxy.revocable({}, {}); p.revoke(); return inspect(p.proxy, { showProxy: true }); });
t('revoked', () => { const p = Proxy.revocable({}, {}); p.revoke(); return inspect(p.proxy); });
t('numericSeparator', () => inspect([1234567.891, -1234567, 12345n, 0.0001234, 1e21, NaN, -0, 123], { numericSeparator: true }));
t('numericSeparator typed', () => inspect(new Float64Array([1234.5678]), { numericSeparator: true }));

print('--- custom inspect');
t('custom args', () => inspect({
  [inspect.custom](depth, options, insp) {
    return [typeof depth, depth, Object.keys(options).join('/'), typeof options.stylize, options.stylize.name,
      insp === inspect, Object.getPrototypeOf(options) === Object.prototype, this.x].join(' ');
  },
  x: 1,
}));
t('custom nested depth', () => inspect({ a: { b: { [inspect.custom]: (d) => `d=${d}` } } }));
t('custom depth null', () => inspect({ a: { [inspect.custom]: (d) => `d=${d}` } }, { depth: null }));
t('custom depth Infinity', () => inspect({ a: { [inspect.custom]: (d) => `d=${d}` } }, { depth: Infinity }));
t('custom throws', () => inspect({ a: { [inspect.custom]: () => boom('custom') } }));
t('custom frames', () => inspect({ a: [{ [inspect.custom]: () => where() }] }));
t('custom getter', () => inspect({ get [inspect.custom]() { return boom('custom get'); } }));
t('custom null proto', () => inspect({ __proto__: null, o: { x: 1 }, [inspect.custom](d, o) {
  return [Object.getPrototypeOf(o), Object.keys(o).join('/'), Object.getPrototypeOf(o.stylize), o.stylize.name,
    o.stylize.length, o.stylize('a', 'number'), isCtor(o.stylize)].join(' ');
} }));
t('custom null proto stylize frames', () => inspect({ __proto__: null, [inspect.custom](d, o) { return o.stylize('a', 'b'); } },
  { stylize: () => where() }));
t('custom null proto stylize throws', () => inspect({ __proto__: null, [inspect.custom](d, o) { return o.stylize('a', 'b'); } },
  { stylize: () => boom('sty') }));
t('custom null proto stylize obj', () => inspect({ __proto__: null, [inspect.custom](d, o) { return o.stylize('a', 'b'); } },
  { stylize: () => ({ toString: () => 'TS' }) }));
t('custom null proto stylize num', () => inspect({ __proto__: null, [inspect.custom](d, o) { return typeof o.stylize('a', 'b'); } },
  { stylize: () => 5 }));
t('custom returns object', () => inspect({ a: { [inspect.custom]: () => ({ z: [1, 2] }) } }));
t('custom returns this', () => inspect({ a: { q: 1, [inspect.custom]() { return this; } } }));
t('custom returns lines', () => inspect({ a: { b: { [inspect.custom]: () => 'x\ny\nz' } } }));
t('custom returns number', () => inspect({ a: { [inspect.custom]: () => 42 } }));
t('custom user options', () => inspect({ [inspect.custom]: (d, o) => Object.keys(o).slice(-3).join('/') + ' ' + o.foo }, { foo: 7, depth: 1 }));
t('custom user options getter', () => inspect({ [inspect.custom]: () => 'x' }, { get foo() { return boom('foo'); } }));
t('custom user options frames', () => inspect({ [inspect.custom]: () => 'x' }, { get foo() { return where(); } }));
t('custom on proto', () => { class C { [inspect.custom]() { return 'C!'; } } return inspect([new C(), C.prototype]); });
t('custom is inspect', () => inspect({ [inspect.custom]: inspect, a: 1 }));
t('custom on proxy', () => inspect(new Proxy({ [inspect.custom](d, o) { return `proxy ${this === p0} ${Object.getPrototypeOf(o)}`; } }, {})));
var p0;
p0 = new Proxy({ [inspect.custom](d, o) { return `this is proxy ${this === p0}`; } }, {});
t('custom this proxy', () => inspect(p0));
t('custom proxy getPrototypeOf', () => inspect(new Proxy({ [inspect.custom]: () => 'c' }, { getPrototypeOf: () => boom('gpo') })));
t('custom ctor proto getter', () => inspect({ constructor: { get prototype() { return boom('ctor proto'); } }, [inspect.custom]: () => 'c' }));
t('custom depth valueOf', () => inspect({ [inspect.custom]: (d) => `d=${d}` }, { depth: { valueOf() { return 3; } } }));
t('custom depth string', () => inspect({ [inspect.custom]: (d) => `d=${d}` }, { depth: '3' }));
t('custom depth throw', () => inspect({ [inspect.custom]: (d) => d }, { depth: { valueOf: () => boom('dv') } }));

print('--- constructors');
t('name getter throws', () => { class A { static get name() { return boom('name'); } } return inspect(new A()); });
{
  let n = 0;
  class B { static get name() { n++; return 'Bee'; } }
  t('name getter count', () => inspect(new B()));
  print('name reads', n);
  n = 0;
  t('name getter count hidden', () => inspect(new B(), { showHidden: true }));
  print('name reads hidden', n);
}
t('name frames', () => { class A { static get name() { return where(); } } return inspect(new A()); });
t('name object', () => { class A {} Object.defineProperty(A, 'name', { value: { toString: () => 'Obj' } }); return inspect(new A()); });
t('name object throws', () => { class A {} Object.defineProperty(A, 'name', { value: { toString: () => boom('nts') } }); return inspect(new A()); });
t('name empty', () => { class A {} Object.defineProperty(A, 'name', { value: '' }); return inspect(new A()); });
t('hasInstance getter', () => { class A { static get [Symbol.hasInstance]() { return boom('hi'); } } return inspect(new A()); });
t('hasInstance frames', () => { class A { static get [Symbol.hasInstance]() { print('hasInstance', where()); return () => true; } } return inspect(new A()); });
t('hasInstance false', () => { class A { static [Symbol.hasInstance]() { return false; } } class B extends A {} return inspect([new A(), new B()]); });
t('proto proxy gopd', () => inspect(Object.setPrototypeOf({ a: 1 }, new Proxy({}, { getOwnPropertyDescriptor: () => boom('gopd') }))));
t('proto proxy gpo', () => inspect(Object.setPrototypeOf({ a: 1 }, new Proxy({}, { getPrototypeOf: () => boom('gpo2') }))));
t('proto proxy has', () => inspect(Object.setPrototypeOf({ a: 1 }, new Proxy({}, { has: () => boom('has') }))));
t('null proto', () => inspect([Object.create(null), Object.assign(Object.create(null), { a: 1 })]));
t('null proto chain', () => inspect(Object.create(Object.create(null))));
t('null proto chain deep', () => inspect({ a: { b: Object.create(Object.create(Object.create(null))) } }));
t('complex proto', () => inspect({ a: { b: { c: Object.create(Object.create(Object.create(null))) } } }, { depth: 1 }));
t('proto named', () => { class F {} return inspect(Object.setPrototypeOf(new F(), Object.create(null))); });
t('proto replaced', () => { function F() {} F.prototype = Object.create(null); return inspect(new F()); });
t('proto anon', () => { const o = Object.create({ x: 1 }); return inspect([o, Object.create(o)]); });
t('anonymous class', () => inspect(new (class {})()));
t('class extends null', () => inspect([class extends null {}, class A extends Array {}]));
t('showHidden proto props', () => {
  class A { get g() { return 1; } }
  A.prototype.v = 5;
  class B extends A { m() {} }
  B.prototype.w = 6;
  return inspect(new B(), { showHidden: true });
});
t('showHidden proto colors', () => { class A {} A.prototype.v = 5; return inspect(new A(), { showHidden: true, colors: true }); });
t('wellKnown tampered', () => {
  const ctor = Array.prototype.constructor;
  Array.prototype.constructor = function Fake() {};
  try { return inspect([[1], new Map(), {}]); } finally { Array.prototype.constructor = ctor; }
});
t('Object ctor tampered', () => {
  const d = Object.getOwnPropertyDescriptor(Object.prototype, 'constructor');
  Object.defineProperty(Object.prototype, 'constructor', { get: () => boom('Object ctor'), configurable: true });
  try { return inspect({ a: 1 }); } finally { Object.defineProperty(Object.prototype, 'constructor', d); }
});

print('--- raw');
t('toStringTag getter', () => inspect({ get [Symbol.toStringTag]() { return boom('tag'); } }));
t('toStringTag proto', () => { class A { get [Symbol.toStringTag]() { return 'Tagged'; } } return inspect([new A(), Object.create(null, { [Symbol.toStringTag]: { value: 'T' } })]); });
t('toStringTag own', () => inspect([{ [Symbol.toStringTag]: 'Own' }, Object.defineProperty({}, Symbol.toStringTag, { value: 'Hidden' })]));
t('toStringTag frames', () => { class A { get [Symbol.toStringTag]() { return where(); } } return inspect(new A()); });
t('iterator in proxy', () => inspect(Object.setPrototypeOf({}, new Proxy({}, { has: (o, k) => boom('has ' + String(k)) }))));
t('typed length own', () => inspect(Object.defineProperty(new Uint8Array(2), 'length', { get: () => boom('tlen') })));
t('typed length proto', () => { class U extends Uint8Array { get length() { return boom('ulen'); } } return inspect(new U(2)); });
t('typed hidden', () => inspect(new Uint8Array([1, 2]), { showHidden: true }));
t('typed null proto', () => inspect(Object.setPrototypeOf(new Int16Array([1, -2]), null)));
t('typed bigint', () => inspect([new BigInt64Array([1n, -2n]), new Float32Array(0)]));
t('regexp source getter', () => inspect(Object.defineProperty(/x/g, 'source', { get: () => boom('src') })));
t('regexp flags frames', () => inspect(Object.defineProperty(/x/, 'flags', { get: () => where() })));
t('regexp null proto', () => inspect(Object.setPrototypeOf(/a+/gi, null)));
t('regexp keys', () => inspect([Object.assign(/x/, { k: 1 }), Object.assign(/x/, { k: { l: { m: 1 } } })], { depth: 0 }));
t('date', () => inspect([new Date(0), new Date(NaN), Object.assign(new Date(0), { k: 1 }), Object.setPrototypeOf(new Date(0), null)]));
t('url like', () => { class U { get href() { return boom('href'); } } return inspect(new U()); });
{
  let n = 0;
  class U2 { get href() { n++; return 'h'; } }
  t('url like count', () => inspect(new U2()));
  print('href reads', n);
}
t('url', () => inspect([new URL('http://a/b?c'), Object.assign(new URL('http://x'), { k: 1 })]));
t('url depth', () => inspect({ a: { u: new URL('http://a/') } }, { depth: 0 }));
t('arraybuffer', () => inspect([new ArrayBuffer(3), new SharedArrayBuffer(2), new DataView(new ArrayBuffer(2), 1)]));
t('arraybuffer max', () => inspect(new Uint8Array(5).buffer, { maxArrayLength: 2 }));
t('arraybuffer detached', () => { const b = new ArrayBuffer(4); structuredClone(b, { transfer: [b] }); return inspect(b); });
t('arraybuffer byteLength', () => inspect(new Uint8Array(2), { showHidden: true, depth: 3 }));
t('arraybuffer null proto', () => inspect(Object.setPrototypeOf(new ArrayBuffer(1), null)));
t('dataview', () => inspect(Object.assign(new DataView(new ArrayBuffer(1)), { x: 1 })));
t('promise', () => inspect([Promise.resolve(1), new Promise(() => {}), Object.assign(Promise.resolve({ a: [1] }), { k: 1 })]));
{
  const rej = Promise.reject(3);
  rej.catch(() => {});
  t('promise rejected', () => inspect(rej));
}
t('weak', () => inspect([new WeakMap([[{}, 1]]), new WeakSet([{}])]));
t('weak hidden', () => { const k = { k: 1 }; return inspect([new WeakMap([[k, 1]]), new WeakSet([k])], { showHidden: true }); });
t('iterators', () => { const m = new Map([[1, 2], [3, 4]]); const s = new Set([5, 6]); return inspect([m.keys(), m.values(), m.entries(), s.values(), s.entries(), m[Symbol.iterator]()]); });
t('iterator tag', () => { const it = new Map([[1, 2]]).keys(); Object.defineProperty(it, Symbol.toStringTag, { value: 'Custom' }); return inspect(it); });
t('arguments', () => inspect((function () { return arguments; })(1, 'a')));
t('boxed', () => inspect([new Number(-0), new String('ab'), new Boolean(false), Object(1n), Object(Symbol('q')), Object.assign(new String('x'), { k: 1 })]));
t('boxed null proto', () => inspect(Object.setPrototypeOf(new Number(3), null)));
t('boxed tag', () => inspect(Object.defineProperty(new Number(3), Symbol.toStringTag, { value: 'Tag' })));
t('boxed colors', () => inspect([new Number(3), Object.assign(new String('ab'), { k: 1 })], { colors: true }));
t('functions', () => inspect([function f() {}, () => {}, async function a() {}, function* g() {}, async function* ag() {}, class K {}, Math.max]));
t('function props', () => inspect(Object.assign(function f() {}, { a: 1 })));
t('function null proto', () => inspect(Object.setPrototypeOf(function f() {}, null)));
t('function name object', () => inspect(Object.defineProperty(function f() {}, 'name', { value: { n: 1 } })));
t('function name getter', () => inspect(Object.defineProperty(function f() {}, 'name', { get: () => boom('fname') })));
t('class name getter', () => inspect(class { static get name() { return boom('cname'); } }));
t('class super name', () => { class A {} Object.defineProperty(A, 'name', { get: () => boom('super name') }); return inspect(class B extends A {}); });
t('class comment', () => inspect(class /* x */ C {}));
t('class tag', () => { class C {} Object.defineProperty(C, Symbol.toStringTag, { value: 'T' }); return inspect(C); });
t('function tag', () => { const f = function f() {}; Object.defineProperty(f, Symbol.toStringTag, { value: 'T' }); return inspect(f); });

print('--- errors');
const E = (msg, props) => Object.assign(new Error(msg), { stack: `Error: ${msg}\n    at f (/x/y.js:1:1)\n    at g (/x/z.js:2:2)` }, props);
t('error', () => inspect(E('m')));
t('error name getter', () => inspect(Object.defineProperty(E('m'), 'name', { get: () => boom('ename') })));
t('error stack getter', () => inspect(Object.defineProperty(E('m'), 'stack', { get: () => boom('estack') })));
t('error stack frames', () => inspect(Object.defineProperty(E('m'), 'stack', { get: () => where() })));
t('error message getter', () => inspect(Object.defineProperty(E('m'), 'message', { get: () => boom('emsg') })));
t('error cause getter', () => inspect(Object.defineProperty(E('m'), 'cause', { get: () => boom('ecause') })));
t('error cause getter enumerable', () => inspect(Object.defineProperty(E('m'), 'cause', { get: () => boom('ecause2'), enumerable: true })));
t('error errors getter', () => inspect(Object.defineProperty(E('m'), 'errors', { get: () => boom('eerrors') })));
t('error cause', () => inspect(E('outer', { cause: E('inner') })));
t('error cause same stack', () => {
  const inner = new Error('in');
  inner.stack = 'Error: in\n    at a (/f.js:1:1)\n    at b (/f.js:2:1)\n    at c (/f.js:3:1)\n    at d (/f.js:4:1)\n    at e (/f.js:5:1)';
  const outer = new Error('out', { cause: inner });
  outer.stack = 'Error: out\n    at z (/f.js:9:1)\n    at a (/f.js:1:1)\n    at b (/f.js:2:1)\n    at c (/f.js:3:1)\n    at d (/f.js:4:1)\n    at e (/f.js:5:1)';
  return inspect(outer);
});
t('error aggregate', () => inspect(Object.assign(new AggregateError([E('a'), 2], 'agg'), { stack: 'AggregateError: agg\n    at q (/q.js:1:1)' })));
t('error no stack', () => inspect(Object.assign(new TypeError('t'), { stack: undefined })));
t('error stack object', () => inspect(Object.assign(new Error('t'), { stack: { s: 1 } })));
t('error stack empty', () => inspect(Object.assign(new Error('t'), { stack: '' })));
t('error renamed', () => inspect(Object.assign(new TypeError('t'), { name: 'Custom', stack: 'TypeError: t\n    at x (/a.js:1:1)' })));
t('error name symbol', () => inspect(Object.assign(new Error('t'), { name: Symbol('s'), stack: 'Error: t\n    at x (/a.js:1:1)' })));
t('error name object', () => inspect(Object.assign(new Error('t'), { name: { toString: () => boom('name ts') } })));
t('error null proto', () => inspect(Object.setPrototypeOf(Object.assign(new Error('np'), { stack: 'Error: np\n    at x (/a.js:1:1)' }), null)));
t('error class', () => { class MyError extends Error {} return inspect(Object.assign(new MyError('mine'), { stack: 'Error: mine\n    at x (/a.js:1:1)' })); });
t('error keys', () => inspect(E('k', { code: 'C', extra: { a: 1 } })));
t('error indent', () => inspect({ nested: { e: E('ind') } }));
t('error tag', () => inspect(Object.defineProperty(E('tg'), Symbol.toStringTag, { value: 'Tag' })));
t('error message not in stack', () => inspect(Object.assign(new Error('msg'), { stack: 'Other\n    at x (/a.js:1:1)' })));
t('error colors', () => inspect(Object.assign(new Error('c'), { stack: `Error: c\n    at x (node:fs:1:1)\n    at y (${process.cwd()}/node_modules/pkg/i.js:1:1)\n    at z (file://${process.cwd()}/a.js:1:1)\n    at w (/elsewhere/node_modules/@s/p/i.js:1:1)` }), { colors: true }));
t('error colors core', () => inspect(Object.assign(new Error('c'), { stack: 'Error: c\n    at node:internal/main:1:1\n    at x (node:nope:1:1)' }), { colors: true }));
t('error hidden', () => inspect(E('h'), { showHidden: true }));

print('--- collections');
t('set iterator', () => { class S extends Set { *[Symbol.iterator]() { yield 'own'; } } return inspect(new S([1])); });
t('set iterator throws', () => { class S extends Set { [Symbol.iterator]() { return boom('siter'); } } return inspect(new S([1])); });
t('set iterator frames', () => { class S extends Set { *[Symbol.iterator]() { yield where(); } } return inspect(new S([1])); });
t('set size getter', () => { class S extends Set { get size() { return boom('size'); } } return inspect(new S([1])); });
t('map entries', () => { class M extends Map { *[Symbol.iterator]() { yield ['k', 'v']; yield 5; } } return inspect(new M([[1, 2]])); });
t('map entries undefined', () => { class M extends Map { *[Symbol.iterator]() { yield undefined; } } return inspect(new M([[1, 2]])); });
t('map entries getter', () => { class M extends Map { *[Symbol.iterator]() { yield { get 0() { return boom('k0'); } }; } } return inspect(new M([[1, 2]])); });
t('set break return', () => {
  class S extends Set { [Symbol.iterator]() { let i = 0; return { next: () => ({ value: i++, done: false }), return() { print('return called'); return {}; } }; } }
  return inspect(new S([1, 2, 3]), { maxArrayLength: 2 });
});
t('null proto set', () => inspect(Object.setPrototypeOf(new Set([1]), null)));
t('null proto map', () => inspect(Object.setPrototypeOf(new Map([[1, 2]]), null)));
t('set keys', () => inspect(Object.assign(new Set([1]), { k: 1 })));
t('array getter element', () => inspect(Object.defineProperty([1, 2], 0, { get: () => boom('el0') })));
t('array getter element shown', () => inspect(Object.defineProperty([1, 2], 0, { get: () => 1 })));
t('array group typeof getter', () => {
  const a = Array.from({ length: 8 }, (_, i) => i);
  let n = 0;
  Object.defineProperty(a, 3, { get() { n++; return 3; }, enumerable: true });
  const s = inspect(a, { getters: true });
  return s + ' reads=' + n;
});
t('array group', () => inspect(Array.from({ length: 30 }, (_, i) => 'x'.repeat(i % 7))));
t('array group numbers', () => inspect(Array.from({ length: 30 }, (_, i) => i * 13)));
t('array group colors', () => inspect(Array.from({ length: 30 }, (_, i) => i * 13), { colors: true }));
t('array group wide', () => inspect(Array.from({ length: 30 }, (_, i) => '中'.repeat(i % 5))));
t('array sparse', () => inspect([1, , , 4, , 6, , , , 10, , 12], { maxArrayLength: 4 }));
t('array sparse max', () => inspect([, , 1, , 2], { maxArrayLength: 2 }));
t('array huge index', () => { const a = [1]; a[2 ** 32 - 2] = 2; return inspect(a); });
t('array proxy elem', () => inspect([new Proxy([1, 2], {}), new Proxy({ a: 1 }, {})]));
t('array extra keys', () => inspect(Object.assign([1, 2], { 'a-b': 1, [Symbol('s')]: 2, __proto__x: 3 })));
t('keys quoting', () => inspect({ 'a b': 1, "it's": 2, '': 3, 0: 4, '01': 5, __proto__: { p: 1 }, ['__proto__']: 6, 'é': 7, a_1: 8 }));
t('symbol keys', () => inspect({ [Symbol('a\nb')]: 1, [Symbol()]: 2, [Symbol.iterator]: 3 }));
t('nonenumerable', () => inspect(Object.defineProperty({}, 'h\nx', { value: 1, enumerable: false }), { showHidden: true }));
t('circular', () => { const a = { x: 1 }; a.self = a; const b = [a]; b.push(b); return inspect([a, b]); });
t('circular compact true', () => { const a = { x: 1 }; a.self = a; return inspect(a, { compact: true }); });
t('circular map', () => { const m = new Map(); m.set(m, m); return inspect(m); });

print('--- format');
t('%s toString', () => format('%s', { toString() { return 'TS'; } }));
t('%s toString throws', () => format('%s', { toString: () => boom('ts') }));
t('%s toPrimitive getter', () => format('%s', { get [Symbol.toPrimitive]() { return boom('tp'); } }));
t('%s toString getter', () => format('%s', { get toString() { return boom('tsg'); } }));
t('%s class instance', () => { class A { toString() { return 'A!'; } } class B extends A {} return format('%s %s', new A(), new B()); });
t('%s builtin', () => format('%s|%s|%s|%s', { a: 1 }, [1, [2]], new Error('e').message, new Date(0)));
t('%s proxy', () => format('%s', new Proxy({ a: 1 }, { get: (o, k) => boom('pget ' + String(k)) })));
t('%s revoked', () => { const p = Proxy.revocable({}, {}); p.revoke(); return format('%s', p.proxy); });
t('%s null proto', () => format('%s', Object.create(null)));
t('%s symbol bigint', () => format('%s %s %s %s', Symbol('q'), 5n, -0, null));
t('%d', () => format('%d %d %d %d %d', 1.5, '42', 5n, Symbol('x'), {}));
t('%d valueOf throws', () => format('%d', { valueOf: () => boom('dv') }));
t('%i', () => format('%i %i %i %i', 1.9, '0x10', 7n, Symbol()));
t('%i toString throws', () => format('%i', { toString: () => boom('it') }));
t('%f', () => format('%f %f %f', '1.5e3', Symbol(), 'x'));
t('%f toString throws', () => format('%f', { toString: () => boom('ft') }));
t('%j', () => format('%j %j', { a: [1] }, 'x'));
t('%j circular', () => { const c = {}; c.c = c; return format('%j', c); });
t('%j toJSON throws', () => format('%j', { toJSON: () => boom('tj') }));
t('%j bigint', () => format('%j', 1n));
t('%j renamed TypeError', () => format('%j', { toJSON() { const e = new TypeError('Converting circular structure to JSON'); throw e; } }));
t('%o', () => format('%o', { a: [1, { b: 2 }], f() {} }));
t('%O', () => format('%O', { a: { b: { c: { d: {} } } } }));
t('%c %%', () => format('%c%s %% %x %', 'color: red', 'a'));
t('extra args', () => format('a', 'b', 1, { c: 1 }));
t('not string', () => format(1, 'b', { c: 1 }));
t('no args', () => format());
t('one', () => format('%s'));
t('trailing %', () => format('100%', 1));
t('%%s', () => format('%%s %s', 'x'));
t('formatWithOptions 5', () => formatWithOptions(5, 'x'));
t('formatWithOptions null', () => formatWithOptions(null, 'x'));
t('formatWithOptions array', () => formatWithOptions([], '%s', 1));
t('formatWithOptions colors', () => formatWithOptions({ colors: true }, '%s %O %d', 'a', { b: 1 }, 3));
t('formatWithOptions numericSeparator getter', () => formatWithOptions({ get numericSeparator() { return boom('ns'); } }, '%d', 1));
t('formatWithOptions numericSeparator', () => formatWithOptions({ numericSeparator: true }, '%d %i %f %s %d', 12345, 12345.6, 12345.6, 12345, 12345n));
t('formatWithOptions spread getter', () => formatWithOptions({ get depth() { return boom('sd'); } }, '%s', [1]));
t('formatWithOptions %o', () => formatWithOptions({ depth: 0 }, '%o', { a: { b: 1 } }));
t('format frames', () => format('%s', { toString: () => where() }));
t('format j frames', () => format('%j', { toJSON: () => where() }));
t('inspect frames', () => inspect({ get [inspect.custom]() { return where(); } }));
