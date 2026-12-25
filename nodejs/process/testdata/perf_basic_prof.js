'use strict';
// --perf-basic-prof in a child: V8's perf map, perf-PID.map in /tmp or --perf-basic-prof-path, a
// line "start size name" for each code object made. Printed are the names of the child's own code,
// once each, without the tier marker (which tiers code reaches is V8's tiering): the kind, the
// function's name, its script and where V8 starts it. The child calls each of its functions, as V8
// names only those it compiles.
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const forms = `'use strict';
function decl(a, b) { return a + b; }
const expr = function (x) { return x; };
const named = function inner(x) { return x; };
const arrow = (x, y) => x * y;
const bare = x => x + 1;
const asyncArrow = async (x) => x;
const o = {
  m(a) { return a; },
  get g() { return 1; },
  set s(v) { this._s = v; },
  ['k' + 1](q) { return q; },
  *gen() { yield 1; },
  async am() { return 2; },
  prop: function () { return 3; },
};
class WithCtor { constructor(v) { this.v = v; } method() { return this.v; } static st() { return 4; } }
class NoCtor { method() { return 5; } }
class Derived extends WithCtor { other() { return 6; } }
class Fields { a = decl(1, 2); #p = 3; static s = decl(3, 4); static { decl(5, 6); } get p() { return this.#p; } }
const Anon = class { f = decl(7, 8); };
function* gfn() { yield 1; }
async function afn() { return 1; }
async function* agfn() { yield 1; }
const dyn = new Function('a', 'b', 'return a - b');
const ev = eval('(function evf(z) { return z; })');
(0, eval)('function inEval(d) { return d; } inEval(4);');
const vm = require('vm');
vm.runInThisContext('function inScript(b) { return b; } inScript(2);', { filename: 'vmscript.js' });
new vm.Script('function off(c) { return c; } off(1);', { filename: 'vmoffset.js', lineOffset: 10, columnOffset: 5 }).runInThisContext();
vm.compileFunction('return c', ['c'], { filename: 'vmfn.js' })(3);
decl(1, 2); expr(1); named(1); arrow(1, 2); bare(1); asyncArrow(1);
o.m(1); o.g; o.s = 1; o.k1(1); o.gen().next(); o.am(); o.prop();
new WithCtor(1).method(); WithCtor.st(); new NoCtor().method(); new Derived(2).other(); new Fields().p; new Anon();
gfn().next(); afn(); agfn().next(); dyn(1, 2); ev(1);
console.log(process.pid);
`;
const esm = `function inModule(a) { return a; }
export const arrowExport = (b) => inModule(b);
arrowExport(1);
console.log(process.pid);
`;
const own = /(^|[ \/])(forms\.js|esm\.mjs|worker\.js|vmscript\.js|vmoffset\.js|vmfn\.js|\[worker eval\]):\d+:\d+$| :\d+:\d+$/;
const mapOf = (dir, pid) => path.join(dir, `perf-${pid}.map`);
const names = (file) => {
  const seen = new Set();
  for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
    const name = line.split(' ').slice(2).join(' ');
    if (own.test(name)) seen.add(name.replace(/^([A-Za-z]+):[~^+*]?/, '$1:').split(TMP).join('<TMP>'));
  }
  return [...seen].sort();
};
const run = (label, file, args, dir = '/tmp') => {
  const c = spawnSync(process.execPath, [...args, file], { encoding: 'utf8' });
  const pid = c.stdout.trim();
  print(label, args.join(' ').split(TMP).join('<TMP>'), 'status', c.status, 'signal', c.signal);
  for (const l of c.stderr.trimEnd().split('\n')) if (l) print('  |', l);
  const map = mapOf(dir, pid);
  if (!fs.existsSync(map)) {
    print('  no map');
    return;
  }
  for (const n of names(map)) print('  >', n);
  fs.rmSync(map);
};
const formsFile = path.join(TMP, 'forms.js');
fs.writeFileSync(formsFile, forms);
const esmFile = path.join(TMP, 'esm.mjs');
fs.writeFileSync(esmFile, esm);
run('forms', formsFile, ['--perf-basic-prof']);
run('esm', esmFile, ['--perf-basic-prof']);
run('only-functions', esmFile, ['--perf-basic-prof-only-functions']);
// A worker's code is in the process's map.
const workerFile = path.join(TMP, 'worker.js');
fs.writeFileSync(workerFile, `const { Worker } = require('worker_threads');
new Worker('function inWorker(a) { return a; } inWorker(1);', { eval: true }).on('exit', () => console.log(process.pid));`);
run('worker', workerFile, ['--perf-basic-prof']);
const dir = path.join(TMP, 'pdir');
fs.mkdirSync(dir);
run('path', esmFile, ['--perf-basic-prof', '--perf-basic-prof-path=' + dir], dir);
run('none', esmFile, []);
const later = path.join(TMP, 'later.js');
fs.writeFileSync(later, `require('v8').setFlagsFromString('--perf-basic-prof'); new Function('return 1')(); console.log(process.pid);`);
run('later', later, []);

// A map that cannot be made is a CHECK of V8's failing as the isolate starts.
const c = spawnSync(process.execPath, ['--perf-basic-prof', '--perf-basic-prof-path=' + path.join(TMP, 'missing'), esmFile],
  { encoding: 'utf8' });
print('missing', 'status', c.status, 'signal', c.signal, 'stdout', JSON.stringify(c.stdout));
for (const l of c.stderr.split('\n')) {
  if (!/^ ?\d+: 0x[0-9a-f]+ /.test(l)) print('  |', l.replace(/0x[0-9a-f]+/g, '0x<addr>'));
}
