// internal/modules/package_json_reader, node's lib/internal/modules/package_json_reader.js: the
// package configs read, readPackage, getNearestParentPackageJSON and getPackageScopeConfig make, a
// package's type, the package.json a bare specifier names (getPackageJSONURL) and
// findPackageJSON, with the errors each throws and their node frames. Under node it runs with
// --expose-internals; warp's test hands it the module.
const pj = globalThis.packageJsonReader ?? require('internal/modules/package_json_reader');
const path = require('path');
const { pathToFileURL } = require('url');
Error.stackTraceLimit = 50;
const cwd = process.cwd();
const clean = (s) => String(s).split(pathToFileURL(cwd).href).join('<cwdurl>').split(cwd).join('<cwd>');
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main|run|t) /.test(l) || /node:internal\/(timers|process\/task_queues|modules\/(cjs|run_main))/.test(l)) break;
    out.push(l.includes('node:') || l.includes('<anonymous>') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const show = (v) => {
  if (v === undefined) return 'undefined';
  const keys = Reflect.ownKeys(v);
  return `${Object.getPrototypeOf(v) === null ? '[null] ' : ''}{${keys.map((k) => {
    const d = Object.getOwnPropertyDescriptor(v, k);
    const val = 'value' in d ? d.value : '<accessor>';
    const s = val !== null && typeof val === 'object' && !(val instanceof URL) ? show(val) : typeof val === 'string' ? JSON.stringify(clean(val)) : clean(val);
    return `${String(k)}${d.writable && d.enumerable && d.configurable ? '' : `(${+!!d.writable}${+!!d.enumerable}${+!!d.configurable})`}: ${s}`;
  }).join(', ')}}`;
};
const t = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', typeof v === 'object' ? show(v) : clean(v));
  } catch (e) {
    print(label, clean(`${e.name} [${e.code}]: ${e.message}`), '|', clean(frames(e)));
  }
};
const abs = (p) => path.join(cwd, 'pj', p);
const url = (p) => pathToFileURL(abs(p));

print('exports', Object.keys(pj).join(','), Object.values(pj).map((f) => `${f.name}/${f.length}`).join(','));

t('read a', () => pj.read(abs('a/package.json')));
t('read b', () => pj.read(abs('b/package.json')));
t('read missing', () => pj.read(abs('nope/package.json')));
t('read bad', () => pj.read(abs('bad/package.json')));
t('read bad esm', () => pj.read(abs('bad/package.json'), { base: url('c/src/x.js'), specifier: 'bad', isESM: true }));
t('read bad base string', () => pj.read(abs('bad/package.json'), { base: 'b', specifier: 'spec' }));
t('read null options', () => pj.read(abs('a/package.json'), null));
t('read options base throws', () => pj.read(abs('a/package.json'), { base: { toString() { throw new Error('base ts'); } } }));
t('read options getter', () => pj.read(abs('a/package.json'), { get isESM() { throw new Error('isESM getter'); } }));
t('readPackage a', () => pj.readPackage(abs('a')));
t('readPackage rel', () => pj.readPackage('pj/ne'));
t('readPackage missing', () => pj.readPackage(abs('a/lib')));
t('readPackage bad', () => pj.readPackage(abs('bad')));
t('readPackage number', () => pj.readPackage(5));
t('nearest deep', () => pj.getNearestParentPackageJSON(abs('a/sub/deep/file.js')));
t('nearest c', () => pj.getNearestParentPackageJSON(abs('c/node_modules/@s/p/i.js')));
t('nearest bad', () => pj.getNearestParentPackageJSON(abs('bad/x.js')));
t('scope url', () => pj.getPackageScopeConfig(url('a/lib/index.js')));
t('scope href', () => pj.getPackageScopeConfig(url('b/x.js').href));
t('scope dep', () => pj.getPackageScopeConfig(url('c/node_modules/dep/m.js')));
t('scope bad', () => pj.getPackageScopeConfig(url('bad/x.js')));
t('scope toString throws', () => pj.getPackageScopeConfig({ toString() { throw new Error('resolved ts'); } }));
t('type a', () => pj.getPackageType(url('a/lib/index.js')));
t('type scoped', () => pj.getPackageType(url('c/node_modules/@s/p/x.js')));
t('type none', () => pj.getPackageType(url('c/src/x.js')));
t('json url dep', () => pj.getPackageJSONURL('dep', url('c/src/x.js')));
t('json url dep sub', () => pj.getPackageJSONURL('dep/a/b.js', url('c/src/x.js')));
t('json url scoped', () => pj.getPackageJSONURL('@s/p/sub', url('c/src/x.js')));
t('json url self', () => pj.getPackageJSONURL('a/sub', url('a/lib/index.js')));
t('json url self no exports', () => pj.getPackageJSONURL('ne', url('ne/x.js')));
for (const s of ['.x', '@s', 'a%b', 'a\\b', '@s\\x/y']) {
  t(`json url invalid ${s}`, () => pj.getPackageJSONURL(s, url('c/src/x.js')));
}
t('find none', () => pj.findPackageJSON());
t('find symbol', () => pj.findPackageJSON(Symbol('s')));
t('find base number', () => pj.findPackageJSON('dep', 5));
t('find bare', () => pj.findPackageJSON('dep', abs('c/src/x.js')));
t('find bare url', () => pj.findPackageJSON('@s/p', url('c/src/x.js')));
t('find relative', () => pj.findPackageJSON('./lib/index.js', url('a/package.json')));
t('find relative href', () => pj.findPackageJSON('./deep/file.js', url('a/sub/x.js').href));
t('find dir', () => pj.findPackageJSON('./lib', url('a/package.json')));
t('find absolute url', () => pj.findPackageJSON(url('a/lib/index.js').href));
t('find missing', () => pj.findPackageJSON('./nope.js', url('a/package.json')));
t('find builtin', () => pj.findPackageJSON('node:fs', url('a/package.json')));
t('find object', () => pj.findPackageJSON({ toString: () => './lib/index.js' }, url('a/package.json')));
t('find base relative', () => pj.findPackageJSON('dep', 'pj/c/src/x.js'));
t('module.findPackageJSON', () => require('module').findPackageJSON('dep', abs('c/src/x.js')));
