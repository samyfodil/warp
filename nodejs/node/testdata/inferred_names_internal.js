// node compiles its own modules eagerly, so their unnamed functions show no inferred names: the
// loader's Module._extensions['.js'] = function () {} is "Object..js" in a trace, not
// "Module._extensions..js".
const names = new Error().stack.split('\n').slice(2, 5).map((l) => l.trim().slice(3).split(' (')[0]);
console.log(names.join('\n'));
