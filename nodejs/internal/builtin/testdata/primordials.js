'use strict';
// internal/per_context/primordials: the object, members of each kind it copies, its Safe* classes and
// promise helpers (when each settles, counted in ticks), hardenRegExp and SafeStringPrototypeSearch,
// with what they throw and the frames of primordials' own. Under node it runs with
// --expose-internals; warp's test hands it internal/test/binding.
const { primordials: P } = globalThis.testBinding ?? require('internal/test/binding');
const frames = (e) => String(e && e.stack).split('\n').map((l) => l.trim())
  .filter((l) => l.startsWith('at ') && l.includes('node:internal/per_context/primordials')).join(' | ');
const fn = (v) => (typeof v === 'function' ?
  `fn ${JSON.stringify(v.name)} ${v.length}${Object.hasOwn(v, 'prototype') ? ' proto' : ''}` :
  v && typeof v === 'object' ? `object ${Object.getPrototypeOf(v) === null ? 'null' : v.constructor && v.constructor.name}` :
    `${typeof v} ${String(v)}`);
const show = (v) => {
  if (Array.isArray(v)) {
    return `${Object.getPrototypeOf(v) === null ? 'null ' : ''}[${Array.prototype.map.call(v, show).join(', ')}]`;
  }
  if (v && typeof v === 'object') {
    const proto = Object.getPrototypeOf(v);
    const name = proto === null ? 'null' : v.constructor && v.constructor.name;
    return `${name} {${Object.keys(v).map((k) => `${k}: ${show(v[k])}`).join(', ')}}`;
  }
  return typeof v === 'string' ? JSON.stringify(v) : String(v);
};
const t = (label, f) => {
  try {
    print(label, show(f()));
  } catch (e) {
    print(label, 'threw', e && e.name, JSON.stringify(e && e.message));
    const fr = frames(e);
    if (fr) print('  ', fr);
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'missing';
  const attrs = `${d.writable ? 'w' : '-'}${d.enumerable ? 'e' : '-'}${d.configurable ? 'c' : '-'}`;
  return 'value' in d ? `${fn(d.value)} ${attrs}` : `accessor ${fn(d.get)} ${fn(d.set)} ${attrs}`;
};
const keys = (o) => Reflect.ownKeys(o).map(String).join(',');
// node makes its primordials in its snapshot, before V8 adds Error.stackTraceLimit and the features it
// ships after the snapshot (Promise.try, the Set methods): node's lack them, and SafeSet their copies,
// which warp's have, made at run time as node's are under --no-node-snapshot.
const lateSetMethods = ['union', 'intersection', 'difference', 'symmetricDifference', 'isSubsetOf', 'isSupersetOf',
  'isDisjointFrom'];
const late = new Set(['ErrorStackTraceLimit', 'PromiseTry',
  ...lateSetMethods.map((m) => `SetPrototype${m[0].toUpperCase()}${m.slice(1)}`)]);

print('object', Object.isFrozen(P), Object.getPrototypeOf(P) === null);
{
  const all = Reflect.ownKeys(P).map(String).filter((k) => !late.has(k));
  print('keys', all.length);
  for (let i = 0; i < all.length; i += 20) print('keys', i, all.slice(i, i + 20).join(','));
}
for (const k of [
  'uncurryThis', 'applyBind', 'Proxy', 'globalThis', 'decodeURI', 'escape', 'eval', 'JSONParse', 'JSONSymbolToStringTag',
  'MathMax', 'MathMaxApply', 'MathPI', 'ReflectApply', 'ProxyRevocable', 'ProxyLength', 'Array', 'ArrayFrom', 'ArrayOf',
  'ArrayOfApply', 'ArrayLength', 'ArrayPrototype', 'ArrayGetSymbolSpecies', 'ArrayPrototypePush', 'ArrayPrototypePushApply',
  'ArrayPrototypeUnshiftApply', 'ArrayPrototypeLength', 'ArrayPrototypeSymbolIterator', 'ArrayPrototypeSymbolUnscopables',
  'ObjectPrototypeGet__proto__', 'ObjectPrototypeSet__proto__', 'ObjectPrototype__defineGetter__', 'FunctionPrototypeCall',
  'FunctionPrototypeSymbolHasInstance', 'StringFromCharCodeApply', 'StringPrototypeConcatApply', 'MapPrototypeGetSize',
  'RegExpPrototypeGetFlags', 'DatePrototypeSymbolToPrimitive', 'ErrorCaptureStackTrace', 'SymbolIterator', 'Promise',
  'PromiseResolve', 'PromiseAll', 'PromiseWithResolvers', 'PromisePrototypeThen', 'PromiseGetSymbolSpecies', 'TypedArray',
  'TypedArrayFrom', 'TypedArrayOf', 'TypedArrayOfApply', 'TypedArrayGetSymbolSpecies', 'TypedArrayPrototype',
  'TypedArrayPrototypeGetLength', 'TypedArrayPrototypeGetSymbolToStringTag', 'ArrayIterator', 'ArrayIteratorPrototype',
  'ArrayIteratorPrototypeNext', 'ArrayIteratorPrototypeSymbolToStringTag', 'StringIterator', 'StringIteratorPrototypeNext',
  'IteratorPrototype', 'SafeArrayIterator', 'SafeStringIterator', 'makeSafe', 'SafeMap', 'SafeWeakMap', 'SafeSet',
  'SafeWeakSet', 'SafeFinalizationRegistry', 'SafeWeakRef', 'SafePromisePrototypeFinally', 'AsyncIteratorPrototype',
  'SafePromiseAll', 'SafePromiseAllReturnArrayLike', 'SafePromiseAllReturnVoid', 'SafePromiseAllSettled',
  'SafePromiseAllSettledReturnVoid', 'SafePromiseAny', 'SafePromiseRace', 'hardenRegExp', 'SafeStringPrototypeSearch',
]) print('key', k, desc(P, k));
print('same', P.Array === Array, P.globalThis === globalThis, P.eval === eval, P.ArrayPrototype === Array.prototype,
  P.TypedArray === Object.getPrototypeOf(Uint8Array), P.TypedArrayPrototype === P.TypedArray.prototype,
  P.ArrayIteratorPrototype === Object.getPrototypeOf([][Symbol.iterator]()),
  P.ArrayIterator.prototype === P.ArrayIteratorPrototype, Object.getPrototypeOf(P.ArrayIterator) === Object.prototype,
  keys(P.ArrayIterator), P.IteratorPrototype === Object.getPrototypeOf(P.ArrayIteratorPrototype),
  P.AsyncIteratorPrototype === Object.getPrototypeOf(Object.getPrototypeOf(async function* () {}).prototype),
  P.SymbolIterator === Symbol.iterator, P.MathPI === Math.PI);

t('uncurryThis', () => P.uncurryThis(Array.prototype.join)([1, 2], '-'));
t('applyBind', () => P.applyBind(Math.max, Math)([1, 3]));
t('ArrayPrototypePush', () => { const a = [0]; return [P.ArrayPrototypePush(a, 1, 2), a]; });
t('ArrayPrototypePushApply', () => { const a = [0]; return [P.ArrayPrototypePushApply(a, [3, 4]), a]; });
t('ArrayOfApply', () => P.ArrayOfApply([1, 2]));
t('MathMaxApply', () => P.MathMaxApply([1, 5, 2]));
t('StringFromCharCodeApply', () => P.StringFromCharCodeApply([104, 105]));
t('ObjectPrototypeGet__proto__', () => P.ObjectPrototypeGet__proto__([]) === Array.prototype);
t('TypedArrayPrototypeGetLength', () => P.TypedArrayPrototypeGetLength(new Uint8Array(3)));
t('TypedArrayOf', () => Array.from(P.TypedArrayOf(Uint8Array, 1, 2)));
t('TypedArrayOfApply', () => Array.from(P.TypedArrayOfApply(Uint8Array, [3, 4])));
t('PromiseResolve', () => P.PromiseResolve(1) instanceof Promise);
t('PromiseAll unbound', () => { const { all } = Promise; return all([]) instanceof Promise; });
t('ArrayIteratorPrototypeNext', () => P.ArrayIteratorPrototypeNext([7][Symbol.iterator]()));
t('MapPrototypeGetSize', () => P.MapPrototypeGetSize(new Map([[1, 2]])));
t('ArrayPrototypePush frozen', () => P.ArrayPrototypePush(Object.freeze([]), 1));

for (const name of ['SafeMap', 'SafeWeakMap', 'SafeSet', 'SafeWeakSet', 'SafeFinalizationRegistry', 'SafeWeakRef']) {
  const C = P[name];
  print('class', name, fn(C), Object.isFrozen(C), Object.isFrozen(C.prototype), Object.getPrototypeOf(C.prototype) === null,
    Object.getPrototypeOf(C) === globalThis[name.slice(4)]);
  print('  static', keys(C));
  print('  proto', Reflect.ownKeys(C.prototype).filter((k) => !lateSetMethods.includes(k))
    .map((k) => `${String(k)} ${desc(C.prototype, k)}`).join('; '));
}
print('copied', P.SafeMap.prototype.get === Map.prototype.get, P.SafeMap.prototype.entries === Map.prototype.entries,
  P.SafeMap.prototype[Symbol.iterator] === P.SafeMap.prototype.entries, P.SafeSet.prototype.keys === P.SafeSet.prototype.values);
t('SafeMap spread', () => [...new P.SafeMap([[1, 'a'], [2, 'b']])]);
t('SafeMap size', () => new P.SafeMap([[1, 'a']]).size);
t('SafeSet values', () => [...new P.SafeSet([1, 2, 2]).values()]);
{
  const it = new P.SafeMap([[1, 2]]).entries();
  const proto = Object.getPrototypeOf(it);
  print('safe iterator', fn(proto.constructor), keys(it), keys(proto), Object.getPrototypeOf(proto) === null,
    Object.isFrozen(proto), Object.isFrozen(proto.constructor), it[Symbol.iterator]() === it, show(it.next()), show(it.next()));
  print('safe iterators', Object.getPrototypeOf(new P.SafeMap().keys()) === proto,
    Object.getPrototypeOf(new P.SafeSet().values()) !== proto);
}
{
  const mapIteratorProto = Object.getPrototypeOf(new Map().entries());
  const next = mapIteratorProto.next;
  mapIteratorProto.next = () => ({ done: true, value: undefined });
  t('SafeMap patched next', () => [...new P.SafeMap([[1, 2]])]);
  mapIteratorProto.next = next;
}
t('SafeMap number', () => new P.SafeMap(5));
t('SafeMap call', () => P.SafeMap());
t('SafeMap extra arguments', () => new P.SafeMap(undefined, 5).size);
t('SafeSet number', () => new P.SafeSet(5));
t('SafeWeakMap key', () => new P.SafeWeakMap([[1, 2]]));
t('SafeWeakSet value', () => new P.SafeWeakSet([1]));
t('SafeFinalizationRegistry', () => new P.SafeFinalizationRegistry(5));
t('SafeWeakRef', () => new P.SafeWeakRef(5));
t('SafeWeakRef deref', () => { const o = {}; return new P.SafeWeakRef(o).deref() === o; });
t('SafeMap entries this', () => P.SafeMap.prototype.entries.call({}));
t('SafeSet values this', () => P.SafeSet.prototype.values.call(new Map()));
t('SafeMap size this', () => Object.getOwnPropertyDescriptor(P.SafeMap.prototype, 'size').get.call({}));
class SubMap extends P.SafeMap {}
t('SafeMap subclass', () => { const m = new SubMap([[1, 2]]); return [m instanceof SubMap, m.get(1)]; });

for (const name of ['SafeArrayIterator', 'SafeStringIterator']) {
  const C = P[name];
  print('iterator class', name, fn(C), Object.isFrozen(C), Object.isFrozen(C.prototype),
    Object.getPrototypeOf(C.prototype) === null, keys(C.prototype), keys(C));
}
t('SafeArrayIterator', () => [...new P.SafeArrayIterator([1, 2])]);
t('SafeArrayIterator own', () => keys(new P.SafeArrayIterator([])));
t('SafeArrayIterator null', () => new P.SafeArrayIterator(null));
t('SafeArrayIterator next this', () => P.SafeArrayIterator.prototype.next.call({}));
t('SafeArrayIterator call', () => P.SafeArrayIterator([1]));
t('SafeStringIterator', () => [...new P.SafeStringIterator('a\u{1F600}b')]);
t('SafeStringIterator number', () => [...new P.SafeStringIterator(12)]);
t('SafeStringIterator null', () => new P.SafeStringIterator(undefined));

t('makeSafe number', () => P.makeSafe(5, {}));
t('makeSafe plain', () => P.makeSafe({ prototype: {} }, { prototype: {} }));
t('makeSafe set', () => {
  const S = P.makeSafe(Set, class SafeX extends Set {
    constructor(i) { super(i); } // eslint-disable-line no-useless-constructor
  });
  return [[...new S([1, 2])], Object.isFrozen(S), keys(S.prototype)];
});

const re = P.hardenRegExp(/a(b)/g);
print('hardenRegExp', keys(re), re.flags, re.global, re.source, re.lastIndex, Object.isFrozen(re));
print('hardened', desc(re, 'exec'), desc(re, 'flags'), desc(re, Symbol.split), desc(re, 'constructor'));
t('hardened replace', () => 'xaby'.replace(re, '$1'));
t('hardened split', () => 'a,b,ab'.split(P.hardenRegExp(/,/)));
t('hardened match', () => 'abab'.match(P.hardenRegExp(/b/g)));
t('hardenRegExp number', () => P.hardenRegExp(5));
t('hardenRegExp object', () => P.hardenRegExp({}));
{
  const R = re.constructor[Symbol.species];
  print('splitter', fn(R), Object.getPrototypeOf(R.prototype) === null, keys(R.prototype),
    desc(R.prototype, 'lastIndex'), desc(R.prototype, 'exec'));
  t('splitter', () => { const s = new R('b', 'g'); const m = s.exec('abcb'); const at = s.lastIndex; s.lastIndex = 0; return [m[0], m.index, at, s.lastIndex]; });
  t('splitter exec this', () => R.prototype.exec.call({}));
  t('splitter lastIndex this', () => Object.getOwnPropertyDescriptor(R.prototype, 'lastIndex').get.call({}));
  t('splitter set lastIndex this', () => Object.getOwnPropertyDescriptor(R.prototype, 'lastIndex').set.call({}, 1));
  t('splitter bad', () => new R('('));
  t('splitter call', () => R('a'));
}
t('SafeStringPrototypeSearch', () => P.SafeStringPrototypeSearch('abcb', /c/));
t('SafeStringPrototypeSearch sticky', () => { const r = /b/y; r.lastIndex = 3; return [P.SafeStringPrototypeSearch('abcb', r), r.lastIndex]; });
t('SafeStringPrototypeSearch none', () => P.SafeStringPrototypeSearch('x', /c/));
t('SafeStringPrototypeSearch frozen', () => P.SafeStringPrototypeSearch('x', Object.freeze(/c/)));
t('SafeStringPrototypeSearch number', () => P.SafeStringPrototypeSearch('x', 5));
t('SafeStringPrototypeSearch object', () => P.SafeStringPrototypeSearch('x', {}));

// When a promise settles: the ticks before it, the awaits of a counter running next to it.
const settle = async (label, f) => {
  const log = [];
  let p;
  try {
    p = f();
  } catch (e) {
    print(label, 'threw', e && e.name, JSON.stringify(e && e.message));
    return;
  }
  p.then((v) => log.push(`fulfilled ${show(v)}`), (e) => {
    log.push(`rejected ${e && e.name} ${JSON.stringify(e && e.message)}`);
    const fr = frames(e);
    if (fr) log.push(`frames ${fr}`);
  });
  for (let i = 0; i < 10; i++) {
    log.push(i);
    await null;
  }
  print(label, fn(p), log.join(' '));
};
(async () => {
  const r = (v) => Promise.resolve(v);
  const j = (m) => Promise.reject(new Error(m));
  await settle('SafePromiseAll', () => P.SafePromiseAll([r(1), r(2)]));
  await settle('SafePromiseAll mapFn', () => P.SafePromiseAll([1, 2], (v, i) => r(v * 10 + i)));
  await settle('SafePromiseAll empty', () => P.SafePromiseAll([]));
  await settle('SafePromiseAll rejected', () => P.SafePromiseAll([r(1), j('no')]));
  await settle('SafePromiseAll value', () => P.SafePromiseAll([2]));
  await settle('SafePromiseAll mapFn throws', () => P.SafePromiseAll([1], () => { throw new Error('map'); }));
  await settle('SafePromiseAll null', () => P.SafePromiseAll(null));
  await settle('SafePromiseAll thenable', () => P.SafePromiseAll([{ then(f) { f('t'); } }], (v) => r(v)));
  await settle('SafePromiseAllReturnArrayLike', () => P.SafePromiseAllReturnArrayLike([r(1), 2]));
  await settle('SafePromiseAllReturnArrayLike mapFn', () => P.SafePromiseAllReturnArrayLike([1], (v, i) => v + i + 1));
  await settle('SafePromiseAllReturnArrayLike empty', () => P.SafePromiseAllReturnArrayLike([]));
  await settle('SafePromiseAllReturnArrayLike arraylike', () => P.SafePromiseAllReturnArrayLike({ length: '2', 0: 'a', 1: r('b') }));
  await settle('SafePromiseAllReturnArrayLike rejected', () => P.SafePromiseAllReturnArrayLike([j('x'), r(1)]));
  await settle('SafePromiseAllReturnArrayLike null', () => P.SafePromiseAllReturnArrayLike(null));
  await settle('SafePromiseAllReturnVoid', () => P.SafePromiseAllReturnVoid([r(1), r(2)]));
  await settle('SafePromiseAllReturnVoid empty', () => P.SafePromiseAllReturnVoid([]));
  await settle('SafePromiseAllReturnVoid mapFn', () => P.SafePromiseAllReturnVoid([1], (v) => r(v)));
  await settle('SafePromiseAllReturnVoid rejected', () => P.SafePromiseAllReturnVoid([j('v')]));
  await settle('SafePromiseAllReturnVoid null', () => P.SafePromiseAllReturnVoid(null));
  await settle('SafePromiseAllSettled', () => P.SafePromiseAllSettled([j('s'), r(2)]));
  await settle('SafePromiseAllSettled mapFn', () => P.SafePromiseAllSettled([1], (v) => r(v)));
  await settle('SafePromiseAllSettledReturnVoid', () => P.SafePromiseAllSettledReturnVoid([j('s'), r(2)]));
  await settle('SafePromiseAllSettledReturnVoid empty', () => P.SafePromiseAllSettledReturnVoid([]));
  await settle('SafePromiseAny', () => P.SafePromiseAny([j('a'), r(2)]));
  await settle('SafePromiseAny rejected', () => P.SafePromiseAny([j('a')]));
  await settle('SafePromiseRace', () => P.SafePromiseRace([new Promise(() => {}), r(3)]));
  await settle('SafePromiseRace empty', () => P.SafePromiseRace([]).then(() => 'never'));
  await settle('SafePromisePrototypeFinally', () => P.SafePromisePrototypeFinally(r(1), () => 'ignored'));
  await settle('SafePromisePrototypeFinally rejected', () => P.SafePromisePrototypeFinally(j('f'), () => {}));
  await settle('SafePromisePrototypeFinally throws', () => P.SafePromisePrototypeFinally(r(1), () => { throw new Error('in finally'); }));
  await settle('SafePromisePrototypeFinally waits', () => P.SafePromisePrototypeFinally(r(1), () => r(2)));
  await settle('SafePromisePrototypeFinally none', () => P.SafePromisePrototypeFinally(r(1)));
  await settle('SafePromisePrototypeFinally value', () => P.SafePromisePrototypeFinally(5, () => {}));
})();
