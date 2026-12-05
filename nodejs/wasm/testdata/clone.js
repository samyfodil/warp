// Clones of WebAssembly objects: a module clones to a new Module of the same code, once per message,
// and through a port; v8.serialize, which has no transfer delegate, writes a module as nothing;
// memories, instances, globals and tables cannot be cloned.
const v8 = require('v8');
const { format } = require('util');
const log = (...a) => print(format(...a));
const t = (n, f) => {
  try {
    log(n, f());
  } catch (e) {
    log(n, 'throws', e.name, e.code, e.message);
  }
};
const bytes = new Uint8Array([0,97,115,109,1,0,0,0, 1,5,1,96,0,1,127, 3,2,1,0, 7,5,1,1,102,0,0, 10,6,1,4,0,65,42,11]);
const m = new WebAssembly.Module(bytes);
t('clone', () => {
  const c = structuredClone(m);
  return [c !== m, c instanceof WebAssembly.Module, new WebAssembly.Instance(c).exports.f(), WebAssembly.Module.exports(c)];
});
t('twice', () => { const o = structuredClone({ a: m, b: [m] }); return [o.a === o.b[0], o.a !== m]; });
t('v8 module', () => v8.serialize(m));
t('v8 in array', () => v8.serialize([m, 1]));
t('v8 module rt', () => v8.deserialize(v8.serialize(m)));
t('v8 memory', () => v8.serialize(new WebAssembly.Memory({ initial: 1 })));
t('memory', () => structuredClone(new WebAssembly.Memory({ initial: 1 })));
t('memory in obj', () => structuredClone({ x: new WebAssembly.Memory({ initial: 1 }) }));
t('instance', () => structuredClone(new WebAssembly.Instance(m)));
t('exports', () => structuredClone(new WebAssembly.Instance(m).exports));
t('func', () => structuredClone(new WebAssembly.Instance(m).exports.f));
t('global', () => structuredClone(new WebAssembly.Global({ value: 'i32' }, 1)));
t('table', () => structuredClone(new WebAssembly.Table({ initial: 1, element: 'anyfunc' })));
t('transfer module', () => structuredClone(m, { transfer: [m] }));

const { port1, port2 } = new MessageChannel();
port2.once('message', (x) => {
  log('port', x instanceof WebAssembly.Module, x !== m, new WebAssembly.Instance(x).exports.f());
  port2.close();
});
port1.postMessage(m);
