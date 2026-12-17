// Node's lib/internal/modules/run_main.js: Module.runMain (executeUserEntryPoint) running CommonJS
// and ES module entry points, with node's frames (the main module's through wrapModuleLoad, an ES
// module's under asyncRunEntryPointWithESMLoader's await), a missing entry, a bad one, and an ES
// module entry point that throws: an uncaught exception from a promise, to an 'uncaughtException'
// listener or the capture callback. It runs as the main module (gen.js --process).
const Module = require('module');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { pathToFileURL } = require('url');
Error.stackTraceLimit = 50;
const TMP = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'runm-')));
process.on('exit', () => fs.rmSync(TMP, { recursive: true, force: true }));
const forms = [[pathToFileURL(TMP).href, 'file://<tmp>'], [path.toNamespacedPath(TMP), '<tmp>'], [TMP, '<tmp>']];
const clean = (v) => {
  let s = String(v);
  for (const [from, to] of forms) s = s.split(from).join(to);
  return s.replace(/\\/g, '/');
};
const v8Name = (l) => l.replace(/^Function\.(?=\S+ (\[as \S+\] )?\(node:internal\/modules\/(cjs\/loader|run_main):)/, 'Module.');
// A stack's frames: node's as they are, a module's in TMP cleaned, the fixture's own as <fixture>.
globalThis.frames = (stack) => String(stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))
  .map((l) => l.slice(3))
  .map((l) => (l.includes('(node:') || l.startsWith('node:') ? v8Name(l) : l.includes(TMP) || l.includes(forms[0][0]) ? clean(l) : '<fixture>'))
  .join(' | ');
globalThis.clean = clean;
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, `${e.name} [${e.code}]: ${clean(e.message)}`, '|', frames(e.stack));
  }
};

fs.writeFileSync(path.join(TMP, 'package.json'), '{"name":"runm"}');
fs.writeFileSync(path.join(TMP, 'entry.js'),
  "print('cjs entry', require.main === module, process.mainModule === module, module.id, clean(module.filename), frames(new Error().stack));\n");
fs.writeFileSync(path.join(TMP, 'entry.mjs'),
  "print('esm entry', clean(import.meta.url), frames(new Error().stack));\nglobalThis.done();\n");
fs.mkdirSync(path.join(TMP, 'esm'));
fs.writeFileSync(path.join(TMP, 'esm', 'package.json'), '{"type":"module"}');
fs.writeFileSync(path.join(TMP, 'esm', 'entry.js'),
  "print('esm .js entry', clean(import.meta.url), typeof require);\nglobalThis.done();\n");
fs.writeFileSync(path.join(TMP, 'throws.mjs'), "throw new Error('esm boom');\n");
fs.writeFileSync(path.join(TMP, 'throws2.mjs'), "await null;\nthrow new TypeError('esm boom after await');\n");

print('runMain', Module.runMain.name, Module.runMain.length, Object.hasOwn(Module.runMain, 'prototype'));
print('main', frames(new Error().stack));
const main = process.mainModule;
t('runMain cjs', () => Module.runMain(path.join(TMP, 'entry')));
print('mainModule', process.mainModule !== main, process.mainModule.id, clean(process.mainModule.filename), process.mainModule.loaded);
t('runMain missing', () => Module.runMain(path.join(TMP, 'nope')));
t('runMain number', () => Module.runMain(5));
t('runMain dir', () => Module.runMain(TMP));
t('runMain()', () => Module.runMain());

// Each ES module entry point settles before the next runs: it calls done, or the handler of its
// error does.
const step = (file) => new Promise((resolve) => {
  globalThis.done = resolve;
  print('runMain esm', Module.runMain(file));
});
(async () => {
  await step(path.join(TMP, 'entry.mjs'));
  await step(path.join(TMP, 'esm', 'entry.js'));
  const onUncaught = (e, origin) => {
    print('uncaught', origin, `${e.name}: ${e.message}`, '|', frames(e.stack));
    globalThis.done();
  };
  process.on('uncaughtException', onUncaught);
  await step(path.join(TMP, 'throws.mjs'));
  process.removeListener('uncaughtException', onUncaught);
  process.setUncaughtExceptionCaptureCallback((e) => {
    print('captured', `${e.name}: ${e.message}`, '|', frames(e.stack));
    globalThis.done();
  });
  await step(path.join(TMP, 'throws2.mjs'));
  process.setUncaughtExceptionCaptureCallback(null);
  print('end', process.mainModule.id);
})();
