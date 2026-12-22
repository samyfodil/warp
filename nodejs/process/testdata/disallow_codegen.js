'use strict';
// --disallow-code-generation-from-strings: the main context and a worker's disallow eval and the
// Function constructors, of strings and of other values; a vm context goes by its own
// codeGeneration.strings, true by default. Each case runs as a child of this one.
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const run = (label, src, args = []) => {
  const file = path.join(TMP, label + '.js');
  fs.writeFileSync(file, src);
  const c = spawnSync(process.execPath, ['--disallow-code-generation-from-strings', ...args, file], { encoding: 'utf8' });
  print(label, 'status', c.status);
  for (const l of c.stdout.trimEnd().split('\n')) print('  >', l);
  for (const l of c.stderr.split(file).join('<file>').split(TMP).join('<TMP>').trimEnd().split('\n')) print('  |', l);
};
run('forms', `const vm = require('vm');
const t = (s, f) => { try { console.log(s, f()); } catch (e) { console.log(s, 'threw', e.name, e.message); } };
t('eval', () => eval('1'));
t('eval number', () => eval(2));
t('eval object', () => eval({}));
t('indirect eval', () => (0, eval)('3'));
t('Function', () => new Function('return 4')());
t('constructor', () => (function () {}).constructor('return 5')());
t('AsyncFunction', () => typeof Object.getPrototypeOf(async function () {}).constructor('return 6'));
t('GeneratorFunction', () => typeof Object.getPrototypeOf(function* () {}).constructor(''));
t('newctx', () => vm.runInNewContext('try { eval("7") } catch (e) { e.message }'));
t('newctx strings', () => vm.runInNewContext('try { eval("8") } catch (e) { e.message }', {}, { contextCodeGeneration: { strings: true } }));
t('newctx no strings', () => vm.runInNewContext('try { eval("9") } catch (e) { e.message }', {}, { contextCodeGeneration: { strings: false } }));
t('createContext', () => vm.runInContext('try { eval("10") } catch (e) { e.message }', vm.createContext({})));
t('createContext no strings', () => vm.runInContext('try { new Function("") } catch (e) { e.name }', vm.createContext({}, { codeGeneration: { strings: false } })));
t('thisctx', () => vm.runInThisContext('11'));
t('Script', () => new vm.Script('12').runInThisContext());
t('compileFunction', () => vm.compileFunction('return 13')());
t('WebAssembly', () => typeof WebAssembly.Module);
t('newctx eval number', () => vm.runInNewContext('eval(14)'));
`);
run('worker', `const { Worker } = require('worker_threads');
new Worker('try { eval("1"); console.log("worker ok") } catch (e) { console.log("worker", e.name, e.message) }', { eval: true });`);
run('uncaught', `function f() { return eval('1 + 1'); }
f();`);
run('enable_source_maps', `try { eval('1'); } catch (e) { console.log(e.name, e.message); }
console.log(require('vm').runInNewContext('eval("2")'));`, ['--enable-source-maps']);
