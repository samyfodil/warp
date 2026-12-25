'use strict';
// --cpu-prof in a child: where the profile is written (--cpu-prof-dir, --cpu-prof-name,
// --diagnostic-dir, the working directory), its name (CPU.date.time.pid.thread.seq.cpuprofile), its
// mode, which ends write it (a return, process.exit, an uncaught exception, a worker's end, not a
// signal), what a write that fails prints, and the profile: its keys, the root and (program)
// nodes, the nodes in preorder, the script's functions' call frames, and samples, deltas and
// position ticks that agree. Counts and times are the host's, so only their agreement is printed.
const fs = require('fs');
const path = require('path');
const { spawnSync, spawn } = require('child_process');
const busy = `'use strict';
function spin(ms) { const t = Date.now(); while (Date.now() - t < ms) {} }
const outer = () => spin(200);
outer();
if (process.argv[2] === 'exit') process.exit(3);
if (process.argv[2] === 'throw') throw new Error('boom');
if (process.argv[2] === 'worker') {
  const { Worker } = require('worker_threads');
  new Worker('function inWorker() { const t = Date.now(); while (Date.now() - t < 200) {} } inWorker();', { eval: true });
}
console.log(process.pid);
`;
const script = path.join(TMP, 'busy.js');
fs.writeFileSync(script, busy);
const clean = (s) => s.split(TMP).join('<TMP>');
const nameRE = /^CPU\.(\d{8})\.(\d{6})\.(\d+)\.(\d+)\.(\d{3})\.cpuprofile$/;
// The samples come at the interval asked for, one longer than the default 1ms: half their deltas at
// least 0.7 of it. A loaded machine only spreads them further, and a host whose timers cannot fire
// under a millisecond (a macOS VM, node's sampler as warp's) still keeps it.
const spacedSamples = (p, us) => {
  const d = p.timeDeltas.slice(1).sort((a, b) => a - b);
  const median = d[d.length >> 1];
  return median >= us * 0.7 ? [true] : [false, 'median delta', median, 'us of', d.length];
};
const describe = (file, pid, spaced) => {
  const base = path.basename(file);
  const m = nameRE.exec(base);
  let name = base;
  if (m) {
    const d = new Date();
    const today = `${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}`;
    name = `CPU.<date ${m[1] === today}>.<time>.<pid ${pid === undefined || m[3] === pid}>.${m[4]}.${m[5]}.cpuprofile`;
  }
  const text = fs.readFileSync(file, 'utf8');
  const p = JSON.parse(text);
  print('  file', clean(path.relative(TMP, path.dirname(file))) + '/' + name, 'mode', (fs.statSync(file).mode & 0o777).toString(8),
    'ends', JSON.stringify(text.slice(-1)));
  const nodeKeys = ['id', 'callFrame', 'hitCount', 'children', 'positionTicks'];
  const keysInOrder = p.nodes.every((n) => {
    const ks = Object.keys(n);
    return ks.slice(0, 3).join() === 'id,callFrame,hitCount' && ks.every((k, i) => i === 0 || nodeKeys.indexOf(ks[i - 1]) < nodeKeys.indexOf(k));
  });
  print('    keys', Object.keys(p).join(), 'node keys in order', keysInOrder);
  const ids = new Map(p.nodes.map((n) => [n.id, n]));
  const order = [];
  const visit = (n) => {
    order.push(n.id);
    for (const c of n.children ?? []) visit(ids.get(c));
  };
  visit(p.nodes[0]);
  const preorder = order.length === p.nodes.length && order.every((id, i) => p.nodes[i].id === id);
  const ticksAgree = p.nodes.every((n) => n.callFrame.url === '' || n.hitCount === 0 ||
    (n.positionTicks ?? []).reduce((a, t) => a + t.ticks, 0) === n.hitCount);
  print('    root', JSON.stringify(p.nodes[0].callFrame), p.nodes[0].hitCount, 'then', p.nodes[1].callFrame.functionName,
    'preorder', preorder);
  print('    samples', p.samples.length === p.timeDeltas.length, p.samples.every((s) => ids.has(s)),
    p.timeDeltas.every(Number.isInteger), Number.isInteger(p.startTime) && p.startTime <= p.endTime,
    'position ticks', ticksAgree, ...(spaced ? ['spaced', ...spacedSamples(p, spaced)] : []));
  // The script's frames down to its deepest function, the busy loop: a loaded machine can starve the
  // sampler thread through much of the loop, so the loop is not always the most sampled.
  const parent = new Map();
  for (const n of p.nodes) for (const c of n.children ?? []) parent.set(c, n.id);
  const user = (n) => /busy\.js|eval\]/.test(n.callFrame.url);
  const depth = (n) => {
    let d = 0;
    for (let m = n; m; m = ids.get(parent.get(m.id))) if (user(m)) d++;
    return d;
  };
  let hot;
  for (const n of p.nodes) {
    if (user(n) && (!hot || depth(n) > depth(hot) || depth(n) === depth(hot) && n.hitCount > hot.hitCount)) hot = n;
  }
  const chain = [];
  for (let n = hot; n; n = ids.get(parent.get(n.id))) if (user(n)) chain.unshift(n);
  for (const n of chain) {
    const f = n.callFrame;
    print('    frame', JSON.stringify(f.functionName), clean(f.url), `${f.lineNumber}:${f.columnNumber}`, 'id', /^\d+$/.test(f.scriptId) && f.scriptId !== '0');
  }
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
  for (const f of files) describe(f, pid, opts.spaced);
  if (!files.length) print('  no profile');
};
run('plain', ['--cpu-prof', script]);
run('exit', ['--cpu-prof', script, 'exit']);
run('throw', ['--cpu-prof', script, 'throw']);
run('worker', ['--cpu-prof', script, 'worker']);
run('dir and name', ['--cpu-prof', '--cpu-prof-dir=a/b', '--cpu-prof-name=n.cpuprofile', script]);
run('diagnostic dir', ['--cpu-prof', '--diagnostic-dir=diag', script]);
run('interval', ['--cpu-prof', '--cpu-prof-interval=10000', script], { spaced: 10000 });
run('eval', ['--cpu-prof', '-e', 'const t = Date.now(); while (Date.now() - t < 200) {}']);
run('none', [script]);
fs.writeFileSync(path.join(TMP, 'afile'), '');
run('dir is a file', ['--cpu-prof', `--cpu-prof-dir=${path.join(TMP, 'afile')}`, script]);

// A signal ends the process with no profile.
{
  const dir = path.join(TMP, 'signal');
  fs.mkdirSync(dir);
  const c = spawn(process.execPath, ['--cpu-prof', '-e', 'console.log(process.pid); setInterval(() => {}, 1000)'], { cwd: dir });
  c.stdout.once('data', () => c.kill('SIGTERM'));
  c.on('exit', (code, signal) => print('signal status', code, signal, 'files', fs.readdirSync(dir).length));
}
