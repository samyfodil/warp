// node's internal/modules/esm/resolve: specifiers resolved as import resolves them, through
// packages' exports, imports and mains and node_modules, the CommonJS hints a failure gets, the
// deprecations it warns of and its errors in their frames. Under node it runs with --expose-internals.
'use strict';
const fs = require('fs');
const path = require('path');
const util = require('util');
const { pathToFileURL } = require('url');
const resolve = globalThis.esmResolve ?? require('internal/modules/esm/resolve');
Error.stackTraceLimit = 50;
const dir = fs.realpathSync(TMP);
const base = pathToFileURL(dir).href;
// clean names the directory TMP in each of its spellings: its file URL, the URL's pathname (/C:/... on
// Windows), JSON-quoted and plain, in any case (on Windows a raw path parses as a c: URL).
const spellings = [[base, 'file://TMP'], [new URL(base).pathname, 'TMP'], [JSON.stringify(dir).slice(1, -1), 'TMP'],
  [dir, 'TMP']].map(([s, to]) => [new RegExp(s.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&'), 'gi'), to]);
const clean = (s) => spellings.reduce((acc, [re, to]) => acc.replace(re, to), String(s));
// The V8 of node 23 names a method call on a function "Function" (at Function._load); V8 14, whose
// stack traces warp's engine has, names it by the function's name (at Module._load).
const v8Name = (l) => l.replace(/^Function\.(?=_\w+ \(node:internal\/modules\/cjs\/loader:)/, 'Module.');
// frames are a stack's frames up to the first of this file's.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('esm_resolve.js')) break;
    out.push(v8Name(l.slice(3)));
  }
  return clean(out.join(' | '));
};
const describe = (e) => clean([e?.name, e?.code, JSON.stringify(e?.message),
  JSON.stringify(String(e?.stack).split('\n    at ')[0]), frames(e),
  e?.cause ? `cause ${e.cause.name} ${e.cause.code} ${JSON.stringify(e.cause.message)}` : '',
  'input' in Object(e) ? `input ${e.input} module ${e.module}` : ''].join(' | '));
const show = (v) => {
  if (v instanceof URL) return `URL(${clean(v.href)})`;
  if (v === null || typeof v !== 'object') return clean(util.inspect(v));
  const proto = Object.getPrototypeOf(v);
  return `${proto === null ? 'null-proto ' : ''}{${Reflect.ownKeys(v)
    .map((k) => `${String(k)}: ${show(v[k])}`).join(', ')}}`;
};
const attempt = (label, f) => {
  try {
    print(label, 'ok', show(f()));
  } catch (e) {
    print(label, describe(e));
  }
};
const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name} ${w.code} ${JSON.stringify(clean(w.message))} | ${frames(w)}`));

const mk = (rel, text = '') => {
  const p = path.join(dir, rel);
  fs.mkdirSync(path.dirname(p), { recursive: true });
  fs.writeFileSync(p, text);
};
const json = (rel, v) => mk(rel, JSON.stringify(v));
json('app/package.json', {
  name: 'app',
  type: 'module',
  imports: {
    '#a': './src/a.js',
    '#dep': 'dep',
    '#deep/*': 'dep/*',
    '#p/*': './src/p/*.js',
    '#arr': ['bad:x', './src/a.js'],
    '#arrnull': [null],
    '#arrempty': [],
    '#arrbad': ['../x.js', 'bad'],
    '#null': null,
    '#cond': { custom: './src/b.js', import: './src/a.js', default: './src/b.js' },
    '#none': { browser: './src/a.js' },
    '#out': '../out.js',
    '#url': 'http://example.com/y.js',
    '#abs': '/abs.js',
    '#num': { 0: './src/a.js' },
    '#seg/*': './src/*',
    '#nm': './node_modules/dep/lib/index.js',
    '#dotdot': './src/../src/a.js',
    '#segtarget': './src//a.js',
    '#slash/': './src/',
    '#bool': true,
    '#escape': '../app/src/a.js',
  },
  exports: {
    '.': './src/a.js',
    './sub': './src/b.js',
    './p/*': './src/p/*.js',
    './p/hidden/*': null,
    './p/*.cjs': null,
    './cond': { node: { import: './src/a.js' }, default: './src/b.js' },
    './obj': { browser: './src/a.js' },
    './pkgjson': './package.json',
    './dir': './src/',
    './star/*': './src/*',
    './two/*/x/*': './src/*',
    './trail/': './src/',
    './nm/*': './node_modules/*',
  },
});
mk('app/src/a.js', 'export default 1;\n');
mk('app/src/b.js');
mk('app/src/index.js');
mk('app/src/p/x.js');
mk('app/main.js');
mk('app/imp.js', "export const missing = () => import('./src/a');\n" +
  "export const dirImport = () => import('./src');\nexport const pkg = () => import('nopkg');\n");
fs.symlinkSync(path.join(dir, 'app/src/a.js'), path.join(dir, 'app/link.js'));
json('app/node_modules/dep/package.json', { name: 'dep', type: 'module', main: 'lib/index' });
mk('app/node_modules/dep/lib/index.js');
json('app/node_modules/noidx/package.json', { type: 'module' });
mk('app/node_modules/noidx/index.js');
json('app/node_modules/plain/package.json', { name: 'plain' });
mk('app/node_modules/plain/index.js');
json('app/node_modules/nomain/package.json', { main: './missing.js' });
json('app/node_modules/mixed/package.json', { exports: { './a': './a.js', b: './b.js' } });
json('app/node_modules/sugar/package.json', { exports: './s.js' });
mk('app/node_modules/sugar/s.js');
json('app/node_modules/sugararr/package.json', { exports: ['bad', './s.js'] });
mk('app/node_modules/sugararr/s.js');
json('app/node_modules/condsugar/package.json', { exports: { import: './i.js', default: './d.js' } });
json('app/node_modules/@sc/pkg/package.json', { name: '@sc/pkg', exports: { '.': './i.js', './x/*': './x/*.js' } });
mk('app/node_modules/@sc/pkg/i.js');
mk('app/node_modules/@sc/pkg/x/y.js');
json('app/node_modules/cjs/package.json', { name: 'cjs', main: 'main' });
mk('app/node_modules/cjs/main.js');
mk('app/node_modules/cjs/sub/file.js');
mk('outside.js');

const app = `${base}/app/main.js`;
const R = (spec, parentURL = app, conditions) =>
  resolve.defaultResolve(spec, conditions === undefined ? { parentURL } : { parentURL, conditions });

function shapes() {
  print('keys', Object.keys(resolve).join());
  for (const k of Object.keys(resolve)) {
    const v = resolve[k];
    print(k, typeof v === 'function' ? `${JSON.stringify(v.name)} ${v.length} ${typeof v.prototype}` :
      `${v} ${v.constructor.name} ${v.lastIndex}`);
  }
  print('regex', resolve.encodedSepRegEx.test('/a%2fb'), resolve.encodedSepRegEx.test('/a%5Cb'),
    resolve.encodedSepRegEx.test('/a/b'));
}

function defaults() {
  for (const [label, spec, parent, conds] of [
    ['relative', './src/a.js'],
    ['file url', `${base}/app/src/b.js`],
    ['query hash', './src/a.js?x=1#h'],
    ['symlink', './link.js'],
    ['data', 'data:text/javascript,export default 1'],
    ['node', 'node:fs'],
    ['node unknown', 'node:nope'],
    ['builtin bare', 'fs'],
    ['builtin sub', 'fs/promises'],
    ['scheme only builtin', 'test'],
    ['http', 'http://example.com/x.js'],
    ['self', 'app'],
    ['self sub', 'app/sub'],
    ['self pattern', 'app/p/x'],
    ['self pattern null', 'app/p/x.cjs'],
    ['self hidden', 'app/p/hidden/x'],
    ['self cond', 'app/cond'],
    ['self cond custom', 'app/cond', app, ['custom']],
    ['self obj none', 'app/obj'],
    ['self pkgjson', 'app/pkgjson'],
    ['self dir', 'app/dir'],
    ['self not exported', 'app/nope'],
    ['self star', 'app/star/p/x.js'],
    ['self trailing slash', 'app/p/x/'],
    ['self trailing slash again', 'app/p/x/'],
    ['self two stars', 'app/two/a/x/b'],
    ['self trail key', 'app/trail/a.js'],
    ['self nm', 'app/nm/dep/lib/index.js'],
    ['self dotdot', 'app/star/../a.js'],
    ['self double slash', 'app/star/p//x.js'],
    ['dep main ext', 'dep'],
    ['dep sub', 'dep/lib/index.js'],
    ['dep sub noext', 'dep/lib/index'],
    ['noidx', 'noidx'],
    ['plain', 'plain'],
    ['nomain', 'nomain'],
    ['mixed', 'mixed'],
    ['sugar', 'sugar'],
    ['sugar sub', 'sugar/s.js'],
    ['sugararr', 'sugararr'],
    ['condsugar', 'condsugar'],
    ['condsugar require', 'condsugar', app, ['require']],
    ['scoped', '@sc/pkg'],
    ['scoped sub', '@sc/pkg/x/y'],
    ['scoped bad', '@sc'],
    ['bad name', '.hidden/x'],
    ['percent name', 'a%2fb'],
    ['missing pkg', 'nopkg'],
    ['missing cjs sub', 'cjs/sub/file'],
    ['missing file', './src/none.js'],
    ['missing noext', './src/a'],
    ['missing up', '../app/src/a'],
    ['dir', './src'],
    ['dir slash', './src/'],
    ['encoded sep', './src%2Fa.js'],
    ['encoded backslash', './src%5ca.js'],
    ['imports a', '#a'],
    ['imports dep', '#dep'],
    ['imports deep', '#deep/lib/index.js'],
    ['imports pattern', '#p/x'],
    ['imports arr', '#arr'],
    ['imports arrnull', '#arrnull'],
    ['imports arrempty', '#arrempty'],
    ['imports arrbad', '#arrbad'],
    ['imports null', '#null'],
    ['imports cond', '#cond'],
    ['imports cond custom', '#cond', app, ['custom']],
    ['imports none', '#none'],
    ['imports out', '#out'],
    ['imports url', '#url'],
    ['imports abs', '#abs'],
    ['imports num', '#num'],
    ['imports seg dotdot', '#seg/../a.js'],
    ['imports seg double', '#seg/p//x.js'],
    ['imports seg nm', '#seg/node_modules/x.js'],
    ['imports nm', '#nm'],
    ['imports dotdot', '#dotdot'],
    ['imports segtarget', '#segtarget'],
    ['imports slash', '#slash/a.js'],
    ['imports bool', '#bool'],
    ['imports escape', '#escape'],
    ['imports undefined', '#zzz'],
    ['imports hash', '#'],
    ['imports hash slash', '#/x'],
    ['imports trailing', '#a/'],
    ['imports outside', '#a', `${base}/outside.js`],
    ['data parent bare', 'fs', 'data:text/javascript,1'],
    ['data parent pkg', 'dep', 'data:text/javascript,1'],
    ['data parent relative', './x.js', 'data:text/javascript,1'],
    ['http parent relative', './y.js', 'http://example.com/x.js'],
    ['http parent bare', 'dep', 'http://example.com/x.js'],
    ['bad parent', './x.js', 123],
    ['null parent', './x.js', null],
    ['url parent', './src/a.js', new URL(app)],
    ['empty', ''],
    ['bad conditions', './src/a.js', app, 'import'],
    ['main', `${dir}/app/main.js`, undefined],
    ['main missing', `${dir}/app/none.js`, undefined],
  ]) attempt(label, () => R(spec, parent, conds));
  attempt('no context', () => resolve.defaultResolve(`${base}/app/src/a.js`));
  attempt('context getters', () => resolve.defaultResolve('./src/b.js', {
    get parentURL() { print('get parentURL'); return app; },
    get conditions() { print('get conditions'); return undefined; },
  }));
  fs.unlinkSync(path.join(dir, 'app/link.js'));
  fs.symlinkSync(path.join(dir, 'app/src/b.js'), path.join(dir, 'app/link.js'));
  attempt('symlink cached', () => R('./link.js'));
  process.noDeprecation = true;
  attempt('no deprecation', () => R('noidx'));
  process.noDeprecation = false;
}

function direct() {
  const pj = new URL(`${base}/app/package.json`);
  attempt('exports', () => resolve.packageExportsResolve(pj, './sub', { exports: { './sub': './src/b.js' } }, app,
    new Set(['import'])));
  attempt('exports no base', () => resolve.packageExportsResolve(pj, './x', { exports: {} }, undefined, new Set()));
  attempt('exports url base', () => resolve.packageExportsResolve(pj, './x', { exports: {} }, new URL(app), new Set()));
  const seen = [];
  attempt('exports conditions', () => resolve.packageExportsResolve(pj, '.',
    { exports: { a: './a.js', b: { c: './c.js', d: './d.js' }, default: './e.js' } }, app,
    { has(k) { seen.push(k); return k === 'd'; } }));
  print('seen', seen.join());
  attempt('exports proto key', () => resolve.packageExportsResolve(pj, './a',
    { exports: Object.create({ './a': './x.js' }) }, app, new Set()));
  attempt('exports pattern order', () => resolve.packageExportsResolve(pj, './a/b/c.js',
    { exports: { './a/*': './1/*', './a/b/*': './2/*', './a/b/*.js': './3/*.js', './*': './4/*' } }, app, new Set()));
  attempt('exports two stars', () => resolve.packageExportsResolve(pj, './a/b',
    { exports: { './*/*': './x/*' } }, app, new Set()));
  attempt('exports invalid', () => resolve.packageExportsResolve(pj, './a', { exports: { './a': 5 } }, app, new Set()));
  attempt('exports invalid object', () => resolve.packageExportsResolve(pj, './a',
    { exports: { './a': [{ x: 1 }, 'y'] } }, app, new Set()));
  attempt('exports subpath no slash', () => resolve.packageExportsResolve(pj, './a/b',
    { exports: { './a/': './x' } }, app, new Set()));
  attempt('imports', () => resolve.packageImportsResolve('#a', app, new Set(['import'])));
  attempt('imports url base', () => resolve.packageImportsResolve('#a', new URL(app), new Set()));
  attempt('package', () => resolve.packageResolve('dep', app, new Set(['import'])));
  attempt('package builtin', () => resolve.packageResolve('fs', app, new Set()));
  attempt('package url base', () => resolve.packageResolve('sugar', new URL(app), new Set()));
  const depJSON = new URL(`${base}/app/node_modules/dep/package.json`);
  attempt('legacy main', () => resolve.legacyMainResolve(depJSON, { main: 'lib/index' }, app));
  attempt('legacy main exact', () => resolve.legacyMainResolve(depJSON, { main: 'lib/index.js' }, app));
  attempt('legacy main dir', () => resolve.legacyMainResolve(depJSON, { main: 'lib' }, app));
  attempt('legacy not url', () => resolve.legacyMainResolve(`${base}/app/package.json`, {}, app));
  attempt('legacy url base', () => resolve.legacyMainResolve(
    new URL(`${base}/app/node_modules/noidx/package.json`), {}, new URL(app)));
  attempt('legacy missing', () => resolve.legacyMainResolve(
    new URL(`${base}/app/node_modules/nomain/package.json`), { main: './missing.js' }, app));
  attempt('legacy no base', () => resolve.legacyMainResolve(
    new URL(`${base}/app/node_modules/nomain/package.json`), {}, undefined));
  for (const v of [undefined, 'x', new URL(app), 1, null, {}]) {
    attempt(`parent ${show(v)}`, () => resolve.throwIfInvalidParentURL(v));
  }
  for (const [spec, parent] of [
    ['./src/a', app],
    ['dep/lib/index', app],
    ['cjs/sub/file', app],
    [`${dir}/app/src/a`, app],
    ['./src/none', app],
    ['./src/a.js', app],
    ['./src/a', 'http://example.com/x.js'],
    ['../src/a', `${base}/app/src/p/x.js`],
  ]) {
    const e = new Error('boom');
    resolve.decorateErrorWithCommonJSHints(e, spec, parent);
    print('hint', clean(spec), JSON.stringify(clean(e.message)), JSON.stringify(clean(e.stack.split('\n    at ')[0])));
  }
  const o = { stack: 'first\nsecond', message: 'm' };
  resolve.decorateErrorWithCommonJSHints(o, './src/a', app);
  print('hint object', JSON.stringify(clean(o.stack)), JSON.stringify(clean(o.message)));
}

async function imports() {
  const m = await import(`${base}/app/imp.js`);
  for (const k of ['missing', 'dirImport', 'pkg']) {
    try {
      await m[k]();
      print('import', k, 'ok');
    } catch (e) {
      print('import', k, describe(e));
    }
  }
}

async function main() {
  shapes();
  defaults();
  direct();
  await imports();
  await new Promise((r) => setImmediate(r));
  for (const w of warnings) print('warning', w);
}

main();
