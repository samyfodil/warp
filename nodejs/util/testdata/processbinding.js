'use strict';
// process.binding('util') and process.binding('natives'), internal/legacy/processbinding's: util's
// keys in util.types' order, the same functions as util.types, a fresh object per call; natives'
// configs and prototype; and the module's own shape. Under node it runs with --expose-internals;
// warp's test hands it the module.
const pb = globalThis.processBindingModule ?? require('internal/legacy/processbinding');
const shape = (v) => typeof v !== 'function' ? `${typeof v} ${String(v)}` :
  `fn ${JSON.stringify(v.name)} ${v.length} [${Reflect.ownKeys(v).map(String).join(' ')}]`;

print('keys', Object.keys(pb).join(','));
for (const k of Object.keys(pb)) print(k, shape(pb[k]), 'prototype' in pb[k]);
const u = process.binding('util');
print('util', Object.keys(u).join(','));
print('util same', Object.keys(u).every((k) => u[k] === require('util').types[k]),
  Object.getPrototypeOf(u) === Object.prototype, process.binding('util') === u);
print('util desc', JSON.stringify(Object.getOwnPropertyDescriptor(u, 'isDate'), (k, v) => typeof v === 'function' ? 'fn' : v));
const n = process.binding('natives');
print('natives', typeof n, Object.getPrototypeOf(n) === Object.prototype, 'configs' in n, typeof n.configs,
  process.binding('natives') === n);
print('direct', Object.keys(pb.util()).length, pb.util() === pb.util());
