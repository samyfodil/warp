'use strict';
// The frame each read of an option runs in: every option is an enumerable getter that notes the
// frames under it (node's, down to the first of this file's), so a read in a spread, a for-in over
// env, a read of process.env, and a direct read each show where node's code made it.
const cp = require('child_process');

const fork = require.resolve('./fork_child.js');
const under = () => {
  const out = [];
  for (const l of new Error().stack.split('\n').slice(3).map((s) => s.trim())) {
    if (l.includes('reads.js')) break;
    out.push(l.slice(3));
    // What is under maybeClose depends on whether the exit or the last stdio stream came last.
    if (l.includes('maybeClose')) break;
  }
  return out.join(' < ');
};
const traced = (label, values) => {
  const o = {};
  for (const k of Object.keys(values)) {
    Object.defineProperty(o, k, {
      enumerable: true,
      get() {
        print(label, k, under());
        return values[k];
      },
    });
  }
  return o;
};
const env = (label) => traced(`${label} env`, { PATH: process.env.PATH, A: 'b' });

const spawnOpts = (label, extra) => traced(label, {
  cwd: undefined, detached: false, uid: undefined, gid: undefined, shell: false, argv0: 'true',
  windowsHide: false, windowsVerbatimArguments: false, env: env(label), stdio: 'pipe', timeout: 0,
  signal: undefined, killSignal: 'SIGTERM', serialization: 'json', ...extra,
});

const quiet = (c) => c && c.on && c.on('error', () => {});
quiet(cp.spawn('true', [], spawnOpts('spawn')));
cp.spawnSync('true', [], spawnOpts('spawnSync', { input: 'x', maxBuffer: 1024, encoding: 'utf8' }));
quiet(cp.execFile('true', [], traced('execFile', { argv0: 'true', encoding: 'utf8', timeout: 0, maxBuffer: 1024,
  killSignal: 'SIGTERM', cwd: undefined, env: env('execFile'), shell: false, windowsHide: false }), () => {}));
quiet(cp.exec('true', traced('exec', { shell: '/bin/sh', env: env('exec'), encoding: 'buffer' }), () => {}));
cp.execFileSync('true', [], traced('execFileSync', { argv0: 'true', stdio: 'pipe', env: env('execFileSync') }));
cp.execSync('true', traced('execSync', { stdio: 'pipe', env: env('execSync') }));
const c = cp.fork(fork, ['exit', '0'], traced('fork', { execPath: process.execPath, execArgv: [], silent: true,
  stdio: undefined, env: env('fork'), serialization: 'json' }));
const str = (label) => ({ toString() { print(label, under()); return 'x'; } });
const iterable = (label) => ({
  length: 0,
  [Symbol.iterator]() {
    print(label, 'iterator', under());
    return { next() { print(label, 'next', under()); return { done: true }; } };
  },
});
quiet(cp.spawn('true', [], { env: { A: str('env value') } }));
quiet(cp.spawn('true', [str('shell arg')], { shell: true }));
c.on('close', (code) => {
  print('fork closed', code);
  cp.fork(fork, ['exit', '0'], { execArgv: iterable('execArgv') }).on('close', () => {
    cp.execFile('false', [str('execFile arg')], (err) => print('execFile failed', err.cmd, err.code));
  });
});
