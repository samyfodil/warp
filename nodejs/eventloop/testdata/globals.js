// globalThis's node properties: process and Buffer as exposeGetterAndSetter makes them, crypto a
// getter alone, the rest data properties, each with node's attributes.
for (const k of ['Buffer', 'process', 'crypto', 'queueMicrotask', 'global', 'globalThis', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'setImmediate', 'clearImmediate', 'structuredClone', 'fetch', 'console', 'URL', 'URLSearchParams', 'WebAssembly', 'performance', 'navigator']) {
  const d = Object.getOwnPropertyDescriptor(globalThis, k);
  if (!d) { print(k, 'absent'); continue; }
  print(k, 'value' in d ? `data w=${d.writable} ${typeof d.value} ${d.value && d.value.name}` : `get=${d.get && d.get.name} set=${d.set && d.set.name}`, d.enumerable, d.configurable);
}
const pd = Object.getOwnPropertyDescriptor(globalThis, 'process');
globalThis.process = 1; print(typeof process, typeof pd.get.call(globalThis), pd.get.name, pd.set.name, pd.set.length, typeof pd.get.prototype);
try { "use strict"; globalThis.crypto = 1; print(typeof crypto); } catch (e) { print(e.name); }
