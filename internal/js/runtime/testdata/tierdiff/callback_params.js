// A callback a builtin calls with more arguments than it declares, whose body has a try region and a
// call that compiles a new unit (new Function), run long enough to get second-tier code part-way
// through the builtin's loop: its parameter must keep its value on every call.
var sources = ["Array", "ArrayBuffer", "Object.getPrototypeOf([][Symbol.iterator]())", "", "BigInt", "Boolean", "DataView",
  "Date", "decodeURI", "decodeURIComponent", "encodeURI", "encodeURIComponent", "Error", "eval", "EvalError", "Float32Array",
  "Float64Array", "Function", "Object.getPrototypeOf(function* () {})", "Int8Array", "Int16Array", "Int32Array", "isFinite",
  "isNaN", "JSON", "Map", "Object.getPrototypeOf(new Map()[Symbol.iterator]())", "Math", "Number", "Object", "parseFloat",
  "parseInt", "Promise", "Proxy", "RangeError", "ReferenceError", "Reflect", "RegExp", "Set", "SharedArrayBuffer", "String",
  "Symbol", "SyntaxError", "TypeError", "Uint8Array", "Uint8ClampedArray", "Uint16Array", "Uint32Array", "URIError", "WeakMap",
  "WeakSet", "WeakRef", "FinalizationRegistry", "AggregateError", "Atomics", "Object.getPrototypeOf(async function () {})",
  "Object.getPrototypeOf(async function* () {})", "%NotAName%", "Iterator", "ShadowRealm", "Temporal", "globalThis",
  "AsyncDisposableStack", "DisposableStack", "SuppressedError", "Float16Array", "BigInt64Array", "BigUint64Array"];
var objs = [];
for (var r = 0; r < 2; r++) for (var i = 0; i < sources.length; i++) objs.push({ name: "%" + i + "%", source: sources[i] });
objs.forEach((wkio) => {
  var actual;

  try {
    actual = new Function("return " + wkio.source)();
  } catch (exception) {
    // Nothing to do here.
  }

  wkio.value = actual;
});
var n = 0;
while (n < objs.length && "value" in objs[n]) n++;
print("filled", n, objs.length, typeof objs[0].value, typeof objs[3].value, typeof objs[57].value);
