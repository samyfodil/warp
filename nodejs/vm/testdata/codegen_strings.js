'use strict';
// Code generation from strings per context (node's ModifyCodeGenerationFromStrings): a context made
// with codeGeneration.strings false refuses eval of any value and Function with its own EvalError;
// every other context allows them, eval of a value that is no string returning it. The same while
// source maps are on (when node asks its callback for every context, which hands each source to the
// source map cache), for contexts made before, while and after they are on.
const vm = require('vm');

const probes = {
  'eval string': 'eval("1 + 1")',
  'eval object': 'typeof eval({ a: 1 })',
  'eval number': 'eval(5)',
  'indirect eval': '(0, eval)("2")',
  'Function': 'Function("return 3")()',
  'new Function': 'new Function("a", "return a")(4)',
  'eval sourceURL': 'eval("6\\n//# sourceURL=gen-x.js")',
};

const run = (label, ctx) => {
  for (const [name, src] of Object.entries(probes)) {
    let r;
    try {
      r = `ok ${String(ctx ? vm.runInContext(src, ctx) : (0, eval)(src))}`;
    } catch (e) {
      const own = ctx ? e instanceof vm.runInContext('EvalError', ctx) : e instanceof EvalError;
      r = `${e.name} ${e.message} own=${own}`;
    }
    print(label, name, r);
  }
};

const make = () => ({
  allow: vm.createContext({}),
  deny: vm.createContext({}, { codeGeneration: { strings: false } }),
  wasmOff: vm.createContext({}, { codeGeneration: { strings: true, wasm: false } }),
});

const before = make();
run('off main', null);
run('off allow', before.allow);
run('off deny', before.deny);
run('off wasmOff', before.wasmOff);

process.setSourceMapsEnabled(true);
const during = make();
run('on main', null);
run('on old allow', before.allow);
run('on old deny', before.deny);
run('on new allow', during.allow);
run('on new deny', during.deny);
run('on new wasmOff', during.wasmOff);
print('on find gen', typeof require('module').findSourceMap('gen-x.js'));
print('newContext deny', (() => {
  try {
    return vm.runInNewContext('eval("1")', {}, { contextCodeGeneration: { strings: false } });
  } catch (e) {
    return `${e.name} ${e.message}`;
  }
})());

process.setSourceMapsEnabled(false);
const after = make();
run('off again main', null);
run('off again old allow', during.allow);
run('off again old deny', during.deny);
run('off again new allow', after.allow);
run('off again new deny', after.deny);
