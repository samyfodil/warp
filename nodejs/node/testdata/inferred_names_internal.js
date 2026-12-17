// node compiles the builtin modules of its startup snapshot eagerly, so their unnamed functions show
// no inferred names: the loader's Module._extensions['.js'] = function () {} is "Object..js" in a
// trace, not "Module._extensions..js", and webidl's converters.object = (V, opts) => {} shows as its
// position alone. The others it compiles lazily, so theirs are named as in any script: the ES module
// loader's onImport.tracePromise(async () => {}, { __proto__: null, ... }) is
// "onImport.tracePromise.__proto__".
const names = new Error().stack.split('\n').slice(2, 5).map((l) => l.trim().slice(3).split(' (')[0]);
print(names.join('\n'));
const internal = (e) => e.stack.split('\n').map((l) => l.trim()).filter((l) => l.includes('node:internal/')).join('\n');
try {
  structuredClone(1, { transfer: [5] });
} catch (e) {
  print(internal(e));
}
import('data:text/javascript,throw new Error("x")').catch((e) => print(internal(e)));
