// A vm context's codeGeneration options: wasm false refuses WebAssembly compilation with V8's
// CompileError, strings false refuses eval and the Function constructor with V8's EvalError.
const { format } = require('util');
const log = (...a) => print(format(...a));
const vm = require('vm');
const c = vm.createContext({}, { codeGeneration: { wasm: false } });
c.bytes = new Uint8Array([0,97,115,109,1,0,0,0]);
for (const src of ['new WebAssembly.Module(bytes)', 'WebAssembly.validate(bytes)', 'typeof WebAssembly.Instance']) {
  try { log(src, vm.runInContext(src, c)); } catch (e) { log(src, e.constructor.name, e.message); }
}
vm.runInContext('WebAssembly.compile(bytes)', c).then((m) => log('compiled', m), (e) => log('compile', e.constructor.name, e.message));
vm.runInContext('WebAssembly.instantiate(bytes)', c).then((m) => log('inst', m), (e) => log('instantiate', e.constructor.name, e.message));
const s = vm.createContext({}, { codeGeneration: { strings: false } });
try { vm.runInContext('eval("1")', s); } catch (e) { log(e.constructor.name, e.message); }
try { vm.runInContext('new Function("return 1")', s); } catch (e) { log(e.constructor.name, e.message); }
