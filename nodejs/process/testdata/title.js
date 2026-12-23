'use strict';
// process.title: argv[0] at first, --title's from the start (on the command line and in
// NODE_OPTIONS), what an assignment makes it, a value's string (one whose string throws makes it
// ""), the system's name for the process after an assignment (/proc/self/comm, 15 bytes of it), and
// in a worker the process's title until the worker assigns its own. node's own --title leaves the
// process named MainThread, which is not printed.
const fs = require('fs');
const { spawnSync } = require('child_process');
const child = (args, env) => {
  const c = spawnSync(process.execPath, args, { encoding: 'utf8', env: { ...process.env, ...env } });
  print('child', JSON.stringify(args.filter((a) => a !== script)), 'status', c.status);
  for (const l of (c.stdout + c.stderr).trimEnd().split('\n')) if (l) print('  |', l.split(process.execPath).join('<exec>'));
};
const script = require('path').join(TMP, 'title.js');
fs.writeFileSync(script, `
const comm = () => require('fs').readFileSync('/proc/self/comm', 'utf8').trim();
console.log(process.title === process.argv0 ? 'argv0' : JSON.stringify(process.title));
if (process.argv[2] === 'set') {
  process.title = 'xy';
  console.log(process.title, comm());
  process.title = 'a title longer than the fifteen bytes of a name';
  console.log(process.title, comm());
  process.title = 42;
  console.log(typeof process.title, process.title);
  try { process.title = Symbol('s'); } catch (e) { console.log(e.constructor.name, e.message, JSON.stringify(process.title)); }
  const d = Object.getOwnPropertyDescriptor(process, 'title');
  console.log(Object.keys(d).join(), d.enumerable, d.configurable, d.writable);
}
`);
child([script]);
child([script, 'set']);
child(['--title=fromargs', script]);
child([script], { NODE_OPTIONS: '--title=fromenv' });
child(['--title=', script]);

// A worker reads the process's title, live, until it assigns its own, which the process keeps out of.
const { Worker } = require('worker_threads');
process.title = 'main';
const w = new Worker(`
const { parentPort } = require('worker_threads');
const d = Object.getOwnPropertyDescriptor(process, 'title');
parentPort.postMessage(['first', process.title, Object.keys(d).join(), d.enumerable, d.configurable]);
parentPort.once('message', () => {
  parentPort.postMessage(['after main set', process.title]);
  (() => { 'use strict'; process.title = 'own'; })();
  parentPort.postMessage(['own', process.title, Object.getOwnPropertyDescriptor(process, 'title').value]);
  process.exit();
});
`, { eval: true });
w.on('message', (m) => {
  print('worker', ...m);
  if (m[0] === 'first') {
    process.title = 'main again';
    w.postMessage('go');
  }
});
w.on('exit', () => print('main', process.title));
