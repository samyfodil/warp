// internal/deps/amaro/dist/index: the exports' shapes, transformSync's results, and its errors with
// node's frames. Under node it runs with --expose-internals; warp's test hands it the module. The
// frames leave out wasm's (wasm://wasm/...), which warp's WebAssembly does not show.
const amaro = globalThis.amaro ?? require('internal/deps/amaro/dist/index');
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.startsWith('at wasm://')) continue;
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
    print(label, 'ok', JSON.stringify(f()));
  } catch (e) {
    print(label, e instanceof Error ? `${e.name}: ${e.message} | ${frames(e)}` : `threw ${JSON.stringify(e)}`);
  }
};

const d = Object.getOwnPropertyDescriptor(amaro, 'transformSync');
print('keys', Object.getOwnPropertyNames(amaro).join());
print('__esModule', JSON.stringify(Object.getOwnPropertyDescriptor(amaro, '__esModule')));
print('transformSync', typeof d.get, d.get.name, d.get.length, d.set, d.enumerable, d.configurable, amaro.transformSync === amaro.transformSync);
const fn = amaro.transformSync;
print('fn', fn.name, fn.length, typeof fn.prototype);

const ts = (src, opts) => () => amaro.transformSync(src, opts);
t('strip', ts('let x: number = 1;\ninterface A { b: string }'));
t('nullish', ts(null));
t('undefined', ts());
t('number', ts(12));
t('toString', ts({ toString() { return 'let y: string = ""'; } }));
t('symbol', ts(Symbol()));
t('unicode', ts('const a = "é😀"; type T = 1;'));
t('lone surrogate', ts('﻿let \uD800x: number = 1'));
t('enum', ts('enum A {}\n'));
t('invalid', ts('let x: = 1'));
t('eof', ts('xxx: '));
t('generic arrow', ts('let x = <T,>(a: T) => a;'));
t('namespace', ts('namespace N { export const x = 1 }'));
t('namespace transform', ts('namespace N { export const x = 1 }', { mode: 'transform' }));
t('module keyword', ts('module N { }', { mode: 'transform' }));
t('enum transform', ts('enum E { A, B = 5 }\nexport { E }', { mode: 'transform', sourceMap: true }));
t('sourceMap filename', ts('let x: number = 1', { mode: 'transform', sourceMap: true, filename: 'f.ts' }));
t('param property', ts('class A { constructor(public x: number) {} }'));
t('param property transform', ts('class A { constructor(public x: number) {} }', { mode: 'transform' }));
t('import type', ts('import type { A } from "a"; import { B } from "b"; let v: A = B;'));
t('decorator', ts('@dec class A {}'));
t('angle assertion', ts('let x = 1 as any satisfies unknown; let y = <any>x;'));
t('transform options', ts('let x: number = 1', { mode: 'transform', transform: { importNotUsedAsValues: 'remove', verbatimModuleSyntax: false } }));

for (const [label, mode] of [
  ['mode symbol', Symbol('q')], ['mode bare symbol', Symbol()], ['mode arrow', () => 1],
  ['mode function', function named() {}], ['mode array', [1, 'a', [2]]], ['mode object', { a: 1 }],
  ['mode error', new Error('boom')], ['mode date', new Date(0)], ['mode bigint', 10n], ['mode null', null],
  ['mode undefined', undefined], ['mode true', true], ['mode number', 5], ['mode bytes', new Uint8Array([115, 116])],
  ['mode buffer', new ArrayBuffer(2)], ['mode map', new Map()], ['mode nope', 'nope'], ['mode strip-only', 'strip-only'],
]) {
  t(label, ts('let x: number = 1', { mode }));
}
t('transform number', ts('let x: number = 1', { transform: 5, mode: 'transform' }));
t('transform array', ts('let x: number = 1', { transform: [], mode: 'transform' }));
t('filename bytes', ts('let x: number = 1', { filename: new Uint8Array([97]), mode: 'transform', sourceMap: true }));
t('sourceMap string', ts('let x: number = 1', { sourceMap: 'yes' }));
t('sourceMap number', ts('let x: number = 1', { mode: 'transform', sourceMap: 1 }));
t('getter throws', ts('let x: number = 1', { get mode() { throw new Error('getter'); } }));
t('inner getter throws', ts('let x: number = 1', { transform: { get verbatimModuleSyntax() { throw new Error('inner'); } }, mode: 'transform' }));
{
  const log = [];
  const opts = new Proxy({ mode: 'strip-only' }, {
    ownKeys(o) { log.push('ownKeys'); return Reflect.ownKeys(o); },
    get(o, k) { log.push(`get ${String(k)}`); return Reflect.get(o, k); },
    getOwnPropertyDescriptor(o, k) { log.push(`gopd ${String(k)}`); return Reflect.getOwnPropertyDescriptor(o, k); },
  });
  t('proxy options', ts('let x: number = 1', opts));
  print('proxy log', log.join());
}
{
  const log = [];
  t('reentrant', ts('let x: number = 1', {
    get mode() { log.push(amaro.transformSync('let y: string = ""').code); return 'strip-only'; },
  }));
  print('reentrant log', JSON.stringify(log));
}
t('after errors', ts('let z: boolean = true'));
