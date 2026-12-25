'use strict';
// internal/source_map/prepare_stack_trace's prepareStackTraceWithSourceMaps, the stack while source
// maps are on: each frame of a script with a map written from its original position, with V8's
// "async " and "new " prefixes and the receiver's type name, the original name of the enclosing
// function or, failing that, of the caller's call in the same file; a frame before the map's first
// mapping as V8 writes it; a node error's "name [code]: message" header; no frames; and an error
// thrown while preparing (a throwing name getter), with node's frames.
const fs = require('fs');
const os = require('os');
const path = require('path');

const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'smp-')));
// The temporary directory is <tmp> and this one <dir>, as paths, as file URLs, and as JSON escapes
// them (a Windows path's backslashes doubled).
const clean = (s) => [[dir, '<tmp>'], [__dirname, '<dir>']].reduce((t, [p, to]) => t
  .split(require('url').pathToFileURL(p).href).join(`file://${to}`)
  .split(JSON.stringify(p).slice(1, -1)).join(to)
  .split(p).join(to), String(s));
const head = (e, n = 3) => clean(String(e?.stack).split('\n').slice(0, n).map((l) => l.trim()).join(' | '));
const frames = (stack) => String(stack).split('\n').slice(1)
  .filter((l) => /node:internal\/source_map\//.test(l))
  .map((l) => l.trim()).join(' | ');

const B64 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
const vlq = (n) => {
  let v = n < 0 ? (-n << 1) | 1 : n << 1;
  let s = '';
  do {
    let d = v & 31;
    v >>>= 5;
    if (v) d |= 32;
    s += B64[d];
  } while (v);
  return s;
};
// lines: per generated line, its segments [generated column, original line, original column, name].
const mappings = (lines) => {
  let pl = 0;
  let pc = 0;
  let pn = 0;
  return lines.map((segs) => {
    let pg = 0;
    return segs.map(([g, l, c, n]) => {
      let s = vlq(g - pg) + vlq(0) + vlq(l - pl) + vlq(c - pc);
      [pg, pl, pc] = [g, l, c];
      if (n !== undefined) {
        s += vlq(n - pn);
        pn = n;
      }
      return s;
    }).join(',');
  }).join(';');
};

const gen = [
  `'use strict'; exports.unmapped = () => { throw new Error('un'); };`,
  'class Foo { m() { throw new Error(\'m\'); } }',
  'async function af() { await null; throw new Error(\'af\'); }',
  'async function aouter() { await af(); }',
  'function C() { throw new Error(\'ctor\'); }',
  'function caller() { return inner(); }',
  'function inner() { throw new Error(\'inner\'); }',
  'Object.assign(exports, { Foo, aouter, C, caller });',
];
const at = (line, s) => gen[line].indexOf(s);
const segs = [
  [],
  [[0, 10, 0], [at(1, 'm()'), 10, 2, 0], [at(1, 'throw'), 11, 4]],
  [[0, 20, 0], [at(2, 'throw'), 21, 4]],
  [[0, 30, 0], [at(3, 'await af'), 31, 2]],
  [[0, 40, 0], [at(4, 'throw'), 41, 4]],
  [[0, 50, 0], [at(5, 'inner()'), 51, 9, 1]],
  [[0, 60, 0], [at(6, 'throw'), 61, 2]],
  [[0, 70, 0]],
];
const map = { version: 3, sources: ['orig.ts'], names: ['origM', 'origInner'], mappings: mappings(segs) };
const file = path.join(dir, 'gen.js');
fs.writeFileSync(file, `${gen.join('\n')}\n//# sourceMappingURL=data:application/json;base64,${
  Buffer.from(JSON.stringify(map)).toString('base64')}\n`);

process.setSourceMapsEnabled(true);
const mod = require(file);
const call = (f) => {
  try {
    f();
  } catch (e) {
    return e;
  }
};
print('method', head(call(() => new mod.Foo().m())));
print('constructor', head(call(() => new mod.C())));
print('caller name', head(call(() => mod.caller()), 4));
print('unmapped', head(call(() => mod.unmapped())));
print('node error', head(call(() => Buffer.alloc('x')), 1));
const limit = Error.stackTraceLimit;
Error.stackTraceLimit = 0;
print('no frames', JSON.stringify(call(() => new mod.C()).stack));
Error.stackTraceLimit = limit;
const plain = {};
Error.captureStackTrace(plain);
print('captured', head(plain, 1));
const named = new Error('x');
Object.defineProperty(named, 'name', { get() { throw new RangeError('nm'); } });
try {
  print('name throws', named.stack);
} catch (e) {
  print('name throws', e.name, e.message, '|', frames(e.stack));
}
mod.aouter().catch((e) => {
  print('async', head(e));
  fs.rmSync(dir, { recursive: true });
});
