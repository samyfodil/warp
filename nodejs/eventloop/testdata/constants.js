'use strict';
// constants: os dlopen, errno, priority and signal constants, then fs's and crypto's, merged in
// that order into one frozen object.
const c = require('constants');
print(c === require('node:constants'), Object.isFrozen(c), Object.getPrototypeOf(c) === Object.prototype);
const keys = Reflect.ownKeys(c);
print(keys.length);
for (const k of keys) {
  const d = Object.getOwnPropertyDescriptor(c, k);
  print(String(k), typeof d.value, d.value, d.enumerable, d.writable, d.configurable);
}
const os = require('os').constants, fs = require('fs').constants, crypto = require('crypto').constants;
for (const [name, g] of [['dlopen', os.dlopen], ['errno', os.errno], ['priority', os.priority], ['signals', os.signals], ['fs', fs], ['crypto', crypto]]) {
  print(name, Object.keys(g).every((k) => k in c));
}
for (const f of [() => { c.O_RDONLY = 9; }, () => { c.zz = 1; }, () => { delete c.SIGINT; }]) {
  try { f(); print('no throw'); } catch (e) { print(e.name, e.message); }
}
