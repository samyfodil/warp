// node's lib/internal/modules/esm leaves: shared_constants, formats, assert, initialize_import_meta
// and get_format. Their exports, the values they give and the errors they throw, in node's frames,
// and what of a caller's code they run, in node's order. Under node it runs with --expose-internals;
// warp's test hands it the modules.
'use strict';
const fs = require('fs');
const path = require('path');
const { pathToFileURL } = require('url');
const load = (g, id) => globalThis[g] ?? require(id);
const shared = load('esmSharedConstants', 'internal/modules/esm/shared_constants');
const formats = load('esmFormats', 'internal/modules/esm/formats');
const assert = load('esmAssert', 'internal/modules/esm/assert');
const meta = load('esmInitializeImportMeta', 'internal/modules/esm/initialize_import_meta');
const getFormat = load('esmGetFormat', 'internal/modules/esm/get_format');
Error.stackTraceLimit = 50;
const tmp = (s) => String(s).split(TMP).join('$TMP').split(pathToFileURL(TMP).href).join('file://$TMP').replace(/\\/g, '/');
// The frames on top of e's stack up to the fixture's own: node's, and V8's builtins'.
const frames = (e, only) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (!l.includes('(node:') && !l.includes('(<anonymous>)')) {
      if (out.length) break;
      continue;
    }
    if (!only || l.includes(only)) out.push(l.slice(3));
  }
  return out.join(' | ');
};
const show = (v) => typeof v === 'string' ? JSON.stringify(tmp(v)) : typeof v === 'symbol' ? v.toString() : String(v);
const t = (label, f, only) => {
  try {
    print(label, 'ok', show(f()));
  } catch (e) {
    print(label, e === null ? 'null' : `${e.name} [${e.code}]: ${only ? '' : tmp(e.message)}`, '|', frames(e, only));
  }
};
const log = [];
const flush = (label) => { print(label, log.join(' ')); log.length = 0; };
const shape = (m) => Object.entries(m).map(([k, v]) => typeof v === 'function' ?
  `${k}:${v.name}/${v.length}${'prototype' in v ? ' p' : ''}` : `${k}:${typeof v}`).join(' ');
process.on('warning', (w) => print('warning', w.name, w.code, tmp(w.message)));

print('shared', shape(shared), JSON.stringify(shared));
print('formats', shape(formats));
const map = formats.extensionFormatMap;
print('map', Object.getPrototypeOf(map), JSON.stringify(Object.entries(map)), getFormat.extensionFormatMap === map);
print('get_format', shape(getFormat));
print('assert', shape(assert), assert.kImplicitTypeAttribute);
print('initialize_import_meta', shape(meta));

for (const mime of ['text/javascript', ' TEXT/JavaScript ', 'application/javascript;charset=utf-8',
  'application/javascript; Charset=UTF8 ', 'application/javascript ;charset=utf-8', 'text/javascript;charset=latin1',
  'text/javascript;', 'application/json', 'application/json ', 'APPLICATION/JSON', 'application/wasm',
  ' ﻿text/javascript 　', 'text/javaſcript', 'teKt/javascript', 'text/javascript\n;charset=utf8',
  '', null, undefined, 5, { toString() { log.push('toString'); return 'text/javascript'; } }]) {
  t(`mimeToFormat ${show(mime)}`, () => formats.mimeToFormat(mime));
}
flush('mime log');
t('mimeToFormat symbol', () => formats.mimeToFormat(Symbol('m')));
t('mimeToFormat throwing', () => formats.mimeToFormat({ toString() { throw new Error('mime'); } }));
for (const u of [undefined, 5, {}, new URL('file:///x')]) {
  t(`getFormatOfExtensionlessFile ${show(u)}`, () => formats.getFormatOfExtensionlessFile(u));
}

const va = assert.validateAttributes;
const attr = (label, ...a) => t(`validateAttributes ${label}`, () => va(...a));
attr('module default', 'u', 'module');
attr('module empty', 'u', 'module', {});
attr('module javascript', 'u', 'module', { type: 'javascript' });
attr('module json', 'u', 'module', { type: 'json' });
attr('module number', 'u', 'module', { type: 5 });
attr('module symbol', 'u', 'module', { type: Symbol('s') });
attr('module inherited', 'u', 'module', Object.create({ type: 'x' }));
attr('module undefined type', 'u', 'module', { type: undefined });
attr('json missing', 'file:///m.json', 'json');
attr('json json', 'u', 'json', { type: 'json' });
attr('json css', 'u', 'json', { type: 'css' });
attr('json javascript', 'u', 'json', { type: 'javascript' });
attr('json inherited', 'u', 'json', Object.create({ type: 'json' }));
attr('json inherited css', 'u', 'json', Object.create({ type: 'css' }));
attr('json symbol', 'u', 'json', { type: Symbol('s') });
attr('json other key', 'u', 'json', { a: 1 });
attr('json other key object', 'u', 'json', { a: {} });
attr('json other key symbol value', 'u', 'json', { a: Symbol('v') });
attr('json keys after type', 'u', 'json', { type: 'json', b: 'x' });
attr('wasm', 'u', 'wasm', {});
attr('builtin json', 'node:fs', 'builtin', { type: 'json' });
attr('commonjs', 'u', 'commonjs');
attr('other', 'u', 'other', { type: 'whatever' });
attr('undefined format', 'u', undefined, { type: 'json' });
attr('symbol format', 'u', Symbol('f'), { type: 'json' });
attr('__proto__ format', 'u', '__proto__', { type: 'json' });
attr('null', 'u', 'module', null);
attr('string', 'u', 'module', 'ab');
attr('number module', 'u', 'module', 5);
attr('number json', 'u', 'json', 5);
attr('object url', { toString() { return 'obj-url'; } }, 'json', { type: 'css' });
attr('number url', 7, 'json');
attr('format object', 'u', { toString() { log.push('format toString'); return 'json'; } }, { type: 'json' });
flush('format log');
{
  const target = { type: 'css' };
  const p = new Proxy(target, {
    ownKeys(t) { log.push('ownKeys'); return Reflect.ownKeys(t); },
    getOwnPropertyDescriptor(t, k) { log.push(`gopd ${String(k)}`); return Reflect.getOwnPropertyDescriptor(t, k); },
    get(t, k, r) { log.push(`get ${String(k)}`); return Reflect.get(t, k, r); },
    has(t, k) { log.push(`has ${String(k)}`); return Reflect.has(t, k); },
  });
  attr('proxy json', 'u', 'json', p);
  flush('proxy json log');
  attr('proxy module', 'u', 'module', p);
  flush('proxy module log');
  target.type = 'json';
  attr('proxy json ok', 'u', 'json', p);
  flush('proxy json ok log');
}
{
  let n = 0;
  attr('getter json', 'u', 'json', { get type() { log.push(`type ${++n}`); return n === 1 ? 'css' : 'json'; } });
  flush('getter json log');
  attr('getter module', 'u', 'module', { get type() { log.push('type'); return 'javascript'; } });
  flush('getter module log');
  attr('getter throws', 'u', 'json', { get type() { throw new TypeError('getter'); } });
  attr('key getter throws', 'u', 'json', { get a() { throw new TypeError('a getter'); } });
}

const init = meta.initializeImportMeta;
const metaOf = (label, m, ctx, loader) => t(`initializeImportMeta ${label}`, () => {
  const out = init(m, ctx, loader);
  return `${out === m} ${Object.keys(out).map((k) => `${k}=${typeof out[k] === 'function' ? 'fn' : tmp(out[k])}`).join(',')}`;
}, ctx && typeof ctx.url === 'string' && ctx.url.startsWith('file:') ? 'esm/' : undefined);
const fileURL = pathToFileURL(path.join(TMP, 'dir', 'm.mjs')).href;
metaOf('file', {}, { url: fileURL }, undefined);
metaOf('data', {}, { url: 'data:text/javascript,1' }, undefined);
metaOf('no resolve', {}, { url: 'data:x' }, { allowImportMetaResolve: false });
metaOf('resolve', {}, { url: 'data:x' }, { allowImportMetaResolve: 1 });
metaOf('number url', {}, { url: 5 }, null);
metaOf('object url', {}, { url: { toString() { log.push('url toString'); return 'file-ish'; } } }, null);
flush('object url log');
metaOf('symbol url', {}, { url: Symbol('u') }, null);
metaOf('undefined url', {}, {}, null);
metaOf('undefined context', {}, undefined, null);
metaOf('null meta', null, { url: 'data:x' }, null);
metaOf('encoded slash', {}, { url: 'file:///a%2fb' }, null);
metaOf('frozen meta', Object.freeze({}), { url: 'data:x' }, null);
{
  const m = {};
  for (const k of ['dirname', 'filename', 'resolve', 'url']) {
    Object.defineProperty(m, k, { set(v) { log.push(`set ${k}`); }, get() { return k; }, enumerable: true });
  }
  metaOf('setters', m, { get url() { log.push('get url'); return fileURL; } },
    { get allowImportMetaResolve() { log.push('get allow'); return true; } });
  flush('setters log');
}
{
  const calls = [];
  const loader = {
    allowImportMetaResolve: true,
    resolveSync(specifier, parentURL) {
      calls.push(`${show(specifier)} ${tmp(parentURL)} this=${this === loader}`);
      if (specifier === 'missing') throw Object.assign(new Error('missing'), { code: 'ERR_MODULE_NOT_FOUND', url: 'file:///found' });
      if (specifier === 'dir') throw Object.assign(new Error('dir'), { code: 'ERR_UNSUPPORTED_DIR_IMPORT', url: '' });
      if (specifier === 'other') throw Object.assign(new Error('other'), { code: 'ERR_OTHER', url: 'file:///other' });
      if (specifier === 'null') throw null;
      if (specifier === 'getter') return { get url() { calls.push('get url'); return 'got'; } };
      if (specifier === 'none') return undefined;
      return { url: `resolved:${specifier}` };
    },
  };
  const m = init({}, { url: fileURL }, loader);
  const resolve = m.resolve;
  print('resolve fn', resolve.name, resolve.length, 'prototype' in resolve, Object.getOwnPropertyNames(resolve).join(','),
    typeof resolve.prototype === 'object' && Object.getOwnPropertyNames(resolve.prototype).join(','));
  for (const s of ['a', 'missing', 'dir', 'other', 'null', 'getter', 'none']) {
    t(`resolve ${s}`, () => resolve(s, 'file:///parent'));
  }
  t('resolve no args', () => resolve());
  t('resolve this', () => resolve.call({}, 'a'));
  t('resolve new', () => new resolve('a'));
  print('resolve calls', calls.join(' ; '));
  const m2 = init({}, { url: 'data:x' }, { allowImportMetaResolve: true, resolveSync: 5 });
  t('resolve not a function', () => m2.resolve('a'));
  t('resolve null loader', () => init({}, { url: 'data:x' }, null).resolve('a'));
}

const ext = getFormat.extname;
for (const u of ['file:///a/b.js', 'file:///a/.js', 'file:///a/b', 'file:///a.b/c', 'file:///a/b.tar.gz', 'file:///a/b.',
  'file:///a/b.JS', 'node:fs', 'data:text/javascript,a.js']) {
  t(`extname ${u}`, () => ext(new URL(u)));
}
for (const p of ['x.js', '.js', 'a/.b', '/.b', 'a.b', '', 5, undefined]) {
  t(`extname pathname ${show(p)}`, () => ext({ pathname: p }));
}
t('extname null', () => ext(null));
t('extname getter', () => ext({ get pathname() { log.push('pathname'); return '/a.b'; } }));
flush('extname log');

const df = getFormat.defaultGetFormat;
const dfw = getFormat.defaultGetFormatWithoutErrors;
const mk = (rel, body) => {
  const f = path.join(TMP, rel);
  fs.mkdirSync(path.dirname(f), { recursive: true });
  if (body !== undefined) fs.writeFileSync(f, body);
  return pathToFileURL(f);
};
mk('typeless/package.json', '{"name":"typeless"}');
mk('esm/package.json', '{"type":"module"}');
mk('cjs/package.json', '{"type":"commonjs"}');
mk('odd/package.json', '{"type":"other"}');
mk('typeless/node_modules/dep/package.json', '{"name":"dep"}');
const fmt = (label, url, ctx, fn = df) => t(`${fn === df ? 'defaultGetFormat' : 'defaultGetFormatWithoutErrors'} ${label}`,
  () => fn(url, ctx));
for (const u of ['node:fs', 'node:nope', 'data:text/javascript,x', 'data:text/javascript;base64,eA==',
  'data:application/json,{}', 'data:application/json;base64,e30=', 'data:application/json;charset=utf-8,{}',
  'data:application/wasm,x', 'data:text/plain,x', 'data:,x', 'data:x', 'data:a/b;c', 'data:/b,x', 'data:a/,x',
  'data:a,b/c,', 'data:text/javascript ;base64,x', 'http://x/y.js', 'https://x/y.mjs', 'blob:x']) {
  fmt(u, new URL(u));
}
for (const rel of ['esm/a.js', 'cjs/a.js', 'odd/a.js', 'typeless/a.js', 'esm/a.mjs', 'cjs/a.mjs', 'esm/a.cjs', 'esm/a.json',
  'esm/a.ts', 'cjs/a.ts', 'odd/a.ts', 'esm/a.mts', 'esm/a.cts', 'esm/a', 'cjs/a', 'odd/a', 'typeless/a', 'esm/a.wasm',
  'esm/a.node', 'esm/a.txt', 'esm/a.']) {
  const url = mk(rel);
  fmt(rel, url);
  fmt(rel, url, undefined, dfw);
}
for (const [label, source] of [['esm', 'export const a = 1;'], ['cjs', 'module.exports = 1;'], ['empty', ''],
  ['buffer', Buffer.from('import "x";')], ['object', { toString() { log.push('source toString'); return 'export {}'; } }],
  ['ambiguous', 'const x = 1;'], ['await', 'await 1;'], ['import.meta', 'import.meta.url;'],
  ['require and import', 'const a = require("a"); import "b";']]) {
  fmt(`typeless/a.js ${label}`, mk('typeless/a.js'), { source });
  fmt(`typeless/a ${label}`, mk('typeless/a'), { source });
}
flush('source log');
fmt('typeless/b.js esm warns once', mk('typeless/b.js'), { source: 'export {}' });
fmt('node_modules esm', mk('typeless/node_modules/dep/a.js'), { source: 'export {}' });
fmt('esm/a.js context getter', mk('esm/a.js'), { get source() { log.push('get source'); return 'x'; } });
fmt('typeless/a.js context getter', mk('typeless/a.js'), { get source() { log.push('get source'); return 'export {}'; } });
flush('context log');
fmt('null context', mk('esm/a.js'), null);
fmt('number context', mk('typeless/a.js'), 5);
fmt('protocol getter', { get protocol() { log.push('protocol'); return 'node:'; } });
fmt('protocol object', { protocol: { toString() { log.push('protocol toString'); return 'node:'; } } });
flush('protocol log');
fmt('protocol __proto__', { protocol: '__proto__' });
fmt('protocol undefined', {});
fmt('null url', null);
fmt('file object', { protocol: 'file:', pathname: '/x/y.mjs' });
fmt('file object no ext', { protocol: 'file:', pathname: '/x/y.zz' });
fmt('file object throws', { protocol: 'file:', get pathname() { throw new RangeError('pathname'); } });
fmt('data object', { protocol: 'data:', pathname: 'application/json,1' });
fmt('data object number', { protocol: 'data:', pathname: 5 });
