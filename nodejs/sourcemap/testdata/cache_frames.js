'use strict';
// internal/source_map/source_map_cache and prepare_stack_trace as module's functions show them:
// getSourceMapsSupport and setSourceMapsSupport with their checks, the maps the CommonJS loader
// caches (an inline data URL, a file beside the module with a sourceRoot, a module under
// node_modules, maps that fail to load), findSourceMap by path and by URL, eval'd code naming itself
// with sourceURL, sourceMapCacheToObject, and a trace's frames mapped through the maps.
const fs = require('fs');
const os = require('os');
const path = require('path');
const { pathToFileURL } = require('url');
const Module = require('module');
const { findSourceMap, getSourceMapsSupport, setSourceMapsSupport, SourceMap } = Module;
const internals = globalThis.sourceMapCache ?? require('internal/source_map/source_map_cache');

const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'smc-')));
// The temporary directory is <tmp> and this one <dir>, as paths, as file URLs, and as JSON escapes
// them (a Windows path's backslashes doubled).
const clean = (s) => [[dir, '<tmp>'], [__dirname, '<dir>']].reduce((t, [p, to]) => t
  .split(require('url').pathToFileURL(p).href).join(`file://${to}`)
  .split(JSON.stringify(p).slice(1, -1)).join(to)
  .split(p).join(to), String(s));
const j = (v) => JSON.stringify(v, (k, x) => (x === undefined ? '<u>' : x));
const frames = (stack) => String(stack).split('\n').slice(1)
  .filter((l) => /node:internal\/source_map\//.test(l))
  .map((l) => l.trim()).join(' | ');
const show = (e) => `${e?.name} ${e?.code} ${clean(e?.message)} | ${frames(e?.stack)}`;
const t = (label, f) => {
  try {
    print(label, 'ok', clean(j(f())));
  } catch (e) {
    print(label, show(e));
  }
};
const head = (e, n = 2) => clean(String(e?.stack).split('\n').slice(0, n).map((l) => l.trim()).join(' | '));
const b64 = (o) => Buffer.from(JSON.stringify(o)).toString('base64');
const inline = (o) => `//# sourceMappingURL=data:application/json;base64,${b64(o)}`;
const write = (name, text) => {
  const file = path.join(dir, name);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, text);
  return file;
};
const thrower = (msg) => `function f() {\n  throw new Error(${JSON.stringify(msg)});\n}\nmodule.exports = f;\n`;
// Line 1 (0-based) of the generated code maps from column 0 to a.ts 9:2, and from column 8 (the
// throw's new) to a.ts 11:4 with the name orig.
const map = (sources, extra) => ({ version: 3, sources, names: ['orig'], mappings: ';AASE,QAEEA', ...extra });
const call = (file) => {
  try {
    require(file)();
  } catch (e) {
    return e;
  }
};

t('support', () => [getSourceMapsSupport(), Object.isFrozen(getSourceMapsSupport()),
  Object.getPrototypeOf(getSourceMapsSupport())]);
t('set no args', () => setSourceMapsSupport());
t('set string', () => setSourceMapsSupport('x'));
t('set null options', () => setSourceMapsSupport(true, null));
t('set nodeModules', () => setSourceMapsSupport(true, { nodeModules: 1 }));
t('set generatedCode', () => setSourceMapsSupport(true, { generatedCode: 'x' }));
t('support after bad', () => getSourceMapsSupport());

const off = write('off.js', thrower('off') + inline(map(['off.ts'])));
print('off stack', head(call(off)));
t('off find', () => findSourceMap(off));

t('set true', () => setSourceMapsSupport(true));
t('support on', () => [getSourceMapsSupport(), getSourceMapsSupport() === getSourceMapsSupport()]);
const a = write('a.js', thrower('boom a') + inline(map(['a.ts'], { sourcesContent: ['x'] })));
print('a stack', head(call(a), 3));
t('a find', () => {
  const sm = findSourceMap(a);
  return [sm instanceof SourceMap, sm.payload.sources, sm.lineLengths, sm.findEntry(1, 8),
    sm === findSourceMap(a), sm === findSourceMap(pathToFileURL(a).href)];
});
t('a findOrigin', () => findSourceMap(a).findOrigin(2, 9));

write('lib/b.js.map', JSON.stringify(map(['b.ts', '/abs/c.ts', 'sub/../d.ts'], { sourceRoot: 'src/' })));
const b = write('lib/b.js', thrower('boom b') + '//# sourceMappingURL=b.js.map');
print('b stack', head(call(b)));
t('b find', () => findSourceMap(b).payload);

const nm = write('node_modules/m/index.js', thrower('boom nm') + inline(map(['nm.ts'])));
print('nm stack', head(call(nm)));
t('nm find', () => findSourceMap(nm));
t('set nodeModules', () => setSourceMapsSupport(true, { nodeModules: true, generatedCode: true }));
t('nm find after', () => findSourceMap(nm));
const nm2 = write('node_modules/m/two.js', thrower('boom nm2') + inline(map(['nm2.ts'])));
print('nm2 stack', head(call(nm2)));
t('nm2 find', () => findSourceMap(nm2).payload.sources);

const badJSON = write('bad.js', thrower('bad json') + '//# sourceMappingURL=data:application/json;base64,e30x');
print('bad stack', head(call(badJSON)));
t('bad find', () => findSourceMap(badJSON));
const proto = write('proto.js', thrower('proto') + '//# sourceMappingURL=https://example.com/x.map');
print('proto stack', head(call(proto)));
t('proto find', () => findSourceMap(proto));
const missing = write('missing.js', thrower('missing') + '//# sourceMappingURL=nope.map');
print('missing stack', head(call(missing)));
t('missing find', () => findSourceMap(missing));
const plain = write('plain.js', thrower('plain') + '//# sourceMappingURL=data:text/plain,abc');
print('plain stack', head(call(plain)));
const raw = write('raw.js', thrower('raw') + `//# sourceMappingURL=data:application/json,${encodeURIComponent(JSON.stringify(map(['raw.ts'])))}`);
print('raw stack', head(call(raw)));
const two = write('two.js', `${thrower('two')}${inline(map(['first.ts']))}\n${inline(map(['second.ts']))}`);
print('two stack', head(call(two)));

try {
  eval(`(function g() {\n  throw new Error("ev");\n})();\n//# sourceURL=${path.join(dir, 'gen.js')}\n${inline(map(['gen.ts']))}`);
} catch (e) {
  print('eval stack', head(e));
}
t('eval find', () => findSourceMap(path.join(dir, 'gen.js'))?.payload.sources);

for (const v of [1, undefined, 'node:fs', 'relative.js', path.join(dir, 'none.js'), 'file:///nowhere.js', '\0']) {
  t(`find ${typeof v === 'string' ? clean(v) : v}`, () => findSourceMap(v));
}

t('toObject', () => {
  const o = internals.sourceMapCacheToObject();
  return [Object.getPrototypeOf(o), Object.keys(o).map(clean).sort(), o[pathToFileURL(a).href] &&
    Object.keys(o[pathToFileURL(a).href])];
});

class E extends Error {}
const ne = new E('custom');
print('custom', head(ne, 1));
try {
  fs.readFileSync(path.join(dir, 'absent'));
} catch (e) {
  print('node error', head(e, 1));
}
const err = new Error('plain');
err.name = 'Named';
print('named', head(err, 1));

t('set false', () => setSourceMapsSupport(false));
print('a stack off', head(call(a)));
t('support off', () => getSourceMapsSupport());
t('process', () => [process.sourceMapsEnabled, process.setSourceMapsEnabled(true), process.sourceMapsEnabled,
  getSourceMapsSupport(), process.setSourceMapsEnabled(false), process.sourceMapsEnabled]);
fs.rmSync(dir, { recursive: true });
