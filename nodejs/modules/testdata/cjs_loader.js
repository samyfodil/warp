// The CommonJS loader, node's lib/internal/modules/cjs/loader.js: Module's shape, statics and
// prototype, resolution (_nodeModulePaths, _resolveLookupPaths, _findPath, _resolveFilename),
// loading (the extension handlers, the cache, circular requires, a patched wrapper), createRequire,
// _initPaths and _preloadModules, and the node frames of what they throw. It runs as the main module
// (gen.js --process), and prints its warnings itself.
const Module = require('module');
const fs = require('fs');
const os = require('os');
const path = require('path');
const win = process.platform === 'win32';
Error.stackTraceLimit = 50;
process.removeAllListeners('warning');
const TMP = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'cjsl-')));
process.on('exit', () => fs.rmSync(TMP, { recursive: true, force: true }));
const home = process.env[win ? 'USERPROFILE' : 'HOME'];
const prefix = win ? path.resolve(process.execPath, '..') : path.resolve(process.execPath, '..', '..');
const cwd = process.cwd();
// TMP's URL and, on Windows, its namespaced form name it too.
const tmpForms = [[require('url').pathToFileURL(TMP).href, 'file://<tmp>'], [path.toNamespacedPath(TMP), '<tmp>'], [TMP, '<tmp>']];
const clean = (v) => {
  let s = String(v);
  for (const [from, to] of [...tmpForms, [cwd, '<cwd>'], [prefix, '<prefix>'], [home, '<home>']]) s = s.split(from).join(to);
  return win ? s.replace(/\\/g, '/').replace(/^[A-Z]:/, '').replace(/([ ,\[:'"(])[A-Z]:\//g, '$1/') : s;
};
const v8Name = (l) => l.replace(/^Function\.(?=\S+ \(node:internal\/modules\/cjs\/loader:)/, 'Module.')
  .replace(/^Function\.(?=\S+ \(node:internal\/modules\/helpers:)/, 'require.');
// The node frames of e's stack above the fixture's t, a fixture's frame as <fixture>.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.startsWith('at t (')) break;
    out.push(l.includes('(node:') || l.startsWith('at node:') ? v8Name(l.slice(3)) : '<fixture>');
  }
  while (out.at(-1) === '<fixture>') out.pop();
  return out.join(' | ');
};
const show = (v) => {
  if (typeof v === 'string') return JSON.stringify(clean(v));
  if (typeof v === 'function') return `[function ${v.name}/${v.length}]`;
  if (Array.isArray(v)) return `[${v.map(show).join(', ')}]`;
  if (v === null || typeof v !== 'object') return String(v);
  return `{${Object.keys(v).map((k) => `${k}: ${show(v[k])}`).join(', ')}}`;
};
const t = (label, f) => {
  try {
    print(label, 'ok', show(f()));
  } catch (e) {
    print(label, `${e.name} [${e.code}]: ${clean(e.message)}`, '|', clean(frames(e)));
  }
};
process.on('warning', (w) => print('warning', w.name, w.code, clean(w.message)));
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const kind = 'value' in d ? `value ${typeof d.value}${typeof d.value === 'function' ? ` ${d.value.name}/${d.value.length}` : ''} w${+d.writable}` :
    `get ${d.get && d.get.name} set ${d.set && d.set.name}`;
  return `${String(k)}: ${kind} e${+d.enumerable} c${+d.configurable}`;
};

// Module's shape
print('Module', typeof Module, Module.name, Module.length, Module === Module.Module, Module === module.constructor);
for (const k of Reflect.ownKeys(Module)) print(' static', desc(Module, k));
for (const k of Reflect.ownKeys(Module.prototype)) print(' proto', desc(Module.prototype, k));
for (const k of Reflect.ownKeys(Module._extensions)) print(' ext', desc(Module._extensions, k));
print('null protos', Object.getPrototypeOf(Module._cache), Object.getPrototypeOf(Module._pathCache), Object.getPrototypeOf(Module._extensions));
print('builtinModules', Object.isFrozen(Module.builtinModules), Module.builtinModules.includes('fs'), Module.builtinModules.includes('node:test'));
print('isBuiltin', Module.isBuiltin('fs'), Module.isBuiltin('node:fs'), Module.isBuiltin('nope'), Module.registerHooks.name);
// Without --expose-internals, node's internal modules are no builtins of the user's.
print('internals', Module.builtinModules.some((id) => id.startsWith('internal/')), Module.isBuiltin('internal/util'),
  (() => { try { require('internal/util'); return 'loaded'; } catch (e) { return e.code; } })());
print('wrapper', JSON.stringify(Module.wrapper), Array.isArray(Module.wrapper), Module.wrap('X'));
print('main', require.main === module, module.id, process.mainModule === module, module.loaded, module.parent, show(module.children));
print('module keys', Reflect.ownKeys(module).map(String).join(','));
print('preloading', module.isPreloading, Object.getOwnPropertyDescriptor(Object.getPrototypeOf(module), 'isPreloading').get.name);
{
  const m = new Module('/a/b/c.js', null);
  print('new Module', show(m), Reflect.ownKeys(m).map(String).join(','), m.parent, m instanceof Module);
  const child = new Module('/a/b/d.js', m);
  print('child', m.children[0] === child, child.parent === m);
  const fake = new Module('/x', { children: 5 });
  print('children not array', show(fake.path));
  print('default id', show(new Module()));
}
t('Module call', () => Module('x'));
t('Module id number', () => new Module(5));
t('Module parent getter', () => new Module('/p', { get children() { throw new Error('children'); } }));
t('_debug', () => typeof Module._debug);
{
  const orig = Module._stat;
  t('_stat set', () => { Module._stat = (p) => orig(p); return Module._stat === orig; });
  Module._stat = orig;
  const rp = Module._readPackage;
  t('_readPackage set', () => { Module._readPackage = rp; return Module._readPackage === rp; });
}

// _nodeModulePaths and _resolveLookupPaths
const nmFrom = win ? ['C:\\', 'C:\\a\\b', 'C:\\a\\node_modules\\b', 'C:\\node_modules', 'C:\\a\\b\\', 'C:/a/b'] : ['/', '/a/b', '/a/node_modules/b', '/node_modules', '/a/b/', '/a//b', '/a/b/..'];
for (const from of nmFrom) t(`_nodeModulePaths ${show(from)}`, () => Module._nodeModulePaths(from));
t('_nodeModulePaths relative', () => Module._nodeModulePaths('rel').slice(0, 2));
t('_nodeModulePaths number', () => Module._nodeModulePaths(5));
const parent = { id: '/p/x.js', filename: '/p/x.js', paths: ['/p/node_modules', '/node_modules'] };
for (const req of ['fs', 'node:fs', 'node:nope', 'x', './x', '../x', '.', '..', '.x', '.\\x', '/abs']) {
  t(`lookup ${show(req)}`, () => Module._resolveLookupPaths(req, parent));
}
t('lookup no parent', () => Module._resolveLookupPaths('./x', undefined));
t('lookup no parent bare', () => Module._resolveLookupPaths('x', null));
t('lookup parent no paths', () => Module._resolveLookupPaths('x', { id: 'y' }));
t('lookup parent no filename', () => Module._resolveLookupPaths('./x', { id: 'y' }));
t('lookup number', () => Module._resolveLookupPaths(5, parent));

// files
const dir = path.join(TMP, 'proj');
const w = (rel, s) => {
  const p = path.join(dir, rel);
  fs.mkdirSync(path.dirname(p), { recursive: true });
  fs.writeFileSync(p, s);
  return p;
};
w('a.js', 'exports.a = 1; exports.dirname = __dirname; exports.args = arguments.length; exports.self = this === exports;');
w('b.json', '\ufeff{"b": 2}');
w('bad.json', '{"b": ');
w('main/package.json', '{"main": "lib/start"}');
w('main/lib/start.js', 'module.exports = "start";');
w('index/index.js', 'module.exports = "index";');
w('badmain/package.json', '{"main": "nope.js"}');
w('badmain/index.js', 'module.exports = "badmain index";');
w('nomain/package.json', '{"main": "nope.js"}');
w('throws.js', 'const x = 1;\nthrow new Error("top level");');
w('syntax.js', 'let = ;');
w('circ1.js', 'exports.early = 1; const c2 = require("./circ2"); exports.late = 2; exports.seen = c2.seen;');
w('circ2.js', 'const c1 = require("./circ1"); exports.seen = [c1.early, c1.late, c1.__esModule, c1.missing, Object.getPrototypeOf(c1) === Object.prototype].join();');
w('node_modules/pkg/package.json', '{"name": "pkg", "exports": {".": "./main.js", "./sub": "./sub.js"}}');
w('node_modules/pkg/main.js', 'module.exports = "pkg main";');
w('node_modules/pkg/sub.js', 'module.exports = "pkg sub";');
w('node_modules/plain/index.js', 'module.exports = "plain";');
w('self/package.json', '{"name": "selfpkg", "exports": {"./x": "./x.js"}, "imports": {"#i": "./i.js"}}');
w('self/x.js', 'module.exports = "self x";');
w('self/i.js', 'module.exports = "self i";');
w('self/user.js', 'module.exports = [require("selfpkg/x"), require("#i")];');
w('self/missing.js', 'require("#nope");');
w('ext/a.test.js', 'module.exports = "test js";');
w('ext/a.txt', 'text body');
w('dir/x.js', 'module.exports = "dir x";');
w('requirer.js', 'module.exports = (s) => require(s);');
const requirer = require(path.join(dir, 'requirer.js'));

t('require a', () => require(path.join(dir, 'a.js')));
t('require a again', () => require(path.join(dir, 'a.js')) === require(path.join(dir, 'a')));
t('require json', () => require(path.join(dir, 'b.json')));
t('require bad json', () => require(path.join(dir, 'bad.json')));
t('require main', () => requirer('./main'));
t('require index', () => requirer('./index'));
t('require index slash', () => requirer('./index/'));
t('require badmain', () => requirer('./badmain'));
t('require nomain', () => requirer('./nomain'));
t('require throws', () => requirer('./throws'));
// The message is the parser's (warp words it its own way); the frames are the loader's.
t('require syntax', () => { try { return requirer('./syntax'); } catch (e) { return `${e.name} ${e instanceof SyntaxError} | ${frames(e)}`; } });
t('require circular', () => requirer('./circ1'));
t('require pkg', () => requirer('pkg'));
t('require pkg sub', () => requirer('pkg/sub'));
t('require pkg missing', () => requirer('pkg/nope'));
t('require plain', () => requirer('plain'));
t('require self', () => require(path.join(dir, 'self/user.js')));
t('require missing import', () => require(path.join(dir, 'self/missing.js')));
t('require missing', () => requirer('./nope'));
t('require missing bare', () => requirer('nope-pkg'));
t('require empty', () => requirer(''));
t('require number', () => requirer(5));
t('require node:nope', () => requirer('node:nope'));
t('require node:fs', () => requirer('node:fs') === fs);
t('require dir trailing', () => requirer('./dir/'));
t('require dot', () => require.resolve('.'));
{
  const m = require.cache[path.join(dir, 'a.js')];
  print('cached a', show(m.id), m.loaded, show(m.filename), m.parent === module, show(m.paths.slice(0, 2)), show(Object.keys(m)));
  delete require.cache[path.join(dir, 'a.js')];
  print('reloaded a', require(path.join(dir, 'a.js')) !== m.exports, module.children.filter((c) => c.id.endsWith('a.js')).length);
}
// A key's lookup paths past the fixture's tree, TMP's ancestors' and the global ones, differ by machine.
const inTmp = (p) => !path.isAbsolute(p) || p.startsWith(TMP);
print('path cache', Object.keys(Module._pathCache).filter((k) => k.includes('proj')).map((k) => clean(k.split('\x00').filter(inTmp).join('|'))).join(' ; '));

// extensions
Module._extensions['.test.js'] = (m, filename) => { m.exports = `custom ${path.basename(filename)}`; };
Module._extensions['.txt'] = function txt(m, filename) { m.exports = fs.readFileSync(filename, 'utf8'); };
t('require multi-dot ext', () => requirer('./ext/a.test.js'));
t('require txt', () => requirer('./ext/a.txt'));
t('require txt bare', () => requirer('./ext/a'));
delete Module._extensions['.test.js'];
delete Module._extensions['.txt'];

// _findPath and _resolveFilename
t('_findPath abs', () => Module._findPath(path.join(dir, 'a'), []));
t('_findPath rel', () => Module._findPath('./a', [dir]));
t('_findPath none', () => Module._findPath('./a', []));
t('_findPath bad paths', () => Module._findPath('a', [5]));
t('_findPath missing', () => Module._findPath('./zz', [dir]));
t('_resolveFilename builtin', () => Module._resolveFilename('fs'));
t('_resolveFilename paths', () => Module._resolveFilename('plain', null, false, { paths: [dir] }));
t('_resolveFilename rel paths', () => Module._resolveFilename('./a', null, false, { paths: [dir] }));
t('_resolveFilename bad paths', () => Module._resolveFilename('x', null, false, { paths: 'nope' }));
t('_resolveFilename stack', () => Module._resolveFilename('zz', { id: 'p', filename: '/p.js', paths: [] }));

// loading by hand
{
  const m = new Module(path.join(dir, 'manual.js'), module);
  t('_compile', () => { m._compile('module.exports = [typeof require, __filename === module.id];', path.join(dir, 'manual.js')); return m.exports; });
  t('load twice', () => { m.loaded = true; m.load(path.join(dir, 'manual.js')); });
}

// a patched wrapper
{
  const orig = Module.wrap;
  Module.wrap = (s) => orig(`exports.patched = true; ${s}`);
  t('patched wrap', () => requirer('./dir/x.js') && require(w('dir/y.js', 'exports.y = 1;')));
  Module.wrap = orig;
}

// createRequire
for (const f of [path.join(dir, 'x.js'), `${dir}${path.sep}`, require('url').pathToFileURL(path.join(dir, 'x.js')), require('url').pathToFileURL(path.join(dir, 'x.js')).href]) {
  t(`createRequire ${clean(f)}`, () => Module.createRequire(f)('./a').a);
}
t('createRequire relative', () => Module.createRequire('rel.js'));
t('createRequire number', () => Module.createRequire(5));

// _initPaths and _preloadModules
{
  const old = process.env.NODE_PATH;
  process.env.NODE_PATH = ['/np1', '', '/np2'].join(path.delimiter);
  Module._initPaths();
  print('globalPaths', show(Module.globalPaths));
  if (old === undefined) delete process.env.NODE_PATH; else process.env.NODE_PATH = old;
  Module._initPaths();
  print('globalPaths reset', show(Module.globalPaths));
}
t('_preloadModules', () => { Module._preloadModules([path.join(dir, 'a.js'), path.join(dir, 'main')]); return module.isPreloading; });
t('_preloadModules not array', () => Module._preloadModules('x'));
t('syncBuiltinESMExports', () => Module.syncBuiltinESMExports());
