'use strict';
// --trace-promises: each promise made, numbered from 0 as made, and each one resolved, with the
// promise it derives from and the stack then. Each case runs as a child of this one.
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const run = (label, src) => {
  const file = path.join(TMP, label + '.js');
  fs.writeFileSync(file, src);
  const c = spawnSync(process.execPath, ['--trace-promises', file], { encoding: 'utf8' });
  print(label, 'status', c.status);
  print(c.stdout.trimEnd());
  for (const l of c.stderr.split(file).join('<file>').split(TMP).join('<TMP>').split('\n')) print('  |', l);
};
run('resolve_then', `function f() { return Promise.resolve(1); }
f().then(function g(v) { return v; });`);
run('new', `new Promise(function ex(res) { res(2); });`);
run('reject_catch', `Promise.reject(new Error('x')).catch(function c() {});`);
run('await', `async function a() { await null; return 1; }
a();`);
run('all', `Promise.all([1, Promise.resolve(2)]);`);
run('chain', `Promise.resolve().then(() => 1).then(() => 2);`);
run('timer', `setTimeout(function t() { Promise.resolve(); }, 1);`);
