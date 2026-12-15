'use strict';
// The objects behind each module's constants as node_constants.cc makes them: null prototypes,
// every constant read-only and not deletable, the os groups plain properties; and
// crypto.constants.defaultCipherList, the accessor loading crypto adds, which settles into a data
// property when read or written.
const os = require('os').constants;
const before = Object.keys(require('constants')).includes('defaultCipherList');
const crypto = require('crypto').constants;
print('defaultCipherList before crypto', before, 'after', 'defaultCipherList' in crypto);

function isConstructor(f) {
  try {
    Reflect.construct(String, [], f);
    return true;
  } catch {
    return false;
  }
}

function signature(o, k) {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const attrs = `${d.enumerable ? 'e' : '-'}${'value' in d ? (d.writable ? 'w' : '-') : ''}${d.configurable ? 'c' : '-'}`;
  return `${'value' in d ? typeof d.value : 'accessor'} ${attrs}`;
}

const groups = [['os', os], ['os.errno', os.errno], ['os.signals', os.signals], ['os.priority', os.priority],
  ['fs', require('fs').constants], ['crypto', crypto], ['zlib', require('zlib').constants]];
for (const [name, g] of groups) {
  const kinds = [...new Set(Reflect.ownKeys(g).map((k) => signature(g, k)))].sort();
  print(name, Object.getPrototypeOf(g) === null, Object.isFrozen(g), Object.isExtensible(g), kinds.join(', '));
}
for (const m of ['os', 'fs', 'crypto', 'zlib']) print(`${m}.constants`, signature(require(m), 'constants'));
print('os.dlopen', Object.getPrototypeOf(os.dlopen) === null, signature(os, 'dlopen'));

for (const f of [() => { os.signals.SIGINT = 9; }, () => { delete os.errno.EPERM; }, () => { os.zz = 1; delete os.zz; }]) {
  try {
    f();
    print('no throw');
  } catch (e) {
    print(e.name, e.message);
  }
}

const d = Object.getOwnPropertyDescriptor(crypto, 'defaultCipherList');
print('accessor', d.get.name, d.get.length, isConstructor(d.get), d.set.name, d.set.length, isConstructor(d.set),
  d.enumerable, d.configurable, Object.keys(crypto).at(-1));
const other = Object.defineProperty({}, 'defaultCipherList', d);
other.defaultCipherList = 'A:B';
print('set', signature(other, 'defaultCipherList'), other.defaultCipherList);
print('read', crypto.defaultCipherList === crypto.defaultCoreCipherList, signature(crypto, 'defaultCipherList'),
  Object.keys(crypto).at(-1));
crypto.defaultCipherList = 'C';
print('written', crypto.defaultCipherList, Object.keys(require('constants')).includes('defaultCipherList'));
