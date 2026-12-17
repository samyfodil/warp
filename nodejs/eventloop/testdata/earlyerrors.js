// Early errors as node's V8 reports them: the message, and the arrow of the source line under the
// place V8 gives (redeclarations, strict mode, classes, regular expressions, break and continue,
// super and new.target, modules).
const vm = require('vm');
const binding = (name) => globalThis.bindings?.[name] ?? require('internal/test/binding').internalBinding(name);
const { arrow_message_private_symbol: arrow } = binding('util').privateSymbols;
const { ModuleWrap } = binding('module_wrap');

const show = (what, src, f) => {
  try {
    f();
    print(what, JSON.stringify(src), 'no throw');
  } catch (e) {
    print(what, JSON.stringify(src), '|', e.name, JSON.stringify(e.message), JSON.stringify(e[arrow]));
  }
};

for (const src of [
  'let a; let a;', 'let a;\nvar a;', 'const b = 1; function b() {}', '{ let c; { var c; } }',
  'switch (1) { case 1: let d; case 2: let d; }', 'try {} catch (e) { let e; }', 'try {} catch ([f, f]) {}',
  'for (let [g, g] of []);', 'class h {} class h {}', 'let i; class i {}', 'function j() { let k; var k; }',
  'let let = 1', 'const l;', 'for (const m in {}) { let n; let n; }', 'let o, o;',
  "'use strict'; with (a) {}", "'use strict'; if (1) function f() {}", "'use strict'; for (var a = 1 in b);",
  "'use strict'; delete x;", "function f(a = 1) { 'use strict'; }", "'use strict'; function f(a, a) {}",
  "'use strict'; var eval;", "'use strict'; eval = 1;", "'use strict'; arguments++;", "'use strict'; var yield;",
  "'use strict'; implements: ;", "'use strict'; 010", "'use strict'; '\\01'", "function f() { 'use strict'; var static; }",
  'class C { #a; #a; }', 'class C { #constructor() {} }', 'class C { static prototype() {} }',
  'class C { get constructor() {} }', 'class C { *constructor() {} }', 'class C { async constructor() {} }',
  'class C { static { arguments } }', 'class C { static { return } }', 'class C { #constructor; }',
  'class C { static prototype; }', 'class C { constructor; }', 'class C { x = arguments }', 'this.#x',
  'class C { m() { this.#y } }', 'if (1) async function f() {}', 'while (1) function* g() {}', 'if (1) class C {}',
  'if (1) let x = 1;', 'label: function* g() {}', '/a/x', '/a/gg', '/a/uv', '/(/', 'x = /(?<a>.)(?<a>.)/',
  '/[b-a]/', '/a{2,1}/', 'super.x', 'new.target', 'function f() { super(); }', 'break;', 'continue;',
  'foo: { continue foo; }', 'while (1) { break bar; }', 'while (1) { continue bar; }', 'x: x: ;',
  'return 1', 'await 1', 'function f() { yield 1 }', 'async function f() { await: ; }', 'new.t',
  '1 = 2', 'a++ = 1', '++a++', 'for (1 of []);', '[a] = 1, ({b} = 2), (c, d) = 3', '({a: 1} = 2)',
  '`${a`', 'a => { "use strict"; delete b }', '(a, a) => 1', 'async (a, a) => 1', '({ get a(b) {} })',
  '({ set a() {} })', 'import("a", "b", "c")', '0b12', '1_', '1__0', '08_1', '"\\u{110000}"', '"\\x0"',
  'a?.b = 1', 'new a?.b()', 'a?.`b`', 'let [a, ...b,] = c', 'function f(...a,) {}', '({...a,} = b)',
  '`\\x`', '`\\xg1`', '`\\u{`', '`\\u{12`', '`\\u{110000}`', '`\\01`', '`\\1`', '`\\8`', '`\\00`', '`a${1}\\x`',
  'x = `ab\\xz` + 1', '`\\u{g}`', '`\\x0`', 'tag`\\x`', '`a\nb\\u00`', "'use strict'; '\\8'", "'use strict'; '\\08'",
]) {
  show('script', src, () => new vm.Script(src, { filename: '/s/p.js' }));
}

for (const src of [
  'export const a = 1; export { a };', 'import a from "x"; let a;', 'import { a, a } from "x";', 'export { b };',
  'import { a as eval } from "x";', 'export { a as "\\uD800" }; const a = 1;', 'export default 1; export default 2;',
  'await: ;', 'let await;', 'new.target', 'export { x as default, y as default }; var x, y;',
  'import x, * as x from "y";', 'export * as a from "x"; export const a = 1;', 'arguments;', 'import { "a" } from "x";',
  'export { "a" };', 'with (a) {}', 'delete a;', 'yield: ;', '<!-- a', 'a\n--> b',
]) {
  show('module', src, () => new ModuleWrap('file:///z.mjs', undefined, src, 0, 0));
}
