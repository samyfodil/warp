// internal/util/comparisons, node's lib/internal/util/comparisons.js: isDeepEqual, isDeepStrictEqual
// and isPartialStrictEqual over each kind of value they tell apart, both ways round, the operations
// they make on the values (proxy traps, getters, a Map's or a Set's has, get, size and iterators) in
// their order, and node's frames that user code they call runs under. Under node it runs with
// --expose-internals; warp's test hands it the module.
const cmp = globalThis.internalComparisons ?? require('internal/util/comparisons');
const crypto = require('crypto');
Error.stackTraceLimit = 50;

const modes = [cmp.isDeepEqual, cmp.isDeepStrictEqual, cmp.isPartialStrictEqual];
const run = (f, a, b) => {
  try {
    return f(a, b) ? 'T' : 'F';
  } catch (e) {
    return `[${e && e.name}: ${e && e.message}]`;
  }
};
const eq = (label, a, b) => {
  print(label, modes.map((f) => run(f, a, b)).join(''), modes.map((f) => run(f, b, a)).join(''));
};

// Primitives.
const sym = Symbol('s');
eq('1 1', 1, 1);
eq('0 -0', 0, -0);
eq('NaN NaN', NaN, NaN);
eq('1 "1"', 1, '1');
eq('" 1 " 1', ' 1 ', 1);
eq('null undefined', null, undefined);
eq('null null', null, null);
eq('undefined 0', undefined, 0);
eq('true 1', true, 1);
eq('1n 1', 1n, 1);
eq('1n 1n', 1n, 1n);
eq('sym sym', sym, sym);
eq('Symbol Symbol', Symbol('a'), Symbol('a'));
eq('"" 0', '', 0);
eq('{} null', {}, null);
eq('[] ""', [], '');
eq('Number(1) 1', new Number(1), 1);
eq('[1] "1"', [1], '1');
const fn = () => {};
eq('fn fn', fn, fn);
eq('fn other', function a() {}, function a() {});

// Objects.
eq('{} {}', {}, {});
eq('{a:1} {a:1}', { a: 1 }, { a: 1 });
eq('{a:1} {a:"1"}', { a: 1 }, { a: '1' });
eq('order', { a: 1, b: 2 }, { b: 2, a: 1 });
eq('{a:1} {a:1,b:2}', { a: 1 }, { a: 1, b: 2 });
eq('{a:undefined} {}', { a: undefined }, {});
eq('null proto', Object.create(null), {});
class A {}
class B {}
eq('A {}', new A(), {});
eq('A A', new A(), new A());
eq('A B', new A(), new B());
eq('hidden a', Object.defineProperty({}, 'a', { value: 1 }), {});
eq('hidden a both', Object.defineProperty({}, 'a', { value: 1 }), Object.defineProperty({}, 'a', { value: 2 }));
eq('sym sym', { [sym]: 1 }, { [sym]: 1 });
eq('sym none', { [sym]: 1 }, {});
eq('sym values', { [sym]: 1 }, { [sym]: 2 });
eq('sym hidden', Object.defineProperty({}, sym, { value: 1 }), {});
eq('sym hidden one', { [sym]: 1 }, Object.defineProperty({}, sym, { value: 1 }));
eq('two syms', { [sym]: 1, [Symbol.iterator]: 2 }, { [sym]: 1 });
eq('nested', { a: { b: [1, { c: 2 }] } }, { a: { b: [1, { c: 2 }] } });
eq('nested differ', { a: { b: [1, { c: 2 }] } }, { a: { b: [1, { c: 3 }] } });
eq('nested partial', { a: { b: [1, { c: 2, d: 3 }] }, e: 4 }, { a: { b: [1, { c: 2 }] } });
eq('arguments', (function () { return arguments; })(1, 2), [1, 2]);
eq('tag', { [Symbol.toStringTag]: 'X' }, { [Symbol.toStringTag]: 'X' });
eq('tag differ', { [Symbol.toStringTag]: 'X' }, {});

// Arrays.
eq('[1,2,3] same', [1, 2, 3], [1, 2, 3]);
eq('[1,2] [1,2,3]', [1, 2], [1, 2, 3]);
// eslint-disable-next-line no-sparse-arrays
eq('holes undefined', [1, , 3], [1, undefined, 3]);
// eslint-disable-next-line no-sparse-arrays
eq('holes holes', [1, , 3], [1, , 3]);
// eslint-disable-next-line no-sparse-arrays
eq('holes moved', [1, , 3, , 5], [1, 2, , , 5]);
eq('array object', ['a'], { 0: 'a' });
const ax = [1, 2];
ax.x = 1;
eq('array prop', ax, [1, 2]);
const as = [1];
as[sym] = 1;
eq('array sym', as, [1]);
eq('partial order', [1, 2, 3, 4], [2, 4]);
eq('partial out of order', [1, 2, 3], [3, 1]);
// eslint-disable-next-line no-sparse-arrays
eq('partial sparse', [1, , 3, 4], [, 3]);
// eslint-disable-next-line no-sparse-arrays
eq('partial sparse a', [1, , 3, 4], [1, 4]);
eq('objects in arrays', [{ a: 1 }, { b: 2 }], [{ a: 1 }, { b: 2 }]);
eq('partial objects in arrays', [{ a: 1, x: 1 }, { b: 2 }], [{ b: 2 }]);
eq('proxy array', new Proxy([1], {}), [1]);
eq('loose array', [1, '2'], ['1', 2]);

// Typed arrays, buffers.
eq('u8 u8', new Uint8Array([1, 2]), new Uint8Array([1, 2]));
eq('u8 differ', new Uint8Array([1, 2]), new Uint8Array([1, 3]));
eq('u8 i8', new Uint8Array([1, 2]), new Int8Array([1, 2]));
eq('f32 NaN', new Float32Array([NaN]), new Float32Array([NaN]));
eq('f64 -0', new Float64Array([0]), new Float64Array([-0]));
eq('f32 partial', new Float32Array([1, 2, 3]), new Float32Array([2]));
eq('u8 partial', new Uint8Array([1, 2, 3, 4]), new Uint8Array([2, 4]));
eq('u16 partial', new Uint16Array([1, 2, 3]), new Uint16Array([3]));
eq('Buffer u8', Buffer.from('ab'), new Uint8Array([97, 98]));
eq('Buffer Buffer', Buffer.from('ab'), Buffer.from('ab'));
const ux = new Uint8Array([1]);
ux.x = 1;
eq('u8 prop', ux, new Uint8Array([1]));
eq('DataView', new DataView(new ArrayBuffer(2)), new DataView(new ArrayBuffer(2)));
eq('DataView differ', new DataView(new Uint8Array([1, 2]).buffer), new DataView(new ArrayBuffer(2)));
eq('ab ab', new ArrayBuffer(2), new ArrayBuffer(2));
eq('ab differ', new Uint8Array([1, 2]).buffer, new ArrayBuffer(2));
eq('ab sab', new ArrayBuffer(2), new SharedArrayBuffer(2));
eq('sab sab', new SharedArrayBuffer(2), new SharedArrayBuffer(2));
eq('ab partial', new Uint8Array([1, 2, 3]).buffer, new Uint8Array([3]).buffer);
eq('u8 view offset', new Uint8Array(new Uint8Array([9, 1, 2]).buffer, 1), new Uint8Array([1, 2]));

// Dates, regular expressions.
eq('date date', new Date(0), new Date(0));
eq('date differ', new Date(0), new Date(1));
eq('invalid dates', new Date(NaN), new Date(NaN));
const dx = new Date(0);
dx.x = 1;
eq('date prop', dx, new Date(0));
eq('date {}', new Date(0), {});
eq('re re', /a/g, /a/g);
eq('re flags', /a/g, /a/i);
eq('re source', /a/, /b/);
const rl = /a/g;
rl.lastIndex = 1;
eq('re lastIndex', rl, /a/g);
const rx = /a/;
rx.x = 1;
eq('re prop', rx, /a/);

// Errors.
eq('error error', new Error('a'), new Error('a'));
eq('error message', new Error('a'), new Error('b'));
eq('TypeError Error', new TypeError('a'), new Error('a'));
eq('cause', new Error('a', { cause: 1 }), new Error('a'));
eq('cause both', new Error('a', { cause: { x: 1 } }), new Error('a', { cause: { x: 1 } }));
eq('cause differ', new Error('a', { cause: { x: 1 } }), new Error('a', { cause: { x: 2 } }));
eq('aggregate', new AggregateError([1], 'a'), new AggregateError([1], 'a'));
eq('aggregate differ', new AggregateError([1], 'a'), new AggregateError([2], 'a'));
const ep = new Error('a');
ep.code = 'X';
eq('error prop', ep, new Error('a'));
eq('error empty message', new Error('a'), new Error(''));
eq('error {}', new Error('a'), { message: 'a' });
eq('error-like', Object.create(Error.prototype), Object.create(Error.prototype));

// Boxed primitives.
eq('Number Number', new Number(1), new Number(1));
eq('Number NaN', new Number(NaN), new Number(NaN));
eq('Number -0', new Number(0), new Number(-0));
eq('String String', new String('a'), new String('a'));
eq('String differ', new String('a'), new String('b'));
eq('Boolean', new Boolean(true), new Boolean(false));
eq('BigInt', Object(1n), Object(1n));
eq('Symbol same', Object(sym), Object(sym));
eq('Symbol differ', Object(Symbol('a')), Object(Symbol('a')));
eq('Number String', new Number(1), new String('1'));
eq('Number {}', new Number(1), {});
const nx = new Number(1);
nx.x = 1;
eq('Number prop', nx, new Number(1));
eq('String index', new String('ab'), new String('ab'));

// Sets.
eq('set same', new Set([1, 2]), new Set([2, 1]));
eq('set loose', new Set([1]), new Set(['1']));
eq('set objects', new Set([{ a: 1 }]), new Set([{ a: 1 }]));
eq('set objects two', new Set([{ a: 1 }, { b: 2 }]), new Set([{ b: 2 }, { a: 1 }]));
eq('set size', new Set([1]), new Set([1, 2]));
eq('set null undefined', new Set([null]), new Set([undefined]));
eq('set NaN', new Set([NaN]), new Set([NaN]));
eq('set partial', new Set([1, 2, 3]), new Set([1, 3]));
eq('set partial objects', new Set([{ a: 1 }, { b: 2 }, 3]), new Set([{ b: 2 }]));
eq('set mixed', new Set([1, { a: 1 }]), new Set([1, { a: 1 }]));
eq('set loose mixed', new Set(['1', { a: 1 }, 2]), new Set([1, { a: 1 }, '2']));
eq('set loose symbol', new Set([sym]), new Set([Symbol('s')]));
eq('set loose NaN string', new Set(['a']), new Set([NaN]));
eq('set prop', Object.assign(new Set([1]), { x: 1 }), new Set([1]));

// Maps.
eq('map same', new Map([[1, 'a']]), new Map([[1, 'a']]));
eq('map loose key', new Map([[1, 'a']]), new Map([['1', 'a']]));
eq('map loose value', new Map([[1, 1]]), new Map([[1, '1']]));
eq('map object keys', new Map([[{ a: 1 }, 'x']]), new Map([[{ a: 1 }, 'x']]));
eq('map swapped', new Map([[{}, 'a'], [{}, 'b']]), new Map([[{}, 'b'], [{}, 'a']]));
eq('map value differ', new Map([[1, { a: 1 }]]), new Map([[1, { a: 2 }]]));
eq('map size', new Map([[1, 1]]), new Map([[1, 1], [2, 2]]));
eq('map partial', new Map([[1, 1], [2, 2]]), new Map([[2, 2]]));
eq('map partial objects', new Map([[{ a: 1 }, 1], [{ b: 2 }, 2]]), new Map([[{ b: 2 }, 2]]));
eq('map undefined value', new Map([[1, undefined]]), new Map([[2, undefined]]));
eq('map loose null', new Map([[null, 1]]), new Map([[undefined, 1]]));
eq('map mixed', new Map([[1, 'a'], [{ k: 1 }, 'b']]), new Map([[1, 'a'], [{ k: 1 }, 'b']]));

// Weak collections, URLs, key objects.
eq('WeakMap', new WeakMap(), new WeakMap());
const wm = new WeakMap();
eq('WeakMap same', wm, wm);
eq('WeakSet', new WeakSet(), new WeakSet());
eq('URL URL', new URL('http://a/'), new URL('http://a/'));
eq('URL differ', new URL('http://a/'), new URL('http://b/'));
eq('URL {}', new URL('http://a/'), {});
eq('url-like', { href: 'a', protocol: 'x:' }, { href: 'a', protocol: 'x:' });
const k1 = crypto.createSecretKey(Buffer.from('k'));
eq('KeyObject', k1, crypto.createSecretKey(Buffer.from('k')));
eq('KeyObject differ', k1, crypto.createSecretKey(Buffer.from('j')));
eq('Map {}', new Map(), {});
eq('Set Map', new Set(), new Map());

// Cycles.
const c1 = {};
c1.self = c1;
const c2 = {};
c2.self = c2;
eq('cycle', c1, c2);
const m1 = { x: {} };
m1.x.y = m1;
const m2 = { x: {} };
m2.x.y = m2;
eq('mutual', m1, m2);
const m3 = { x: {} };
m3.x.y = m3.x;
eq('mutual differ', m1, m3);
const r1 = [];
r1.push(r1);
const r2 = [];
r2.push(r2);
eq('array cycle', r1, r2);
const d1 = { a: { b: { c: {} } } };
d1.a.b.c.d = d1.a;
const d2 = { a: { b: { c: {} } } };
d2.a.b.c.d = d2.a;
eq('deep cycle', d1, d2);
const s1 = new Set();
s1.add(s1);
const s2 = new Set();
s2.add(s2);
eq('set cycle', s1, s2);

// What they do on the values, in order.
let log = [];
const trace = (label, a, b) => {
  for (const [i, f] of modes.entries()) {
    log = [];
    const res = run(f, a, b);
    print(label, i, res, log.join(', '));
  }
};
const getters = (name) => ({
  get x() {
    log.push(`${name}.x`);
    return 1;
  },
  get y() {
    log.push(`${name}.y`);
    return { z: 2 };
  },
});
trace('getters', getters('a'), getters('b'));
const traps = (name, target) => new Proxy(target, {
  getPrototypeOf(t) {
    log.push(`${name} getPrototypeOf`);
    return Reflect.getPrototypeOf(t);
  },
  ownKeys(t) {
    log.push(`${name} ownKeys`);
    return Reflect.ownKeys(t);
  },
  getOwnPropertyDescriptor(t, k) {
    log.push(`${name} gopd ${String(k)}`);
    return Reflect.getOwnPropertyDescriptor(t, k);
  },
  get(t, k, r) {
    log.push(`${name} get ${String(k)}`);
    return Reflect.get(t, k, r);
  },
  has(t, k) {
    log.push(`${name} has ${String(k)}`);
    return Reflect.has(t, k);
  },
});
trace('proxy object', traps('a', { x: 1, [sym]: 2 }), traps('b', { x: 1, [sym]: 2 }));
trace('proxy array', traps('a', [1, 2]), traps('b', [1, 2]));
trace('proxy differ', traps('a', { x: 1 }), traps('b', { x: 2 }));
trace('proxy error', traps('a', new Error('e')), traps('b', new Error('e')));
class LMap extends Map {
  constructor(name, entries) {
    super(entries);
    Object.defineProperty(this, 'tag', { value: name });
  }
  has(k) {
    log.push(`${this.tag}.has(${typeof k === 'object' ? 'obj' : String(k)})`);
    return super.has(k);
  }
  get(k) {
    log.push(`${this.tag}.get(${typeof k === 'object' ? 'obj' : String(k)})`);
    return super.get(k);
  }
  get size() {
    log.push(`${this.tag}.size`);
    return super.size;
  }
  entries() {
    log.push(`${this.tag}.entries`);
    return super.entries();
  }
  [Symbol.iterator]() {
    log.push(`${this.tag}[Symbol.iterator]`);
    return super[Symbol.iterator]();
  }
}
// The tag is not enumerable, which no mode compares: only the entries decide.
trace('map prims', new LMap('a', [[1, 'x'], [2, 'y']]), new LMap('b', [[1, 'x'], [2, 'y']]));
trace('map loose', new LMap('a', [[1, 'x']]), new LMap('b', [['1', 'x']]));
trace('map objects', new LMap('a', [[{ k: 1 }, 'x'], [{ k: 2 }, 'y']]), new LMap('b', [[{ k: 2 }, 'y'], [{ k: 1 }, 'x']]));
trace('map one object', new LMap('a', [[{ k: 1 }, 'x']]), new LMap('b', [[{ k: 1 }, 'x']]));
trace('map partial', new LMap('a', [[1, 'x'], [{ k: 2 }, 'y'], [3, 'z']]), new LMap('b', [[{ k: 2 }, 'y']]));
class LSet extends Set {
  constructor(name, values) {
    super(values);
    Object.defineProperty(this, 'tag', { value: name });
  }
  has(k) {
    log.push(`${this.tag}.has(${typeof k === 'object' ? 'obj' : String(k)})`);
    return super.has(k);
  }
  get size() {
    log.push(`${this.tag}.size`);
    return super.size;
  }
  values() {
    log.push(`${this.tag}.values`);
    return super.values();
  }
  [Symbol.iterator]() {
    log.push(`${this.tag}[Symbol.iterator]`);
    return super[Symbol.iterator]();
  }
}
trace('set prims', new LSet('a', [1, 2]), new LSet('b', [2, 1]));
trace('set loose', new LSet('a', [1, '2']), new LSet('b', ['1', 2]));
trace('set objects', new LSet('a', [{ k: 1 }, { k: 2 }]), new LSet('b', [{ k: 2 }, { k: 1 }]));
trace('set one object', new LSet('a', [{ k: 1 }]), new LSet('b', [{ k: 1 }]));
trace('set partial', new LSet('a', [1, { k: 2 }, 3]), new LSet('b', [{ k: 2 }]));
const tagged = (name) => ({
  get [Symbol.toStringTag]() {
    log.push(`${name} toStringTag`);
    return 'T';
  },
});
trace('toStringTag', tagged('a'), tagged('b'));
const views = (name) => {
  const u = new Uint8Array([1, 2]);
  for (const k of ['buffer', 'byteOffset', 'byteLength', 'length']) {
    const v = u[k];
    Object.defineProperty(u, k, {
      get() {
        log.push(`${name}.${k}`);
        return v;
      },
    });
  }
  return u;
};
trace('typed array', views('a'), views('b'));
const urlish = (name) => ({
  [Symbol.toStringTag]: 'U',
  get href() {
    log.push(`${name}.href`);
    return 'h';
  },
  get protocol() {
    log.push(`${name}.protocol`);
    return 'p:';
  },
});
trace('url-like', urlish('a'), urlish('b'));
const regexps = (name) => {
  const re = /a/g;
  for (const k of ['source', 'flags']) {
    Object.defineProperty(re, k, {
      get() {
        log.push(`${name}.${k}`);
        return k;
      },
    });
  }
  return re;
};
trace('regexp', regexps('a'), regexps('b'));

// node's frames under user code they call, and of what it throws.
const frames = (stack) => {
  const out = [];
  for (let l of String(stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(?:Object\.)?probe /.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(.+?) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
let stacks = [];
const probe = (label, a, b) => {
  for (const [i, f] of modes.entries()) {
    stacks = [];
    let res;
    try {
      res = f(a, b) ? 'T' : 'F';
    } catch (e) {
      res = `threw ${e.message} at ${frames(e.stack)}`;
    }
    print(label, i, res);
    for (const s of stacks) print('  ', s);
  }
};
const record = () => stacks.push(frames(new Error().stack));
const recorder = (depth) => {
  const o = {
    get x() {
      record();
      return 1;
    },
  };
  return depth === 0 ? o : { a: [recorder(depth - 1)] };
};
probe('getter', recorder(0), recorder(0));
probe('getter deep', recorder(2), recorder(2));
const thrower = () => ({
  get x() {
    throw new Error('boom');
  },
});
probe('throws', thrower(), thrower());
probe('throws deep', { a: { b: thrower() } }, { a: { b: thrower() } });
class RMap extends Map {
  has(k) {
    record();
    return super.has(k);
  }
  get(k) {
    record();
    return super.get(k);
  }
  [Symbol.iterator]() {
    record();
    return super[Symbol.iterator]();
  }
}
probe('map', new RMap([[1, 1], [{}, 2]]), new RMap([[1, 1], [{}, 2]]));
probe('map one', new RMap([[{}, 2]]), new RMap([[{}, 2]]));
class RSet extends Set {
  has(k) {
    record();
    return super.has(k);
  }
  values() {
    record();
    return super.values();
  }
  [Symbol.iterator]() {
    record();
    return super[Symbol.iterator]();
  }
}
probe('set', new RSet([1, {}]), new RSet([1, {}]));
probe('set one', new RSet([{}]), new RSet([{}]));
probe('set loose', new RSet(['1']), new RSet([1]));
const pr = () => new Proxy({ x: 1 }, {
  getPrototypeOf(t) {
    record();
    return Reflect.getPrototypeOf(t);
  },
  ownKeys(t) {
    record();
    return Reflect.ownKeys(t);
  },
  getOwnPropertyDescriptor(t, k) {
    record();
    return Reflect.getOwnPropertyDescriptor(t, k);
  },
});
probe('proxy', pr(), pr());
const recorded = (o, k) => Object.defineProperty(o, k, { enumerable: true, get() { record(); return 1; } });
probe('error', recorded(new Error('a'), 'x'), Object.assign(new Error('a'), { x: 1 }));
const errs = (name) => {
  const e = new Error('m');
  Object.defineProperty(e, 'message', {
    get() {
      record();
      return 'm';
    },
  });
  return e;
};
probe('error message', errs(), errs());
probe('sparse', [1, , { get x() { record(); return 1; } }], [1, , { x: 1 }]);
probe('partial array', [1, { get x() { record(); return 1; } }], [{ x: 1 }]);
probe('partial sparse', [1, , { get x() { record(); return 1; } }], [, { x: 1 }]);
probe('key object', recorded(crypto.createSecretKey(Buffer.from('k')), 'z'), Object.assign(crypto.createSecretKey(Buffer.from('k')), { z: 1 }));

// What only a user's override reaches: the entries a Map's iterator yields, a size or length that
// converts, a proxy's symbols and keys, a method that is no function, and node's unreachable code.
class EMap extends Map {
  *[Symbol.iterator]() {
    for (const [k, v] of super.entries()) {
      yield {
        get 0() {
          record();
          return k;
        },
        1: v,
      };
    }
  }
}
probe('map entry getters', new EMap([[1, 1], [{}, 2]]), new EMap([[1, 1], [{}, 2]]));
class UMap extends Map {
  *[Symbol.iterator]() {
    yield undefined;
  }
}
probe('map undefined entry', new UMap([[1, 1]]), new UMap([[1, 1]]));
class VMap extends Map {
  entries() {
    return { next: () => ({}) };
  }
}
probe('map entries value', new VMap([[{}, 1]]), new VMap([[{}, 1]]));
const errorish = () => new Proxy({}, {
  get: (t, k) => (k === Symbol.toStringTag ? 'E' : undefined),
  getPrototypeOf() {
    record();
    return Object.prototype;
  },
});
probe('isError', errorish(), errorish());
const sized = (n) => ({
  valueOf() {
    record();
    return n;
  },
});
class SzSet extends Set {
  get size() {
    return sized(super.size);
  }
}
probe('size valueOf', new SzSet([1, {}]), new SzSet([1, {}]));
const L = sized(1);
const lengthy = () => new Proxy([{}], { get: (t, k, r) => (k === 'length' ? L : Reflect.get(t, k, r)) });
probe('length valueOf', lengthy(), lengthy());
const sa = Symbol('sa');
const sb = Symbol('sb');
const symbolic = (hidden) => {
  const t = { [sa]: 1 };
  if (hidden) Object.defineProperty(t, sb, { value: 1 });
  return new Proxy(t, {
    getOwnPropertyDescriptor(t, k) {
      if (k === sb) record();
      return Reflect.getOwnPropertyDescriptor(t, k);
    },
  });
};
probe('enumerable symbols', symbolic(false), symbolic(true));
const keyed = () => new Proxy([1], {
  ownKeys(t) {
    record();
    return Reflect.ownKeys(t);
  },
});
probe('array keys', keyed(), keyed());
class NSet extends Set {
  get has() {
    return 1;
  }
}
probe('has not a function', new NSet([{}]), new NSet([{}]));
class FSet extends Set {
  get size() {
    return 5;
  }
  *[Symbol.iterator]() {}
}
// Only the module's frames: the one above them, internal/assert's fail, is named by its receiver, the
// function assert, which V8 12 names Function and V8 13 assert.
try {
  cmp.isPartialStrictEqual(new FSet(), new Set([{}]));
} catch (e) {
  const own = frames(e.stack).split(' | ').filter((f) => f.includes('node:internal/util/comparisons:'));
  print('unreachable', e.code, JSON.stringify(e.message), own.join(' | '));
}
