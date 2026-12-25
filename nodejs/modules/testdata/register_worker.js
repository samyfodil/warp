// node's internal/modules/esm/worker, the thread module.register's hooks run on: the answers it
// posts back (a hook's result, its error serialized, a primitive thrown as itself), the source buffers
// it transfers, the synchronous requests (import.meta.resolve), and a hook's process.exit. It runs as
// the main module (gen.js --process); a hook ending the process ends it.
'use strict';
const fs = require('fs');
const path = require('path');
const { register } = require('module');
const { pathToFileURL } = require('url');
const dir = fs.realpathSync(fs.mkdtempSync(path.join(require('os').tmpdir(), 'register-')));
process.on('exit', () => fs.rmSync(dir, { recursive: true, force: true }));
const base = pathToFileURL(dir).href;
const clean = (s) => String(s).split(base).join('file://TMP').split(dir).join('TMP');
// The hooks thread takes a request as its port's message event or by polling the port
// (checkForMessages), whichever comes first, so a stack is cut at handleMessage, named without its
// receiver.
const frames = (e) => {
  const out = [];
  for (const l of clean(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    out.push(l.replace(/^at (async )?MessagePort\.handleMessage/, 'at $1handleMessage'));
    if (/handleMessage \(/.test(l)) break;
  }
  return out.join(' | ');
};

fs.writeFileSync(path.join(dir, 'hooks.mjs'), `
let init;
export async function initialize(data) {
  if (data?.throwInit) throw new RangeError('initialize threw');
  init = data;
}
export async function resolve(spec, ctx, next) {
  switch (spec) {
    case 'v:init': case 'v:bytes': case 'v:view': case 'v:ab': case 'v:pooled': case 'v:shared':
      return { url: spec, shortCircuit: true };
    case 'v:throw': throw Object.assign(new TypeError('resolve threw'), { code: 'ERR_X', extra: { n: 1 } });
    case 'v:num': throw 42;
    case 'v:str': throw 'a string';
    case 'v:undef': throw undefined;
    case 'v:null': throw null;
    case 'v:sym': throw Symbol('s');
    case 'v:fn': throw function thrown() {};
    case 'v:obj': throw { a: 1, b: [2] };
    case 'v:bad': return { url: 7 };
    case 'v:exit': process.exit(7);
  }
  return next(spec, ctx);
}
export async function load(url, ctx, next) {
  const enc = (s) => new TextEncoder().encode(s);
  switch (url) {
    case 'v:init': return { format: 'module', source: 'export default ' + JSON.stringify(JSON.stringify(init)), shortCircuit: true };
    case 'v:bytes': return { format: 'module', source: enc('export default "bytes"'), shortCircuit: true };
    case 'v:view': return { format: 'module', source: new DataView(enc('export default "view"').buffer), shortCircuit: true };
    case 'v:ab': return { format: 'module', source: enc('export default "ab"').buffer, shortCircuit: true };
    case 'v:pooled': return { format: 'module', source: Buffer.from('export default "pooled"'), shortCircuit: true };
    case 'v:shared': {
      const b = enc('export default "shared"');
      const s = new Uint8Array(new SharedArrayBuffer(b.length));
      s.set(b);
      return { format: 'module', source: s, shortCircuit: true };
    }
  }
  return next(url, ctx);
}
`);
fs.writeFileSync(path.join(dir, 'meta.mjs'), `
export const resolved = import.meta.resolve('v:init');
let threw;
try { import.meta.resolve('v:throw'); } catch (e) { threw = e; }
export { threw };
`);

const show = (e) => {
  if (e === null || (typeof e !== 'object' && typeof e !== 'function')) return `${typeof e} ${String(e)}`;
  const own = Object.keys(e).map((k) => `${k}=${JSON.stringify(e[k])}`).join(',');
  return `${e.constructor && e.constructor.name} ${clean(e.message)} [${own}]`;
};

(async () => {
  try {
    register('./hooks.mjs', pathToFileURL(path.join(dir, 'main.js')), { data: { throwInit: true } });
  } catch (e) {
    print('register initialize threw', show(e));
    print('frames', frames(e));
  }
  print('register', register('./hooks.mjs', pathToFileURL(path.join(dir, 'main.js')), { data: { n: 1 } }));
  for (const spec of ['v:init', 'v:bytes', 'v:view', 'v:ab', 'v:pooled']) {
    print(spec, (await import(spec)).default);
  }
  for (const spec of ['v:shared', 'v:throw', 'v:num', 'v:str', 'v:undef', 'v:null', 'v:sym', 'v:fn', 'v:obj', 'v:bad', 'v:missing']) {
    try {
      await import(spec);
      print(spec, 'loaded');
    } catch (e) {
      print(spec, show(e));
      if (spec === 'v:throw') print('frames', frames(e));
    }
  }
  const meta = await import(pathToFileURL(path.join(dir, 'meta.mjs')));
  print('import.meta.resolve', meta.resolved, show(meta.threw));
  print('frames', frames(meta.threw));
  process.on('exit', (code) => print('exit', code));
  await import('v:exit');
  print('not reached');
})();
