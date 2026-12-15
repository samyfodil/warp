// readFile, writeFile and appendFile and their sync forms take a path or an fd, and node's fs tells
// them apart with isFd, validators' isInt32: path === (path | 0). So -1 is an fd (out of range), and
// 2 ** 31 and 2 ** 32 - 1 are paths (not strings); the | throws for a Symbol and for a BigInt,
// which does not mix with the 0, and runs an object's valueOf, before the path is validated.
// appendFile asks too, and then writeFile again. The C++ fast paths for UTF-8 (readFileSync, and
// writeFileSync of a string) take an int32 as an fd as it is, where the others validate it. (-0 is
// left out: node 23's readFileSync(-0, 'utf8') aborts in its C++; and -1 from the callback forms,
// where readFile throws its RangeError from a tick.)
const fs = require('fs');
const path = require('path');
const f = path.join(TMP, 'isfd');
const obj = { valueOf() { print('  valueOf'); return f; }, toString() { return f; } };
const inputs = [['-1', -1], ['2**31', 2 ** 31], ['2**32-1', 2 ** 32 - 1], ['1.5', 1.5],
  ['Symbol', Symbol('x')], ['1n', 1n], ['obj', obj], ['NaN', NaN], ['true', true]];
const show = (e) => e ? `${e.name}${e.code ? ' ' + e.code : ''}: ${e.message}` : 'ok';
const sync = [
  ['readFileSync', (p) => fs.readFileSync(p)],
  ['readFileSync utf8', (p) => fs.readFileSync(p, 'utf8')],
  ['writeFileSync', (p) => fs.writeFileSync(p, 'x')],
  ['writeFileSync buffer', (p) => fs.writeFileSync(p, Buffer.from('x'))],
  ['appendFileSync', (p) => fs.appendFileSync(p, 'x')],
];
for (const [name, fn] of sync) {
  for (const [label, p] of inputs) {
    let err;
    try { fn(p); } catch (e) { err = e; }
    print(`${name}(${label}) ${show(err)}`);
  }
}
const callbacks = [
  ['readFile', (p, cb) => fs.readFile(p, cb)],
  ['writeFile', (p, cb) => fs.writeFile(p, 'x', cb)],
  ['appendFile', (p, cb) => fs.appendFile(p, 'x', cb)],
];
(async () => {
  for (const [name, fn] of callbacks) {
    for (const [label, p] of inputs.slice(1)) {
      const r = await new Promise((resolve) => {
        try {
          fn(p, (e) => resolve('callback ' + show(e)));
        } catch (e) {
          resolve('throws ' + show(e));
        }
      });
      print(`${name}(${label}) ${r}`);
    }
  }
})();
