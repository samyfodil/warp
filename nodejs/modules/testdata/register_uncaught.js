// node's internal/modules/esm/worker when a hook throws outside the hook's own promise while the main
// thread waits on it synchronously (import.meta.resolve): the hooks thread's errorHandler wakes the
// main thread and makes the exception the thread's uncaught one. It runs as the main module (gen.js
// --process).
'use strict';
const fs = require('fs');
const path = require('path');
const { register } = require('module');
const { pathToFileURL } = require('url');
const dir = fs.realpathSync(fs.mkdtempSync(path.join(require('os').tmpdir(), 'register-')));
process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));

fs.writeFileSync(path.join(dir, 'hooks.mjs'), `
export async function resolve(spec, ctx, next) {
  if (spec === 'v:info') {
    const p = process;
    return { url: 'v:info:' + [p.exit.name, p.exit.length, p.listenerCount('beforeExit'), p.listenerCount('uncaughtException')].join(','), shortCircuit: true };
  }
  if (spec === 'v:boom') return new Promise(() => { setTimeout(() => { throw new RangeError('boom'); }, 1); });
  return next(spec, ctx);
}
`);
fs.writeFileSync(path.join(dir, 'meta.mjs'), `
print('sync info', import.meta.resolve('v:info'));
print('boom', import.meta.resolve('v:boom'));
`);

register('./hooks.mjs', pathToFileURL(path.join(dir, 'main.js')));
process.on('exit', (code) => print('exit', code));
(async () => {
  try { await import('v:info'); } catch (e) { print('async info', e.code, e.message.replace(/\n.*/s, '')); }
  await import(pathToFileURL(path.join(dir, 'meta.mjs')));
  print('not reached');
})().catch((e) => print('caught', e && e.code, e && e.message));
