'use strict';
// internal/source_map/source_map_cache_map's SourceMapCacheMap: entries by key on their module
// instances, set's WeakRef target check, get, size, the iterator (which goes on through entries set
// while it iterates; a key set again keeps its place; one that is done stays done), keys of any kind
// (SameValueZero), an array-like of keys, the private member checks on an object that is no
// SourceMapCacheMap, and the class and its frozen prototype. Every instance is kept alive.
const { SourceMapCacheMap } = globalThis.sourceMapCacheMap ??
  require('internal/source_map/source_map_cache_map');
const frames = (stack) => String(stack).split('\n').slice(1)
  .filter((l) => /node:internal\/source_map\//.test(l))
  .map((l) => l.trim()).join(' | ');
const t = (label, f) => {
  try {
    print(label, 'ok', String(f()));
  } catch (e) {
    print(label, e.name, e.message, '|', frames(e.stack));
  }
};
const keep = [];
const inst = () => {
  const o = {};
  keep.push(o);
  return o;
};

const m = new SourceMapCacheMap();
const a = inst();
const b = inst();
t('size empty', () => m.size);
t('set a', () => m.set(['k1', 'k2'], { d: 'a' }, a));
t('set b', () => m.set(['k3'], { d: 'b' }, b));
t('get k1', () => m.get('k1').d);
t('get k2 same', () => m.get('k2') === m.get('k1'));
t('get k3', () => m.get('k3').d);
t('get none', () => m.get('zz'));
t('size', () => m.size);
t('instance keys', () => Reflect.ownKeys(a).length);
t('set again', () => m.set(['k1'], { d: 'a2' }, b));
t('after set again', () => ['k1', 'k2', 'k3'].map((k) => m.get(k).d).join());
t('order', () => [...m].map(([k, v]) => `${k}=${v.d}`).join());
t('iterate adding', () => {
  const out = [];
  for (const [k] of m) {
    out.push(k);
    if (k === 'k1') m.set(['k4'], { d: 'c' }, inst());
  }
  return out.join();
});
t('iterator shape', () => {
  const it = m[Symbol.iterator]();
  return [it[Symbol.iterator]() === it, Reflect.ownKeys(it).map(String).join(' '), it.next.name,
    it.next.length, 'prototype' in it.next, Object.getPrototypeOf(it) === Object.prototype].join();
});
t('iterator done stays', () => {
  const it = m[Symbol.iterator]();
  const first = JSON.stringify(it.next());
  while (!it.next().done);
  m.set(['k5'], { d: 'e' }, inst());
  return `${first} ${JSON.stringify(it.next())} ${Reflect.ownKeys(it.next()).join()}`;
});
t('set primitive', () => m.set(['x'], {}, 1));
t('set undefined', () => m.set(['x'], {}, undefined));
t('size after bad', () => m.size);
t('set string keys', () => m.set('ab', { d: 's' }, inst()));
t('get a b', () => [m.get('a')?.d, m.get('b')?.d, m.get('ab')].join());
t('set keys null', () => m.set(null, {}, inst()));
t('other keys', () => {
  const o = {};
  m.set([1, NaN, o, -0], { d: 'n' }, inst());
  return [m.get(1)?.d, m.get(NaN)?.d, m.get(o)?.d, m.get(0)?.d, m.get('1')].join();
});
t('set returns', () => m.set([], {}, inst()));
t('size end', () => m.size);
t('brand get', () => SourceMapCacheMap.prototype.get.call({}, 'k'));
t('brand size', () => Object.getOwnPropertyDescriptor(SourceMapCacheMap.prototype, 'size').get.call({}));
t('brand set', () => SourceMapCacheMap.prototype.set.call({}, ['k'], {}, inst()));
t('brand set empty', () => SourceMapCacheMap.prototype.set.call({}, [], {}, inst()));
t('brand iterator', () => SourceMapCacheMap.prototype[Symbol.iterator].call({}));
t('proto frozen', () => Object.isFrozen(SourceMapCacheMap.prototype));
t('proto keys', () => Reflect.ownKeys(SourceMapCacheMap.prototype).map(String).join());
t('class', () => [SourceMapCacheMap.name, SourceMapCacheMap.length, typeof SourceMapCacheMap].join());
t('call class', () => SourceMapCacheMap());
