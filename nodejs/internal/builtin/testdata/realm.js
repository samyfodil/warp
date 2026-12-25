'use strict';
// internal/bootstrap/realm. The process's own loaders: process.binding and _linkedBinding, and
// internalBinding through internal/test/binding, with what they throw. Then a realm of the test's:
// internalBinding('builtins').compileFunction('internal/bootstrap/realm') run over a process object,
// getLinkedBinding and getInternalBinding of the test's: what it defines and the bindings it asks
// for, its loaders, BuiltinModule's shape and its map's modules, the static methods with what they
// throw, a module loaded, compiled for the public loader and given an ESM facade, its process.binding,
// and a realm that fails, in its frames. Under node it runs with --expose-internals; warp's test
// hands it internal/test/binding.
const { internalBinding, primordials } = globalThis.testBinding ?? require('internal/test/binding');
// The frames up to the first anonymous one of this file's, with its path as <file>.
const frames = (stack) => {
  let out = '';
  for (const l of String(stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out += (out ? ' | ' : '') + f;
    if (f.startsWith('<file>')) break;
  }
  return out;
};
const shape = (v) => typeof v !== 'function' ? `${typeof v} ${String(v)}` :
  `fn ${JSON.stringify(v.name)} ${v.length} [${Reflect.ownKeys(v).map(String).join(' ')}]`;
const t = (label, f) => {
  try {
    print(label, '->', String(f()));
  } catch (e) {
    print(label, 'threw', e?.name, e?.code, JSON.stringify(e?.message));
    print('  ', frames(e?.stack));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const v = typeof d.value === 'function' ? `${shape(d.value)} ${'prototype' in d.value}` : typeof d.value;
  return `${String(k)}: ${v} ${d.writable} ${d.enumerable} ${d.configurable}`;
};

for (const k of ['binding', '_linkedBinding']) print('process', k, shape(process[k]), 'prototype' in process[k]);
print(desc(process, 'moduleLoadList'));
t('process.binding nope', () => process.binding('nope'));
t('process._linkedBinding nope', () => process._linkedBinding('nope'));
t('internalBinding nope', () => internalBinding('nope'));
t('internalBinding internal_only', () => internalBinding('internal_only_x'));
t('internalBinding fs', () => internalBinding('fs') === process.binding('fs'));

const builtins = internalBinding('builtins');
const realmFn = builtins.compileFunction('internal/bootstrap/realm');
print('realm function', shape(realmFn), 'prototype' in realmFn);

const asked = ['builtins', 'module_wrap', 'errors', 'fs', 'async_wrap'];
const calls = [];
let loaders;
const getInternal = (name) => {
  if (asked.includes(name)) calls.push(name);
  if (name === 'builtins') {
    return {
      builtinIds: builtins.builtinIds,
      natives: builtins.natives,
      configs: builtins.configs,
      compileFunction: builtins.compileFunction,
      setInternalLoaders(b, r) { loaders = [b, r]; },
    };
  }
  if (name === 'errors') {
    return {
      setPrepareStackTraceCallback(fn) { print('setPrepareStackTraceCallback', typeof fn); },
      setEnhanceStackForFatalException(a, b) { print('setEnhanceStackForFatalException', typeof a, typeof b); },
    };
  }
  return internalBinding(name);
};
const getLinked = (name) => { throw new Error(`no linked ${name}`); };
// The process the realm runs over: the real one's properties, warnings printed.
const proc = Object.create(process, {
  emitWarning: { value(...a) { print('emitWarning', ...a); }, writable: true, enumerable: true, configurable: true },
});
const prepareStackTrace = Object.getOwnPropertyDescriptor(Error, 'prepareStackTrace');
delete Error.prepareStackTrace;
print('realm returns', realmFn(proc, getLinked, getInternal, primordials));
print(desc(Error, 'prepareStackTrace'));
Object.defineProperty(Error, 'prepareStackTrace', prepareStackTrace);
print('asked', calls.join(','));
print('process keys', Reflect.ownKeys(proc).join(','));
print(desc(proc, 'moduleLoadList'));
for (const k of ['binding', '_linkedBinding']) print(desc(proc, k));
const list = (re) => proc.moduleLoadList.filter((e) => re.test(e)).join(',');
const ownLoads = /^(Internal Binding (builtins|module_wrap|errors|fs|async_wrap)|NativeModule (internal\/errors|internal\/querystring))$/;
print('moduleLoadList', list(ownLoads));

const [ib, requireBuiltin] = loaders;
print('loaders', shape(ib), 'prototype' in ib, shape(requireBuiltin), 'prototype' in requireBuiltin);
const L = requireBuiltin('internal/bootstrap/realm');
print('loaderExports', Reflect.ownKeys(L).join(','), L.internalBinding === ib, L.require === requireBuiltin,
  requireBuiltin('internal/bootstrap/realm') === L, Object.getPrototypeOf(L) === Object.prototype);
const BM = L.BuiltinModule;
print('class', shape(BM), String(BM).startsWith('class BuiltinModule'));
for (const k of Reflect.ownKeys(BM)) if (k !== 'length' && k !== 'name') print('static', desc(BM, k));
for (const k of Reflect.ownKeys(BM.prototype)) print('proto', desc(BM.prototype, k));
print('map', BM.map instanceof Map, Object.getPrototypeOf(BM.map) === primordials.SafeMap.prototype,
  [...BM.map.keys()].join() === builtins.builtinIds.join(), BM.map.has('internal/bootstrap/realm'));
const pathMod = BM.map.get('path');
print('instance', Reflect.ownKeys(pathMod).join(','), Object.getPrototypeOf(pathMod) === BM.prototype,
  pathMod.filename, pathMod.id, JSON.stringify(pathMod.exports), pathMod.loaded, pathMod.loading, pathMod.module,
  pathMod.exportKeys);
const made = new BM('x/y');
print('new', Reflect.ownKeys(made).join(','), made.filename, made.id, BM.map.has('x/y'));
t('call without new', () => BM('x'));
t('new with a symbol', () => new BM(Symbol('s')));

for (const id of ['path', 'fs', 'node:fs', 'node:path', 'internal/util', 'node:internal/util', 'internal/bootstrap/realm', 'nope', 5]) {
  print('static of', String(id), BM.exists(id), BM.canBeRequiredByUsers(id), BM.canBeRequiredWithoutScheme(id),
    BM.normalizeRequirableId(id), BM.isBuiltin(id));
}
print('isBuiltin', BM.isBuiltin(undefined), BM.isBuiltin({}), BM.isBuiltin('node:nope'));
t('normalizeRequirableId undefined', () => BM.normalizeRequirableId(undefined));
print('scheme only', BM.getSchemeOnlyModuleNames().join(), BM.getSchemeOnlyModuleNames() !== BM.getSchemeOnlyModuleNames());
const all = BM.getAllBuiltinModuleIds();
print('all ids', all.slice(-5).join(), all.includes('fs'), all.includes('internal/util'), all.includes('node:fs'));

t('missing internal module', () => requireBuiltin('internal/nope'));
t('missing number', () => requireBuiltin(5));
const qs = requireBuiltin('internal/querystring');
const qsMod = BM.map.get('internal/querystring');
print('loaded', Object.keys(qs).join(','), qsMod.loaded, qsMod.loading, qs === qsMod.exports,
  requireBuiltin('internal/querystring') === qs, proc.moduleLoadList.at(-1));
t('public internal', () => qsMod.compileForPublicLoader());
const pathExports = pathMod.compileForPublicLoader();
print('public', pathExports === pathMod.exports, pathMod.loaded, Array.isArray(pathMod.exportKeys),
  pathMod.exportKeys.includes('join'), pathMod.exportKeys.join() === Object.keys(pathExports).join());
const facade = pathMod.getESMFacade();
const ns = facade.getNamespace();
print('facade', facade === pathMod.module, pathMod.getESMFacade() === facade, ns.default === pathExports,
  ns.join === pathExports.join, Object.keys(ns).includes('default'), pathMod.syncExports());
t('facade before public', () => BM.map.get('os').getESMFacade());
const self = BM.map.get('internal/bootstrap/realm');
t('compile the realm as a module', () => self.compileForInternalLoader());
print('after', self.loaded, self.loading, proc.moduleLoadList.at(-1));

t('allow self', () => BM.allowRequireByUsers('internal/bootstrap/realm'));
BM.allowRequireByUsers('internal/util');
print('allowed', BM.canBeRequiredByUsers('internal/util'), BM.canBeRequiredWithoutScheme('internal/util'),
  BM.getAllBuiltinModuleIds().at(-6), BM.normalizeRequirableId('internal/util'));
BM.exposeInternals();
print('exposed', BM.canBeRequiredByUsers('internal/errors'), BM.canBeRequiredByUsers('internal/bootstrap/realm'),
  BM.canBeRequiredWithoutScheme('internal/errors'), BM.isBuiltin('node:internal/errors'));
BM.setRealmAllowRequireByUsers(['fs', 'internal/util', 'bogus', 'path']);
print('realm allow', ['fs', 'internal/util', 'bogus', 'path', 'os'].map((id) =>
  `${id}:${BM.canBeRequiredByUsers(id)}/${BM.canBeRequiredWithoutScheme(id)}`).join(' '), BM.getAllBuiltinModuleIds().join());
t('realm allow undefined', () => BM.setRealmAllowRequireByUsers(undefined));

t('binding fs', () => proc.binding('fs') === internalBinding('fs'));
t('binding async_wrap', () => proc.binding('async_wrap') === internalBinding('async_wrap'));
t('binding util', () => Object.keys(proc.binding('util')).join(','));
t('binding natives', () => typeof proc.binding('natives'));
t('binding nope', () => proc.binding('nope'));
t('binding symbol', () => proc.binding(Symbol('s')));
t('linked', () => proc._linkedBinding('x'));
t('internalBinding fs', () => ib('fs') === internalBinding('fs'));
print('moduleLoadList', list(ownLoads));
print('asked', calls.join(','));

t('realm without setPrepareStackTraceCallback', () => realmFn({}, getLinked, (name) => name === 'errors' ? {} : getInternal(name), primordials));
Object.defineProperty(Error, 'prepareStackTrace', prepareStackTrace);
