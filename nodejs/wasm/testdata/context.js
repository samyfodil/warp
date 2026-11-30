// Each vm context has a WebAssembly of its own, made of its own builtins, as V8 gives every context
// one: its classes are not the main context's, and its modules instantiate and run.
const { format } = require('util');
const log = (...a) => print(format(...a));
const vm = require('vm');
const c = vm.createContext({});
const r = vm.runInContext('typeof WebAssembly + " " + (WebAssembly.Module.prototype.constructor === WebAssembly.Module) + " " + Object.prototype.toString.call(WebAssembly)', c);
log(r, vm.runInContext('WebAssembly', c) === WebAssembly, vm.runInContext('Object.getPrototypeOf(WebAssembly.CompileError) === Error', c));
const bytes = new Uint8Array([0,97,115,109,1,0,0,0,1,7,1,96,2,127,127,1,127,3,2,1,0,7,7,1,3,97,100,100,0,0,10,9,1,7,0,32,0,32,1,106,11]);
c.bytes = bytes;
log(vm.runInContext('new WebAssembly.Instance(new WebAssembly.Module(bytes)).exports.add(2, 3)', c));
vm.runInContext('WebAssembly.instantiate(bytes).then(r => r.instance.exports.add(4, 5))', c).then(v => log('async', v, v.constructor === Number));
log(vm.runInContext('new WebAssembly.Module(bytes) instanceof WebAssembly.Module', c), new (vm.runInContext('WebAssembly.Module', c))(bytes) instanceof WebAssembly.Module);
