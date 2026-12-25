'use strict';
// --trace-exit: as an environment ends by process.exit or a fatal exception, a warning naming the
// process (and a worker's thread) with the exit code, then the stack running then. A natural end,
// even with process.exitCode set, writes none. Each case runs as a child of this one.
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const run = (label, src, flags = []) => {
  const file = path.join(TMP, label + '.js');
  fs.writeFileSync(file, src);
  const c = spawnSync(process.execPath, ['--trace-exit', ...flags, file], { encoding: 'utf8' });
  print(label, 'status', c.status);
  print(c.stdout.trimEnd());
  for (const l of c.stderr.split(file).join('<file>').split(TMP).join('<TMP>').replace(/\(node:\d+/g, '(node:PID').split('\n')) print('  |', l);
};
run('exit', `function f() { process.exit(2); }
function g() { f(); }
g();`);
run('uncaught', `throw 1;`);
run('rejection', `Promise.reject(new Error('r'));`);
run('timer', `setTimeout(function t() { process.exit(); }, 1);`);
run('exit_code', `process.exitCode = 4;`);
run('natural', `console.log('done');`);
run('in_exit_listener', `process.on('exit', function onExit(c) { console.log('exit', c); process.exit(5); });
process.exit(2);`);
run('uncaught_exit_code', `process.exitCode = 9;
throw new Error('x');`);
run('worker', `const { Worker } = require('worker_threads');
new Worker('function w() { process.exit(3); } w();', { eval: true }).on('exit', (c) => console.log('worker exit', c));`);
run('limit', `function r(n) { if (n === 0) process.exit(1); r(n - 1); }
r(5);`, ['--stack-trace-limit=3']);
