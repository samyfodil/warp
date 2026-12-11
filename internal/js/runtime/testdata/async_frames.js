const out = [];
const lines = (e) => e.stack.split('\n').slice(1).map(l => l.trim()).filter(l => !l.includes('node:')).map(l => l.replace(/[^ (]*:(\d+):(\d+)/, ':$1:$2'));
const show = (label, e) => out.push(label + ':', ...lines(e));
const tick = async () => { for (let i = 0; i < 3; i++) await null; };

async function c() { await null; throw new Error('x'); }
async function b() { await c(); }
async function a() { await b(); }
async function syncC() { throw new Error('x'); }
async function syncB() { await syncC(); }
async function slow(i) { await tick(); if (i === 1) throw new Error('x'); return i; }
async function all() { await Promise.all([slow(0), slow(1)]); }
async function allSettled() { const r = await Promise.allSettled([slow(1)]); throw r[0].reason; }
async function any() { await Promise.any([slow(1)]); }
async function race() { await Promise.race([c(), tick()]); }
async function inAll() { await Promise.all([1, (async () => { await c(); })()]); }
async function thenHandler() { await Promise.resolve().then(() => { throw new Error('x'); }); }
async function thenable() { await { then(r, j) { c().then(r, j); } }; }
function syncThen() { return Promise.resolve().then(() => c()); }
async function viaSyncThen() { await syncThen(); }
async function caught() { try { await c(); } catch (e) { await null; throw e; } }
async function rethrowNew() { try { await c(); } catch { throw new Error('y'); } }
async function created() { await null; return new Error('x'); }
class K { async m() { await c(); } static async s() { await c(); } }
class D extends K { async m() { await super.m(); } }
const o = { async m() { await c(); }, f: async () => { await c(); } };
const arrow = async () => { await c(); };
async function* g() { await c(); yield 1; }
async function forAwait() { for await (const v of g()) {} }
async function* g2() { await null; throw new Error('x'); }
async function genNext() { await g2().next(); }
async function deep(n) { if (n === 0) { await null; throw new Error('x'); } await deep(n - 1); }
async function captured() { await null; const t = {}; Error.captureStackTrace(t, capB); return t; }
async function capB() { return await captured(); }
async function capturedSkip() { const t = await capB(); return t; }
async function sites() {
  await null;
  const prev = Error.prepareStackTrace;
  Error.prepareStackTrace = (e, cs) => cs.map(s => [s.isAsync(), s.isPromiseAll(), s.getPromiseIndex(), s.getFunctionName(), s.getLineNumber()].join(',')).join(' ');
  try { return new Error('x').stack; } finally { Error.prepareStackTrace = prev; }
}
async function sitesAll() { return (await Promise.all([sites()]))[0]; }

async function main() {
  for (const [label, f] of [['chain', a], ['sync-throw', syncB], ['all', all], ['allSettled', allSettled], ['any', any],
    ['race', race], ['inAll', inAll], ['then', thenHandler], ['thenable', thenable], ['syncThen', viaSyncThen],
    ['caught', caught], ['rethrowNew', rethrowNew], ['method', () => new K().m()], ['static', () => K.s()],
    ['super', () => new D().m()], ['obj', () => o.m()], ['objArrow', () => o.f()], ['arrow', arrow],
    ['anon', () => (async () => { await c(); })()], ['forAwait', forAwait], ['genNext', genNext], ['deep', () => deep(12)]]) {
    try { await f(); out.push(label + ': none'); } catch (e) { show(label, e.errors ? e.errors[0] : e); }
  }
  show('created', await created());
  out.push('captured:', ...lines(await capturedSkip()));
  out.push('sites: ' + await sitesAll());
}
main().then(() => { if (typeof process === 'object') console.log(out.join('\n')); });
