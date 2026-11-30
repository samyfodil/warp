// vm.compileFunction and vm.Script: a function compiled from a body and parameter names, its source
// text, where its frames and syntax errors point under a script origin's line and column offsets, and
// context extensions; a body cannot close the function early. (node 23.11 segfaults on a parameter
// that is not an identifier, so none is.)
const vm = require('vm');
const top = (e) => e.stack.split('\n').slice(0, 2).join(' | ');
const f = vm.compileFunction('return 1', ['a', 'b']);
print(JSON.stringify(f.toString()), JSON.stringify(f.name), f.length, f(1, 2));
const g = vm.compileFunction('\n  throw new Error("x")', [], { filename: 'f.js', lineOffset: 3, columnOffset: 5 });
try { g(); } catch (e) { print(top(e)); }
const h = vm.compileFunction('throw new Error("y")', [], { filename: 'h.js', lineOffset: 3, columnOffset: 5 });
try { h(); } catch (e) { print(top(e)); }
const k = vm.compileFunction('return x + typeof $ext0', [], { contextExtensions: [{ x: 41 }] });
print(k(), JSON.stringify(k.toString()));
const k2 = vm.compileFunction('return [x, y, typeof z]', [], { contextExtensions: [{ x: 1, y: 2 }, { y: 3 }] });
print(JSON.stringify(k2()));
for (const body of ['return (', '}, function() {', '}); (function () {', '\n\nlet let = 1']) {
  try { vm.compileFunction(body, []); print('compiled'); } catch (e) { print(e.name); }
}
print(vm.compileFunction('#!/usr/bin/env node\nreturn 5')());
const s = new vm.Script('\nnew Error("z").stack', { filename: 'sc.js', lineOffset: 2, columnOffset: 4 });
print(JSON.stringify(s.runInThisContext().split('\n').slice(0, 2)));
const s2 = new vm.Script('new Error("z").stack', { filename: 'sc2.js', lineOffset: 2, columnOffset: 4 });
print(JSON.stringify(s2.runInThisContext().split('\n').slice(0, 2)));
print(vm.compileFunction('"use strict"; return this', [])(), vm.compileFunction('return arguments.length', ['a'])(1, 2, 3));
print(vm.compileFunction('return new Error("q").stack.split("\\n")[1]', [], { filename: 'q.js' })());
const fn = vm.compileFunction('function inner() { return new Error("i").stack.split("\\n")[1] } return inner', [], { filename: 'i.js', lineOffset: 1, columnOffset: 2 });
print(fn()(), JSON.stringify(fn().toString()));
const cs = vm.compileFunction('return (() => { const o = {}; Error.captureStackTrace(o); return o.stack.split("\\n")[1]; })()', [], { filename: 'c.js' });
print(cs());
const ctx = vm.createContext({ v: 7 });
print(vm.compileFunction('return v * w', ['w'], { parsingContext: ctx })(6));
print(vm.runInNewContext('\n\nnew Error("n").stack.split("\\n")[1]', {}, { filename: 'n.js', lineOffset: 10 }));
