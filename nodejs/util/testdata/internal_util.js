// internal/util, node's lib/internal/util.js: every export's shape, and what each does, with the
// warnings deprecate, promisify and emitExperimentalWarning emit and the node frames of what is
// thrown through them. Under node it runs with --expose-internals; warp's test hands it the module.
const u = globalThis.internalUtil ?? require('internal/util');
const util = require('util');
const fs = require('fs');
const path = require('path');
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main|run) /.test(l) || /node:internal\/(timers|process\/task_queues|modules)/.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const show = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', typeof v === 'function' ? `[function ${v.name}]` : util.inspect(v));
  } catch (e) {
    print(label, head(e), '|', e && e.code, '|', frames(e));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const v = (x) => (typeof x === 'function' ? 'fn:' + x.name : x !== null && typeof x === 'object' ? 'object' : typeof x === 'symbol' ? String(x) : String(x));
  return Object.keys(d).map((x) => `${x}=${v(d[x])}`).join(',');
};
const fnInfo = (f) => `${typeof f} ${f.name} ${f.length}`;
const members = (o) => Reflect.ownKeys(o).map((k) => `${String(k)}{${desc(o, k)}}`).join(' ');
const tick = () => new Promise((resolve) => setImmediate(resolve));
process.on('warning', (w) => print('warning', w.name, w.code, w.message, '|', frames(w)));
class Thrower { constructor() { throw new Error('ctor'); } }

async function main() {
  print('keys', Reflect.ownKeys(u).map(String).join(','));
  for (const k of Reflect.ownKeys(u)) {
    const v = u[k];
    let info = typeof v;
    if (typeof v === 'function') {
      info = `${fnInfo(v)} own:${Reflect.ownKeys(v).map(String).join('/')}`;
      if (v.prototype) info += ` proto:${Reflect.ownKeys(v.prototype).map(String).join('/')}`;
    }
    print('export', String(k), desc(u, k), info);
  }
  print('customInspectSymbol', u.customInspectSymbol === Symbol.for('nodejs.util.inspect.custom'));
  print('symbols', String(u.customPromisifyArgs), String(u.kIsEncodingSymbol), String(u.kVmBreakFirstLineSymbol),
        Symbol.keyFor(u.customPromisifyArgs));
  print('kEmptyObject', Object.isFrozen(u.kEmptyObject), Object.getPrototypeOf(u.kEmptyObject), Reflect.ownKeys(u.kEmptyObject).length);
  print('kEnumerableProperty', Object.isFrozen(u.kEnumerableProperty), Object.getPrototypeOf(u.kEnumerableProperty),
        members(u.kEnumerableProperty));
  print('platform', u.isWindows === (process.platform === 'win32'), u.isMacOS === (process.platform === 'darwin'));
  print('encodingsMap', Object.getPrototypeOf(u.encodingsMap), JSON.stringify(u.encodingsMap));
  print('promisify.custom', u.promisify.custom === Symbol.for('nodejs.util.promisify.custom'), desc(u.promisify, 'custom'));
  print('public', util.deprecate === u.deprecate, util.promisify === u.promisify);

  function target(a, b) { return [this && this.tag, a, b, new.target === undefined]; }
  target.extra = 1;
  const d = u.deprecate(target, 'target is deprecated', 'DEP_X1');
  print('deprecate fn', fnInfo(d), members(d), Object.getPrototypeOf(d) === target, d.prototype === target.prototype, d.extra);
  print('deprecate call', JSON.stringify(d.call({ tag: 't' }, 1, 2)));
  await tick();
  print('deprecate again', JSON.stringify(d(3)));
  u.deprecate(target, 'same code again', 'DEP_X1')();
  const d3 = u.deprecate(target, 'no code');
  d3();
  d3();
  await tick();
  const d4 = u.deprecate(() => 1, 'arrow');
  print('deprecate arrow', fnInfo(d4), 'prototype' in d4, typeof d4.prototype, Reflect.ownKeys(d4.prototype).map(String).join('/'));
  class K { constructor(x) { this.x = x; } }
  const DK = u.deprecate(K, 'K is deprecated', 'DEP_X2');
  const k = new DK(5);
  print('deprecate class', k instanceof K, k.x, Object.getPrototypeOf(k) === K.prototype, DK.prototype === K.prototype);
  class Sub extends DK {}
  print('deprecate subclass', new Sub(7) instanceof Sub, new Sub(7).x);
  show('deprecate class call', () => DK(1));
  await tick();
  show('deprecate badcode', () => u.deprecate(target, 'm', 5));
  show('deprecate throws', () => u.deprecate(function inner() { throw new Error('inner'); }, 'm', 'DEP_X3')());
  show('deprecate ctor throws', () => new (u.deprecate(Thrower, 'm', 'DEP_X3'))());
  show('deprecate method', () => ({ m: u.deprecate(function inner() { throw new Error('inner'); }, 'm', 'DEP_X3') }).m());
  await tick();
  u.deprecate(target, 'experimental', 'ExperimentalWarning')();
  await tick();
  process.noDeprecation = true;
  u.deprecate(target, 'silenced', 'DEP_X4')();
  await tick();
  process.noDeprecation = false;
  u.deprecate(target, 'sync emit', 'DEP_X5', true)();
  print('after sync emit');
  await tick();
  show('deprecate nonfn', () => u.deprecate(5, 'm', 'DEP_X6'));
  show('deprecate nonfn call', () => u.deprecate({}, 'm', 'DEP_X7')());
  await tick();

  const pd = u.pendingDeprecate(target, 'pending', 'DEP_X8');
  print('pendingDeprecate', fnInfo(pd), 'prototype' in pd, Object.getPrototypeOf(pd) === Function.prototype, JSON.stringify(pd(1)));
  show('pendingDeprecate throws', () => u.pendingDeprecate(function inner() { throw new Error('p'); }, 'm', 'DEP_X8')());
  show('pendingDeprecate new', () => typeof new (u.pendingDeprecate(function F() { this.a = 1; }, 'm', 'DEP_X8'))().a);
  await tick();

  u.emitExperimentalWarning('Feature X');
  u.emitExperimentalWarning('Feature X');
  u.emitExperimentalWarning('Feature Y', 'Prefix: ', 'CODE_Y');
  await tick();

  function cbfn(a, cb) { setImmediate(() => cb(a === 'bad' ? new Error('bad') : null, a + '!', 'second')); }
  cbfn.own = 'own';
  const p = u.promisify(cbfn);
  print('promisify fn', fnInfo(p), Object.getPrototypeOf(p) === Function.prototype, members(p), p.prototype === cbfn.prototype);
  print('promisify ok', await p('x'));
  try { await p('bad'); } catch (e) { print('promisify err', e.message); }
  print('promisify again', u.promisify(cbfn) === p ? 'same' : 'new', u.promisify(p) === p);
  function two(cb) { cb(null, 1, 2); }
  two[u.customPromisifyArgs] = ['a', 'b'];
  print('promisify args', JSON.stringify(await u.promisify(two)()));
  function one(cb) { cb(null, 1); }
  one[u.customPromisifyArgs] = ['a', 'b'];
  print('promisify args one', JSON.stringify(await u.promisify(one)()));
  const custom = () => 'custom';
  function withCustom() {}
  withCustom[u.promisify.custom] = custom;
  print('promisify custom', u.promisify(withCustom) === custom, desc(custom, u.promisify.custom));
  function badCustom() {}
  badCustom[u.promisify.custom] = 5;
  show('promisify bad custom', () => u.promisify(badCustom));
  show('promisify nonfn', () => u.promisify(1));
  try {
    await u.promisify(function thrower() { throw new Error('sync'); })();
  } catch (e) {
    print('promisify sync throw', e.message, '|', frames(e));
  }
  const unsettled = u.promisify(async function returnsPromise(cb) {})();
  print('promisify returns promise', unsettled instanceof Promise);
  await tick();
  function Proto() {}
  Object.setPrototypeOf(Proto, K);
  print('promisify proto', Object.getPrototypeOf(u.promisify(Proto)) === K);

  const o = u.once(function(a) { return [this && this.t, a]; });
  print('once', fnInfo(o), 'prototype' in o, JSON.stringify(o.call({ t: 1 }, 2)), JSON.stringify(o(3)));
  const o2 = u.once((a) => a * 2, { preserveReturnValue: true });
  print('once preserve', o2(4), o2(5));
  show('once null opts', () => u.once(() => 1, null));
  show('once throws', () => u.once(function inner() { throw new Error('once'); })());
  show('once new', () => JSON.stringify(new (u.once(function F() { this.a = 1; }))()));

  let n = 0;
  const gl = u.getLazy(() => ++n);
  print('getLazy', fnInfo(gl), 'prototype' in gl, gl(), gl(), n);
  show('getLazy throws', () => u.getLazy(function inner() { throw new Error('lazy'); })());
  show('cachedResult throws', () => u.cachedResult(function inner() { throw new Error('cached'); })());
  const cr = u.cachedResult(() => [1, 2]);
  const a1 = cr();
  const a2 = cr();
  print('cachedResult', fnInfo(cr), 'prototype' in cr, a1 !== a2, JSON.stringify(a1));
  show('cachedResult undefined', () => u.cachedResult(() => undefined)());

  const W = u.createClassWrapper(K);
  print('createClassWrapper', fnInfo(W), members(W), Object.getPrototypeOf(W) === K, W.prototype === K.prototype,
        W(1) instanceof K, new W(2).x);
  class WSub extends W {}
  print('createClassWrapper sub', new WSub(3) instanceof WSub, new WSub(3).x);
  show('createClassWrapper throws', () => u.createClassWrapper(Thrower)());
  show('createClassWrapper new throws', () => new (u.createClassWrapper(Thrower))());
  u.emitExperimentalWarning('Feature Z', '', undefined, function myCtor() {});
  await tick();

  print('convertToValidSignal', u.convertToValidSignal('sigterm'), u.convertToValidSignal('SIGKILL'), u.convertToValidSignal(9));
  show('convertToValidSignal bad', () => u.convertToValidSignal('NOPE'));
  show('convertToValidSignal num', () => u.convertToValidSignal(1000));
  show('convertToValidSignal obj', () => u.convertToValidSignal({}));

  print('getConstructorOf', u.getConstructorOf(new K(1)) === K, u.getConstructorOf(Object.create(null)),
        u.getConstructorOf({ __proto__: { constructor: function() {} } }) === Object, u.getConstructorOf(null),
        u.getConstructorOf([]) === Array);

  const map = u.getSystemErrorMap();
  const enoent = [...map].find(([, [name]]) => name === 'ENOENT');
  print('getSystemErrorMap', map instanceof Map, map.size > 50, JSON.stringify(enoent[1]));
  print('getSystemErrorName', u.getSystemErrorName(enoent[0]), u.getSystemErrorName(-99999), u.getSystemErrorName(1));
  print('getSystemErrorMessage', u.getSystemErrorMessage(enoent[0]));

  print('join', u.join([], ','), u.join(['a'], ','), u.join(['a', 1, null], '-'));
  const list = [1, 2, 3, 4];
  u.spliceOne(list, 1);
  u.spliceOne(list, 2);
  print('spliceOne', JSON.stringify(list));
  print('filterDuplicateStrings', JSON.stringify(u.filterDuplicateStrings(['B', 'a', 'b', 'A', 'c'])),
        JSON.stringify(u.filterDuplicateStrings(['B', 'a', 'b', 'A', 'c'], true)));
  const fo = u.filterOwnProperties({ a: 1, b: 2, __proto__: { c: 3 } }, ['a', 'c', 'z']);
  print('filterOwnProperties', Object.getPrototypeOf(fo), JSON.stringify(fo));
  const t = {};
  print('setOwnProperty', u.setOwnProperty(t, 'k', 1) === t, members(t));
  u.defineOperation(t, 'op', target);
  u.exposeInterface(t, 'If', K);
  u.exposeNamespace(t, 'ns', {});
  u.exposeGetterAndSetter(t, 'gs', () => 1);
  u.exposeGetterAndSetter(t, 'gs2', () => 1, (v) => v);
  print('define helpers', members(t));
  print('isUnderNodeModules', u.isUnderNodeModules('/a/node_modules/b.js'), u.isUnderNodeModules('C:\\x\\node_modules\\y'),
        u.isUnderNodeModules('/a/b.js'), u.isUnderNodeModules(''), u.isUnderNodeModules(undefined));
  print('removeColors', JSON.stringify(u.removeColors('\u001b[31mred\u001b[39m \u001b[1mb\u001b[22m')));
  print('isError', u.isError(new TypeError()), u.isError({ __proto__: Error.prototype }), u.isError({}), u.isError(null));
  const encs = [undefined, null, 'utf8', 'utf-8', 'UTF8', 'UTF-8', 'Utf8', 'ucs2', 'UCS-2', 'utf16le', 'UTF-16LE',
    'utf-16le', 'latin1', 'binary', 'BINARY', 'Latin1', 'base64', 'Base64', 'base64url', 'BASE64URL', 'hex', 'HeX',
    'ascii', 'ASCII', 'AsCii', '', 'nope', 'utf32', 5];
  print('normalizeEncoding', encs.map((e) => `${String(e)}=${u.normalizeEncoding(e)}`).join(' '));
  show('normalizeEncoding obj', () => u.normalizeEncoding({}));
  const fd = fs.openSync(path.join(TMP, 'f'), 'w');
  print('guessHandleType', u.guessHandleType(fd));
  fs.closeSync(fd);

  const lazy = {};
  u.defineReplaceableLazyAttribute(lazy, 'path', ['sep', 'delimiter']);
  u.defineReplaceableLazyAttribute(lazy, 'path', ['posix'], false);
  print('defineReplaceableLazyAttribute', members(lazy));
  print('lazy get', lazy.sep === path.sep, lazy.posix === path.posix);
  lazy.sep = 'X';
  print('lazy set', lazy.sep);
  const desc2 = Object.getOwnPropertyDescriptor(lazy, 'sep');
  print('lazy fns', fnInfo(desc2.get), fnInfo(desc2.set), 'prototype' in desc2.get);
  show('lazy readonly set', () => { 'use strict'; lazy.posix = 1; });
  const lazy2 = {};
  u.defineReplaceableLazyAttribute(lazy2, 'path', ['sep'], true, function() { if (this !== lazy2) throw new TypeError('check'); });
  show('lazy check', () => Object.getOwnPropertyDescriptor(lazy2, 'sep').get.call({}));
  const li = {};
  u.exposeLazyInterfaces(li, 'path', ['sep']);
  print('exposeLazyInterfaces', members(li), li.sep === path.sep, members(li));
  const lp = {};
  u.defineLazyProperties(lp, 'path', ['delimiter']);
  print('defineLazyProperties', members(lp), lp.delimiter === path.delimiter, members(lp));

  print('lazyDOMExceptionClass', u.lazyDOMExceptionClass() === DOMException);
  const de = u.lazyDOMException('msg', 'AbortError');
  print('lazyDOMException', de instanceof DOMException, de.name, de.code, de.message, '|', frames(de));

  const exec = u.SideEffectFreeRegExpPrototypeExec(/a(b)/, 'xab');
  print('SideEffectFreeExec', JSON.stringify(exec), Array.isArray(exec), exec instanceof Array, exec.index);
  const re = /b/g;
  re.exec = () => { throw new Error('patched'); };
  print('SideEffectFreeReplace', u.SideEffectFreeRegExpPrototypeSymbolReplace(re, 'abcb', 'X'), re.lastIndex);
  print('SideEffectFreeSplit', JSON.stringify(u.SideEffectFreeRegExpPrototypeSymbolSplit(/,/, 'a,b,c')),
        JSON.stringify(u.SideEffectFreeRegExpPrototypeSymbolSplit(/,/, 'a,b,c', 2)));
  const ig = u.getInternalGlobal();
  print('getInternalGlobal', typeof ig, ig === globalThis, ig === u.getInternalGlobal(), ig.RegExp === RegExp);
  const stack = u.getStructuredStack();
  print('getStructuredStack', Array.isArray(stack), stack.length > 1, stack[0].getFileName(), stack[0].getFunctionName(),
        typeof stack[1].getLineNumber());
  print('getCWDURL', u.getCWDURL().href === require('url').pathToFileURL(process.cwd() + path.sep).href,
        u.getCWDURL() === u.getCWDURL());

  show('sleep', () => u.sleep(1));
  show('sleep bad', () => u.sleep(-1));
  show('assertCrypto', () => u.assertCrypto());
  const plain = new Error('plain');
  const before = plain.stack;
  u.decorateErrorStack(plain);
  u.decorateErrorStack(null);
  print('decorateErrorStack', plain.stack === before);

  const obj = {};
  const w = new u.WeakReference(obj);
  print('WeakReference', members(u.WeakReference.prototype), w.get() === obj, w.incRef(), w.incRef(), w.decRef(), w.decRef());
  show('WeakReference call', () => u.WeakReference(obj));
}

main().catch((e) => print('main failed', e && e.stack));
