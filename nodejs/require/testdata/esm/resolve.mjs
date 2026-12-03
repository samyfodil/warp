// ES module resolution: relative and file: URL specifiers, packages through "exports" (conditions,
// nested conditions, subpath patterns, null targets), "imports", self-reference, "main", scoped
// packages, JSON with import attributes, core modules, import.meta, and node's resolution errors.
import { pathToFileURL } from 'node:url';
const dir = process.cwd();
const dirURL = pathToFileURL(dir).href;
const clean = (s) => String(s).split(dirURL).join('file://$DIR').split(dir).join('$DIR');
const show = (label, e) => print(label + ':', e.code, e.constructor.name, clean(e.message));

import { flavor } from 'dual';
import dualDefault from 'dual';
import { feature } from 'dual/feature';
import pkgJson from 'dual/package.json' with { type: 'json' };
import { a } from 'patterns/a';
import { b } from 'patterns/utils/b.js';
import info from 'patterns/data/info.json' with { type: 'json' };
import internalA from '#internal/a';
import cfg from '#cfg';
import { flavor as depFlavor } from '#dep';
import { self } from 'esm-fixture';
import selfSub from 'esm-fixture/self-sub';
import legacy from 'legacy';
import { scoped } from '@scope/pkg';
import data from 'json-pkg/data' with { type: 'json' };
import * as relative from './lib/rel.mjs';
import modPkg, { kind } from './mod-pkg/lib.js';
import plain from './mod-pkg/plain.cjs';

print('dual', flavor, dualDefault(), feature, pkgJson.name);
print('patterns', a, b, info.kind);
print('imports', internalA.name, cfg, depFlavor);
print('self', self, selfSub.sub);
print('legacy', legacy(), legacy.extra);
print('scoped', scoped, data.answer);
print('relative', Object.keys(relative).join(','), relative.count);
print('type module', modPkg, kind, plain.kind);

print('meta', clean(import.meta.url), clean(import.meta.filename), clean(import.meta.dirname));
print('meta keys', Object.keys(import.meta).join(','), Object.getPrototypeOf(import.meta));
print('meta.resolve', clean(import.meta.resolve('./lib/rel.mjs')), import.meta.resolve('node:fs'),
  import.meta.resolve('fs'), clean(import.meta.resolve('dual')), clean(import.meta.resolve('./nothere.js')));
try { import.meta.resolve('no-such-pkg'); } catch (e) { show('meta.resolve bare', e); }

const byURL = await import(new URL('./lib/rel.mjs', import.meta.url).href);
print('file url', byURL === relative);
const withQuery = await import('./lib/rel.mjs?x=1');
print('query', withQuery === relative, withQuery.count);
const dataJS = await import('data:text/javascript,export const answer = 6 * 7; export default import.meta.url.length;');
print('data: module', dataJS.answer, dataJS.default, Object.keys(await import('data:text/javascript;base64,ZXhwb3J0IGNvbnN0IGIgPSAxOw==')).join(','));
print('data: json', (await import('data:application/json,{"x":[1,2]}', { with: { type: 'json' } })).default.x.join(','));
print('data: builtin', (await import('data:text/javascript,import { sep } from "node:path"; export default sep;')).default);
for (const spec of ['data:text/javascript,import "./rel.mjs";', 'data:text/javascript,import "dual";', 'data:text/plain,x']) {
  try { await import(spec); print('data: accepted', spec); } catch (e) { print('data:', e.code, e.name, e.message); }
}
const json2 = await import('./lib/data.json', { with: { type: 'json' } });
print('dynamic json', json2.default.json, Object.keys(json2).join(','));

import fs, { readFileSync, existsSync } from 'fs';
import * as fsNs from 'node:fs';
import path, { join, sep } from 'node:path';
import EventEmitter, { once } from 'events';
import * as util from 'node:util';
print('core', fs === fsNs.default, readFileSync === fs.readFileSync, typeof existsSync, join('a', 'b'), sep,
  path.basename('/x/y.js'), typeof EventEmitter, typeof once, typeof util.format);
print('core names', ['readFileSync', 'writeFileSync', 'promises', 'constants', 'default'].every((k) => k in fsNs));
const dynFs = await import('fs');
print('core dyn', dynFs === fsNs, dynFs.default === fs, (await import('node:path')).join === join);

const tries = [
  ['missing file', './lib/nope.mjs'],
  ['missing extension', './lib/cjsfile'],
  ['directory', './lib'],
  ['missing package', 'no-such-pkg'],
  ['null target', 'patterns/internal/x'],
  ['not exported', 'dual/nope'],
  ['no main export', 'patterns'],
  ['import not defined', '#nope'],
  ['import target missing', '#missing'],
  ['unknown extension', './lib/file.txt'],
  ['unknown builtin', 'node:nope'],
  ['json without type', './lib/data.json'],
  ['bad scheme', 'https://example.com/x.js'],
  ['invalid target', 'badpkg'],
  ['invalid package name', '@scope'],
  ['missing export', './lib/bad-import.mjs'],
  ['missing static dependency', './lib/bad-static.mjs'],
  ['ambiguous export', './lib/ambiguous.mjs'],
];
for (const [label, spec] of tries) {
  try {
    await import(spec);
    print(label + ':', 'no error');
  } catch (e) {
    show(label, e);
  }
}
try { await import('./lib/rel.mjs', { with: { type: 'json' } }); } catch (e) { show('json type on js', e); }
try { await import('./lib/data.json', { with: { type: 'css' } }); } catch (e) { show('css type', e); }
try { await import('./lib/data.json', { with: { type: 'json', other: 'x' } }); } catch (e) { show('extra attribute', e); }
