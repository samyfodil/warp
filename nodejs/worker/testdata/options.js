'use strict';
// A worker's node options: execArgv and its env's NODE_OPTIONS parsed as node's Worker parses them
// (the per-isolate options only, V8's refused in an execArgv), the errors the constructor throws
// for them, and the options the worker sees.
const { Worker } = require('worker_threads');

const probe = `
const { getOptionValue } = require('internal/options');
const { parentPort } = require('worker_threads');
parentPort.postMessage([process.execArgv, ...NAMES.map((n) => getOptionValue(n)),
  process.noDeprecation, process.throwDeprecation]);
`;
const names = ['--conditions', '--warnings', '--deprecation', '--trace-warnings', '--pending-deprecation',
  '--preserve-symlinks', '--title', '--stack-trace-limit'];

function run(label, opts) {
  return new Promise((resolve) => {
    let w;
    try {
      w = new Worker(probe.replace('NAMES', JSON.stringify(names)), { eval: true, ...opts });
    } catch (e) {
      console.log(label, 'throws', e.code, e.message);
      return resolve();
    }
    w.on('message', (m) => console.log(label, JSON.stringify(m)));
    w.on('error', (e) => console.log(label, 'error', e.code, e.message));
    w.on('exit', resolve);
  });
}

(async () => {
  await run('1 execArgv', { execArgv: ['--expose-internals', '--conditions=dev', '--no-deprecation', 'x', '--y'] });
  await run('2 env NODE_OPTIONS', {
    execArgv: ['--expose-internals'], env: { NODE_OPTIONS: '--conditions=a --trace-warnings --stack-trace-limit=4' },
  });
  await run('3 env options', {
    execArgv: ['--expose-internals'], env: { NODE_PENDING_DEPRECATION: '1', NODE_PRESERVE_SYMLINKS: '1' },
  });
  await run('4 env without execArgv', { env: { NODE_OPTIONS: '--expose-internals --throw-deprecation' } });
  await run('5 per-process option', { execArgv: ['--expose-internals', '--title=t'] });
  await run('6 V8 option', { execArgv: ['--expose-internals', '--stack-trace-limit=3'] });
  await run('7 unknown option', { execArgv: ['--bogus', '--other'] });
  await run('8 missing value', { execArgv: ['--require'] });
  await run('9 bad NODE_OPTIONS', { execArgv: ['--expose-internals'], env: { NODE_OPTIONS: '--eval 1' } });
  await run('10 NODE_OPTIONS escape', { env: { NODE_OPTIONS: '"--title\\' } });
  await run('11 bad combination', { execArgv: ['--check', '--watch'] });
  await run('12 terminator', { execArgv: ['--expose-internals', '--', '--no-warnings'] });
})();
