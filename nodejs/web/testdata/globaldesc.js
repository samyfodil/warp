// The web interfaces and functions node exposes on globalThis with defineLazyProperties: each a lazy
// data property, computed on its first read, reflection on it included, and replaced by a write.
const shape = (d) => ('value' in d ? `data w=${d.writable} ${typeof d.value}` : `accessor get=${typeof d.get} set=${typeof d.set}`) + ` e=${d.enumerable} c=${d.configurable}`;
const keys = ['AbortController', 'AbortSignal', 'EventTarget', 'Event', 'CustomEvent', 'DOMException', 'TextEncoder',
  'TextDecoder', 'TextEncoderStream', 'TextDecoderStream', 'CompressionStream', 'DecompressionStream',
  'TransformStream', 'WritableStream', 'ReadableStream',
  'ByteLengthQueuingStrategy', 'CountQueuingStrategy', 'structuredClone', 'atob', 'btoa', 'BroadcastChannel',
  'MessageChannel', 'MessagePort', 'Blob', 'File', 'Performance', 'PerformanceObserver', 'FormData', 'Headers',
  'Request', 'Response', 'MessageEvent', 'Crypto', 'CryptoKey', 'SubtleCrypto', 'Navigator', 'performance', 'navigator'];
for (const k of keys) print(k, shape(Object.getOwnPropertyDescriptor(globalThis, k)));
print(Object.getOwnPropertyDescriptor(globalThis, 'Blob').value === Blob, globalThis.__lookupGetter__('Headers'));
globalThis.TextEncoder = 1;
print(TextEncoder, shape(Object.getOwnPropertyDescriptor(globalThis, 'TextEncoder')));
const child = Object.create(globalThis);
child.File = 2;
print(child.File, Object.getOwnPropertyDescriptor(child, 'File').enumerable, typeof File);
// The replaceable lazy attributes are accessors whose get and set are plain functions.
for (const k of ['performance', 'navigator']) {
  const d = Object.getOwnPropertyDescriptor(globalThis, k);
  print(k, d.get.name, d.get.length, d.set && d.set.name, d.set && d.set.length, 'prototype' in d.get,
    Object.getOwnPropertyNames(d.get).join(), Object.getOwnPropertyDescriptor(d.get, 'prototype').writable);
}
const perf = performance;
performance = 4;
print(performance, typeof perf.now());
// The order node defines them in.
const order = new Set(['TextEncoder', 'TextDecoder', 'TransformStream', 'WritableStream', 'ReadableStream',
  'CountQueuingStrategy', 'TextEncoderStream', 'TextDecoderStream', 'CompressionStream', 'DecompressionStream',
  'structuredClone', 'Blob', 'Navigator']);
print(Object.getOwnPropertyNames(globalThis).filter((k) => order.has(k)).join());
