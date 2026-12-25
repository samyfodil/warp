// node's internal/modules/esm/load: the default load hook and its sync twin, what they read of the
// context and in what order, the ticks they take, and their errors in their frames, async ones too.
// Under node it runs with --expose-internals.
'use strict';
const fs = require('fs');
const path = require('path');
const util = require('util');
const { pathToFileURL } = require('url');
const load = globalThis.esmLoad ?? require('internal/modules/esm/load');
Error.stackTraceLimit = 50;
const dir = fs.realpathSync(TMP);
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('esm_load.js')) break;
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const clean = (s) => String(s).replaceAll(pathToFileURL(dir).href, 'file://TMP').replaceAll(JSON.stringify(dir).slice(1, -1), 'TMP').replaceAll(dir, 'TMP');
const describe = (e) => clean([e?.name, e?.code, JSON.stringify(e?.message),
  JSON.stringify(String(e?.stack).split('\n    at ')[0]), frames(e)].join(' | '));
const show = (v) => {
  if (v === null || typeof v !== 'object') return util.inspect(v);
  if (Buffer.isBuffer(v)) return `Buffer(${JSON.stringify(v.toString())})`;
  return `${Object.getPrototypeOf(v) === null ? 'null-proto ' : ''}{${Reflect.ownKeys(v).map((k) => `${String(k)}: ${show(v[k])}`).join(', ')}}`;
};
const fn = (f) => `${typeof f} ${JSON.stringify(f.name)} ${f.length} ${typeof f.prototype} ${util.types.isAsyncFunction(f)} ${util.inspect(f)}`;

// ticks is how many microtask turns p takes to settle, counted by a chain of awaits begun with it.
const ticks = async (p) => {
  let settled = false;
  p.then(() => { settled = true; }, () => { settled = true; });
  let n = 0;
  while (!settled && n < 50) {
    await null;
    n++;
  }
  return n;
};
const traced = (target, log) => new Proxy(target, {
  get(t, k, r) { log.push(`get ${String(k)}`); return Reflect.get(t, k, r); },
  has(t, k) { log.push(`has ${String(k)}`); return Reflect.has(t, k); },
  ownKeys(t) { log.push('ownKeys'); return Reflect.ownKeys(t); },
  getOwnPropertyDescriptor(t, k) { log.push(`gopd ${String(k)}`); return Reflect.getOwnPropertyDescriptor(t, k); },
});

const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name} ${w.code} ${w.message}`));

async function main() {
  print('keys', Object.keys(load).join());
  for (const k of Object.keys(load)) print(k, fn(load[k]));

  fs.writeFileSync(path.join(dir, 'a.mjs'), 'export default 1;\n');
  fs.writeFileSync(path.join(dir, 'b.cjs'), 'module.exports = 2;\n');
  fs.writeFileSync(path.join(dir, 'c.json'), '{"c":3}\n');
  const file = (n) => pathToFileURL(path.join(dir, n)).href;

  const cases = [
    ['node builtin', 'node:fs'],
    ['node format', 'node:fs', { format: 'module' }],
    ['data js', 'data:text/javascript,export default 1'],
    ['data json', 'data:application/json,{"a":1}', { importAttributes: { type: 'json' } }],
    ['data json bare', 'data:application/json,{"a":1}'],
    ['data base64', 'data:text/javascript;base64,ZXhwb3J0IGRlZmF1bHQgMg=='],
    ['data no mime', 'data:,x'],
    ['data wasm', 'data:application/wasm,abc'],
    ['data failure', 'data:'],
    ['data source given', 'data:text/javascript,x', { source: 'given' }],
    ['file mjs', file('a.mjs')],
    ['file cjs', file('b.cjs')],
    ['file json', file('c.json'), { importAttributes: { type: 'json' } }],
    ['file missing', file('missing.mjs')],
    ['file dir', file('')],
    ['file commonjs', file('missing.js'), { format: 'commonjs' }],
    ['file addon', file('missing.node'), { format: 'addon' }],
    ['file source given', file('missing.mjs'), { source: 'export {}' }],
    ['file format given', file('a.mjs'), { format: 'module' }],
    ['https', 'https://example.com/x.mjs'],
    ['ftp', 'ftp://example.com/x.mjs'],
    ['invalid url', 'not a url'],
    ['assertions', 'data:application/json,{"b":2}', { importAssertions: { type: 'json' } }],
    ['assertions and attributes', 'data:application/json,{"b":2}', { importAttributes: { type: 'json' }, importAssertions: {} }],
    ['bad attribute', 'data:text/javascript,1', { importAttributes: { type: 'json' } }],
    ['unknown attribute', 'node:fs', { importAttributes: { foo: 'bar' } }],
    ['null context', 'node:fs', null],
    ['string context', 'node:fs', 'str'],
    ['number url', 7],
  ];
  for (const [label, url, context] of cases) {
    const args = context === undefined ? [url] : [url, context];
    let p;
    try {
      p = load.defaultLoad(...args);
    } catch (e) {
      print('load threw', label, describe(e));
      continue;
    }
    const n = /^(file|https|ftp)/.test(String(url)) ? '-' : await ticks(p);
    try {
      print('load', label, n, p instanceof Promise, clean(show(await p)));
    } catch (e) {
      print('load rejected', label, n, describe(e));
    }
  }
  print('warnings', JSON.stringify(warnings));

  const log = [];
  for (const [label, run] of [
    ['data', () => load.defaultLoad('data:text/javascript,1', traced({ format: undefined, extra: 1 }, log))],
    ['assertions', () => load.defaultLoad('data:application/json,1', traced({ importAssertions: { type: 'json' } }, log))],
    ['attributes', () => load.defaultLoad('data:application/json,1', traced({ importAttributes: { type: 'json' } }, log))],
    ['node', () => load.defaultLoad('node:path', traced({}, log))],
    ['commonjs', () => load.defaultLoad('file:///x.js', traced({ format: 'commonjs' }, log))],
    ['sync', () => load.defaultLoadSync('data:text/javascript,1', traced({}, log))],
    ['sync node', () => load.defaultLoadSync('node:path', traced({ source: 's' }, log))],
  ]) {
    log.length = 0;
    try {
      print('traced', label, clean(show(await run())), '|', log.join(', '));
    } catch (e) {
      print('traced threw', label, describe(e), '|', log.join(', '));
    }
  }

  const syncCases = [
    ['node builtin', 'node:os'],
    ['data js', 'data:text/javascript,export default 1', {}],
    ['data default context', 'data:text/javascript,1'],
    ['data json', 'data:application/json,[1]', { importAttributes: { type: 'json' } }],
    ['data failure', 'data:', {}],
    ['file mjs', file('a.mjs'), {}],
    ['file missing', file('missing.mjs'), {}],
    ['file source given', file('missing.mjs'), { source: 'x' }],
    ['file format given', file('a.mjs'), { format: 'commonjs' }],
    ['https', 'https://example.com/x.mjs', {}],
    ['ftp', 'ftp://example.com/x.mjs', {}],
    ['frozen context', 'data:text/javascript,1', Object.freeze({})],
    ['invalid url', 'nope', {}],
  ];
  for (const [label, url, context] of syncCases) {
    const args = context === undefined ? [url] : [url, context];
    try {
      const r = load.defaultLoadSync(...args);
      print('loadSync', label, clean(show(r)), context ? clean(show(context)) : '');
    } catch (e) {
      print('loadSync threw', label, describe(e));
    }
  }

  for (const [label, url] of [
    ['file', new URL(file('a.mjs'))], ['data', new URL('data:text/plain,hi')], ['failure', new URL('data:')],
    ['other', new URL('https://example.com/')], ['missing', new URL(file('missing.mjs'))],
    ['plain object', { protocol: 'data:', href: 'data:,x' }], ['string', 'file:///x'],
  ]) {
    try {
      print('getSourceSync', label, clean(show(load.getSourceSync(url))));
    } catch (e) {
      print('getSourceSync threw', label, describe(e));
    }
  }

  for (const [url, format] of [
    ['data:text/x-thing,abc', undefined], ['data:application/x-a;base64,YQ==', null], ['file:///x.foo', ''],
    ['data:,x', 0], ['file:///y', false], [{ toString() { return 'data:a/b,c'; } }, undefined],
  ]) {
    try {
      load.throwUnknownModuleFormat(url, format);
      print('no throw');
    } catch (e) {
      print('unknown format', util.inspect(format), describe(e));
    }
  }
}
main().catch((e) => print('main', describe(e)));
