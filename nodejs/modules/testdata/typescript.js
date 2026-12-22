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

// What amaro's parser makes of code: stripped, transformed (with a source map, or a source URL), and
// its UnsupportedSyntax and InvalidSyntax errors.
const json = (f) => () => JSON.stringify(f());
t('parse strip', json(() => strip('let a: number = 1;\ninterface I { x: string }\nconst f = <T,>(v: T): T => v;')));
t('parse strip unicode', json(() => strip('const s: string = "é😀\\u{1F600}"; type T = 1;')));
t('parse strip enum', () => strip('enum E { A }'));
t('parse strip namespace', () => strip('namespace N { export const x = 1 }'));
t('parse strip param property', () => strip('class A { constructor(public x: number) {} }'));
t('parse strip angle assertion', () => strip('let y = <any>x;'));
t('parse invalid', () => strip('let x: = 1'));
t('parse invalid eof', () => strip('let x = ('));
t('parse transform', json(() => strip('enum E { A, B = 5 }\nexport { E }', { mode: 'transform' })));
t('parse transform class', json(() => strip('class A { constructor(public x: number) {} }', { mode: 'transform' })));
t('parse transform module', () => strip('module N { }', { mode: 'transform' }));
t('parse transform sourceMap', json(() => strip('let a: number = 1;\nenum E { A }', { mode: 'transform', sourceMap: true })));
t('parse transform sourceUrl', json(() => strip('let a: number = 1;', { mode: 'transform', sourceUrl: 'file:///a.ts' })));
t('parse many', () => {
  let n = 0;
  for (let i = 0; i < 200; i++) n += strip(`let v${i}: number = ${i};`).length;
  return n;
});
t('module strip', json(() => mod('import type { A } from "a";\nexport const b: A = 1;', 'a.ts', false)));
t('module export enum', () => mod('export enum E { A }', 'b.ts', false));
t('module unsupported', () => mod('enum E { A }', 'c.ts', false));
t('module invalid', () => mod('let x: = 1', 'd.ts', false));
