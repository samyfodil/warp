'use strict';
// --jitless and the flags it implies: V8 warns as it turns --expose-wasm off, which leaves every
// context made from then on without WebAssembly; --lite-mode implies --jitless, and
// --correctness-fuzzer-suppressions keeps WebAssembly. A V8 that does not initialize prints no
// warning, and setFlagsFromString enforces no implication. Each case runs as a child of this one.
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const run = (label, src, args) => {
  const file = path.join(TMP, label + '.js');
  fs.writeFileSync(file, src);
  const c = spawnSync(process.execPath, [...args, file], { encoding: 'utf8' });
  print(label, args.join(' '), 'status', c.status);
  for (const l of c.stdout.trimEnd().split('\n')) print('  >', l);
  for (const l of c.stderr.split(file).join('<file>').split(TMP).join('<TMP>').trimEnd().split('\n')) print('  |', l);
};
const wasm = `const vm = require('vm');
console.log(typeof WebAssembly, vm.runInNewContext('typeof WebAssembly'), eval('1 + 1'), /a+b/.test('aab'));`;
run('wasm', wasm, ['--jitless']);
run('wasm', wasm, ['--jitless', '--expose-wasm']);
run('wasm', wasm, ['--jitless', '--no-expose-wasm']);
run('wasm', wasm, ['--jitless', '--correctness-fuzzer-suppressions']);
run('wasm', wasm, ['--lite-mode']);
run('wasm', wasm, ['--no-jitless']);
run('wasm', wasm, ['--no-expose-wasm']);
run('later', `const v8 = require('v8'), vm = require('vm');
v8.setFlagsFromString('--expose-wasm');
console.log(typeof WebAssembly, vm.runInNewContext('typeof WebAssembly'));
v8.setFlagsFromString('--no-expose-wasm');
console.log(vm.runInNewContext('typeof WebAssembly'));`, ['--jitless']);
run('later', `const v8 = require('v8'), vm = require('vm');
v8.setFlagsFromString('--jitless');
console.log(typeof WebAssembly, vm.runInNewContext('typeof WebAssembly'));`, []);
const worker = `const { Worker } = require('worker_threads');
try {
  new Worker('1', { eval: true, execArgv: ['--jitless'] });
} catch (e) { console.log(e.code, e.message); }
new Worker('console.log("worker", typeof WebAssembly)', { eval: true });`;
run('worker', worker, ['--jitless']);
run('worker', worker, []);
for (const args of [['--version'], ['--v8-options'], ['--bogus-option']]) {
  const c = spawnSync(process.execPath, ['--jitless', ...args], { encoding: 'utf8' });
  print('early', args[0], 'status', c.status, 'warned', c.stderr.includes('disabling flag'));
}
// V8's help once it initialized: the values the implications gave.
const flags = new Set(['--jitless', '--expose-wasm', '--regexp-interpret-all', '--sparkplug', '--turbofan', '--maglev',
  '--validate-asm', '--track-field-types', '--jitless-and-not-correctness-fuzzer-suppressions', '--optimize-for-size']);
for (const args of [['--jitless'], ['--lite-mode'], []]) {
  const file = path.join(TMP, 'help.js');
  fs.writeFileSync(file, `require('v8').setFlagsFromString('--help');`);
  const c = spawnSync(process.execPath, [...args, file], { encoding: 'utf8' });
  print('help', args.join(' '), 'status', c.status);
  const lines = c.stdout.split('\n');
  lines.forEach((l, i) => {
    const m = /^  (--[\w-]+) /.exec(l);
    if (m && flags.has(m[1])) print('  >', l.trim(), '|', lines[i + 1].trim());
  });
}
