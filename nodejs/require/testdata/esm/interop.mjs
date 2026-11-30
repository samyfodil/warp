// ES modules importing CommonJS: module.exports is the default export (and "module.exports"), and
// the names cjs-module-lexer detects are named exports, reexports followed.
import * as lib from 'cjs-lib';
import libDefault, { a, c, d, e } from 'cjs-lib';
print('cjs-lib keys', Object.keys(lib).join(','));
print('cjs-lib values', libDefault === lib.default, libDefault === lib['module.exports'], a, c, d, e, lib['b-dash'],
  lib.f, lib.fromInner, 'neverSet' in lib, lib.default === 'default-prop');
print('namespace', Object.prototype.toString.call(lib), Object.getPrototypeOf(lib), Object.isFrozen(lib));

import * as obj from 'cjs-obj';
print('cjs-obj', Object.keys(obj).join(','));
import * as reexp from 'cjs-reexp';
print('cjs-reexp', Object.keys(reexp).join(','), reexp.implB);
import * as babel from 'cjs-esmodule';
print('cjs-esmodule', Object.keys(babel).join(','), babel.default === babel['module.exports'], babel.depA, babel.__esModule);
import * as ts from 'cjs-ts';
print('cjs-ts', Object.keys(ts).join(','), ts.tsB);
import * as legacyNs from 'legacy';
print('legacy', Object.keys(legacyNs).join(','), typeof legacyNs.default);

import usesRequire from './lib/uses-require.cjs';
print('cjs requires dual', usesRequire);
const dyn = await import('cjs-lib');
print('dynamic same', dyn === lib);

import primed from './lib/prime.cjs';
import shared from './lib/shared.cjs';
print('shared', primed === shared);

import counter, { count } from './lib/counter.cjs';
counter.inc();
print('counter', count, counter.count);

import { createRequire, isBuiltin, builtinModules } from 'node:module';
const require = createRequire(import.meta.url);
const clean = (s) => String(s).split(process.cwd()).join('$DIR');
print('createRequire', require('dual').flavor, require('./lib/counter.cjs') === counter, require('./lib/shared.cjs') === shared);
print('isBuiltin', isBuiltin('fs'), isBuiltin('node:path'), isBuiltin('nope'), builtinModules.includes('fs'));
print('require.resolve', clean(require.resolve('dual')), require.resolve('fs'), require.resolve('node:fs'),
  clean(require.resolve('./lib/cjsfile')), clean(require.resolve('#internal/a')));
try { require.resolve('./nope'); } catch (e) { print('require.resolve missing', e.code); }
try { createRequire('relative/path'); } catch (e) { print('createRequire relative', e.code, e.message); }
