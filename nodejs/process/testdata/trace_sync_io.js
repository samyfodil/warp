'use strict';
// --trace-sync-io in children: from the end of the main script until 'exit', a warning and the
// stack before each synchronous call into the system node's bindings make (fs's, a Dir's, glob's
// Cache, zlib's, crypto's jobs, spawnSync), none for what node does without one (existsSync,
// readFileSync's utf8 read, rmSync's removal, opendirSync, createHash); the frames of fs's own
// functions as node's. A realpath walks from the root, one lstat per component of TMP, which the
// count leaves out. Then rm's failures: RmSync's (sync), rimraf's (async).
const fs = require('fs');
const path = require('path');
const { spawnSync } = require('child_process');
const child = path.join(TMP, 'child.js');
const depth = TMP.split(path.sep).filter(Boolean).length;
fs.writeFileSync(child, `'use strict';
const fs = require('fs');
const path = require('path');
const d = path.join(__dirname, 'w');
fs.mkdirSync(path.join(d, 'tree', 'sub'), { recursive: true });
fs.writeFileSync(path.join(d, 'f.txt'), 'hello');
fs.writeFileSync(path.join(d, 'empty.txt'), '');
fs.writeFileSync(path.join(d, 'tree', 'a.txt'), 'a');
fs.writeFileSync(path.join(d, 'tree', 'sub', 'b.txt'), 'b');
fs.writeFileSync(path.join(d, 'mod.js'), 'module.exports = 1;');
fs.symlinkSync('f.txt', path.join(d, 'link'));
const f = path.join(d, 'f.txt');
const out = path.join(d, 'out.txt');
fs.writeFileSync(out, 'out');
const cases = {
  readFileBuffer: () => fs.readFileSync(f),
  readFileUtf8: () => fs.readFileSync(f, 'utf8'),
  readFileEmpty: () => fs.readFileSync(path.join(d, 'empty.txt')),
  readFileFd: () => { const fd = fs.openSync(f); fs.readFileSync(fd); fs.closeSync(fd); },
  readFileMissing: () => { try { fs.readFileSync(path.join(d, 'none')); } catch (e) { console.log(e.code); } },
  writeFileString: () => fs.writeFileSync(out, 'abc'),
  writeFileEmpty: () => fs.writeFileSync(out, ''),
  writeFileBuffer: () => fs.writeFileSync(out, Buffer.from('abc')),
  writeFileFlush: () => fs.writeFileSync(out, 'abc', { flush: true }),
  appendFile: () => fs.appendFileSync(out, 'x'),
  writeSync: () => { const fd = fs.openSync(out, 'w'); fs.writeSync(fd, Buffer.from('a')); fs.writeSync(fd, 'b'); fs.closeSync(fd); },
  stat: () => { fs.statSync(f); fs.lstatSync(f); fs.accessSync(f); fs.existsSync(f); },
  mkdir: () => { fs.mkdirSync(path.join(d, 'm')); fs.mkdirSync(path.join(d, 'n', 'o'), { recursive: true }); },
  truncate: () => fs.truncateSync(out),
  readdir: () => { fs.readdirSync(d); fs.readdirSync(path.join(d, 'tree'), { withFileTypes: true }); },
  readdirRecursive: () => fs.readdirSync(path.join(d, 'tree'), { recursive: true }),
  rmFile: () => fs.rmSync(out, { force: true }),
  rmTree: () => fs.rmSync(path.join(d, 'tree'), { recursive: true }),
  rmTreeForce: () => fs.rmSync(path.join(d, 'tree'), { recursive: true, force: true }),
  rmdir: () => { fs.mkdirSync(path.join(d, 'e')); fs.rmdirSync(path.join(d, 'e')); },
  rmdirRecursive: () => fs.rmdirSync(path.join(d, 'tree'), { recursive: true }),
  dir: () => { const dir = fs.opendirSync(path.join(d, 'tree')); while (dir.readSync()); dir.closeSync(); },
  cp: () => fs.cpSync(f, path.join(d, 'copy.txt')),
  globLiteral: () => fs.globSync('tree/a.txt', { cwd: d }),
  globStar: () => fs.globSync('*.txt', { cwd: d }),
  globstar: () => fs.globSync('**/*.txt', { cwd: path.join(d, 'tree') }),
  globTypes: () => fs.globSync('tree/*', { cwd: d, withFileTypes: true, exclude: (e) => e.name === 'none' }),
  realpath: () => fs.realpathSync(path.join(d, 'link')),
  realpathNative: () => fs.realpathSync.native(path.join(d, 'link')),
  require: () => require(path.join(d, 'mod.js')),
  zlib: () => require('zlib').gunzipSync(require('zlib').gzipSync('x')),
  random: () => { const c = require('crypto'); c.randomBytes(8); c.randomBytes(0); c.randomInt(10); c.randomInt(10); c.randomUUID(); c.randomUUID(); },
  kdf: () => { const c = require('crypto'); c.pbkdf2Sync('a', 'b', 1, 8, 'sha256'); c.scryptSync('a', 'b', 8); c.hkdfSync('sha256', 'a', 'b', 'c', 8); },
  hash: () => require('crypto').createHash('sha256').update('x').digest(),
  spawn: () => require('child_process').spawnSync(process.execPath, ['-e', '0']),
};
setImmediate(function later() {
  cases[process.argv[2]]();
});
`);
const strip = (s) => s.split(TMP).join('<tmp>').split(process.execPath).join('<exec>')
  .replace(/\(node:\d+\)/g, '(node:<pid>)');
for (const name of ['readFileBuffer', 'readFileUtf8', 'readFileEmpty', 'readFileFd', 'readFileMissing',
  'writeFileString', 'writeFileEmpty', 'writeFileBuffer', 'writeFileFlush', 'appendFile', 'writeSync', 'stat',
  'mkdir', 'truncate', 'readdir', 'readdirRecursive', 'rmFile', 'rmTree', 'rmTreeForce', 'rmdir',
  'rmdirRecursive', 'dir', 'cp', 'globLiteral', 'globStar', 'globstar', 'globTypes', 'realpath', 'realpathNative', 'require', 'zlib', 'random', 'kdf', 'hash',
  'spawn']) {
  fs.rmSync(path.join(TMP, 'w'), { recursive: true, force: true });
  const c = spawnSync(process.execPath, ['--trace-sync-io', child, name], { encoding: 'utf8' });
  const traces = c.stderr.split(/WARNING: Detected use of sync API\r?\n/).length - 1;
  print(name, 'status', c.status, 'stdout', JSON.stringify(c.stdout),
    'traces', name === 'realpath' ? `${traces - depth} past TMP` : traces);
  if (['zlib', 'random', 'kdf', 'spawn'].includes(name)) {
    // zlib's and crypto's own frames are no port's yet: the calls' frames in the child
    for (const l of strip(c.stderr).split('\n')) if (l.includes('<tmp>')) print('  |', l);
    continue;
  }
  if (name === 'realpath') continue;
  for (const l of strip(c.stderr).trimEnd().split('\n')) if (l) print('  |', l);
}

// rm's failures: RmSync's ErrnoException (sync), rimraf's, the error of the operation that failed
// on the path it failed on (async); the frames of node's code an async removal's callback runs under
Error.stackTraceLimit = 50;
const locked = path.join(TMP, 'locked');
fs.mkdirSync(path.join(locked, 'sub'), { recursive: true });
fs.writeFileSync(path.join(locked, 'sub', 'f'), 'x');
fs.writeFileSync(path.join(TMP, 'file'), 'x');
fs.chmodSync(path.join(locked, 'sub'), 0o500);
const masked = (s) => String(s).split(TMP).join('<tmp>');
const shape = (e) => [masked(e.message), e.code, e.errno, e.syscall, masked(e.path), Object.keys(e).join(),
  masked(e.stack.split('\n').find((l) => l.includes('(node:')) || '').trim()].join(' | ');
const nodeFrames = () => new Error().stack.split('\n').slice(1).map((l) => l.trim())
  .filter((l) => l.includes('(node:') || l.startsWith('at node:'));
for (const [label, fn] of [
  ['rmSync', () => fs.rmSync(locked, { recursive: true })],
  ['rmSync maxRetries', () => fs.rmSync(locked, { recursive: true, maxRetries: 2, retryDelay: 1 })],
  ['rmdirSync recursive', () => fs.rmdirSync(locked, { recursive: true })],
  ['rmdirSync recursive file', () => fs.rmdirSync(path.join(TMP, 'file'), { recursive: true })],
  ['rmdirSync recursive locked file', () => fs.rmdirSync(path.join(locked, 'sub', 'f'), { recursive: true })],
]) {
  try {
    fn();
    print(label, 'removed');
  } catch (e) {
    print(label, shape(e));
  }
}
const steps = [
  ['rm', (cb) => fs.rm(locked, { recursive: true }, cb)],
  ['rmdir recursive', (cb) => fs.rmdir(locked, { recursive: true }, cb)],
  ['rmdir recursive file', (cb) => fs.rmdir(path.join(TMP, 'file'), { recursive: true }, cb)],
  ['rmdir recursive missing', (cb) => fs.rmdir(path.join(TMP, 'none'), { recursive: true }, cb)],
  ['rm missing forced', (cb) => fs.rm(path.join(TMP, 'none'), { recursive: true, force: true }, cb)],
  ['promises.rm', (cb) => fs.promises.rm(locked, { recursive: true, maxRetries: 1, retryDelay: 1 }).then(() => cb(null), cb)],
  // A mode does not keep Windows from removing a directory's entries, so the tree is gone there.
  ['unlocked', (cb) => { if (fs.existsSync(path.join(locked, 'sub'))) fs.chmodSync(path.join(locked, 'sub'), 0o700); cb(null); }],
  ['rm tree', (cb) => fs.rm(locked, { recursive: true }, cb)],
  ['rm file', (cb) => fs.rm(path.join(TMP, 'file'), cb)],
  ['rm empty dir', (cb) => { fs.mkdirSync(locked); fs.rm(locked, { recursive: true }, cb); }],
];
const next = (i) => {
  if (i === steps.length) return print('cleaned', fs.existsSync(locked));
  const [label, step] = steps[i];
  step((e) => {
    print(label, e ? shape(e) : 'removed');
    if (label !== 'promises.rm' && label !== 'unlocked') for (const l of nodeFrames()) print('  |', l);
    next(i + 1);
  });
};
next(0);
