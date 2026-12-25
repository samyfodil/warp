'use strict';
// internal/webidl: type, the converters, convertToInt, evenRound, makeException and the converter
// factories (enum, dictionary, sequence, interface): what each returns, what it reads and calls of
// its arguments and in what order, the errors it throws and their frames, and the shape of the
// module's functions. Under node it runs with --expose-internals; warp's test hands it the module.
const webidl = globalThis.webidlModule ?? require('internal/webidl');
const {
  type, converters, convertToInt, createEnumConverter, createInterfaceConverter, createSequenceConverter,
  createDictionaryConverter, evenRound, makeException,
} = webidl;

// The frames from the first of node's after skip of this file's, up to the next of this file's.
const frames = (stack, skip = 0) => {
  const out = [];
  for (const l of String(stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    if (f.includes('<file>') && skip > 0) {
      skip--;
      continue;
    }
    out.push(f);
    if (f.includes('<file>')) break;
  }
  return out.join(' | ');
};
const show = (v) => {
  if (typeof v === 'symbol') return v.toString();
  if (typeof v === 'bigint') return `${v}n`;
  if (Object.is(v, -0)) return '-0';
  if (typeof v === 'string') return JSON.stringify(v);
  if (typeof v === 'function') return `[function ${v.name}]`;
  if (Array.isArray(v)) return `[${v.map(show).join(', ')}]`;
  if (v !== null && typeof v === 'object') {
    const body = Object.keys(v).map((k) => `${k}=${show(v[k])}`).join(', ');
    return Object.getPrototypeOf(v) === null ? `{null: ${body}}` : `{${body}}`;
  }
  return String(v);
};
const log = [];
const logged = () => (log.length ? ` | ${log.join(' ')}` : '');
// attempt prints what fn returns or throws; a throw's frames skip that many of this file's first.
const attempt = (label, fn, skip = 0) => {
  log.length = 0;
  try {
    const r = fn();
    print(label, 'ok', show(r) + logged());
  } catch (e) {
    print(label, 'threw', e?.name, e?.code, JSON.stringify(String(e?.message).split('\n')[0]) + logged(), '|',
      frames(e?.stack, skip));
  }
};
const showErr = (e) => [e instanceof TypeError, e.name, JSON.stringify(e.message), e.code, Object.keys(e).join(),
  Object.getOwnPropertyNames(e).join(), frames(e.stack)].join(' | ');
// tracked logs the reads and key listings a proxy for obj sees.
const tracked = (name, obj) => new Proxy(obj, {
  get(t, k, r) {
    log.push(`get ${name}.${String(k)}`);
    return Reflect.get(t, k, r);
  },
  ownKeys(t) {
    log.push(`ownKeys ${name}`);
    return Reflect.ownKeys(t);
  },
  getOwnPropertyDescriptor(t, k) {
    log.push(`gopd ${name}.${String(k)}`);
    return Reflect.getOwnPropertyDescriptor(t, k);
  },
  getPrototypeOf(t) {
    log.push(`getPrototypeOf ${name}`);
    return Reflect.getPrototypeOf(t);
  },
});
const valued = (name, v) => ({
  valueOf() {
    log.push(`${name}.valueOf`);
    return v;
  },
  toString() {
    log.push(`${name}.toString`);
    return String(v);
  },
});
// counted is a key whose toString answers 'k', or throws on its nth call.
const counted = (n) => {
  let calls = 0;
  return {
    toString() {
      calls++;
      log.push(`toString#${calls}`);
      if (calls === n) throw new Error(`toString#${calls}`);
      return 'k';
    },
  };
};

// The module's shape.
print('exports', Object.keys(webidl).join());
for (const k of Object.keys(webidl)) {
  const f = webidl[k];
  if (typeof f === 'function') {
    print('fn', k, JSON.stringify(f.name), f.length, Object.hasOwn(f, 'prototype'), Object.getOwnPropertyNames(f).join());
  }
}
print('converters', Object.getPrototypeOf(converters), Object.keys(converters).slice(0, 4).join());
for (const k of ['any', 'object', 'DOMString', 'sequence<object>']) {
  const f = converters[k];
  print('conv', k, JSON.stringify(f.name), f.length, Object.hasOwn(f, 'prototype'), Object.getOwnPropertyNames(f).join());
}
for (const [k, f] of [['enum', createEnumConverter('E', [])], ['dict', createDictionaryConverter([])],
  ['seq', createSequenceConverter(converters.any)], ['iface', createInterfaceConverter('I', {})]]) {
  print('made', k, JSON.stringify(f.name), f.length, Object.hasOwn(f, 'prototype'), Object.getOwnPropertyNames(f).join());
}
print('distinct', createEnumConverter('E', []) !== createEnumConverter('E', []),
  createInterfaceConverter('I', {}) !== createInterfaceConverter('I', {}));

// type.
for (const v of [undefined, null, true, 0, NaN, 'x', Symbol('s'), 1n, {}, [], function f() {}, () => {},
  new Proxy({}, {}), Object(1)]) {
  print('type', show(v), type(v).toString());
}
print('type none', type().toString(), type(1) === type(2), typeof type(1), type({}) === type(null),
  type(() => {}) === type({}));

// evenRound.
for (const v of [0, -0, 0.5, 1.5, 2.5, 3.5, -0.5, -1.5, -2.5, -3.5, 0.4, 0.6, -0.4, -0.6, 1.49999, 7.25, -7.75,
  2 ** 52, 2 ** 53, -(2 ** 53), 1e21, NaN, Infinity, -Infinity, '2.5', '', null, undefined, true, [], [3.5], 'x']) {
  attempt(`evenRound ${show(v)}`, () => evenRound(v));
}
attempt('evenRound valueOf', () => evenRound(valued('v', 2.5)));
attempt('evenRound bigint', () => evenRound(1n));
attempt('evenRound symbol', () => evenRound(Symbol('s')));
attempt('evenRound valueOf then bigint', () => {
  let n = 0;
  return evenRound({
    valueOf() {
      log.push('valueOf');
      return n++ ? 1n : 2.5;
    },
  });
});
attempt('evenRound valueOf throws second', () => {
  let n = 0;
  return evenRound({
    valueOf() {
      if (n++) throw new Error('second');
      return 1;
    },
  });
}, 1);

// convertToInt over values, bit lengths and options.
const intValues = [0, -0, 1, -1, 0.5, -0.5, 1.5, 2.5, -2.5, 127, 128, 255, 255.5, 256, 257, -128, -129, 65535, 65536,
  2 ** 31, 2 ** 31 - 1, -(2 ** 31), 2 ** 32, 2 ** 32 + 1, 2 ** 53, 2 ** 53 + 2, -(2 ** 53), 1e300, -1e300, NaN, Infinity,
  -Infinity, '42', '0x10', ' 12 ', 'x', '', null, undefined, true, false, [], [7], {}];
const intOptions = [undefined, {}, { signed: true }, { enforceRange: true }, { signed: true, enforceRange: true },
  { clamp: true }, { signed: true, clamp: true }, { enforceRange: true, clamp: true }, { signed: 1, clamp: 'y' }];
for (const bits of [8, 16, 32, 64]) {
  for (const o of intOptions) {
    const row = intValues.map((v) => {
      try {
        return show(convertToInt('n', v, bits, o));
      } catch (e) {
        return `!${e.code ?? e.name}`;
      }
    });
    print('int', bits, JSON.stringify(o), row.join(' '));
  }
}
attempt('int enforce NaN', () => convertToInt('size', NaN, 32, { enforceRange: true }));
attempt('int enforce range', () => convertToInt('size', 2 ** 33, 32, { enforceRange: true }));
attempt('int enforce negative', () => convertToInt('size', -1, 32, { enforceRange: true }));
attempt('int enforce dotted name', () => convertToInt('options.size', -1, 32, { enforceRange: true }));
attempt('int enforce name object', () => convertToInt({ n: 1 }, Infinity, 8, { enforceRange: true }));
attempt('int enforce -0.5', () => convertToInt('n', -0.5, 8, { enforceRange: true }));
attempt('int symbol', () => convertToInt('n', Symbol('s'), 8));
attempt('int bigint', () => convertToInt('n', 1n, 8));
attempt('int valueOf', () => convertToInt('n', valued('v', 300), 8));
attempt('int throwing valueOf', () => convertToInt('n', { valueOf() { throw new Error('boom'); } }, 8), 1);
attempt('int options null', () => convertToInt('n', 1, 8, null));
attempt('int options 5', () => convertToInt('n', 300, 8, 5));
attempt('int options string', () => convertToInt('n', 300, 8, 'abc'));
attempt('int options tracked', () => convertToInt('n', -1.5, 8, tracked('o', { signed: 1, clamp: 'yes' })));
attempt('int options getter throws', () => convertToInt('n', 1, 8, {
  get enforceRange() {
    throw new Error('getter');
  },
}), 1);
attempt('int no args', () => convertToInt());
attempt('int bits string', () => convertToInt('n', 300, '8'));
attempt('int bits valueOf', () => convertToInt('n', 300, valued('b', 8)));
attempt('int bits valueOf signed', () => convertToInt('n', 200, valued('b', 8), { signed: true }));
attempt('int bits valueOf clamp', () => convertToInt('n', 200, valued('b', 8), { clamp: true }));
attempt('int bits bigint', () => convertToInt('n', 300, 8n));
attempt('int bits bigint signed', () => convertToInt('n', 300, 8n, { signed: true }));
attempt('int bits symbol', () => convertToInt('n', 300, Symbol('b')));
attempt('int bits throwing valueOf', () => convertToInt('n', 300, { valueOf() { throw new Error('bits'); } }), 1);
for (const b of [0, 1, 7.5, 30, 31, 32, 33, 33.5, 52, 53, 54, 63, 65, 1100, -1, -31, 0.5, NaN, Infinity, -Infinity,
  undefined]) {
  attempt(`int bits ${show(b)}`, () => [
    convertToInt('n', 3e9, b), convertToInt('n', -3e9, b, { signed: true }), convertToInt('n', 1e10, b, { clamp: true }),
    convertToInt('n', 2 ** 40 + 3, b), convertToInt('n', 5, b, { signed: true, clamp: true }),
  ].map(show).join(' '));
  attempt(`int bits ${show(b)} enforce`, () => convertToInt('n', 5.5, b, { enforceRange: true, signed: true }));
}

// converters.any, .object and .DOMString.
attempt('any', () => converters.any(5));
attempt('any none', () => converters.any());
for (const v of [{}, [], function f() {}, null, undefined, 5, 'x', Symbol('s'), 1n]) {
  attempt(`object ${show(v)}`, () => converters.object(v));
}
attempt('object opts ignored', () => converters.object(5, { prefix: 'P', context: 'C', code: 'X' }));
attempt('object plain call', () => {
  const f = converters.object;
  return f(5);
});
attempt('object as another method', () => ({ check: converters.object }).check(5));
for (const v of ['s', 1, -0, null, undefined, true, 1n, {}, [1, 2], { toString() { log.push('toString'); return 'T'; } }]) {
  attempt(`DOMString ${show(v)}`, () => converters.DOMString(v));
}
attempt('DOMString symbol', () => converters.DOMString(Symbol('s')));
attempt('DOMString throwing toString', () => converters.DOMString({ toString() { throw new Error('ts'); } }), 1);
attempt('DOMString plain call', () => {
  const f = converters.DOMString;
  return f(Symbol('x'));
});
attempt('DOMString as another method', () => ({ str: converters.DOMString }).str(Symbol('x')));

// Sequences.
const seq = converters['sequence<object>'];
attempt('seq array', () => seq([{ a: 1 }, [2]]));
attempt('seq set', () => seq(new Set([{}, []])));
attempt('seq empty', () => seq([]));
attempt('seq string', () => seq('ab'));
attempt('seq number', () => seq(5));
attempt('seq number ctx', () => seq(5, { prefix: 'P', context: 'C' }));
attempt('seq null', () => seq(null));
attempt('seq opts null', () => seq(5, null));
attempt('seq no iterator', () => seq({}));
attempt('seq bad element', () => seq([{}, 5]));
attempt('seq bad element ctx', () => seq([{}, 5], { context: 'list', prefix: 'P' }));
attempt('seq iterator not callable', () => seq({ [Symbol.iterator]: 5 }));
attempt('seq iterator undefined', () => seq({ [Symbol.iterator]() { return undefined; } }));
attempt('seq iterator null', () => seq({ [Symbol.iterator]() { return null; } }));
attempt('seq iterator 5', () => seq({ [Symbol.iterator]() { return 5; } }));
attempt('seq next not callable', () => seq({ [Symbol.iterator]() { return { next: 5 }; } }));
attempt('seq next missing', () => seq({ [Symbol.iterator]() { return {}; } }));
attempt('seq next undefined', () => seq({ [Symbol.iterator]() { return { next() {} }; } }));
attempt('seq next null', () => seq({ [Symbol.iterator]() { return { next() { return null; } }; } }));
attempt('seq next 5', () => seq({ [Symbol.iterator]() { return { next() { return 5; } }; } }));
attempt('seq done truthy', () => {
  let i = 0;
  return seq({ [Symbol.iterator]() { return { next() { return i++ < 2 ? { done: 1, value: {} } : { done: true }; } }; } });
});
attempt('seq throwing next', () => seq({ [Symbol.iterator]() { return { next() { throw new Error('next'); } }; } }), 1);
attempt('seq throwing iterator', () => seq({ [Symbol.iterator]() { throw new Error('iter'); } }), 1);
attempt('seq tracked', () => {
  const items = [{ x: 1 }];
  let i = 0;
  const it = tracked('it', {
    next() {
      log.push('next');
      return tracked('res', i < items.length ? { done: false, value: items[i++] } : { done: true });
    },
  });
  return seq(tracked('V', {
    [Symbol.iterator]() {
      log.push('iter');
      return it;
    },
  }), tracked('opts', { context: 'C', prefix: 'P' }));
});
attempt('seq context throws', () => seq([{}], { context: { toString() { throw new Error('ctx'); } } }), 1);
attempt('seq as another method', () => ({ s: seq }).s(5));
attempt('seq plain call', () => {
  const f = seq;
  return f(5);
});
const echo = function(v, o) {
  log.push(`conv ${show(v)} ${show(o)} ${this === undefined}`);
  return v;
};
attempt('createSequence custom', () => createSequenceConverter(echo)([1, 2], { prefix: 'p', context: 'c', other: 1 }));
attempt('createSequence no opts', () => createSequenceConverter(echo)([1]));
attempt('createSequence opts without context', () => createSequenceConverter(echo)([1], { z: 1 }));
attempt('createSequence non-callable converter', () => createSequenceConverter(5)([1]));
attempt('createSequence none', () => createSequenceConverter()([]));
attempt('createSequence none 1', () => createSequenceConverter()([1]));

// makeException.
for (const [label, opts] of [['none', undefined], ['empty', {}], ['prefix', { prefix: 'P' }], ['context', { context: 'C' }],
  ['empty context', { context: '' }], ['array context', { context: [] }], ['length0', { context: { length: 0 } }],
  ['code', { code: 'ERR_X' }], ['falsy code', { code: 0 }], ['all', { prefix: 'P', context: 'C', code: 'ERR_Y' }],
  ['number prefix', { prefix: 7 }], ['null context', { context: null }], ['number context', { context: 5 }],
  ['primitive opts', 5], ['string opts', 'abc']]) {
  attempt(`makeException ${label}`, () => showErr(makeException('msg', opts)));
}
attempt('makeException tracked', () => showErr(makeException('msg', tracked('o', { prefix: 'P', context: 'C', code: 'E' }))));
attempt('makeException null opts', () => makeException('msg', null));
attempt('makeException symbol prefix', () => makeException('msg', { prefix: Symbol('p') }));
attempt('makeException symbol context', () => makeException('msg', { context: Symbol('c') }));
attempt('makeException symbol message', () => makeException(Symbol('m')));
attempt('makeException throwing context', () => makeException('m', { context: { toString() { throw new Error('c'); } } }), 1);
attempt('makeException throwing message', () => makeException({ toString() { throw new Error('m'); } }), 1);
attempt('makeException object message', () => showErr(makeException({ toString() { log.push('toString'); return 'M'; } })));
attempt('makeException prefix valueOf', () => showErr(makeException('m', { prefix: valued('p', 'V') })));
attempt('makeException no args', () => showErr(makeException()));
attempt('makeException code setter', () => {
  Object.defineProperty(TypeError.prototype, 'code', {
    configurable: true,
    set(v) {
      log.push(`set code ${v}`);
    },
  });
  try {
    return showErr(makeException('m'));
  } finally {
    delete TypeError.prototype.code;
  }
});

// Enums.
const Color = createEnumConverter('Color', ['red', 'green']);
attempt('enum ok', () => Color('red'));
attempt('enum coerces', () => Color({ toString() { log.push('toString'); return 'green'; } }));
attempt('enum bad', () => Color('blue'));
attempt('enum bad opts', () => Color('blue', { prefix: 'P', context: 'C', code: 'IGNORED' }));
attempt('enum bad tracked opts', () => Color('blue', tracked('o', { prefix: 'P', context: 'C' })));
attempt('enum bad null opts', () => Color('blue', null));
attempt('enum symbol', () => Color(Symbol('s')));
attempt('enum throwing toString', () => Color({ toString() { throw new Error('ts'); } }), 1);
attempt('enum as another method', () => ({ e: Color }).e('x'));
attempt('enum plain call', () => {
  const f = Color;
  return f('x');
});
attempt('enum values set', () => createEnumConverter('T', new Set(['a']))('a'));
attempt('enum values tracked', () => createEnumConverter('T', tracked('vals', ['a', 'b']))('b'));
attempt('enum values string', () => createEnumConverter('T', 'ab')('a'));
attempt('enum values undefined', () => createEnumConverter('T')('undefined'));
attempt('enum values number', () => createEnumConverter('T', 5));
attempt('enum values non-string', () => createEnumConverter('T', [1])('1'));
attempt('enum name object', () => createEnumConverter({ toString() { log.push('name'); return 'N'; } }, [])('x'));
attempt('enum name symbol', () => createEnumConverter(Symbol('n'), [])('x'));

// Dictionaries.
const Dict = createDictionaryConverter([
  { key: 'zeta', converter: converters.DOMString },
  { key: 'alpha', converter: converters.any, defaultValue: () => 'dflt' },
  { key: 'mid', converter: converters.object, required: true },
]);
attempt('dict ok', () => Dict({ zeta: 1, mid: {} }));
attempt('dict all', () => Dict({ zeta: 1, alpha: 2, mid: [] }));
attempt('dict missing required', () => Dict({ zeta: 1 }));
attempt('dict missing required ctx', () => Dict({}, { prefix: 'P', context: 'C' }));
attempt('dict null', () => Dict(null));
attempt('dict undefined', () => Dict());
attempt('dict primitive', () => Dict(5));
attempt('dict primitive ctx', () => Dict('s', { context: 'C' }));
attempt('dict function', () => Dict(Object.assign(() => {}, { mid: {} })));
attempt('dict member throws', () => Dict({ zeta: Symbol('s'), mid: {} }));
attempt('dict member throws ctx', () => Dict({ mid: 5 }, { prefix: 'P', context: 'C' }));
attempt('dict tracked', () => Dict(tracked('V', { zeta: 'z', mid: {}, extra: 1 })));
attempt('dict tracked opts', () => Dict({ zeta: 'z', mid: {} }, tracked('o', { prefix: 'P', context: 'C' })));
attempt('dict inherited', () => Dict(Object.create({ zeta: 'inherited', mid: {} })));
attempt('dict as another method', () => ({ d: Dict }).d(5));
attempt('dict plain call', () => {
  const f = Dict;
  return f(5);
});
attempt('dict sort', () => {
  const ms = ['b', 'a', 'c', 'a', 'd'].map((k, i) => tracked(`m${i}`, {
    key: k,
    converter(v, o) {
      log.push(`conv ${k} ${show(o)} ${this === undefined}`);
      return v;
    },
  }));
  log.push('--');
  const d = createDictionaryConverter(ms);
  log.push('--');
  return d({ a: 1, b: 2, c: 3 }, { context: 'X', prefix: 'P' });
});
attempt('dict members 5', () => createDictionaryConverter(5)({}));
attempt('dict members undefined', () => createDictionaryConverter());
attempt('dict members array-like', () => createDictionaryConverter({ length: 1, 0: { key: 'k', converter: converters.any } })({ k: 1 }));
attempt('dict key getter throws', () => createDictionaryConverter([{ get key() { throw new Error('key'); } }, { key: 'b' }]), 1);
attempt('dict symbol keys compare', () => createDictionaryConverter([{ key: Symbol('a') }, { key: Symbol('b') }]));
attempt('dict symbol key', () => createDictionaryConverter([{ key: Symbol('a'), converter: converters.any }])({}));
attempt('dict symbol key present', () => {
  const k = Symbol('a');
  return createDictionaryConverter([{ key: k, converter: converters.any }])({ [k]: 1 });
});
attempt('dict converter not callable', () => createDictionaryConverter([{ key: 'k', converter: 5 }])({ k: 1 }));
attempt('dict defaultValue non-function', () => createDictionaryConverter([{ key: 'k', defaultValue: 5, required: true }])({}));
attempt('dict defaultValue this', () => createDictionaryConverter([{
  key: 'k',
  defaultValue() {
    log.push(`this ${this.key}`);
    return 1;
  },
}])({}));
attempt('dict defaultValue throws', () => createDictionaryConverter([{ key: 'k', defaultValue() { throw new Error('dv'); } }])({}), 1);
attempt('dict member null', () => createDictionaryConverter([null])({}));
attempt('dict member 5', () => createDictionaryConverter([5])({}));
for (const n of [1, 2, 3]) {
  attempt(`dict key toString #${n}`, () => createDictionaryConverter([{ key: counted(n), converter: converters.any }])({ k: 1 }), 1);
  attempt(`dict key toString #${n} ctx`, () => createDictionaryConverter([{ key: counted(n), converter: converters.any }])({ k: 1 }, { context: 'C' }), 1);
  attempt(`dict key toString #${n} default`, () => createDictionaryConverter([{ key: counted(n), defaultValue: () => 2 }])({}), 1);
  attempt(`dict key toString #${n} required`, () => createDictionaryConverter([{ key: counted(n), required: true }])({}), 1);
}

// Interfaces.
class Foo {}
const IFoo = createInterfaceConverter('Foo', Foo.prototype);
attempt('iface ok', () => IFoo(new Foo()) instanceof Foo);
attempt('iface inherited', () => IFoo(Object.create(new Foo())) !== undefined);
attempt('iface bad', () => IFoo({}));
attempt('iface bad ctx', () => IFoo({}, { context: 'signal' }));
attempt('iface bad ctx number', () => IFoo({}, { context: 5 }));
attempt('iface primitive', () => IFoo(5));
attempt('iface null', () => IFoo(null));
attempt('iface opts null', () => IFoo(5, null));
attempt('iface tracked opts', () => IFoo(5, tracked('o', { context: 'c' })));
attempt('iface context getter', () => {
  let n = 0;
  return IFoo(5, {
    get context() {
      log.push('context');
      return n++ ? 7 : 'first';
    },
  });
});
attempt('iface proxy', () => IFoo(new Proxy({}, {
  getPrototypeOf() {
    log.push('getPrototypeOf');
    return Foo.prototype;
  },
})) !== undefined);
attempt('iface I null', () => createInterfaceConverter('X', null)({}));
attempt('iface I null primitive', () => createInterfaceConverter('X', null)(5));
attempt('iface as another method', () => ({ f: IFoo }).f(5));
attempt('iface plain call', () => {
  const f = IFoo;
  return f(5);
});
attempt('iface name array', () => createInterfaceConverter(['A', 'B'], Foo.prototype)(1));
attempt('iface name lower', () => createInterfaceConverter('foo', Foo.prototype)(1));

// Throws in an object literal's spread, and in a member context's conversion.
const throwingOpts = () => ({
  get prefix() {
    throw new Error('spread');
  },
});
attempt('enum spread throws', () => Color('blue', throwingOpts()), 1);
attempt('seq spread throws', () => seq([{}], throwingOpts()), 1);
attempt('dict context throws', () => Dict({ zeta: 1, mid: {} }, { context: { toString() { throw new Error('ctx'); } } }), 1);
