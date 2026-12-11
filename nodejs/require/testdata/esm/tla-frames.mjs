// The async frames of a trace taken under a module's top-level await end at the module's frame, as
// V8's do: the module's evaluation settles through the engine, not through a promise its importer
// (or node's loader) awaits.
import './tla/frames-static.mjs';

const here = (s) => s.split(import.meta.url).join('F').split(new URL('./tla/frames-dynamic.mjs', import.meta.url).href).join('D');
async function f() { await null; return new Error('x').stack; }
print(here(await f()));
async function g() { await null; throw new Error('y'); }
try { await g(); } catch (e) { print(here(e.stack)); }
const h = async () => { await null; return new Error('z').stack; };
print(here(await Promise.all([h()]).then((a) => a[0])));
print(here(await (async () => { await import('./tla/frames-dynamic.mjs'); return new Error('w').stack; })()));
await null;
print(here(new Error('top').stack));
