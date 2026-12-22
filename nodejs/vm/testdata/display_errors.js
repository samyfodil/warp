'use strict';
// A script run with displayErrors (the default) decorates the stack of what it throws with the
// source line and a caret ("file:line", the line, "^", a blank line): an Error thrown at the top, with
// line and column offsets, from a function, a callback and an eval; one thrown twice or first run
// without displayErrors; one run in a new context. A non-error, a primitive, a timeout, an error
// caught inside, a run without displayErrors and a compiled function's throw are not decorated.
const vm = require('vm');
const top = (s) => String(s).split('\n').slice(0, 5).join(' / ').split(__filename).join('<file>');
const cases = [
  ['top', () => vm.runInThisContext('throw new Error("x")', { filename: 'f.js' })],
  ['nodisplay', () => vm.runInThisContext('throw new Error("x")', { filename: 'f.js', displayErrors: false })],
  ['offset', () => vm.runInThisContext('  throw new Error("o")', { filename: 'o.js', lineOffset: 3, columnOffset: 5 })],
  ['offset-line2', () => vm.runInThisContext('0;\n\tthrow new Error("o2")', { filename: 'o2.js', lineOffset: 3, columnOffset: 5 })],
  ['nested', () => vm.runInThisContext('function f() {\n  null.x;\n}\nf()', { filename: 'n.js' })],
  ['nonerror', () => vm.runInThisContext('throw {a: 1}', { filename: 'p.js' })],
  ['prim', () => vm.runInThisContext('throw 5', { filename: 'q.js' })],
  ['twice', () => {
    const s = new vm.Script('throw globalThis.e', { filename: 't.js' });
    globalThis.e = new Error('t');
    try { s.runInThisContext(); } catch {}
    s.runInThisContext();
  }],
  ['nodisplay-then-display', () => {
    globalThis.e2 = new Error('u');
    try { vm.runInThisContext('throw globalThis.e2', { filename: 'u1.js', displayErrors: false }); } catch {}
    vm.runInThisContext('throw globalThis.e2', { filename: 'u2.js' });
  }],
  ['caught-inside', () => vm.runInThisContext('try { throw new Error("c") } catch (e) { e.stack.split("\\n")[0] }', { filename: 'c.js' })],
  ['timeout', () => vm.runInThisContext('for(;;);', { filename: 'to.js', timeout: 20 })],
  ['ctx', () => vm.runInNewContext('throw new TypeError("x")', {}, { filename: 'x.js' })],
  ['script-ctx', () => new vm.Script('throw new Error("y")', { filename: 'g.js' }).runInNewContext({ Error })],
  ['fn', () => vm.compileFunction('throw new Error("cf")', [], { filename: 'cf.js' })()],
  ['from-callback', () => vm.runInThisContext('[1].map(() => { throw new RangeError("cb") })', { filename: 'cb.js' })],
  ['eval-inside', () => vm.runInThisContext('eval("throw new Error(\\"ev\\")")', { filename: 'ev.js' })],
];
for (const [k, f] of cases) {
  try {
    print(k, '->', f());
  } catch (e) {
    print(k, 'threw', top(e?.stack ?? e), e !== null && typeof e === 'object' ? JSON.stringify(Object.keys(e)) : '');
  }
}
