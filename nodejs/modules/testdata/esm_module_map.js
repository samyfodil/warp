// node's lib/internal/modules/esm/module_map: ResolveCache and LoadCache, the ES module loader's
// caches. Their shapes, keys, values and errors, in node's frames, and what of a caller's code they
// run. Under node it runs with --expose-internals; warp's test hands it the modules.
'use strict';
const util = require('util');
const mm = globalThis.esmModuleMap ?? require('internal/modules/esm/module_map');
const { ModuleJobBase } = globalThis.esmModuleJob ?? require('internal/modules/esm/module_job');
const { ResolveCache, LoadCache } = mm;
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('esm_module_map.js')) {
      if (out.length) break;
      continue;
    }
    if (l.includes('node:internal/modules/cjs/')) break;
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const show = (v) => typeof v === 'string' ? JSON.stringify(v) : typeof v === 'symbol' ? v.toString() :
  typeof v === 'function' ? `fn ${v.name}` : v instanceof Map ? `Map(${[...v.keys()].map(String)})` :
  typeof v === 'object' && v !== null ? Object.prototype.toString.call(v) : String(v);
const t = (label, f) => {
  try {
    print(label, 'ok', show(f()));
  } catch (e) {
    print(label, `${e.name} [${e.code}]: ${e.message}`, '|', frames(e));
  }
};
const log = [];
const flush = (label) => { print(label, log.join(' ')); log.length = 0; };
const desc = (o) => Reflect.ownKeys(o).map((k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const v = 'value' in d ? (typeof d.value === 'function' ? `fn ${d.value.name}/${d.value.length}${'prototype' in d.value ? ' p' : ''}` : show(d.value)) : 'accessor';
  return `${String(k)}=${v}${d.writable ? ' w' : ''}${d.enumerable ? ' e' : ''}${d.configurable ? ' c' : ''}`;
}).join(', ');

print('exports', Object.keys(mm).join(','));
for (const C of [ResolveCache, LoadCache]) {
  print(C.name, C.length, util.inspect(C), Object.getPrototypeOf(C).name,
    Object.getPrototypeOf(C.prototype) === Object.getPrototypeOf(C).prototype);
  print(C.name, 'statics', desc(C));
  print(C.name, 'prototype', desc(C.prototype));
  t(`${C.name} call`, () => C());
  t(`${C.name} new`, () => new C());
}
t('ResolveCache iterable', () => new ResolveCache([[1, 2]]));
t('ResolveCache empty iterable', () => new ResolveCache([]));
t('LoadCache iterable', () => new LoadCache([['u', 'x']]));
t('LoadCache iterable job', () => new LoadCache([['u', 'json', () => {}]]));
t('LoadCache empty iterable', () => new LoadCache([]));

const rc = new ResolveCache();
const sk = (label, ...a) => t(`serializeKey ${label}`, () => rc.serializeKey(...a));
sk('empty', 'a', {});
sk('type', 'a', { type: 'json' });
sk('sorted', './x.js', { b: '1', a: '2', B: '3', '10': '4', '9': '5' });
sk('values', 's', { n: 1, o: { z: [1, 'x'] }, u: undefined, f() {}, sym: Symbol('s'), nul: null, s: 'q"\n ' });
sk('toJSON', 's', { k: { toJSON(key) { log.push(`toJSON ${key}`); return 'J'; } } });
flush('toJSON log');
sk('number specifier', 5, {});
sk('null specifier', null, { a: 'b' });
sk('object specifier', { valueOf() { log.push('valueOf'); return 'V'; }, toString() { log.push('toString'); return 'T'; } }, {});
flush('object specifier log');
sk('symbol specifier', Symbol('s'), {});
sk('null attributes', 'a', null);
sk('string attributes', 'a', 'xy');
sk('bigint value', 'a', { k: 1n });
sk('getter', 'a', { get k() { log.push('get k'); return 'v'; } });
flush('getter log');
sk('throwing getter', 'a', { get k() { throw new RangeError('k'); } });
sk('symbol specifier attrs', Symbol('s'), { get a() { log.push('get a'); return 'b'; } });
flush('symbol specifier attrs log');
sk('throwing ownKeys', 'a', new Proxy({}, { ownKeys() { throw new RangeError('ownKeys'); } }));
sk('throwing valueOf', { valueOf() { throw new RangeError('valueOf'); } }, { a: 'b' });
sk('array attributes', 'a', ['x', 'y']);
sk('supplementary order', 'a', { '\u{1F600}': '1', '\uFFFD': '2', z: '3' });
{
  const p = new Proxy({ b: '1', a: '2' }, {
    ownKeys(t) { log.push('ownKeys'); return Reflect.ownKeys(t); },
    getOwnPropertyDescriptor(t, k) { log.push(`gopd ${String(k)}`); return Reflect.getOwnPropertyDescriptor(t, k); },
    get(t, k, r) { log.push(`get ${String(k)}`); return Reflect.get(t, k, r); },
  });
  sk('proxy', 'a', p);
  flush('proxy log');
}
print('serializeKey shape', rc.serializeKey.name, rc.serializeKey.length, 'prototype' in rc.serializeKey);

const r1 = { url: 'file:///r1', format: 'module' };
t('set', () => rc.set('k::', 'file:///p', r1) === rc);
t('get', () => rc.get('k::', 'file:///p') === r1);
t('get other key', () => rc.get('k2::', 'file:///p'));
t('get other parent', () => rc.get('k::', 'file:///q'));
t('has', () => rc.has('k::', 'file:///p'));
t('has other', () => rc.has('k2::', 'file:///p'));
t('size', () => rc.size);
t('map entry', () => Object.getPrototypeOf(Map.prototype.get.call(rc, 'file:///p')));
t('map entry keys', () => Object.keys(Map.prototype.get.call(rc, 'file:///p')).join());
t('has __proto__', () => rc.has('__proto__', 'file:///p'));
t('has toString', () => rc.has('toString', 'file:///p'));
t('object key', () => rc.set({ toString() { log.push('key toString'); return 'ok'; } }, 'p2', 1).get('ok', 'p2'));
flush('object key log');
t('symbol key', () => { const s = Symbol('k'); rc.set(s, 'p3', 2); return rc.get(s, 'p3') + ' ' + rc.has(s, 'p3'); });
t('object parent', () => { const p = {}; rc.set('a', p, 3); return rc.get('a', p) + ' ' + rc.get('a', {}); });
t('number entry', () => { Map.prototype.set.call(rc, 'num', 0); return rc.get('a', 'num'); });
t('number entry set', () => rc.set('a', 'num', 1));
t('number entry has', () => rc.has('a', 'num'));
t('null entry', () => { Map.prototype.set.call(rc, 'nul', null); rc.set('a', 'nul', 4); return rc.get('a', 'nul'); });
t('false entry', () => { Map.prototype.set.call(rc, 'f', false); return rc.get('a', 'f'); });
t('inherited delete', () => rc.delete('nul') + ' ' + rc.has('a', 'nul'));
t('brand get', () => ResolveCache.prototype.get.call({}, 'k', 'p'));
t('brand set', () => ResolveCache.prototype.set.call(new Map(), 'k', 'p', 1));
t('brand has', () => ResolveCache.prototype.has.call(undefined, 'k', 'p'));
t('brand serializeKey', () => ResolveCache.prototype.serializeKey.call(null, 'k', {}));
t('brand get number', () => ResolveCache.prototype.get.call(5, 'k', 'p'));
t('brand set null', () => ResolveCache.prototype.set.call(null, 'k', 'p', 1));
t('brand proxy', () => ResolveCache.prototype.has.call(new Proxy(new ResolveCache(), {}), 'k', 'p'));
t('frozen entry', () => { Map.prototype.set.call(rc, 'fz', Object.freeze({})); return rc.set('k', 'fz', 1); });
t('proxy entry', () => { Map.prototype.set.call(rc, 'px', new Proxy({}, { get() { throw new RangeError('get'); }, has() { throw new RangeError('has'); } })); return rc.get('k', 'px'); });
t('proxy entry has', () => rc.has('k', 'px'));
t('symbol key on number', () => rc.has(Symbol('q'), 'num'));
t('brand load', () => ResolveCache.prototype.get.call(new LoadCache(), 'k', 'p'));
class SubResolve extends ResolveCache {}
t('subclass', () => new SubResolve().set('a', 'b', 5).get('a', 'b'));
t('Map.prototype.get patched', () => {
  const saved = Map.prototype.get;
  Map.prototype.get = function () { log.push('patched get'); return saved.apply(this, arguments); };
  try { return new ResolveCache().get('a', 'b'); } finally { Map.prototype.get = saved; }
});
flush('patched log');

const lc = new LoadCache();
const job = function job() {};
const mj = Object.create(ModuleJobBase.prototype);
t('load get missing', () => lc.get('u'));
t('load set fn', () => lc.set('u', undefined, job) === lc);
t('load get', () => lc.get('u'));
t('load get javascript', () => lc.get('u', 'javascript'));
t('load get json', () => lc.get('u', 'json'));
t('load has', () => lc.has('u'));
t('load has json', () => lc.has('u', 'json'));
t('load set json ModuleJob', () => lc.set('u', 'json', mj) === lc);
t('load get json', () => lc.get('u', 'json') === mj);
t('load entry', () => { const e = Map.prototype.get.call(lc, 'u'); return `${Object.getPrototypeOf(e)} ${Object.keys(e)}`; });
t('load delete json', () => lc.delete('u', 'json'));
t('load has json after delete', () => lc.has('u', 'json'));
t('load entry after delete', () => Object.keys(Map.prototype.get.call(lc, 'u')).join());
t('load delete default', () => lc.delete('u'));
t('load delete missing', () => lc.delete('missing'));
t('load delete number', () => lc.delete(5, {}));
t('load delete object type', () => { lc.set('d', 'x', job); lc.delete('d', { toString() { log.push('type toString'); return 'x'; } }); return lc.has('d', 'x'); });
flush('delete log');
t('load size', () => lc.size);
t('load get number', () => lc.get(5));
t('load get type number', () => lc.get('u', 5));
t('load set number', () => lc.set(5, 'x', job));
t('load set type symbol', () => lc.set('u', Symbol('t'), job));
t('load has number', () => lc.has(null));
t('load has type', () => lc.has('u', {}));
t('load set object job', () => lc.set('u', 'x', {}));
t('load set null job', () => lc.set('u', 'x', null));
t('load set string job', () => lc.set('u', 'x', 'job'));
t('load set class job', () => lc.set('u', 'x', class {}) === lc);
{
  const p = new Proxy({}, { getPrototypeOf(t) { log.push('getPrototypeOf'); return ModuleJobBase.prototype; } });
  t('load set proxy job', () => lc.set('u', 'p', p) === lc);
  flush('proxy job log');
}
t('load brand get', () => LoadCache.prototype.get.call({}, 'u'));
t('load brand set', () => LoadCache.prototype.set.call(new ResolveCache(), 'u', 'x', job));
t('load brand delete', () => LoadCache.prototype.delete.call({}, 'u'));
t('load brand has undefined', () => LoadCache.prototype.has.call(undefined, 'u'));
t('load on map', () => LoadCache.prototype.get.call(new Map([['u', { javascript: 7 }]]), 'u'));
t('load get prototype type', () => { lc.set('w', 'toString', job); return lc.get('w', 'valueOf'); });
t('load get proxy entry', () => { Map.prototype.set.call(lc, 'px', new Proxy({}, { get() { throw new RangeError('px'); } })); return lc.get('px'); });
t('load has proxy entry', () => lc.has('px', 'json'));
t('load set frozen entry', () => { Map.prototype.set.call(lc, 'fz', Object.freeze({ __proto__: null })); return lc.set('fz', 'x', job); });
t('load delete frozen entry', () => lc.delete('fz', 'x'));
t('load set primitive entry', () => { Map.prototype.set.call(lc, 'pr', 'str'); return lc.set('pr', 'x', job); });
t('load get primitive entry', () => lc.get('pr', 'length'));
