// node's internal/deps/cjs-module-lexer/lexer: the names a CommonJS module offers an ES module that
// imports it, and the errors of a source the lexer cannot read, with where it stopped and the frames
// of lexer.js. Under node it runs with --expose-internals.
'use strict';
const util = require('util');
const lexer = globalThis.cjsLexer ?? require('internal/deps/cjs-module-lexer/lexer');
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('cjs_lexer.js')) break;
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const describe = (e) => [e.name, JSON.stringify(e.message), e.code, e.loc, Object.keys(e).join(),
  JSON.stringify(String(e.stack).split('\n    at ')[0]), frames(e)].join(' | ');

print('keys', Object.keys(lexer).join());
for (const k of Object.keys(lexer)) {
  const f = lexer[k];
  print(k, typeof f, JSON.stringify(f.name), f.length, typeof f.prototype, util.inspect(f));
}
const p = lexer.init();
print('init', p === lexer.init(), p instanceof Promise, util.inspect(p), lexer.initSync());

let deepTemplate = 'x';
for (let i = 0; i < 1100; i++) deepTemplate = '`${' + deepTemplate + '}`';
for (const src of [
  '', 'exports.a = 1; exports["b"] = 2; module.exports.c = 3; exports.a = 4;',
  'module.exports = { a, b: c, "d": 1, ...require("./x"), e }', 'module.exports = require("./y")',
  'module.exports = require("./y"); module.exports = { f }',
  'Object.defineProperty(exports, "e", { enumerable: true, get: function () { return x.e; } })',
  'Object.defineProperty(exports, "g", { enumerable: true, get() { return 1 + 1; } })',
  'Object.defineProperty(exports, "__esModule", { value: true })', '__exportStar(require("./z"), exports)',
  'var _x = require("./w"); Object.keys(_x).forEach(function (k) { if (k === "default" || k === "__esModule") return; exports[k] = _x[k]; });',
  'exports.\\u0061b = 1; exports["\\ud800"] = 2; exports["\\u{1F600}"] = 3; exports.ünï = 4',
  'import("x"); exports.d = 1', '`a${b}c`; exports.t = 1', '/re[/]/.test(x); exports.r = 1',
  '#!/usr/bin/env node\nexports.s = 1', '#!', 'a = b / c / d; exports.div = 1',
  '('.repeat(1100) + ')'.repeat(1100) + '; exports.deep = 1', '{'.repeat(1100) + '}'.repeat(1100) + '; exports.braces = 1',
  deepTemplate + '; exports.tn = 1', 'if (a) {}\n/x/.test(y); exports.re2 = 1', 'class A {}\n/y/; exports.cls = 1',
  'for (;;) {} /z/; exports.loop = 1', 'x = y++ / 2; exports.inc = 1',
  'exports["\\01"] = 1; exports["\\8"] = 2; exports["\\u{D800}"] = 3; exports["a\\\u2028b"] = 4; exports["\\400"] = 5; exports["\\0"] = 6; exports["\\08"] = 7; exports["\\377"] = 8',
  'exports["\ud800"] = 1; exports["\ud83d\ude00"] = 2; exports.b\u00e9 = 3; module.exports = { "\udc00": 1, c }',
]) {
  const r = lexer.parse(src);
  print('parse', JSON.stringify(src.length > 80 ? src.slice(0, 40) + '...' + src.slice(-40) : src), JSON.stringify(r),
    Object.getPrototypeOf(r) === Object.prototype, Array.isArray(r.exports));
}

for (const [src, name] of [
  ['"abc'], ['"\ud800\n'], ['x = 1;\n  "abc\n'], ['x = "\u{1F600}\u{1F600}\nexports.y = 1'], ['\n'.repeat(3) + 'require("abc'],
  ['module.exports = require("abc'], ['module.exports = { "abc'], ['module.exports = { ...require("abc'],
  ['exports["abc'], ['Object.defineProperty(exports, "abc'],
  ["Object.defineProperty(exports, 'a', { enumerable: true, get: function () { return x['abc"],
  ['/abc'], ['/[abc'], ['x = /[abc\n]/'], ['`abc'], ['`${'], ['`${a}'], [')'], ['}'], ['{ `${ ) }'], ['{'], ['(('],
  ['import x from "y"'], ['import.meta'], ['export const a = 1'], ['export{a}'], ['if (a) { import x from "y" }'],
  ['"abc', 'file.js'], ['"abc', 7], ['"abc', null], ['"abc', Symbol('s')], ['"abc', { toString() { return 'obj'; } }],
  [undefined], [null], [123], [{}], [[]], [new String('exports.q = 1')], [new String('"q')],
]) {
  try {
    print('lex', util.inspect(src), String(name?.toString?.()), 'ok', JSON.stringify(lexer.parse(src, name)));
  } catch (e) {
    print('lex', util.inspect(src).slice(0, 60), String(name?.toString?.()), describe(e));
  }
}

const { parse } = lexer;
try {
  parse('require("');
} catch (e) {
  print('plain', describe(e));
}
try {
  parse.call(undefined, 'export x');
} catch (e) {
  print('call', describe(e));
}
const err = (() => { try { lexer.parse('import a from "b"'); } catch (e) { return e; } })();
print('esm own', JSON.stringify(Object.getOwnPropertyNames(err)), JSON.stringify(Object.getOwnPropertyDescriptor(err, 'code')),
  JSON.stringify(Object.getOwnPropertyDescriptor(err, 'message')), err instanceof Error, Object.getPrototypeOf(err) === Error.prototype);
const ref = (() => { try { lexer.parse('`'); } catch (e) { return e; } })();
print('ref', ref instanceof ReferenceError, JSON.stringify(Object.getOwnPropertyNames(ref)));
const saved = globalThis.Error;
globalThis.Error = function Fake(msg) { this.fake = msg; };
try {
  lexer.parse('"');
} catch (e) {
  print('patched Error', e instanceof saved, typeof e, JSON.stringify(Object.keys(e)), JSON.stringify(e.fake));
} finally {
  globalThis.Error = saved;
}
