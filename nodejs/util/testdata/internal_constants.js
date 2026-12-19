'use strict';
// internal/constants: its keys in order, their values and attributes, and EOL, which is the
// platform's.
const c = globalThis.internalConstants ?? require('internal/constants');
print('proto', Object.getPrototypeOf(c) === Object.prototype, Object.isExtensible(c));
for (const k of Reflect.ownKeys(c)) {
  const d = Object.getOwnPropertyDescriptor(c, k);
  print(k, k === 'EOL' ? d.value === (process.platform === 'win32' ? '\r\n' : '\n') : d.value,
    d.writable, d.enumerable, d.configurable);
}
