'use strict';
// --heap-prof in a child: where the profile is written (--heap-prof-dir, --heap-prof-name,
// --diagnostic-dir, the working directory), its name (Heap.date.time.pid.thread.seq.heapprofile, after
// --cpu-prof's), its mode, which ends write it (a return, process.exit, an uncaught exception, a
// worker's end, not a signal), what a profile directory that cannot be made prints, and the profile:
// its keys, the root, ids and samples that agree, and the script's functions' call frames down to
// where what it keeps was made. Sizes and counts are the engine's, so only their agreement is
// printed. V8's own profiles vary from run to run in whether every sample's node is in the tree (it
// samples while it builds the tree), whether every leaf has a sample (a pinned parent keeps an
// empty child) and whether a function that only made garbage has a node (its code and feedback
// live on), so none of those is printed.
const fs = require('fs');
const path = require('path');
const { spawnSync, spawn } = require('child_process');
const keep = `'use strict';
const kept = [];
function leaf(i) { return { i, s: 'x' + i, a: [i, i + 1] }; }
function mid(n) { for (let i = 0; i < n; i++) kept.push(leaf(i)); }
const outer = () => mid(20000);
outer();
function churn() { let s = 0; for (let i = 0; i < 300000; i++) s += [i].length; return s; }
churn();
globalThis.kept = kept;
if (typeof gc === 'function') gc();
if (process.argv[2] === 'exit') process.exit(3);
if (process.argv[2] === 'throw') throw new Error('boom');
if (process.argv[2] === 'worker') {
  const { Worker } = require('worker_threads');
  new Worker('globalThis.k = []; for (let i = 0; i < 5000; i++) globalThis.k.push({ i });', { eval: true });
}
console.log(process.pid);
`;
const script = path.join(TMP, 'keep.js');
fs.writeFileSync(script, keep);
const clean = (s) => s.split(TMP).join('<TMP>');
const nameRE = /^(CPU|Heap)\.(\d{8})\.(\d{6})\.(\d+)\.(\d+)\.(\d{3})\.(cpuprofile|heapprofile)$/;
const describe = (file, pid, frames) => {
  const base = path.basename(file);
  const m = nameRE.exec(base);
  let name = base;
  if (m) {
    const d = new Date();
    const today = `${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}`;
    name = `${m[1]}.<date ${m[2] === today}>.<time>.<pid ${pid === undefined || m[4] === pid}>.${m[5]}.${m[6]}.${m[7]}`;
  }
  const text = fs.readFileSync(file, 'utf8');
  print('  file', clean(path.relative(TMP, path.dirname(file))) + '/' + name, 'mode', (fs.statSync(file).mode & 0o777).toString(8),
    'ends', JSON.stringify(text.slice(-1)));
  if (!file.endsWith('.heapprofile')) return;
  const p = JSON.parse(text);
  const nodes = [];
  const parent = new Map();
  const visit = (n, up) => {
    nodes.push(n);
    parent.set(n, up);
    for (const c of n.children) visit(c, n);
  };
  visit(p.head, undefined);
  const ids = new Map(nodes.map((n) => [n.id, n]));
  const nodeKeys = nodes.every((n) => Object.keys(n).join() === 'callFrame,selfSize,id,children' &&
    Object.keys(n.callFrame).join() === 'functionName,scriptId,url,lineNumber,columnNumber');
  const sampleKeys = p.samples.every((s) => Object.keys(s).join() === 'size,nodeId,ordinal');
  print('    keys', Object.keys(p).join(), 'node keys', nodeKeys, 'sample keys', sampleKeys);
  print('    root', JSON.stringify(p.head.callFrame), p.head.selfSize, 'id', p.head.id);
  const sampled = new Set(p.samples.map((s) => s.nodeId));
  const ordinals = new Set(p.samples.map((s) => s.ordinal));
  print('    ids distinct', ids.size === nodes.length,
    'sizes', p.samples.every((s) => Number.isInteger(s.size) && s.size > 0),
    'ordinals distinct', ordinals.size === p.samples.length && p.samples.every((s) => Number.isInteger(s.ordinal) && s.ordinal > 0),
    'self sizes are the samples\'', nodes.every((n) => (n.selfSize > 0) === sampled.has(n.id)));
  if (!frames) return;
  // The script's frames down to the node of leaf, which made what the script keeps.
  const user = (n) => n.callFrame.url === script;
  const leaf = nodes.find((n) => user(n) && n.callFrame.functionName === 'leaf');
  const chain = [];
  for (let n = leaf; n; n = parent.get(n)) if (user(n)) chain.unshift(n);
  for (const n of chain) {
    const f = n.callFrame;
    print('    frame', JSON.stringify(f.functionName), clean(f.url), `${f.lineNumber}:${f.columnNumber}`, 'id', /^\d+$/.test(f.scriptId) && f.scriptId !== '0');
  }
  print('    many', p.samples.length > 500);
};
let runs = 0;
const run = (label, args, opts = {}) => {
  const dir = path.join(TMP, `r${++runs}`);
  fs.mkdirSync(dir);
  const c = spawnSync(process.execPath, args, { cwd: dir, encoding: 'utf8' });
  const pid = c.stdout.trim().split('\n').pop() || undefined;
  print(label, clean(args.join(' ')), 'status', c.status, 'signal', c.signal);
  for (const l of c.stderr.trimEnd().split('\n')) {
    if (l && !l.startsWith('    at ')) print('  |', clean(l).replace(/\.\d{8}\.\d{6}\.\d+\./, '.<date>.<time>.<pid>.'));
  }
  const files = [];
  const walk = (d) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true }).sort((a, b) => a.name < b.name ? -1 : 1)) {
      if (e.isDirectory()) walk(path.join(d, e.name));
      else files.push(path.join(d, e.name));
    }
  };
  walk(dir);
  for (const f of files) describe(f, pid, opts.frames);
  if (!files.length) print('  no profile');
};
run('plain', ['--heap-prof', script]);
run('interval', ['--heap-prof', '--heap-prof-interval=1024', '--expose-gc', script], { frames: true });
run('exit', ['--heap-prof', script, 'exit']);
run('throw', ['--heap-prof', script, 'throw']);
run('worker', ['--heap-prof', script, 'worker']);
run('dir and name', ['--heap-prof', '--heap-prof-dir=a/b', '--heap-prof-name=n.heapprofile', script]);
run('diagnostic dir', ['--heap-prof', '--diagnostic-dir=diag', script]);
run('with cpu', ['--cpu-prof', '--heap-prof', script]);
run('eval', ['--heap-prof', '-e', 'globalThis.k = Array.from({ length: 1000 }, (_, i) => ({ i }))']);
run('none', [script]);
run('interval 0', ['--heap-prof', '--heap-prof-interval=0', script]);
fs.writeFileSync(path.join(TMP, 'afile'), '');
run('dir is a file', ['--heap-prof', `--heap-prof-dir=${path.join(TMP, 'afile')}`, script]);
run('dir under a file', ['--heap-prof', `--heap-prof-dir=${path.join(TMP, 'afile', 'sub')}`, script]);
run('cpu dir under a file', ['--cpu-prof', `--cpu-prof-dir=${path.join(TMP, 'afile', 'sub')}`, script]);

// A signal ends the process with no profile.
{
  const dir = path.join(TMP, 'signal');
  fs.mkdirSync(dir);
  const c = spawn(process.execPath, ['--heap-prof', '-e', 'console.log(process.pid); setInterval(() => {}, 1000)'], { cwd: dir });
  c.stdout.once('data', () => c.kill('SIGTERM'));
  c.on('exit', (code, signal) => print('signal status', code, signal, 'files', fs.readdirSync(dir).length));
}
