// The callback API, one operation after another so the output order is fixed. Each line prints the
// arguments the callback got. TMP is a fresh empty directory.
const fs = require('fs');
const path = require('path');
const T = TMP;
const p = (...a) => path.join(T, ...a);
const rel = (s) => (typeof s === 'string' ? s.split(T).join('<tmp>') : s);

function fmt(v) {
  if (v instanceof Error) return `[${v.name} ${v.code} ${v.errno} ${v.syscall} ${rel(v.path)} | ${rel(v.message)}]`;
  if (Buffer.isBuffer(v)) return `<Buffer ${v.toString('hex')}>`;
  if (v instanceof fs.Stats) return `Stats(file=${v.isFile()} dir=${v.isDirectory()} size=${v.isDirectory() ? "(fs-dependent)" : v.size})`;
  if (v instanceof fs.Dirent) return `Dirent(${v.name} ${v.isDirectory() ? 'dir' : 'file'})`;
  if (Array.isArray(v)) return `[${v.map(fmt).join(',')}]`;
  if (typeof v === 'string') return JSON.stringify(rel(v));
  return String(v);
}

const steps = [];
const step = (label, f) => steps.push([label, f]);
function run(i) {
  if (i === steps.length) return print('done');
  const [label, f] = steps[i];
  let called = 0;
  f((...args) => {
    if (called++) print(label, 'CALLED TWICE');
    print(label, `(${args.length})`, ...args.map(fmt));
    run(i + 1);
  });
}

step('writeFile', (cb) => fs.writeFile(p('a.txt'), 'hello', cb));
step('readFile buffer', (cb) => fs.readFile(p('a.txt'), cb));
step('readFile utf8', (cb) => fs.readFile(p('a.txt'), 'utf8', cb));
step('readFile options', (cb) => fs.readFile(p('a.txt'), { encoding: 'base64' }, cb));
step('appendFile', (cb) => fs.appendFile(p('a.txt'), ' world', cb));
step('readFile appended', (cb) => fs.readFile(p('a.txt'), 'utf8', cb));
step('readFile missing', (cb) => fs.readFile(p('nope'), cb));
step('readFile dir', (cb) => fs.readFile(T, cb));
step('writeFile binary', (cb) => {
  const b = Buffer.alloc(256);
  for (let i = 0; i < 256; i++) b[i] = 255 - i;
  fs.writeFile(p('bin'), b, cb);
});
step('readFile binary', (cb) => fs.readFile(p('bin'), (err, b) => {
  let ok = !err && b.length === 256;
  for (let i = 0; ok && i < 256; i++) ok = b[i] === 255 - i;
  cb(err, ok);
}));
step('stat', (cb) => fs.stat(p('a.txt'), cb));
step('stat bigint', (cb) => fs.stat(p('a.txt'), { bigint: true }, (err, s) => cb(err, typeof s.size, s.size)));
step('stat missing', (cb) => fs.stat(p('nope'), cb));
step('lstat', (cb) => fs.lstat(T, cb));
step('exists', (cb) => fs.exists(p('a.txt'), cb));
step('exists missing', (cb) => fs.exists(p('nope'), cb));
step('access', (cb) => fs.access(p('a.txt'), cb));
step('access missing', (cb) => fs.access(p('nope'), fs.constants.R_OK, cb));
step('mkdir', (cb) => fs.mkdir(p('d'), cb));
step('mkdir existing', (cb) => fs.mkdir(p('d'), cb));
step('mkdir recursive', (cb) => fs.mkdir(p('d', 'e', 'f'), { recursive: true }, cb));
step('mkdir recursive existing', (cb) => fs.mkdir(p('d', 'e'), { recursive: true }, cb));
step('writeFile deep', (cb) => fs.writeFile(p('d', 'e', 'f', 'x.txt'), 'x', cb));
step('readdir', (cb) => fs.readdir(T, cb));
step('readdir types', (cb) => fs.readdir(p('d'), { withFileTypes: true }, cb));
step('readdir recursive', (cb) => fs.readdir(p('d'), { recursive: true }, cb));
step('readdir file', (cb) => fs.readdir(p('a.txt'), cb));
step('rm dir no recursive', (cb) => fs.rm(p('d'), cb));
step('rm missing', (cb) => fs.rm(p('nope'), cb));
step('rm missing force', (cb) => fs.rm(p('nope'), { force: true }, cb));
step('rm recursive', (cb) => fs.rm(p('d'), { recursive: true }, cb));
step('exists after rm', (cb) => fs.exists(p('d'), cb));
step('mkdir for rmdir', (cb) => fs.mkdir(p('r'), cb));
step('rmdir', (cb) => fs.rmdir(p('r'), cb));
step('rmdir missing', (cb) => fs.rmdir(p('r'), cb));
step('copyFile', (cb) => fs.copyFile(p('a.txt'), p('b.txt'), cb));
step('copyFile excl', (cb) => fs.copyFile(p('a.txt'), p('b.txt'), fs.constants.COPYFILE_EXCL, cb));
step('rename', (cb) => fs.rename(p('b.txt'), p('c.txt'), cb));
step('rename missing', (cb) => fs.rename(p('b.txt'), p('c.txt'), cb));
step('unlink', (cb) => fs.unlink(p('c.txt'), cb));
step('unlink missing', (cb) => fs.unlink(p('c.txt'), cb));
step('symlink', (cb) => fs.symlink(p('a.txt'), p('l'), cb));
step('readlink', (cb) => fs.readlink(p('l'), cb));
step('realpath', (cb) => fs.realpath(p('l'), cb));
step('realpath native', (cb) => fs.realpath.native(p('l'), cb));
step('realpath missing', (cb) => fs.realpath(p('nope', 'x'), cb));
step('chmod', (cb) => fs.chmod(p('a.txt'), 0o600, cb));
step('stat mode', (cb) => fs.stat(p('a.txt'), (err, s) => cb(err, (s.mode & 0o777).toString(8))));
step('truncate', (cb) => fs.truncate(p('a.txt'), 4, cb));
step('readFile truncated', (cb) => fs.readFile(p('a.txt'), 'utf8', cb));
step('utimes', (cb) => fs.utimes(p('a.txt'), 5, 6, cb));
step('stat times', (cb) => fs.stat(p('a.txt'), (err, s) => cb(err, s.atimeMs, s.mtimeMs, s.mtime.toISOString())));
step('mkdtemp', (cb) => fs.mkdtemp(p('t-'), (err, d) => cb(err, /^<tmp>\/t-.{6}$/.test(rel(d)))));

// File descriptors.
let fd;
step('open', (cb) => fs.open(p('fd.txt'), 'w+', (err, f) => { fd = f; cb(err, typeof f); }));
step('write buffer', (cb) => fs.write(fd, Buffer.from('abcdef'), (err, n, buf) => cb(err, n, buf)));
step('write string', (cb) => fs.write(fd, 'XY', 1, (err, n, s) => cb(err, n, s)));
step('write string enc', (cb) => fs.write(fd, '5a5a', 6, 'hex', cb));
step('write buffer offset', (cb) => fs.write(fd, Buffer.from('0123456789'), 8, 2, 8, cb));
step('read', (cb) => {
  const buf = Buffer.alloc(12);
  fs.read(fd, buf, 0, 12, 0, (err, n, b) => cb(err, n, b === buf, b.toString('utf8', 0, n)));
});
step('read options', (cb) => fs.read(fd, { buffer: Buffer.alloc(3), position: 2 }, (err, n, b) => cb(err, n, b)));
step('read eof', (cb) => fs.read(fd, Buffer.alloc(4), 0, 4, 1000, cb));
step('fstat', (cb) => fs.fstat(fd, cb));
step('ftruncate', (cb) => fs.ftruncate(fd, 3, cb));
step('fsync', (cb) => fs.fsync(fd, cb));
step('close', (cb) => fs.close(fd, cb));
step('close again', (cb) => fs.close(fd, cb));
step('read closed', (cb) => fs.read(fd, Buffer.alloc(1), 0, 1, 0, cb));
step('open missing', (cb) => fs.open(p('nope', 'x'), 'r', cb));

// Throws synchronously, before any I/O, on a bad argument.
step('sync throws', (cb) => {
  const out = [];
  for (const f of [() => fs.readFile(p('a.txt')), () => fs.stat(42, () => {}), () => fs.mkdir(p('m'), { recursive: 1 }, () => {}),
                   () => fs.open(p('a.txt'), 'nope', () => {}), () => fs.write(fd, 42, () => {})]) {
    try { f(); out.push('no throw'); } catch (e) { out.push(`${e.code}: ${e.message}`); }
  }
  cb(...out);
});

// Callbacks run after the code that started the operation.
step('async order', (cb) => {
  const order = [];
  fs.stat(T, () => { order.push('callback'); cb(order.join(',')); });
  order.push('sync');
});

// Many operations in flight at once, completing in any order.
step('concurrent', (cb) => {
  const n = 20;
  let left = n;
  const got = new Array(n);
  for (let i = 0; i < n; i++) {
    fs.writeFile(p(`c${i}`), String(i * i), (err) => {
      if (err) return cb(err);
      fs.readFile(p(`c${i}`), 'utf8', (err, s) => {
        got[i] = s;
        if (--left === 0) cb(got.join(','));
      });
    });
  }
});

print('scheduled', steps.length);
run(0);
print('after run(0)');
