// path's shape (keys, names, lengths, attributes), code-unit behavior, case folding, a patched
// process.cwd, and ERR_INVALID_ARG_TYPE's description of every kind of value.
const path = require('path');
for (const ns of ['posix', 'win32']) {
  const p = path[ns];
  print(ns, Object.keys(p).join());
  for (const k of Object.keys(p)) {
    const v = p[k];
    if (typeof v === 'function') {
      const d = Object.getOwnPropertyDescriptor(p, k);
      print(' ', k, v.name, v.length, 'prototype' in v, d.writable, d.enumerable, d.configurable, Object.getOwnPropertyNames(v).join());
    }
  }
  print(' _makeLong is toNamespacedPath', p._makeLong === p.toNamespacedPath);
  try { new p.join('a'); } catch (e) { print(' new join:', e.constructor.name); }
}
const lone = '\ud800/a\udc00b.\ud83d\ude00';
print(JSON.stringify([path.basename(lone), path.extname(lone), path.dirname(lone), path.parse(lone), path.basename('x\ud83d\ude00', '\ude00'), path.win32.basename('x\ud83d\ude00', '\ude00')]));
print(JSON.stringify(path.posix.normalize('\u00e9/../\u0130/./\ud800')), JSON.stringify(path.win32.normalize('\u00e9\\..\\\u0130')));
for (const [a, b] of [['C:\\\u0130', 'C:\\i\u0307'], ['C:\\\u0130\\x', 'c:\\i\u0307\\y'], ['C:\\\u00df', 'C:\\SS'], ['C:\\\u212a', 'C:\\k'], ['C:\\\u03a3\u03a3', 'C:\\\u03c3\u03c2'], ['\\\\\u0130\\s\\a', '\\\\i\u0307\\s\\b']]) {
  print('win32.relative', JSON.stringify([a, b]), JSON.stringify(path.win32.relative(a, b)));
}
const realCwd = process.cwd;
process.cwd = () => '/patched/dir';
print('patched cwd', path.posix.resolve('x'), path.posix.relative('a', '/patched'), path.win32.resolve('x').endsWith('\\patched\\dir\\x'));
process.cwd = realCwd;
class NoName {}
Object.defineProperty(NoName, 'name', { value: '' });
const values = [1, -0, 0, NaN, Infinity, -Infinity, 1.5e300, 12345678901234567890n, true, false, Symbol('s'), Symbol(),
  function named() {}, () => {}, class K {}, {}, [], Object.create(null), new NoName(), { constructor: 5 }, { constructor: { name: 7 } },
  'short', "it's", 'a'.repeat(30), "a'".repeat(20), '\ud800'.repeat(30), 'x\n"y'.repeat(1), new Map([[1, 2]]), /re/g, new Date(0), null];
for (const v of values) {
  try { path.join(v); } catch (e) { print(e.code, e.message); }
}
try { path.join({ get constructor() { throw new Error('getter'); } }); } catch (e) { print('getter:', e.message); }
try { path.format(null); } catch (e) { print(e.message); }
try { path.format([]); } catch (e) { print(e.message); }
try { path.format(() => {}); } catch (e) { print(e.message); }
print(path.format({ dir: 'd', ext: 5 }), path.format({ name: 'n', ext: { 0: '.', toString() { return '.x'; } } }), path.win32.format({ root: 'C:\\', dir: 'C:\\' , base: 'f' }));
