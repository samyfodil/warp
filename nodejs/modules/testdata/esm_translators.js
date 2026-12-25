// node's internal/modules/esm/translators: the map of translators, what each one reads and makes,
// the ModuleWraps they hand back once evaluated, what they leave in the CommonJS cache, the
// warnings they emit and their errors in their frames. Under node it runs with --expose-internals.
'use strict';
const fs = require('fs');
const path = require('path');
const util = require('util');
const { pathToFileURL, fileURLToPath } = require('url');
const { translators } = globalThis.esmTranslators ?? require('internal/modules/esm/translators');
const cjs = globalThis.cjsLoaderInternal ?? require('internal/modules/cjs/loader');
const CJSModule = cjs.Module;
Error.stackTraceLimit = 50;
const dir = fs.realpathSync(TMP);
const base = pathToFileURL(dir).href;
const clean = (s) => String(s).replaceAll(base, 'file://TMP').replaceAll(JSON.stringify(dir).slice(1, -1), 'TMP').replaceAll(dir, 'TMP');
// The V8 of node 23 names a method call on a function "Function" (at Function._load); V8 14, whose
// stack traces warp's engine has, names it by the function's name (at Module._load).
const v8Name = (l) => l.replace(/^Function\.(?=_\w+ \(node:internal\/modules\/cjs\/loader:)/, 'Module.')
  .replace(/^Function\.(?=resolve \(node:internal\/modules\/esm\/translators:)/, 'require.');
// frames are a stack's frames up to the first of this file's.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('esm_translators.js')) break;
    out.push(v8Name(l.slice(3)));
  }
  return clean(out.join(' | '));
};
const describe = (e) => clean([e?.name, e?.code, JSON.stringify(e?.message),
  JSON.stringify(String(e?.stack).split('\n    at ')[0]), frames(e)].join(' | '));
const show = (v) => {
  if (typeof v === 'function') return `function ${v.name}`;
  if (v?.constructor?.name === 'ModuleWrap') return `ModuleWrap(${clean(v.url)}) [${Reflect.ownKeys(v).map(String).join()}]`;
  if (v instanceof Promise) return 'Promise';
  if (v === null || typeof v !== 'object') return clean(util.inspect(v));
  if (Buffer.isBuffer(v)) return `Buffer(${JSON.stringify(v.toString())})`;
  const proto = Object.getPrototypeOf(v);
  return `${proto === null ? 'null-proto ' : ''}{${Reflect.ownKeys(v)
    .map((k) => `${String(k)}: ${show(v[k])}`).join(', ')}}`;
};
const fn = (f) => `${typeof f} ${JSON.stringify(f.name)} ${f.length} ${typeof f.prototype} ` +
  `${util.types.isAsyncFunction(f)} ${util.inspect(f)}`;
const ticks = async (p) => {
  let settled = false;
  p.then(() => { settled = true; }, () => { settled = true; });
  let n = 0;
  while (!settled && n < 50) {
    await null;
    n++;
  }
  return n;
};
// Warnings are emitted on a tick, which node's wasm compile delays: they print at the end.
const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name}: ${w.message}`));

const url = (name) => `${base}/${name}`;
const file = (name, text) => {
  fs.writeFileSync(path.join(dir, name), text);
  return url(name);
};
const loader = {};
const T = (format, ...args) => translators.get(format).call(loader, ...args);
const attempt = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', show(v));
    return v;
  } catch (e) {
    print(label, describe(e));
  }
};
let ModuleWrap;
const wrapped = (w) => `${w instanceof ModuleWrap} ${clean(w.url)} ${w.getStatus()}` +
  ` ${w.url.startsWith('file:') && w[Object.getOwnPropertySymbols(w)[0]] === CJSModule._cache[fileURLToPath(w.url)]}`;
// run instantiates and evaluates a wrap, and shows its namespace.
const run = async (label, w) => {
  try {
    w.instantiate();
    await w.evaluate(-1, false);
    const ns = w.getNamespace();
    print(label, Reflect.ownKeys(ns).map((k) => `${String(k)}: ${show(ns[k])}`).join(', '));
  } catch (e) {
    print(label, 'throws', describe(e));
  }
};
const cached = (label, filename) => {
  const m = CJSModule._cache[filename];
  if (!m) return print(label, 'not cached');
  print(label, m.constructor.name, clean(m.id), clean(m.filename), m.loaded, m[cjs.kIsCachedByESMLoader],
    m[cjs.kModuleExportNames] && [...m[cjs.kModuleExportNames]].join(), typeof m[cjs.kModuleSource],
    Array.isArray(m.paths) && clean(m.paths[0]));
};

function shapes() {
  print('map', Object.getPrototypeOf(translators).constructor.name, translators instanceof Map, translators.size);
  for (const [k, f] of translators) print('translator', k, fn(f));
}

async function moduleStrategy() {
  const w = attempt('module string', () => T('module', url('m1.mjs'), 'export const a = 1;', false));
  ModuleWrap = w.constructor;
  print('module wrap', ModuleWrap.name, wrapped(w), w.getModuleRequests().length);
  await run('module evaluated', w);
  const b = attempt('module buffer', () => T('module', url('m2.mjs'), Buffer.from('export default 2;'), false));
  await run('module buffer evaluated', b);
  const u = attempt('module bytes', () => T('module', url('m3.mjs'), new TextEncoder().encode('export const u = 3;')));
  await run('module bytes evaluated', u);
  attempt('module array buffer', () => T('module', url('m4.mjs'), new TextEncoder().encode('export {};').buffer));
  attempt('module number', () => T('module', url('m5.mjs'), 5, false));
  attempt('module null', () => T('module', url('m6.mjs'), null, false));
  attempt('module syntax', () => T('module', url('m7.mjs'), 'export const = 1;', false));
  attempt('module no this', () => translators.get('module')(url('m8.mjs'), 'export {};', false));
}

async function json() {
  const p = path.join(dir, 'j1.json');
  const w = attempt('json', () => T('json', file('j1.json', '{"x": [1, 2]}'), '{"x": [1, 2]}'));
  print('json wrap', wrapped(w), show(CJSModule._cache[p]));
  await run('json evaluated', w);
  const again = attempt('json cached', () => T('json', url('j1.json'), '{"other": 1}'));
  await run('json cached evaluated', again);
  const q = attempt('json query', () => T('json', `${url('j2.json')}?q=1`, Buffer.from('﻿{"q": 1}')));
  print('json query cache', show(CJSModule._cache[path.join(dir, 'j2.json')]));
  await run('json query evaluated', q);
  const h = attempt('json hash', () => T('json', `${url('j3.json')}#h`, '[3]'));
  await run('json hash evaluated', h);
  const d = attempt('json data', () => T('json', 'data:application/json,{"d":4}', '{"d":4}'));
  await run('json data evaluated', d);
  CJSModule._cache[path.join(dir, 'j4.json')] = { loaded: true, exports: { fromCache: true } };
  const c = attempt('json from cjs cache', () => T('json', url('j4.json'), 'not json'));
  await run('json from cjs cache evaluated', c);
  CJSModule._cache[path.join(dir, 'j5.json')] = { loaded: false, exports: { fromCache: true } };
  const nl = attempt('json cjs cache not loaded', () => T('json', url('j5.json'), '{"fresh": 5}'));
  print('json cjs cache replaced', show(CJSModule._cache[path.join(dir, 'j5.json')]));
  await run('json cjs cache not loaded evaluated', nl);
  attempt('json bad', () => T('json', url('j6.json'), '{"x": '));
  attempt('json bad data', () => T('json', 'data:application/json,x', 'x'));
  attempt('json bad https', () => T('json', 'https://example.com/a.json', '{'));
  attempt('json number', () => T('json', url('j7.json'), 7));
  print('json bad not cached', show(CJSModule._cache[path.join(dir, 'j6.json')]));
}

function builtin() {
  const w = attempt('builtin fs', () => T('builtin', 'node:fs'));
  print('builtin wrap', wrapped(w), w === T('builtin', 'node:fs'));
  attempt('builtin nope', () => T('builtin', 'node:nope'));
  attempt('builtin no scheme', () => T('builtin', 'fs'));
  attempt('builtin other scheme', () => T('builtin', 'xxxxxfs'));
}

async function commonjs() {
  file('c1.cjs', 'exports.a = 1; exports.b = 2; module.exports.c = 3;');
  file('c2.cjs', "module.exports = { ...require('./c1.cjs'), d: 4 };");
  file('c3.cjs', "module.exports = require('./missing.cjs'); exports.e = 5;");
  file('c4.cjs', "exports.g = 1; Object.defineProperty(exports, 'g', { get() { throw new Error('getter'); } }); exports.h = 2;");
  file('c5.cjs', 'if (false) exports.never = 1; exports.yes = 1;');
  file('c6.cjs', 'exports.x = 1; module.exports = 42;');
  file('c7.cjs', "exports.before = 1;\nthrow new RangeError('cjs boom');");
  file('c8.cjs', "exports.default = 'own default'; exports['module.exports'] = 'own'; exports.z = 1;");
  for (const [name, label] of [['c1.cjs', 'plain'], ['c2.cjs', 'reexport'], ['c3.cjs', 'missing reexport'],
    ['c4.cjs', 'getter'], ['c5.cjs', 'never'], ['c6.cjs', 'number'], ['c7.cjs', 'throws'], ['c8.cjs', 'own names']]) {
    const w = attempt(`commonjs ${label}`, () => T('commonjs', url(name), null, false));
    if (!w) continue;
    print(`commonjs ${label} wrap`, wrapped(w));
    cached(`commonjs ${label} cache`, path.join(dir, name));
    await run(`commonjs ${label} evaluated`, w);
    cached(`commonjs ${label} cache after`, path.join(dir, name));
  }
  const missing = attempt('commonjs no file', () => T('commonjs', url('none.cjs'), undefined, false));
  print('commonjs no file wrap', missing);

  file('s1.cjs', 'ignored on disk');
  const src = 'exports.req = require; exports.r = require(\'./c1.cjs\'); exports.res = require.resolve(\'./c1.cjs\');' +
    " exports.fs = require('fs') === require('node:fs'); exports.json = require('./sj.json');" +
    ' exports.self = this === module.exports; exports.args = [typeof __filename, typeof __dirname];';
  file('sj.json', '{"sj": true}');
  const s = attempt('commonjs source', () => T('commonjs', url('s1.cjs'), src, false));
  cached('commonjs source cache', path.join(dir, 's1.cjs'));
  await run('commonjs source evaluated', s);
  const req = CJSModule._cache[path.join(dir, 's1.cjs')].exports.req;
  print('commonjs require', fn(req.resolve), req.name, req.length, typeof req.prototype, Object.keys(req).join(),
    req.main === process.mainModule, Object.getOwnPropertyDescriptor(req, 'main').enumerable);
  attempt('commonjs require.resolve builtin', () => req.resolve('node:path'));
  attempt('commonjs require.resolve missing', () => req.resolve('./nope.cjs'));
  attempt('commonjs require missing', () => req('./nope.cjs'));
  cached('commonjs source cache after', path.join(dir, 's1.cjs'));
  const sb = attempt('commonjs source throws', () => T('commonjs', url('s2.cjs'), 'exports.k = 1;\nnull.f;', false));
  await run('commonjs source throws evaluated', sb);
  attempt('commonjs number source', () => T('commonjs', url('s3.cjs'), 3, false));

  file('r1.cjs', 'exports.r1 = 1;');
  const r = attempt('require-commonjs', () => T('require-commonjs', url('r1.cjs'), undefined, false));
  cached('require-commonjs cache', path.join(dir, 'r1.cjs'));
  await run('require-commonjs evaluated', r);
  file('r2.cjs', 'exports.r2 = 2;');
  const rs = attempt('commonjs-sync', () => T('commonjs-sync', url('r2.cjs'), undefined, false));
  await run('commonjs-sync evaluated', rs);
  file('r3.cjs', 'exports.r3 = 3;');
  CJSModule._cache[path.join(dir, 'r3.cjs')] = undefined;
  const rx = attempt('commonjs-sync replaced', () => T('commonjs-sync', url('r3.cjs'), undefined, false));
  delete CJSModule._cache[path.join(dir, 'r3.cjs')];
  await run('commonjs-sync replaced evaluated', rx);

  const own = Object.getOwnPropertyDescriptor(process, 'mainModule');
  file('main.cjs', 'exports.main = require.main === module;');
  const mw = attempt('commonjs main', () => T('commonjs', url('main.cjs'), null, true));
  print('commonjs main set', clean(process.mainModule?.id), Object.getOwnPropertyDescriptor(process, 'mainModule')?.enumerable);
  await run('commonjs main evaluated', mw);
  if (own) Object.defineProperty(process, 'mainModule', own);
  else delete process.mainModule;
}

async function addon() {
  attempt('addon string', () => T('addon', url('a.node'), 'source', false));
  attempt('addon undefined', () => T('addon', url('a.node'), undefined, false));
  file('ad.cjs', 'exports.ad = 1;');
  const w = attempt('addon', () => T('addon', url('ad.cjs'), null, false));
  print('addon wrap', wrapped(w));
  cached('addon cache', path.join(dir, 'ad.cjs'));
  await run('addon evaluated', w);
  const m = attempt('addon missing', () => T('addon', url('none.node'), null, false));
  await run('addon missing evaluated', m);
}

async function wasm() {
  const bytes = new Uint8Array([0, 0x61, 0x73, 0x6d, 1, 0, 0, 0, 1, 5, 1, 0x60, 0, 1, 0x7f, 3, 2, 1, 0,
    7, 5, 1, 1, 0x66, 0, 0, 10, 6, 1, 4, 0, 0x41, 0x2a, 0x0b]);
  const p = T('wasm', url('w.wasm'), bytes);
  print('wasm returns', p instanceof Promise);
  print('wasm settles', await ticks(p) > 0);
  const w = await p;
  print('wasm wrap', wrapped(w), w.getModuleRequests().length);
  await run('wasm evaluated', w);
  for (const [label, source] of [['wasm string', 'x'], ['wasm null', null]]) {
    const q = T('wasm', url('x.wasm'), source);
    print(`${label} ticks`, await ticks(q));
    await q.then((v) => print(label, 'ok', show(v)), (e) => print(label, describe(e)));
  }
}

function typescript() {
  attempt('module-typescript number', () => T('module-typescript', url('t.mts'), 1, false));
  attempt('commonjs-typescript number', () => T('commonjs-typescript', url('t.cts'), 1, false));
  attempt('require-commonjs-typescript number', () => T('require-commonjs-typescript', url('t.cts'), 1, false));
}

async function main() {
  await null;
  shapes();
  await moduleStrategy();
  await json();
  builtin();
  await commonjs();
  await addon();
  await wasm();
  typescript();
  print('warnings', warnings.join(' / '));
}
process.nextTick(() => main().catch((e) => print('main', describe(e))));
