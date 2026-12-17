// internal/modules/helpers, node's lib/internal/modules/helpers.js: every export, the require
// function makeRequireFunction makes for a module, the errors each throws and their node frames.
// Under node it runs with --expose-internals; warp's test hands it the module.
const h = globalThis.modulesHelpers ?? require('internal/modules/helpers');
const fs = require('fs');
const path = require('path');
const Module = require('module');
Error.stackTraceLimit = 50;
const cwd = process.cwd();
const { pathToFileURL } = require('url');
const clean = (s) => String(s).split(pathToFileURL(TMP).href).join('file://<tmp>').split(TMP).join('<tmp>')
  .split(pathToFileURL(cwd).href).join('file://<cwd>').split(cwd).join('<cwd>')
  .split(`empty on ${process.platform}`).join('empty on <platform>');
// The V8 of node 23 names a method call on a function "Function" (at Function.resolve); V8 14, whose
// stack traces warp's engine has, names it by the function's name (at require.resolve).
const v8Name = (l) => l.replace(/^Function\.(?=resolve \(node:internal\/modules\/helpers:)/, 'require.')
  .replace(/^Function\.(?=paths \(node:internal\/modules\/helpers:)/, 'resolve.')
  .replace(/^Function\.(?=\S+ \(node:internal\/modules\/cjs\/loader:)/, 'Module.')
  .replace(/^Function\.(?=fail \(node:internal\/assert:)/, 'assert.');
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = v8Name(l.slice(3));
    if (/^(t|show) /.test(l)) break;
    out.push(l.includes('node:') || l.includes('<anonymous>') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const fn = (f) => `${f.name}/${f.length}${'prototype' in f ? ' prototype' : ''}`;
const attrs = (o) => Reflect.ownKeys(o).map((k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const v = 'value' in d ? typeof d.value : `${typeof d.get}/${typeof d.set}`;
  return `${String(k)}:${v}${+!!d.writable}${+!!d.enumerable}${+!!d.configurable}`;
}).join(' ');
const t = (label, f) => {
  try {
    print(label, 'ok', clean(f()));
  } catch (e) {
    print(label, clean(`${e.name} [${e.code}]: ${e.message}`), '|', clean(frames(e)));
  }
};

print('exports', Object.keys(h).join(','));
print('shapes', Object.values(h).map((v) => (typeof v === 'function' ? fn(v) : typeof v)).join(' '));
{
  const d = Object.getOwnPropertyDescriptor(process, 'getBuiltinModule');
  print('process.getBuiltinModule', process.getBuiltinModule === h.getBuiltinModule, d.writable, d.enumerable, d.configurable);
}

const { constants } = h;
print('constants', Object.isFrozen(constants), Object.getPrototypeOf(constants), Object.keys(constants).join(','),
  Object.isFrozen(constants.compileCacheStatus), Object.getPrototypeOf(constants.compileCacheStatus),
  JSON.stringify(constants.compileCacheStatus));

t('stripBOM', () => [h.stripBOM('﻿a'), h.stripBOM('a﻿'), h.stripBOM(''), h.stripBOM('﻿')].map((s) => JSON.stringify(s)).join(' '));
t('stripBOM number', () => h.stripBOM(5));
t('stripBOM object', () => {
  let n = 0;
  return `${h.stripBOM({ toString() { n++; return '﻿x'; } })} ${n}`;
});
t('stripBOM throws', () => h.stripBOM({ toString() { throw new Error('ts'); } }));
t('stripBOM call', () => h.stripBOM.call(null, '﻿y'));

t('cjs conditions', () => {
  const c = h.getCjsConditions();
  return `${Object.getPrototypeOf(c) === Set.prototype} ${c instanceof Set} ${[...c].join(',')} ${c === h.getCjsConditions()}`;
});
t('cjs conditions again', () => {
  const before = h.getCjsConditions();
  const r = h.initializeCjsConditions();
  return `${r} ${before === h.getCjsConditions()} ${[...h.getCjsConditions()].join(',')}`;
});

t('loadBuiltinModule fs', () => {
  const m = h.loadBuiltinModule('fs');
  return `${m.id} ${m.filename} ${m.exports === fs} ${m.canBeRequiredByUsers} ${m.loaded}`;
});
for (const id of ['node:fs', 'nope', 5, 'util', 'node:util']) {
  t(`loadBuiltinModule ${String(id)}`, () => String(h.loadBuiltinModule(id)?.id));
}

for (const id of ['fs', 'node:fs', 'util', 'nope', 'node:nope', 'node:']) {
  t(`getBuiltinModule ${id}`, () => {
    const m = h.getBuiltinModule(id);
    return m === undefined ? 'undefined' : `${m === require(id.startsWith('node:') ? id : `node:${id}`)}`;
  });
}
t('getBuiltinModule number', () => h.getBuiltinModule(5));
t('process.getBuiltinModule number', () => process.getBuiltinModule(5));
t('getBuiltinModule toString', () => h.getBuiltinModule({ toString() { return 'fs'; } }));

const mod = new Module(path.join(cwd, 'x', 'y.js'));
mod.filename = path.join(cwd, 'x', 'y.js');
mod.paths = Module._nodeModulePaths(path.join(cwd, 'x'));
const req = h.makeRequireFunction(mod);
print('require', fn(req), attrs(req));
print('require.resolve', fn(req.resolve), attrs(req.resolve));
print('require.resolve.paths', fn(req.resolve.paths), attrs(req.resolve.paths));
print('require props', req.main === process.mainModule, req.extensions === Module._extensions, req.cache === Module._cache,
  h.makeRequireFunction(mod) === req, h.makeRequireFunction(mod).resolve === req.resolve);
t('require fs', () => req('fs') === fs);
t('require new', () => new req('fs') === fs);
t('require.resolve fs', () => req.resolve('fs'));
t('require.resolve paths', () => req.resolve.paths('fs'));
t('require.resolve.paths rel', () => req.resolve.paths('./a').map(clean).join());
t('require.resolve number', () => req.resolve(5));
t('require.resolve.paths number', () => req.resolve.paths(5));
t('require.resolve missing', () => req.resolve('./nope'));
t('require.resolve options', () => req.resolve('fs', { paths: [cwd] }));
t('require missing', () => req('./nope'));
t('require patched', () => {
  mod.require = function (p) { return `${this === mod} ${p} ${frames(new Error())}`; };
  try {
    return req('q');
  } finally {
    delete mod.require;
  }
});
t('require.resolve patched', () => {
  const orig = Module._resolveFilename;
  Module._resolveFilename = function (...args) {
    return `${this === Module} ${args.length} ${args[1] === mod} ${args[2]} ${frames(new Error())}`;
  };
  try {
    return req.resolve('q', 'opts');
  } finally {
    Module._resolveFilename = orig;
  }
});
t('require.resolve.paths patched', () => {
  const orig = Module._resolveLookupPaths;
  Module._resolveLookupPaths = function (...args) { return `${this === Module} ${args.length} ${args[1] === mod} ${frames(new Error())}`; };
  try {
    return req.resolve.paths('q');
  } finally {
    Module._resolveLookupPaths = orig;
  }
});
t('makeRequireFunction object', () => h.makeRequireFunction({}));
t('makeRequireFunction subclass', () => fn(h.makeRequireFunction(new (class extends Module {})('s'))));
t('makeRequireFunction main', () => {
  const saved = process.mainModule;
  process.mainModule = mod;
  try {
    return h.makeRequireFunction(mod).main === mod;
  } finally {
    process.mainModule = saved;
  }
});

t('addBuiltinLibsToObject', () => {
  const o = { fs: 1 };
  h.addBuiltinLibsToObject(o, '<test>');
  const names = Object.getOwnPropertyNames(o);
  const before = Object.getOwnPropertyDescriptor(o, 'os');
  const os = o.os;
  const after = Object.getOwnPropertyDescriptor(o, 'os');
  o.util = 7;
  const want = Module.builtinModules.filter((n) => n[0] !== '_' && !n.includes('/') && n !== 'fs');
  return [names.slice(1).join() === want.join(), names.includes('fs/promises'), names.includes('_http_agent'), o.fs, typeof before.get, before.enumerable,
    os === require('os'), typeof after.get, after.get === before.get, after.set === before.set, after.enumerable, o.util,
    Object.getOwnPropertyDescriptor(o, 'util').enumerable].join(' ');
});
t('addBuiltinLibsToObject names', () => {
  const o = {};
  h.addBuiltinLibsToObject(o, '<test>');
  const names = Object.getOwnPropertyNames(o);
  return `${names.join() === Module.builtinModules.filter((n) => n[0] !== '_' && !n.includes('/')).join()} ` +
    `${names.includes('node:test')} ${names.includes('util')}`;
});
t('addBuiltinLibsToObject frozen', () => {
  const o = {};
  h.addBuiltinLibsToObject(o, '<test>');
  Object.freeze(o);
  return o.path === path;
});

for (const v of [null, undefined, path.join(cwd, 'a.js'), 'file://x', 'http://a/b', 'rel', 'node:fs', '']) {
  t(`normalizeReferrerURL ${clean(v)}`,() => String(h.normalizeReferrerURL(v)));
}
t('normalizeReferrerURL number', () => h.normalizeReferrerURL(5));
t('normalizeReferrerURL object', () => h.normalizeReferrerURL({ toString() { return 'x'; } }));

for (const v of [undefined, '', 'http://x', 5, 'file:///a/b']) {
  t(`urlToFilename ${String(v)}`, () => String(h.urlToFilename(v)));
}
t('urlToFilename host', () => h.urlToFilename('file://host/a'));
t('urlToFilename object', () => h.urlToFilename({ toString() { return 'file:///a'; } }));
t('urlToFilename object throws', () => h.urlToFilename({ toString() { throw new Error('ts'); } }));

for (const [label, v] of [['string', 's'], ['u8', new Uint8Array(1)], ['ab', new ArrayBuffer(1)], ['sab', new SharedArrayBuffer(1)],
  ['dv', new DataView(new ArrayBuffer(1))], ['number', 5], ['null', null], ['object', {}], ['buffer', Buffer.from('x')]]) {
  t(`assertBufferSource ${label}`, () => String(h.assertBufferSource(v, false, 'load')));
  t(`assertBufferSource ${label} string ok`, () => String(h.assertBufferSource(v, true, 'resolve')));
}
t('stringify string', () => h.stringify('abc'));
t('stringify bom', () => JSON.stringify(h.stringify(new Uint8Array([0xef, 0xbb, 0xbf, 0x68, 0xc3, 0xa9]))));
t('stringify invalid', () => JSON.stringify(h.stringify(new Uint8Array([0x61, 0xff, 0xe2, 0x82, 0x62, 0xf0, 0x9f]))));
t('stringify ab', () => h.stringify(new TextEncoder().encode('ok').buffer));
t('stringify number', () => h.stringify(5));

t('toRealPath', () => h.toRealPath(cwd));
t('toRealPath rel', () => h.toRealPath('.'));
t('toRealPath missing', () => h.toRealPath(path.join(cwd, 'nope')));
t('toRealPath number', () => h.toRealPath(5));
t('toRealPath patched', () => {
  const orig = fs.realpathSync;
  fs.realpathSync = function (p, o) {
    return `${this === fs} ${p} ${Object.getPrototypeOf(o) === Object.prototype} ${Object.keys(o).length} ` +
      `${Object.getOwnPropertySymbols(o).map(String)} ${Object.prototype.toString.call(o[Object.getOwnPropertySymbols(o)[0]])}`;
  };
  try {
    return h.toRealPath('p');
  } finally {
    fs.realpathSync = orig;
  }
});
if (process.platform !== 'win32') {
  fs.mkdirSync(`${TMP}/real`);
  fs.symlinkSync(`${TMP}/real`, `${TMP}/link`);
  t('toRealPath link', () => h.toRealPath(`${TMP}/link`));
  // The link repointed: toRealPath answers from its cache, of the path and of the link in another.
  fs.mkdirSync(`${TMP}/real2`);
  fs.unlinkSync(`${TMP}/link`);
  fs.symlinkSync(`${TMP}/real2`, `${TMP}/link`);
  t('toRealPath cached', () => h.toRealPath(`${TMP}/link`));
  t('toRealPath cached link', () => h.toRealPath(`${TMP}/link/x`));
  t('realpathSync uncached', () => fs.realpathSync(`${TMP}/link`));
}

print('flushCompileCache', typeof h.flushCompileCache, fn(h.flushCompileCache));
t('getCompileCacheDir', () => String(h.getCompileCacheDir()));
t('enableCompileCache number', () => h.enableCompileCache(5));
t('enableCompileCache', () => { const r = h.enableCompileCache(path.join(TMP, 'cc')); return `${Object.keys(r)} ${r.status} ${clean(r.directory)}`; });
t('enableCompileCache again', () => { const r = h.enableCompileCache(path.join(TMP, 'cc2')); return `${Object.keys(r)} ${r.status} ${r.directory.startsWith(path.join(TMP, 'cc') + path.sep)}`; });
t('getCompileCacheDir enabled', () => String(h.getCompileCacheDir()).startsWith(path.join(TMP, 'cc')));

t('started', () => `${h.hasStartedUserCJSExecution()} ${h.hasStartedUserESMExecution()}`);
h.setHasStartedUserESMExecution();
t('started esm', () => `${h.hasStartedUserCJSExecution()} ${h.hasStartedUserESMExecution()}`);
