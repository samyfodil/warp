// Compile errors as node reports them: V8's message, and the arrow of the source line under the
// failing token, put above the stack where node decorates it (vm.Script, vm.compileFunction, a
// CommonJS module), only attached where it does not (ModuleWrap), and none for eval and Function.
const vm = require('vm');
const fs = require('fs');
const path = require('path');
const { pathToFileURL } = require('url');
const binding = (name) => globalThis.bindings?.[name] ?? require('internal/test/binding').internalBinding(name);
const { arrow_message_private_symbol: arrow, decorated_private_symbol: decorated } = binding('util').privateSymbols;
const { ModuleWrap } = binding('module_wrap');

const clean = (s) => String(s).split(TMP).join('<tmp>').split(pathToFileURL(TMP).pathname).join('<tmp>');
const describe = (e) => {
  const lines = String(e.stack).split('\n');
  const at = lines.findIndex((l) => l.startsWith('    at '));
  const head = at < 0 ? lines : lines.slice(0, at);
  const frame = at < 0 ? '' : lines[at].includes('node:') ? lines[at].trim() : '<fixture>';
  return [e.name, JSON.stringify(e.message), JSON.stringify(clean(e[arrow])), e[decorated] === true,
    JSON.stringify(clean(head.join('\n'))), frame].join(' | ');
};
const show = (what, f) => {
  try {
    f();
    print(what, 'no throw');
  } catch (e) {
    print(what, '|', describe(e));
  }
};

for (const src of ['var a = 1;\n  (', 'a b', 'function () {}', 'function* () {}', '}', 'if (a) }',
  'x = ☃', 'x = 💩', 'x = #', 'x ☃ y', '1 +', 'var 1', 'a.b c', 'f(1 2)', '[1, 2', '({ a: 1 b })', 'x = `a', 'x = "a\n"', 'x\ty z',
  'new a?.b()', 'new a?.b', 'new a()?.b', 'new new a()?.b']) {
  show('script ' + JSON.stringify(src), () => new vm.Script(src, { filename: '/s/p.js' }));
}
show('script offsets', () => new vm.Script('a b', { filename: '/s/o.js', lineOffset: 3, columnOffset: 5 }));
show('script offsets line 2', () => new vm.Script('x;\n a b', { filename: '/s/o.js', lineOffset: 3, columnOffset: 5 }));
show('runInThisContext', () => vm.runInThisContext('a b', { filename: '/s/r.js' }));
show('compileFunction', () => vm.compileFunction('(', [], { filename: '/s/f.js' }));
show('compileFunction body', () => vm.compileFunction('return 1\n  x y', [], { filename: '/s/f.js' }));
show('compileFunction offsets', () => vm.compileFunction('a b', [], { filename: '/s/f.js', lineOffset: 2, columnOffset: 4 }));
show('eval', () => eval('a b'));
show('indirect eval', () => (0, eval)('('));
show('Function', () => new Function('a b'));
show('ModuleWrap', () => new ModuleWrap('file:///z.mjs', undefined, 'export const a = (', 0, 0));
show('ModuleWrap token', () => new ModuleWrap('file:///z.mjs', undefined, 'import x from\nexport y', 0, 0));
for (const src of ['import { "a" } from "x";', 'import { if } from "x";', 'import { let } from "x";', 'import { await } from "x";',
  'import { implements } from "x";', 'import { "a" as a, b, c as if2 } from "x";']) {
  show('ModuleWrap ' + JSON.stringify(src), () => new ModuleWrap('file:///z.mjs', undefined, src, 0, 0));
}

fs.writeFileSync(path.join(TMP, 'bad.js'), 'module.exports = {\n  a: 1\n  b: 2\n};\n');
show('require', () => require(path.join(TMP, 'bad.js')));
fs.writeFileSync(path.join(TMP, 'bad.mjs'), 'export const a = 1;\nexport const b = ;\n');
import(pathToFileURL(path.join(TMP, 'bad.mjs')).href).then(() => print('import no throw'), (e) => print('import |', describe(e)));
