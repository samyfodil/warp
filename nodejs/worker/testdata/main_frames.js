'use strict';
// internal/main/worker_thread's frames: the stacks a worker's code sees under the main's message
// handler when it runs an eval'd script, an eval'd module, a preload, a file and stdin's data, and
// under its _fatalException on an uncaught exception, with the error the parent gets; and the argv
// the main gives the worker's process.
const { Worker } = require('worker_threads');
const { once } = require('events');
const fs = require('fs');
const path = require('path');
const fr = `const fr = (s) => String(s).split('\\n').slice(1).map((l) => l.trim()).filter((l) => l.startsWith('at ') && !/(pre|file)\\.js:/.test(l)).join(' | ');`;
const pre = path.join(TMP, 'pre.js');
fs.writeFileSync(pre, `Error.stackTraceLimit = 50; ${fr} console.log('preload:', fr(new Error().stack));`);
const file = path.join(TMP, 'file.js');
fs.writeFileSync(file, `Error.stackTraceLimit = 50; ${fr} console.log('file:', fr(new Error().stack));`);
const cwdURL = require('url').pathToFileURL(process.cwd()).href;
const paths = (s) => String(s).split(TMP).join('<TMP>').split(cwdURL).join('<cwd>');
const run = async (label, src, opts) => {
  const w = new Worker(src, { ...opts, stdout: true });
  let out = '';
  w.stdout.setEncoding('utf8').on('data', (s) => { out += s; });
  w.on('error', (e) => print(label, 'error event:', e.message, '|', paths(String(e.stack).split('\n').slice(0, 5).join(' / '))));
  if (opts?.stdin) {
    await once(w, 'online');
    w.stdin.write('x');
  }
  const code = await new Promise((res) => w.on('exit', res));
  await new Promise((res) => setImmediate(res));
  for (const l of out.trimEnd().split('\n')) if (l) print(label, paths(l));
  print(label, 'exit', code);
};
(async () => {
  const throws = `Error.stackTraceLimit = 50; ${fr} process.on('exit', () => console.log('exit-handler:', fr(new Error().stack))); throw new Error('boom');`;
  await run('uncaught', throws, { eval: true });
  await run('module', throws, { eval: true, execArgv: ['--input-type=module'] });
  await run('preload', '0', { eval: true, execArgv: ['--require', pre] });
  await run('file', file, {});
  await run('stdin', `Error.stackTraceLimit = 50; ${fr} process.stdin.on('data', () => { console.log('data:', fr(new Error().stack)); process.exit(0); });`, { eval: true, stdin: true });
  await run('argv', `console.log(process.argv.slice(1).map(s => s.replace(/.*[\\\\/]/, '')).join(' '))`, { eval: true, argv: ['a', 'b'] });
  await run('displayErrors', `require('vm').runInThisContext('throw new Error("x")', { filename: 'f.js' })`, { eval: true });
  await run('thrown', 'throw new Error("boom")', { eval: true });
})();
