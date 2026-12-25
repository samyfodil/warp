// node's internal/modules/esm/hooks: Hooks, the chains of resolve and load hooks node runs on its
// hooks thread (each hook given its context and the next hook; their arguments, results and
// short-circuits checked in the frames of the hooks and the next functions), the hooks a loader's
// exports give, register, and HooksProxy's shape. Under node it runs with --expose-internals.
'use strict';
const fs = require('fs');
const path = require('path');
const util = require('util');
const { pathToFileURL } = require('url');
const hooksModule = globalThis.esmHooks ?? require('internal/modules/esm/hooks');
const { Hooks, HooksProxy } = hooksModule;
Error.stackTraceLimit = 50;
const dir = fs.realpathSync(TMP);
const base = pathToFileURL(dir).href;
// clean names the directory TMP in each of its spellings: its file URL, the URL's pathname (/C:/... on
// Windows), JSON-quoted and plain, in any case.
const spellings = [[base, 'file://TMP'], [new URL(base).pathname, 'TMP'], [JSON.stringify(dir).slice(1, -1), 'TMP'],
  [dir, 'TMP']].map(([s, to]) => [new RegExp(s.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&'), 'gi'), to]);
const clean = (s) => spellings.reduce((acc, [re, to]) => acc.replace(re, to), String(s));
// The V8 of node 23 names a method call on a function "Function" (at Function._load); V8 14, whose
// stack traces warp's engine has, names it by the function's name (at Module._load).
const v8Name = (l) => l.replace(/^Function\.(?=_\w+ \(node:internal\/modules\/cjs\/loader:)/, 'Module.');
// frames are a stack's frames up to the first of this file's that is no hook (a hook's name ends in
// Hook); a hook's frame is written with this file's name alone.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('esm_hooks.js')) {
      if (!/Hook \(/.test(l)) break;
      out.push(l.slice(3).replace(/\(.*esm_hooks\.js:/, '(esm_hooks.js:'));
      continue;
    }
    out.push(v8Name(l.slice(3)));
  }
  return clean(out.join(' | '));
};
const describe = (e) => clean([e?.name, e?.code, JSON.stringify(e?.message),
  JSON.stringify(String(e?.stack).split('\n    at ')[0]), frames(e)].join(' | '));
const AsyncFunction = Object.getPrototypeOf(async () => {});
const kind = (f) => {
  if (typeof f !== 'function') return typeof f;
  const proto = Object.getPrototypeOf(f);
  const k = proto === Function.prototype ? 'function' : proto === AsyncFunction ? 'async' : 'other';
  return `${k} ${JSON.stringify(f.name)} ${f.length} ${Object.hasOwn(f, 'prototype') ? 'prototype' : 'no-prototype'}`;
};
const show = (v) => {
  if (v instanceof URL) return `URL(${clean(v.href)})`;
  if (typeof v === 'function') return kind(v);
  if (v === null || typeof v !== 'object') return clean(util.inspect(v));
  if (Array.isArray(v)) return `[${v.map(show).join(', ')}]`;
  if (ArrayBuffer.isView(v) || v instanceof ArrayBuffer || v instanceof SharedArrayBuffer) {
    const bytes = ArrayBuffer.isView(v) ? new Uint8Array(v.buffer, v.byteOffset, v.byteLength) : new Uint8Array(v);
    return `${Object.prototype.toString.call(v)}(${JSON.stringify(clean(Buffer.from(bytes).toString()))})`;
  }
  const proto = Object.getPrototypeOf(v);
  return `${proto === null ? 'null-proto ' : ''}{${Reflect.ownKeys(v)
    .map((k) => `${String(k)}: ${show(v[k])}`).join(', ')}}`;
};
const step = async (label, f) => {
  try {
    print(label, 'ok', show(await f()));
  } catch (e) {
    print(label, describe(e));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  return `${'value' in d ? 'data' : 'accessor'}${d.writable ? ' w' : ''}${d.enumerable ? ' e' : ''}${d.configurable ? ' c' : ''}`;
};
const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name} ${w.code} ${JSON.stringify(clean(w.message))} | ${frames(w)}`));

const mk = (rel, text = '') => {
  const p = path.join(dir, rel);
  fs.mkdirSync(path.dirname(p), { recursive: true });
  fs.writeFileSync(p, text);
};
mk('a.mjs', 'export default 1;\n');
mk('b.json', '{"b":1}\n');
mk('c.txt', 'text\n');
mk('loader.mjs', `export async function initialize(data) {
  print('loader initialize', JSON.stringify(data));
  return 'ignored';
}
export async function resolve(specifier, context, nextResolve) {
  print('loader resolve', specifier);
  if (specifier === 'virtual:x') return { url: 'file:///virtual/x.mjs', shortCircuit: true };
  return nextResolve(specifier, context);
}
export async function load(url, context, nextLoad) {
  print('loader load', url);
  if (url === 'file:///virtual/x.mjs') return { format: 'module', source: 'export default 7', shortCircuit: true };
  return nextLoad(url, context);
}
`);
const main = `${base}/main.mjs`;

function shapes() {
  print('exports', Object.keys(hooksModule).join());
  for (const C of [Hooks, HooksProxy]) {
    print(C.name, kind(C), desc(C, 'prototype'), Object.getPrototypeOf(C.prototype));
    for (const k of Reflect.ownKeys(C.prototype)) {
      print(`  ${C.name}.prototype.${String(k)}`, desc(C.prototype, k), k === 'constructor' ? C.prototype[k] === C : kind(C.prototype[k]));
    }
  }
  try {
    Hooks();
  } catch (e) {
    print('Hooks()', e.name, e.message);
  }
  try {
    HooksProxy();
  } catch (e) {
    print('HooksProxy()', e.name, e.message);
  }
  const h = new Hooks();
  print('new Hooks', Reflect.ownKeys(h).map((k) => `${String(k)} ${desc(h, k)} ${h[k]}`).join(), Object.getPrototypeOf(h) === Hooks.prototype);
}

async function defaults() {
  const h = new Hooks();
  await step('resolve', () => h.resolve('./a.mjs', main));
  await step('resolve attributes', () => h.resolve('./b.json', main, { type: 'json' }));
  await step('resolve no parent', () => h.resolve(`${base}/a.mjs`));
  await step('resolve bad parent', () => h.resolve('./a.mjs', 5));
  await step('resolve missing', () => h.resolve('./none.mjs', main));
  await step('resolve bare', () => h.resolve('nope-pkg', main));
  await step('resolve builtin', () => h.resolve('node:fs', main));
  await step('load', () => h.load(`${base}/a.mjs`, { format: 'module' }));
  await step('load no context', () => h.load(`${base}/a.mjs`));
  await step('load json', () => h.load(`${base}/b.json`, { format: 'json', importAttributes: { type: 'json' } }));
  await step('load missing', () => h.load(`${base}/none.mjs`, { format: 'module' }));
  await step('load data', () => h.load('data:text/javascript,export default 1'));
  await step('load builtin', () => h.load('node:fs'));
  await step('load unknown extension', () => h.load(`${base}/c.txt`));
  await step('resolveSync', () => h.resolveSync('x'));
  await step('forceLoadHooks', () => h.forceLoadHooks());
  await step('importMetaInitialize', () => {
    const meta = {};
    const out = h.importMetaInitialize(meta, { url: `${base}/a.mjs`, isMain: false }, { allowImportMetaResolve: false });
    return [out === meta, Reflect.ownKeys(meta).join()];
  });
  await step('importMetaInitialize resolve', () => {
    const meta = {};
    h.importMetaInitialize(meta, { url: `${base}/a.mjs`, isMain: true }, null);
    return [Reflect.ownKeys(meta).join(), meta.filename, kind(meta.resolve), meta.resolve('./b.json')];
  });
}

async function custom() {
  const h = new Hooks();
  async function resolveHook(specifier, context, nextResolve) {
    print('resolveHook', specifier, Reflect.ownKeys(context).join(), show(context.conditions),
      show(context.importAttributes), clean(context.parentURL), kind(nextResolve));
    const d = Object.getOwnPropertyDescriptor(context, 'importAssertions');
    print('importAssertions', desc(context, 'importAssertions'), kind(d.get), kind(d.set));
    print('importAssertions get', show(context.importAssertions));
    context.importAssertions = { type: 'x' };
    print('importAttributes after set', show(context.importAttributes), Reflect.ownKeys(context).join());
    return nextResolve(specifier);
  }
  async function loadHook(url, context, nextLoad) {
    print('loadHook', clean(url), Reflect.ownKeys(context).join(), show(context.format), kind(nextLoad));
    return nextLoad(url, { format: 'module' });
  }
  print('addCustomLoader', show(h.addCustomLoader('file:///loader1.mjs',
    { resolve: resolveHook, load: loadHook, initialize: (d) => d * 2 }, 21)));
  await step('custom resolve', () => h.resolve('./a.mjs', main, { type: 'x' }));
  await step('custom load', () => h.load(`${base}/a.mjs`));
  await step('custom load context', () => h.load(`${base}/a.mjs`, { format: 'commonjs', extra: 1 }));

  const chain = new Hooks();
  chain.addCustomLoader('file:///low.mjs', {
    async resolve(s, c, next) {
      print('low', s, Reflect.ownKeys(c).join(), c.extra);
      return next(s, c);
    },
  });
  chain.addCustomLoader('file:///high.mjs', {
    resolve: async function highHook(s, c, next) {
      print('high', s);
      return next(s, { extra: 1 });
    },
  });
  await step('chain', () => chain.resolve('./a.mjs', main));
  const lowBad = new Hooks();
  lowBad.addCustomLoader('file:///lowbad.mjs', { resolve: async function lowBadHook() { return 5; } });
  lowBad.addCustomLoader('file:///highok.mjs', { resolve: async function highOkHook(s, c, next) { return next(s, c); } });
  await step('chain low result', () => lowBad.resolve('./a.mjs', main));
  const highBad = new Hooks();
  highBad.addCustomLoader('file:///lowok.mjs', { resolve: async function lowOkHook(s, c, next) { return next(s, c); } });
  highBad.addCustomLoader('file:///highbad.mjs', {
    resolve: async function highBadHook(s, c, next) {
      await next(s, c);
      return 'done';
    },
  });
  await step('chain high result', () => highBad.resolve('./a.mjs', main));
}

async function validation() {
  const bad = async (label, hook, ...args) => {
    const h = new Hooks();
    h.addCustomLoader('file:///bad.mjs', { resolve: hook });
    await step(label, () => h.resolve('./a.mjs', main, ...args));
  };
  await bad('next non-string', async function nonStringHook(s, c, next) { return next(5); });
  await bad('next bad context', async function contextHook(s, c, next) { return next(s, 5); });
  await bad('next null context', async function nullContextHook(s, c, next) { return next(s, null); });
  await bad('non-object', async function nonObjectHook() { return 5; });
  await bad('null', async function nullHook() { return null; });
  await bad('incomplete', async function incompleteHook() { return { url: `${base}/a.mjs` }; });
  await bad('short circuit', async function shortHook() { return { url: `${base}/a.mjs`, shortCircuit: true }; });
  await bad('url number', async function urlNumberHook() { return { shortCircuit: true, url: 5 }; });
  await bad('url invalid', async function urlInvalidHook() { return { shortCircuit: true, url: 'not a url' }; });
  await bad('assertions', async function assertionsHook() {
    return { shortCircuit: true, url: 'file:///x.mjs', importAssertions: { type: 'json' } };
  });
  await bad('assertions and attributes', async function bothHook() {
    return { shortCircuit: true, url: 'file:///x.mjs', importAssertions: 1, importAttributes: { type: 'css' } };
  });
  await bad('attributes number', async function attributesHook() {
    return { shortCircuit: true, url: 'file:///x.mjs', importAttributes: 5 };
  });
  await bad('format number', async function formatHook() { return { shortCircuit: true, url: 'file:///x.mjs', format: 5 }; });
  await bad('format null', async function formatNullHook() {
    return { shortCircuit: true, url: 'file:///x.mjs', format: null };
  });
  await bad('next then spread', async function spreadHook(s, c, next) {
    const r = await next(s, c);
    return { ...r, extra: 1 };
  });
  await bad('throws', async function throwHook() { throw new RangeError('hook boom'); });
  await bad('throws sync', function syncThrowHook() { throw new RangeError('sync boom'); });
  await bad('sync result', function syncHook(s, c, next) { return next(s, c); });
  await bad('plain result', function plainHook() { return { url: 'file:///p.mjs', shortCircuit: true, format: 'module' }; });
  await bad('getters', async function getterHook() {
    return {
      get shortCircuit() { print('get shortCircuit'); return true; },
      get url() { print('get url'); return 'file:///g.mjs'; },
      get format() { print('get format'); return 'module'; },
      get importAttributes() { print('get importAttributes'); return undefined; },
      get importAssertions() { print('get importAssertions'); return undefined; },
    };
  });
  await bad('next twice', async function twiceHook(s, c, next) {
    await next(s, c);
    return next('./b.json', c);
  });
}

async function loads() {
  const bad = async (label, hook, url = `${base}/a.mjs`, ctx) => {
    const h = new Hooks();
    h.addCustomLoader('file:///badload.mjs', { load: hook });
    await step(label, () => h.load(url, ctx));
  };
  await bad('load next non-string', async function urlTypeHook(u, c, next) { return next(5); });
  await bad('load next invalid', async function urlValueHook(u, c, next) { return next('nope'); });
  await bad('load next bad context', async function loadContextHook(u, c, next) { return next(u, 5); });
  await bad('load next format', async function nextFormatHook(u, c, next) { return next(u, { format: 'module' }); });
  await bad('load non-object', async function loadNonObjectHook() { return 'x'; });
  await bad('load incomplete', async function loadIncompleteHook() { return { format: 'module', source: '' }; });
  const short = (extra) => async function loadShortHook() {
    return { shortCircuit: true, format: 'module', source: 'export {}', ...extra };
  };
  await bad('load short circuit', short({}));
  await bad('responseURL', short({ responseURL: 'file:///r.mjs' }));
  await bad('responseURL relative', short({ responseURL: 'r.mjs' }));
  await bad('responseURL number', short({ responseURL: 5 }));
  await bad('responseURL unnormalized', short({ responseURL: 'FILE:///r.mjs' }));
  await bad('responseURL null', short({ responseURL: null }));
  await bad('format undefined', short({ format: undefined }));
  await bad('format null', short({ format: null }), `${base}/c.txt`);
  await bad('format number', short({ format: 5 }));
  await bad('format unknown', short({ format: 'weird' }));
  await bad('source number', short({ source: 5 }));
  await bad('source null', short({ source: null }));
  await bad('source Uint8Array', short({ source: new TextEncoder().encode('export {}') }));
  await bad('source ArrayBuffer', short({ source: new TextEncoder().encode('export {}').buffer }));
  await bad('source DataView', short({ source: new DataView(new TextEncoder().encode('export {}').buffer) }));
  await bad('source SharedArrayBuffer', short({ source: new SharedArrayBuffer(2) }));
  await bad('source object', short({ source: { toString() { return 'export {}'; } } }));
  await bad('load throws', async function loadThrowHook() { throw new TypeError('load boom'); });
  await bad('load context', async function loadSeeHook(u, c, next) {
    print('load context', Reflect.ownKeys(c).join(), show(c.importAttributes), c.extra);
    return next(u, c);
  }, `${base}/a.mjs`, { format: 'module', extra: 2, importAttributes: { a: 'b' } });
  await bad('load getters', async function loadGetterHook() {
    return {
      get shortCircuit() { print('get shortCircuit'); return true; },
      get format() { print('get format'); return 'module'; },
      get source() { print('get source'); return 'export {}'; },
      get responseURL() { print('get responseURL'); return undefined; },
    };
  });
}

async function plucking() {
  const h = new Hooks();
  await step('globalPreload', () => h.addCustomLoader('file:///gp.mjs', { globalPreload() {} }));
  await step('globalPreload again', () => h.addCustomLoader('file:///gp2.mjs', { globalPreload() {} }));
  await step('globalPreload and initialize', () => h.addCustomLoader('file:///gp3.mjs', {
    globalPreload() {},
    initialize: function initializeHook(d) { return d; },
  }, 'kept'));
  await step('null exports', () => h.addCustomLoader('file:///n.mjs', null));
  await step('undefined exports', () => h.addCustomLoader('file:///u.mjs', undefined));
  await step('primitive exports', () => h.addCustomLoader('file:///p.mjs', 5));
  await step('getter order', () => h.addCustomLoader('file:///g.mjs', {
    get load() { print('get load'); return undefined; },
    get resolve() { print('get resolve'); return undefined; },
    get initialize() { print('get initialize'); return undefined; },
    get globalPreload() { print('get globalPreload'); return undefined; },
  }));
  await step('initialize promise', () => h.addCustomLoader('file:///i.mjs', { initialize: async (d) => d }, 'data'));
  await step('initialize throws', () => h.addCustomLoader('file:///t.mjs', {
    initialize: function initializeThrowHook() { throw new Error('init boom'); },
  }));
  await step('initialize non-function', () => h.addCustomLoader('file:///nf.mjs', { initialize: 5 }));
  await step('falsy hooks', () => h.addCustomLoader('file:///f.mjs', { resolve: 0, load: '', initialize: null }));
  await step('non-function resolve', async () => {
    const o = new Hooks();
    o.addCustomLoader('file:///nfr.mjs', { resolve: 5 });
    return o.resolve('./a.mjs', main);
  });
  await step('url object', async () => {
    const o = new Hooks();
    o.addCustomLoader({ toString() { print('url toString'); return 'file:///obj.mjs'; } }, {
      resolve: async function objUrlHook() { return 5; },
    });
    return o.resolve('./a.mjs', main);
  });
}

async function registering() {
  const h = new Hooks();
  await step('register', () => h.register(`${base}/loader.mjs`, main, { n: 1 }));
  await step('registered resolve', () => h.resolve('virtual:x', main));
  await step('registered resolve through', () => h.resolve('./a.mjs', main));
  await step('registered load', () => h.load('file:///virtual/x.mjs'));
  await step('register relative', () => h.register('./loader.mjs', main));
  await step('register missing', () => h.register('./none.mjs', main));
  await step('register internal', () => h.register('internal/modules/esm/shared_constants', undefined, undefined, true));
  await step('register internal missing', () => h.register('internal/nope', undefined, undefined, true));
  await step('register own addCustomLoader', () => {
    const o = new Hooks();
    o.addCustomLoader = function addHook(...a) {
      print('addHook', a.length, clean(a[0]), Object.keys(a[1]).join(), a[2]);
      return 'added';
    };
    return o.register(`${base}/loader.mjs`, main, 3);
  });
  await step('register no addCustomLoader', () => Hooks.prototype.register.call({}, `${base}/loader.mjs`, main));
}

async function proxy() {
  await step('waitForWorker brand', () => HooksProxy.prototype.waitForWorker.call({}));
  await step('makeSyncRequest brand', () => HooksProxy.prototype.makeSyncRequest.call({}, 'x'));
  await step('makeAsyncRequest brand', () => HooksProxy.prototype.makeAsyncRequest.call({}, 'x'));
  await step('importMetaInitialize brand', () => HooksProxy.prototype.importMetaInitialize.call({}, {}, {}, null));
  await step('Hooks resolve brand', () => Hooks.prototype.resolve.call({}, 'x'));
  await step('Hooks load brand', () => Hooks.prototype.load.call({}, 'x'));
  await step('Hooks addCustomLoader brand', () => Hooks.prototype.addCustomLoader.call({}, 'u', { resolve() {} }));
  await step('Hooks addCustomLoader brand no hooks', () => Hooks.prototype.addCustomLoader.call({}, 'u', {}));
  await step('Hooks importMetaInitialize any', () => {
    const meta = {};
    Hooks.prototype.importMetaInitialize.call(5, meta, { url: 'data:,x' }, { allowImportMetaResolve: false });
    return Reflect.ownKeys(meta).join();
  });
}

(async () => {
  shapes();
  await defaults();
  await custom();
  await validation();
  await loads();
  await plucking();
  await registering();
  await proxy();
  await new Promise((resolve) => setImmediate(resolve));
  for (const w of warnings) print('warning', w);
})();
