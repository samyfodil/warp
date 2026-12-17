// node's lib/internal/modules/esm/utils: the ES module loader's conditions, its module registries
// and the callbacks of import() and import.meta that module_wrap calls. Under node it runs with
// --expose-internals; warp's test hands it the module, and TMP.
'use strict';
const fs = require('fs');
const path = require('path');
const util = require('util');
const vm = require('vm');
const u = globalThis.esmUtils ?? require('internal/modules/esm/utils');
const dir = globalThis.TMP ?? fs.mkdtempSync(path.join(require('os').tmpdir(), 'esmutils-'));
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('esm_utils.js')) {
      if (out.length) break;
      continue;
    }
    if (l.includes('node:internal/modules/cjs/')) break;
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const show = (v) => typeof v === 'string' ? JSON.stringify(v) : typeof v === 'symbol' ? v.toString() :
  typeof v === 'function' ? `fn ${v.name}` : typeof v === 'object' && v !== null ? Object.prototype.toString.call(v) : String(v);
const describe = (e) => `${e.name} [${e.code}]: ${e.message} | ${frames(e)}`.replaceAll(dir, 'TMP').replaceAll(__dirname, 'DIR');
const t = (label, f) => {
  try {
    print(label, 'ok', show(f()));
  } catch (e) {
    print(label, describe(e));
  }
};
const log = [];
const flush = (label) => { print(label, log.join(' ')); log.length = 0; };
// settle prints how many microtask turns p takes to settle, and to what.
const settle = async (label, p) => {
  let n = 0;
  let out;
  p.then((v) => { out = `ok ${show(v)}`; }, (e) => { out = describe(e); });
  while (out === undefined && n < 40) {
    await null;
    n++;
  }
  print(label, n, out);
};
const settleIO = async (label, p) => {
  try {
    print(label, 'ok', show(await p));
  } catch (e) {
    print(label, describe(e));
  }
};

print('exports', Object.keys(u).join(','));
for (const [k, v] of Object.entries(u)) {
  print(k, typeof v === 'function' ?
    `${v.name}/${v.length} ${'prototype' in v} ${Object.getPrototypeOf(v).constructor.name} ${util.inspect(v)}` : show(v));
}
const dc = u.getDefaultConditions();
print('default conditions', JSON.stringify(dc), Object.isFrozen(dc), Array.isArray(dc), dc === u.getDefaultConditions());
const ds = u.getConditionsSet();
print('default set', ds.constructor.name, [...ds].join(), ds === u.getConditionsSet(), ds === u.getConditionsSet(dc),
  ds === u.getConditionsSet(undefined));
t('conditions array', () => { const s = u.getConditionsSet(['a', 'b', 'a']); return `${s.constructor.name} ${[...s]}`; });
t('conditions copy', () => u.getConditionsSet([...dc]) === ds);
t('conditions string', () => u.getConditionsSet('abc'));
t('conditions null', () => u.getConditionsSet(null));
t('conditions object', () => u.getConditionsSet({ length: 1, 0: 'x' }));
t('conditions proxy array', () => [...u.getConditionsSet(new Proxy(['p'], {}))].join());
t('conditions revoked', () => { const { proxy, revoke } = Proxy.revocable([], {}); revoke(); return u.getConditionsSet(proxy); });
t('conditions iterator', () => {
  const a = ['i'];
  a[Symbol.iterator] = function* () { log.push('iterate'); yield 'j'; };
  return [...u.getConditionsSet(a)].join();
});
flush('iterator log');
t('conditions throwing iterator', () => { const a = []; a[Symbol.iterator] = () => { throw new RangeError('iter'); }; return u.getConditionsSet(a); });
print('forceDefaultLoader', u.forceDefaultLoader());

t('register plain', () => u.registerModule({}, { __proto__: null }));
t('register null', () => u.registerModule(null, {}));
t('register undefined registry', () => u.registerModule({}, undefined));
t('register frozen registry', () => u.registerModule({}, Object.freeze({})));
t('register getter registry', () => u.registerModule({}, { get callbackReferrer() { log.push('get callbackReferrer'); return 1; } }));
flush('register getter log');
t('register setter registry', () => u.registerModule({}, { set callbackReferrer(v) { log.push(`set callbackReferrer ${show(v)}`); } }));
flush('register setter log');
t('register string', () => u.registerModule('s', {}));

t('compile', () => { const w = u.compileSourceTextModule('file:///x.mjs', 'export const a = 1;'); return `${w.constructor.name} ${w.url} ${show(w.sourceMapURL)}`; });
t('compile loader', () => {
  const w = u.compileSourceTextModule('file:///y.mjs', 'export default 1;\n//# sourceMappingURL=y.map', {});
  return `${w.url} ${show(w.sourceMapURL)}`;
});
t('compile syntax', () => u.compileSourceTextModule('file:///z.mjs', 'export {'));
t('compile shape', () => `${u.compileSourceTextModule.length} ${u.compileSourceTextModule.name}`);

const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name} ${w.message}`));

(async () => {
  fs.writeFileSync(path.join(dir, 'meta.mjs'),
    'export const url = import.meta.url, filename = import.meta.filename, dirname = import.meta.dirname, resolve = typeof import.meta.resolve, keys = Object.keys(import.meta).join();\n' +
    'export const dyn = () => import("./dep.mjs");\n');
  fs.writeFileSync(path.join(dir, 'dep.mjs'), 'export default "dep";\n');
  const file = path.join(dir, 'meta.mjs');
  const url = require('url').pathToFileURL(file).href;
  await settleIO('import file', import(url).then((ns) => `${ns.url === url} ${ns.filename === file} ${ns.dirname === dir} ${ns.resolve} ${ns.keys}`));
  const meta = await import(url);
  await settleIO('import from module', meta.dyn().then((ns) => ns.default));
  await settle('import builtin', import('node:path').then((ns) => ns.default === path));
  await settle('import missing', import('./no-such-module.mjs'));
  await settle('import bad attributes', import('node:path', { with: { type: 'json' } }));

  const script = (label, opts, src = 'import("node:path")') => {
    try {
      return new vm.Script(src, { filename: path.join(dir, `${label}.js`), ...opts }).runInThisContext();
    } catch (e) {
      print(label, 'compile', describe(e));
    }
  };
  await settle('vm none', script('none', {}));
  await settle('vm callback', script('callback', { importModuleDynamically() { log.push('callback'); return {}; } }));
  flush('vm callback log');
  await settle('vm main context', script('main', { importModuleDynamically: vm.constants.USE_MAIN_CONTEXT_DEFAULT_LOADER }).then((ns) => ns.default === path));
  await settle('vm main context missing', script('main2', { importModuleDynamically: vm.constants.USE_MAIN_CONTEXT_DEFAULT_LOADER }, 'import("./nope.js")'));
  const fn = vm.compileFunction('return import("node:path")', [], { importModuleDynamically: vm.constants.USE_MAIN_CONTEXT_DEFAULT_LOADER });
  await settle('vm function', fn().then((ns) => ns.default === path));
  await settle('eval import', eval('import("node:path")').then((ns) => ns.default === path));
  await new Promise((resolve) => setImmediate(resolve));
  print('warnings', warnings.join(' / '));

  u.initializeESM(true);
  print('forceDefaultLoader after', u.forceDefaultLoader());
  u.initializeESM();
  print('forceDefaultLoader reset', u.forceDefaultLoader(), u.getDefaultConditions() === dc, u.getConditionsSet() === ds);
  await settle('import after reinit', import('node:path').then((ns) => ns.default === path));

  const hooks = u.initializeHooks();
  print('hooks promise', util.inspect(hooks));
  await settle('hooks', hooks.then((h) => `${h.constructor.name}`));
})();
