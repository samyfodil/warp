// internal/modules/typescript, node's lib/internal/modules/typescript.js: what a build without amaro
// (warp's) shares with node's: the exports, the validation stripTypeScriptTypes and
// stripTypeScriptModuleTypes do before the parser loads, in node's frames, and their warnings.
// Under node it runs with --expose-internals; warp's test hands it the module.
const ts = globalThis.modulesTypescript ?? require('internal/modules/typescript');
Error.stackTraceLimit = 50;
// The node: frames on top of e's stack, up to the fixture's own.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (!l.includes('(node:')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const t = (label, f) => {
  try {
    print(label, 'ok', String(f()));
  } catch (e) {
    print(label, `${e.name} [${e.code}]: ${e.message}`, '|', frames(e));
  }
};
process.on('warning', (w) => print('warning', w.name, w.message));

print('exports', Object.keys(ts).join(','));
print('shapes', Object.values(ts).map((f) => `${f.name}/${f.length}${'prototype' in f ? ' prototype' : ''}`).join(' '));

const strip = ts.stripTypeScriptTypes;
t('code number', () => strip(5));
t('code object', () => strip({ toString() { return 'x'; } }));
t('options number', () => strip('x', 5));
t('options null', () => strip('x', null));
t('options array', () => strip('x', []));
t('options function', () => strip('x', () => {}));
t('mode bad', () => strip('x', { mode: 'bad' }));
t('mode number', () => strip('x', { mode: 5 }));
t('mode inherited', () => strip('x', Object.create({ mode: 'nope' })));
t('sourceMap number', () => strip('x', { sourceMap: 5 }));
t('sourceUrl number', () => strip('x', { sourceUrl: 5 }));
t('strip sourceMap', () => strip('x', { sourceMap: true }));
t('strip sourceMap mode', () => strip('x', { mode: 'strip', sourceMap: true }));
t('transform sourceUrl', () => strip('x', { mode: 'transform', sourceUrl: 7 }));
{
  const log = [];
  t('getter order', () => strip('x', {
    get mode() { log.push('mode'); return 'bad'; },
    get sourceUrl() { log.push('sourceUrl'); return ''; },
    get sourceMap() { log.push('sourceMap'); return false; },
  }));
  print('getter order', log.join(','));
}
t('getter throws', () => strip('x', { get sourceUrl() { throw new Error('g'); } }));

const mod = ts.stripTypeScriptModuleTypes;
t('module source number', () => mod(5, 'a.ts', false));
t('module node_modules', () => mod('x', `${process.platform === 'win32' ? 'C:\\a\\node_modules\\b.ts' : '/a/node_modules/b.ts'}`, false));
t('module node_modules warn', () => mod('x', `${process.platform === 'win32' ? 'C:\\a\\node_modules\\c.ts' : '/a/node_modules/c.ts'}`));
