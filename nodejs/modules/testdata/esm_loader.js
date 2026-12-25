// node's internal/modules/esm/loader: ModuleLoader, which every import and require(esm) goes through
// (resolution and its cache, loading, translation, module jobs and require(esm)'s checks of what it
// finds cached), a loader's customizations, and the module's functions. Under node it runs with
// --expose-internals.
'use strict';
const fs = require('fs');
const path = require('path');
const util = require('util');
const { pathToFileURL } = require('url');
const dc = require('diagnostics_channel');
const loaderModule = globalThis.esmLoader ?? require('internal/modules/esm/loader');
const { createModuleLoader, getOrInitializeCascadedLoader } = loaderModule;
Error.stackTraceLimit = 50;
const dir = fs.realpathSync(TMP);
const base = pathToFileURL(dir).href;
const parent = `${base}/main.mjs`;
// clean names this file FIXTURE and the directory TMP in each of its spellings: its file URL, the URL's
// pathname (/C:/... on Windows), JSON-quoted and plain, in any case.
const spellings = [[JSON.stringify(__filename).slice(1, -1), 'FIXTURE'], [__filename, 'FIXTURE'],
  [base, 'file://TMP'], [new URL(base).pathname, 'TMP'], [JSON.stringify(dir).slice(1, -1), 'TMP'],
  [dir, 'TMP']].map(([s, to]) => [new RegExp(s.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&'), 'gi'), to]);
const clean = (s) => spellings.reduce((acc, [re, to]) => acc.replace(re, to), String(s));
// The V8 of node 23 names a method call on a function "Function" (at Function._load); V8 14, whose
// stack traces warp's engine has, names it by the function's name (at Module._load, at assert.fail).
const v8Name = (l) => l.replace(/^Function\.(?=_\w+ \(node:internal\/modules\/cjs\/loader:)/, 'Module.')
  .replace(/^Function\.(?=fail \(node:internal\/assert:)/, 'assert.');
// frames are a stack's frames up to the first of this file's.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('esm_loader.js')) break;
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
const show = (v, depth = 0) => {
  if (v instanceof URL) return `URL(${clean(v.href)})`;
  if (typeof v === 'function') return kind(v);
  if (typeof v === 'symbol') return v.toString();
  if (v === null || typeof v !== 'object') return clean(util.inspect(v));
  if (Array.isArray(v)) return `[${v.map((x) => show(x, depth + 1)).join(', ')}]`;
  if (ArrayBuffer.isView(v)) {
    const text = Buffer.from(v.buffer, v.byteOffset, v.byteLength).toString();
    return `${Object.prototype.toString.call(v)}(${JSON.stringify(clean(text))})`;
  }
  const proto = Object.getPrototypeOf(v);
  if (proto !== null && proto !== Object.prototype) return `${proto.constructor?.name ?? '?'} instance`;
  if (depth > 1) return '{...}';
  return `${proto === null ? 'null-proto ' : ''}{${Reflect.ownKeys(v)
    .map((k) => `${String(k)}: ${show(v[k], depth + 1)}`).join(', ')}}`;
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
  return p;
};
const url = (rel) => `${base}/${rel}`;
mk('a.mjs', 'export default 1;\nexport const a = "a";\n');
mk('b.json', '{"b":1}\n');
mk('c.cjs', 'module.exports = { c: 3 };\n');
mk('bad.mjs', 'export const = 1;\n');
mk('throws.mjs', 'throw new TypeError("module boom");\n');
mk('tla.mjs', 'await 0;\nexport default 2;\n');
mk('cyc1.mjs', 'import "./cyc2.cjs";\nexport default 1;\n');
mk('cyc2.cjs', 'require("./cyc1.mjs");\n');
mk('cjsa.cjs', 'require("./cjsb.mjs");\n');
mk('cjsb.mjs', 'import "./cjsa.cjs";\nexport default 1;\n');
mk('d.mjs', 'export default 4;\n');
mk('e.mjs', 'export default 5;\n');
mk('f.mjs', 'import "./nope.mjs";\nexport default 6;\n');
mk('g.mjs', 'export default 7;\n');
mk('req.mjs', 'export default 8;\n');
mk('req2.mjs', 'export const r = 9;\n');
mk('h.mjs', 'export default 10;\n');

const shapes = () => {
  print('exports', Object.keys(loaderModule).map((k) => `${k}: ${kind(loaderModule[k])}`).join(' | '));
  const cascaded = getOrInitializeCascadedLoader();
  const loader = createModuleLoader();
  const ModuleLoader = loader.constructor;
  print('cascaded', cascaded === getOrInitializeCascadedLoader(), cascaded instanceof ModuleLoader, cascaded === loader);
  print('class', kind(ModuleLoader), Object.getPrototypeOf(ModuleLoader.prototype), desc(ModuleLoader, 'prototype'));
  for (const k of Reflect.ownKeys(ModuleLoader.prototype)) {
    print('proto', String(k), desc(ModuleLoader.prototype, k), kind(ModuleLoader.prototype[k]));
  }
  print('own', Reflect.ownKeys(loader).map((k) => `${String(k)} ${desc(loader, k)} ${show(loader[k])}`).join(' | '));
  print('translators', loader.translators === createModuleLoader().translators,
    loader.loadCache === createModuleLoader().loadCache);
  print('allow', new ModuleLoader().allowImportMetaResolve, new ModuleLoader(0).allowImportMetaResolve,
    new ModuleLoader({ allowImportMetaResolve: 'x' }).allowImportMetaResolve,
    new ModuleLoader({}).allowImportMetaResolve);
  try {
    ModuleLoader();
  } catch (e) {
    print('call', describe(e));
  }
  const fresh = new ModuleLoader();
  fresh.setCustomizations({ allowImportMetaResolve: 3 });
  print('setCustomizations', fresh.allowImportMetaResolve, fresh.setCustomizations(null), fresh.allowImportMetaResolve);
  return ModuleLoader;
};

const brands = async (ModuleLoader) => {
  const p = ModuleLoader.prototype;
  const o = {};
  for (const [label, f] of [
    ['resolve', () => p.resolve.call(o, './a.mjs', parent)],
    ['resolveSync', () => p.resolveSync.call(o, './a.mjs', parent)],
    ['defaultResolve', () => p.defaultResolve.call(o, './a.mjs', parent)],
    ['setCustomizations', () => p.setCustomizations.call(o, null)],
    ['forceLoadHooks', () => p.forceLoadHooks.call(o)],
    ['importMetaInitialize', () => p.importMetaInitialize.call(o, {}, {})],
    ['load', () => p.load.call(o, url('a.mjs'), {})],
    ['getModuleJobForImport', () => p.getModuleJobForImport.call(o, './a.mjs', parent, {})],
    ['getModuleJobForRequireInImportedCJS', () => p.getModuleJobForRequireInImportedCJS.call(o, './a.mjs', parent, {})],
    ['import', () => p.import.call(o, './a.mjs', parent, {})],
    ['eval', () => p.eval.call(o, 'export default 1;', url('ev.mjs'))],
    ['executeModuleJob', () => p.executeModuleJob.call(o, url('ev.mjs'), undefined)],
    ['register', () => p.register.call(o, 'x', parent)],
    ['getModuleJobForRequire', () => p.getModuleJobForRequire.call(o, './a.mjs', parent, {})],
    ['loadAndTranslate', () => p.loadAndTranslate.call(o, url('a.mjs'), {}, false)],
    ['loadAndTranslateForRequireInImportedCJS', () => p.loadAndTranslateForRequireInImportedCJS.call(o, url('a.mjs'), {}, false)],
    ['importSyncForRequire', () => p.importSyncForRequire.call(o, {}, path.join(dir, 'a.mjs'), '', false, undefined)],
    ['validateLoadResult', () => p.validateLoadResult.call(o, url('a.mjs'), null)],
  ]) {
    await step(`brand ${label}`, f);
  }
};

const resolving = async () => {
  const loader = createModuleLoader();
  const first = loader.resolve('./a.mjs', parent, {});
  print('resolve', show(first), first === loader.resolve('./a.mjs', parent, {}),
    first === loader.resolveSync('./a.mjs', parent, {}), first === loader.resolve('./a.mjs', url('other.mjs'), {}));
  const json = loader.resolve('./b.json', parent, { type: 'json' });
  print('resolve json', show(json), json === loader.resolve('./b.json', parent, {}));
  print('resolveSync default', show(loader.resolveSync('./c.cjs', parent)));
  const d1 = loader.defaultResolve('./a.mjs', parent, {});
  print('defaultResolve', show(d1), d1 === loader.defaultResolve('./a.mjs', parent, {}));
  let n = 0;
  const spec = { toString() { n++; return './a.mjs'; } };
  print('resolve object', show(loader.resolve(spec, parent, {})), n, show(loader.resolveSync(spec, parent, {})), n);
  print('resolve URL', show(loader.resolve(new URL('./c.cjs', parent), parent, {})));
  for (const [label, s, p] of [
    ['builtin', 'fs', parent],
    ['node builtin', 'node:fs', parent],
    ['data', 'data:text/javascript,export default 1', parent],
    ['no parent', url('a.mjs'), undefined],
  ]) {
    await step(`resolve ${label}`, () => loader.resolve(s, p, {}));
  }
  for (const [label, s, p] of [
    ['symbol', Symbol('s'), parent],
    ['missing', './nope.mjs', parent],
    ['bare', 'nope-package', parent],
    ['unknown builtin', 'node:nope', parent],
    ['bad parent', './a.mjs', 'not a url'],
    ['directory', './', parent],
  ]) {
    await step(`resolve ${label}`, () => loader.resolve(s, p, {}));
    await step(`resolveSync ${label}`, () => loader.resolveSync(s, p, {}));
  }
};

const loading = async () => {
  const loader = createModuleLoader();
  await step('load module', () => loader.load(url('a.mjs'), { format: 'module', importAttributes: {} }));
  await step('load json', () => loader.load(url('b.json'), { format: 'json', importAttributes: { type: 'json' } }));
  await step('load commonjs', () => loader.load(url('c.cjs'), { format: 'commonjs', importAttributes: {} }));
  await step('load no format', () => loader.load(url('a.mjs'), { importAttributes: {} }));
  await step('load builtin', () => loader.load('node:fs', { format: 'builtin', importAttributes: {} }));
  await step('load missing', () => loader.load(url('nope.mjs'), { format: 'module', importAttributes: {} }));
  await step('validateLoadResult', () => loader.validateLoadResult(url('a.mjs'), 'module'));
  await step('validateLoadResult null', () => loader.validateLoadResult(url('a.mjs'), null));
  await step('validateLoadResult undefined', () => loader.validateLoadResult(url('a.mjs'), undefined));
  const meta = loader.importMetaInitialize({}, { url: url('a.mjs') });
  print('importMetaInitialize', Reflect.ownKeys(meta).map((k) => `${k}: ${show(meta[k])}`).join(' | '));
  print('forceLoadHooks', loader.forceLoadHooks());
};

const jobs = async () => {
  const loader = createModuleLoader();
  const events = [];
  const channel = dc.tracingChannel('module.import');
  const handlers = Object.fromEntries(['start', 'end', 'asyncStart', 'asyncEnd', 'error'].map((name) => [name, (ctx) => {
    events.push(`${name} ${clean(ctx.url)} ${clean(ctx.parentURL)} ${Reflect.ownKeys(ctx).join()}${ctx.error ? ` ${ctx.error.code ?? ctx.error.name}` : ''}`);
  }]));
  const job = await loader.getModuleJobForImport('./a.mjs', parent, {});
  print('job', show(job), clean(job.url), job === loader.loadCache.get(job.url, undefined),
    job === await loader.getModuleJobForImport('./a.mjs', parent, {}));
  channel.subscribe(handlers);
  await step('import', () => loader.import('./a.mjs', parent, {}));
  await step('import json', () => loader.import('./b.json', parent, { type: 'json' }));
  await step('import missing', () => loader.import('./nope.mjs', parent, {}));
  await step('import bad', () => loader.import('./bad.mjs', parent, {}));
  await step('import throws', () => loader.import('./throws.mjs', parent, {}));
  await step('import entry', () => loader.import('./h.mjs', parent, {}, true));
  await step('eval', () => loader.eval('export const x = 1;', url('ev1.mjs')));
  channel.unsubscribe(handlers);
  print('events', events.join(' || '));
  await step('eval bad', () => loader.eval('export const = 1;', url('ev2.mjs')));
  const wrap = loader.createModuleWrap('export default 9;', url('w.mjs'));
  print('createModuleWrap', show(wrap), clean(wrap.url));
  await step('executeModuleJob', () => loader.executeModuleJob(url('w.mjs'), wrap));
  await step('loadAndTranslate', () => loader.loadAndTranslate(url('a.mjs'), { format: 'module', importAttributes: {} }, false));
  await step('loadAndTranslate unknown', () => loader.loadAndTranslate(url('a.mjs'), { format: 'nope', importAttributes: {} }, false));
  await step('loadAndTranslate missing', () => loader.loadAndTranslate(url('nope.mjs'), { format: 'module', importAttributes: {} }, false));
  await step('for require in imported cjs', () => {
    const j = loader.getModuleJobForRequireInImportedCJS('./c.cjs', parent, {});
    return `${j.constructor.name} ${clean(j.url)} ${show(j.module)} ${j === loader.loadCache.get(j.url, undefined)}`;
  });
  await step('for require in imported cjs missing', () => loader.getModuleJobForRequireInImportedCJS('./nope.cjs', parent, {}));
  await step('translate for require cjs', () => loader.loadAndTranslateForRequireInImportedCJS(url('c.cjs'), { format: 'commonjs', importAttributes: {} }, false));
  await step('translate for require module', () => loader.loadAndTranslateForRequireInImportedCJS(url('a.mjs'), { format: 'module', importAttributes: {} }, false));
  await step('translate for require wasm', () => loader.loadAndTranslateForRequireInImportedCJS(url('a.mjs'), { format: 'wasm', importAttributes: {} }, false));
  await step('translate for require unknown', () => loader.loadAndTranslateForRequireInImportedCJS(url('a.mjs'), { format: 'nope', importAttributes: {} }, false));
};

const requiring = async () => {
  const loader = createModuleLoader();
  for (const [label, s] of [
    ['http', 'http://example.com/x.mjs'],
    ['https', 'https://example.com/x.mjs'],
    ['ftp', 'ftp://example.com/x.mjs'],
    ['missing', './nope.mjs'],
  ]) {
    await step(`for require ${label}`, () => loader.getModuleJobForRequire(s, parent, {}));
  }
  await step('for require module', () => {
    const j = loader.getModuleJobForRequire('./req.mjs', parent, {});
    return `${j.constructor.name} ${clean(j.url)} ${show(j.module)} ${j === loader.loadCache.get(j.url, undefined)} ${j === loader.getModuleJobForRequire('./req.mjs', parent, {})}`;
  });
  await step('for require cjs', () => {
    const j = loader.getModuleJobForRequire('./c.cjs', parent, {});
    return `${j.constructor.name} ${clean(j.url)} ${show(j.module)}`;
  });
  await step('for require data', () => loader.getModuleJobForRequire('data:text/javascript,export default 1', parent, {}).constructor.name);
  await step('for require json', () => loader.getModuleJobForRequire('./b.json', parent, { type: 'json' }).constructor.name);
  const mod = {};
  await step('importSyncForRequire', () => loader.importSyncForRequire(mod, path.join(dir, 'req2.mjs'),
    'export const r = 9;\n', false, undefined));
  print('required symbols', Object.getOwnPropertySymbols(mod).map((s) => `${s.toString()} ${show(mod[s])}`).join());
  await step('importSyncForRequire again', () => loader.importSyncForRequire({}, path.join(dir, 'req2.mjs'), '', false, { filename: path.join(dir, 'p.cjs') }));
  await step('importSyncForRequire tla', () => loader.importSyncForRequire({}, path.join(dir, 'tla.mjs'), 'await 0;\nexport default 2;\n', false, undefined));
  await step('importSyncForRequire tla again', () => loader.importSyncForRequire({}, path.join(dir, 'tla.mjs'), '', false, { filename: path.join(dir, 'p.cjs') }));
  await step('importSyncForRequire bad', () => loader.importSyncForRequire({}, path.join(dir, 'bad.mjs'), 'export const = 1;\n', false, undefined));
  const race = await loader.getModuleJobForImport('./d.mjs', parent, {});
  print('race module', show(race.module));
  await step('importSyncForRequire race', () => loader.importSyncForRequire({}, path.join(dir, 'd.mjs'), '', false, { filename: path.join(dir, 'p.cjs') }));
  await step('importSyncForRequire race no parent', () => loader.importSyncForRequire({}, path.join(dir, 'd.mjs'), '', false, undefined));
  const linked = await loader.getModuleJobForImport('./e.mjs', parent, {});
  await linked.modulePromise;
  await linked.instantiate();
  await step('importSyncForRequire instantiated', () => loader.importSyncForRequire({}, path.join(dir, 'e.mjs'), '', false, undefined));
  const broken = await loader.getModuleJobForImport('./f.mjs', parent, {});
  await broken.modulePromise;
  await broken.instantiate().catch(() => {});
  await step('importSyncForRequire link error', () => loader.importSyncForRequire({}, path.join(dir, 'f.mjs'), '', false, undefined));
  const unlinked = await loader.getModuleJobForImport('./g.mjs', parent, {});
  await unlinked.modulePromise;
  await step('importSyncForRequire unlinked', () => loader.importSyncForRequire({}, path.join(dir, 'g.mjs'), '', false, { filename: path.join(dir, 'p.cjs') }));
  await step('require cycle', () => require(path.join(dir, 'cyc1.mjs')));
  await step('require cjs cycle', () => require(path.join(dir, 'cjsa.cjs')));
  await step('require tla', () => require(path.join(dir, 'tla.mjs')));
};

const customized = async () => {
  const loader = createModuleLoader();
  const calls = [];
  const customizations = {
    allowImportMetaResolve: 'maybe',
    register(...a) { calls.push(`register ${a.map(show).join(', ')}`); return 'registered'; },
    resolve(...a) { calls.push(`resolve ${a.map(show).join(', ')}`); return { url: url('a.mjs'), format: 'module' }; },
    resolveSync(...a) { calls.push(`resolveSync ${a.map(show).join(', ')}`); return { url: url('c.cjs'), format: 'commonjs' }; },
    load(...a) { calls.push(`load ${a.map(show).join(', ')}`); return Promise.resolve({ format: 'module', source: 'export default 11;' }); },
    loadSync(...a) { calls.push(`loadSync ${a.map(show).join(', ')}`); return { format: 'commonjs', source: 'module.exports = 12;' }; },
    importMetaInitialize(...a) { calls.push(`importMetaInitialize ${a.length} ${a[2] === loader}`); return 'meta'; },
    forceLoadHooks(...a) { calls.push(`forceLoadHooks ${a.length}`); return 'forced'; },
  };
  loader.setCustomizations(customizations);
  print('customized allow', loader.allowImportMetaResolve);
  await step('customized resolve', () => loader.resolve(7, parent, { a: 'b' }));
  await step('customized resolveSync', () => loader.resolveSync(7, parent));
  await step('customized load', () => loader.load(url('x.mjs'), { format: 'module' }));
  await step('customized register', () => loader.register(new URL('./r.mjs', parent), undefined, { d: 1 }, [], true));
  await step('customized importMetaInitialize', () => loader.importMetaInitialize({}, { url: url('a.mjs') }));
  await step('customized forceLoadHooks', () => loader.forceLoadHooks());
  await step('customized for require', () => loader.getModuleJobForRequire('./whatever.cjs', parent, {}).constructor.name);
  await step('customized for require in imported cjs', () => loader.getModuleJobForRequireInImportedCJS('./whatever2.cjs', parent, {}).constructor.name);
  await step('customized import', () => loader.import('./whatever3.mjs', parent, {}));
  print('calls', calls.join(' || '));
  const bare = createModuleLoader();
  bare.setCustomizations({ allowImportMetaResolve: false });
  for (const [label, f] of [
    ['resolve', () => bare.resolve('./a.mjs', parent, {})],
    ['resolveSync', () => bare.resolveSync('./a.mjs', parent, {})],
    ['load', () => bare.load(url('a.mjs'), {})],
    ['register', () => bare.register('x', parent)],
    ['importMetaInitialize', () => bare.importMetaInitialize({}, {})],
    ['forceLoadHooks', () => bare.forceLoadHooks()],
    ['for require', () => bare.getModuleJobForRequire('./c.cjs', parent, {})],
  ]) {
    await step(`bare ${label}`, f);
  }
};

const nullish = async () => {
  const loader = createModuleLoader();
  loader.setCustomizations({ resolve() {}, resolveSync() {}, load() {}, loadSync() {}, register() {} });
  await step('nullish import', () => loader.import('./a.mjs', parent, {}));
  await step('nullish for import', () => loader.getModuleJobForImport('./a.mjs', parent, {}));
  await step('nullish loadAndTranslate', () => loader.loadAndTranslate(url('a.mjs'), {}, false));
  await step('nullish for require', () => loader.getModuleJobForRequire('./a.mjs', parent, {}));
  await step('nullish for require in imported cjs', () => loader.getModuleJobForRequireInImportedCJS('./a.mjs', parent, {}));
  await step('nullish translate for require', () => loader.loadAndTranslateForRequireInImportedCJS(url('a.mjs'), {}, false));
  await step('nullish register symbol', () => loader.register(Symbol('r'), parent));
  await step('nullish register parent symbol', () => loader.register('x', Symbol('p')));
  await step('import no attributes', () => createModuleLoader().getModuleJobForImport('./a.mjs', parent, undefined));
  await step('for require no attributes', () => createModuleLoader().getModuleJobForRequire('./a.mjs', parent, undefined));
};

const hooked = async () => {
  const { registerHooks } = require('module');
  const loader = createModuleLoader();
  const seen = [];
  const hooks = registerHooks({
    resolve(specifier, context, nextResolve) {
      seen.push(`resolve ${specifier} ${Reflect.ownKeys(context).join()} ${kind(nextResolve)}`);
      if (specifier === 'boom') throw new TypeError('resolve boom');
      return nextResolve(specifier, context);
    },
    load(u, context, nextLoad) {
      seen.push(`load ${clean(u)} ${Reflect.ownKeys(context).join()} ${kind(nextLoad)}`);
      if (u.endsWith('boom.mjs')) throw new TypeError('load boom');
      return nextLoad(u, context);
    },
  });
  try {
    await step('hooked resolve', () => loader.resolve('./a.mjs', parent, {}));
    await step('hooked resolveSync', () => loader.resolveSync('./c.cjs', parent));
    await step('hooked resolve throws', () => loader.resolve('boom', parent, {}));
    await step('hooked load', () => loader.load(url('a.mjs'), { format: 'module', importAttributes: {} }));
    await step('hooked load throws', () => loader.load(url('boom.mjs'), { format: 'module', importAttributes: {} }));
    await step('hooked for require', () => loader.getModuleJobForRequire('./req.mjs', parent, {}).constructor.name);
  } finally {
    hooks.deregister();
  }
  print('seen', clean(seen.join(' || ')));
};

(async () => {
  const ModuleLoader = shapes();
  await brands(ModuleLoader);
  await resolving();
  await loading();
  await jobs();
  await requiring();
  await customized();
  await nullish();
  await hooked();
  await new Promise((r) => setImmediate(r));
  print('warnings', warnings.join(' || '));
})();
