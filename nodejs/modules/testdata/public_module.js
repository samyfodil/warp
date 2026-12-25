'use strict';
// lib/module.js: Module with the loaders' functions and the source map API set on it in node's
// order and frames, which setters on Module see as it loads (nothing loads it before the main
// module); a load that throws is no load, and the next require runs it again.
const Module = require.main.constructor;
const keys = ['register', 'constants', 'enableCompileCache', 'findPackageJSON', 'flushCompileCache',
  'getCompileCacheDir', 'stripTypeScriptTypes', 'findSourceMap', 'SourceMap', 'getSourceMapsSupport',
  'setSourceMapsSupport'];
const frames = (e) => e.stack.split('\n').slice(1).filter((l) => l.includes('node:module'))
  .map((l) => l.trim()).join(' | ');
const seen = [];
let fail = 'flushCompileCache';
for (const k of keys) {
  Object.defineProperty(Module, k, {
    configurable: true,
    set(v) {
      if (k === fail) throw new Error(`no ${k}`);
      seen.push(`${k}:${typeof v}`);
      Object.defineProperty(Module, k, { value: v, writable: true, enumerable: true, configurable: true });
    },
  });
}
print('loaded before', process.moduleLoadList.includes('NativeModule module'));
try {
  require('module');
} catch (e) {
  print('throws', e.message, '|', frames(e));
}
print('seen', seen.join(' '));
print('loaded after throw', process.moduleLoadList.includes('NativeModule module'));
fail = '';
seen.length = 0;
const m = require('node:module');
print('seen again', seen.join(' '));
print('exports', m === Module, require('module') === m, keys.every((k) => m[k] !== undefined));
