// node's internal/modules/esm/worker when a hook never settles: once the hooks thread has nothing left
// to run, its beforeExit answers each request still waiting with never-settle, and the main thread
// asking for it synchronously (import.meta.resolve) ends. It runs as the main module (gen.js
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
  if (spec === 'v:never') return new Promise(() => {});
  if (spec === 'v:later') return new Promise((r) => setTimeout(() => r({ url: 'v:later', shortCircuit: true }), 20));
  return next(spec, ctx);
}
export async function load(url, ctx, next) {
  if (url === 'v:later') return { format: 'module', source: 'export default "later"', shortCircuit: true };
  return next(url, ctx);
}
`);
fs.writeFileSync(path.join(dir, 'meta.mjs'), `
print('meta resolving');
print('meta', import.meta.resolve('v:never'));
`);

register('./hooks.mjs', pathToFileURL(path.join(dir, 'main.js')));
process.on('exit', (code) => print('exit', code));
import('v:never').then(() => print('never settled'), (e) => print('never rejected', e && e.code));
(async () => {
  print('later', (await import('v:later')).default);
  await import(pathToFileURL(path.join(dir, 'meta.mjs')));
  print('not reached');
})().catch((e) => print('caught', e && e.code, e && e.message));
