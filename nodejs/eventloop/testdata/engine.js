// The language of node's V8 (12.4): the newer features warp's engine has are not there, in syntax or
// builtins, and Intl.Locale's info is the getters V8 had before the functions.
const probes = {
  Temporal: () => typeof Temporal, toTemporalInstant: () => typeof Date.prototype.toTemporalInstant,
  ShadowRealm: () => typeof ShadowRealm, DisposableStack: () => typeof DisposableStack,
  AsyncDisposableStack: () => typeof AsyncDisposableStack, SuppressedError: () => typeof SuppressedError,
  iteratorDispose: () => typeof Iterator.prototype[Symbol.dispose],
  Float16Array: () => typeof Float16Array, f16round: () => typeof Math.f16round, getFloat16: () => typeof DataView.prototype.getFloat16,
  isError: () => typeof Error.isError, pause: () => typeof Atomics.pause, concat: () => typeof Iterator.concat,
  zip: () => typeof Iterator.zip, sumPrecise: () => typeof Math.sumPrecise, allKeyed: () => typeof Promise.allKeyed,
  escape: () => typeof RegExp.escape, fromBase64: () => typeof Uint8Array.fromBase64, toHex: () => typeof Uint8Array.prototype.toHex,
  transferToImmutable: () => typeof ArrayBuffer.prototype.transferToImmutable, getOrInsert: () => typeof Map.prototype.getOrInsert,
  getCalendars: () => typeof Intl.Locale.prototype.getCalendars, variants: () => 'variants' in Intl.Locale.prototype,
  disposeSymbol: () => typeof Symbol.dispose, asyncDisposeSymbol: () => typeof Symbol.asyncDispose,
};
for (const [k, f] of Object.entries(probes)) print(k, f());
const d = Object.getOwnPropertyDescriptor(Intl.Locale.prototype, 'calendars');
print(d.get.name, d.enumerable, d.configurable, JSON.stringify(new Intl.Locale('en-US').calendars), JSON.stringify(new Intl.Locale('en-US').hourCycles));
for (const src of ['{ using x = null; }', 'async () => { await using y = null; }', 'for (using z of []) {}']) {
  try { new Function(src); print('parsed', src); } catch (e) { print(e.name); }
}
const vm = require('vm');
print(vm.runInNewContext('typeof Temporal + typeof Float16Array + typeof Error.isError'));
var using = 3; print(using);
