// The sync API. TMP is a fresh empty directory (t.TempDir() under Go, mkdtemp under gen.js);
// every path printed is relative to it.
const fs = require('fs');
const path = require('path');
const T = TMP;
const p = (...a) => path.join(T, ...a);
const rel = (s) => (typeof s === 'string' ? s.split(T).join('<tmp>') : s);
function err(label, f) {
  try {
    const r = f();
    print(label, 'ok', rel(JSON.stringify(r)));
  } catch (e) {
    print(label, e.name, e.code, e.errno, e.syscall, rel(e.path), rel(e.dest), '|', rel(e.message));
  }
}

// Files: write, read (Buffer and encodings), append, exists.
fs.writeFileSync(p('a.txt'), 'hello');
print('read buffer', Buffer.isBuffer(fs.readFileSync(p('a.txt'))), fs.readFileSync(p('a.txt')).length);
print('read utf8', fs.readFileSync(p('a.txt'), 'utf8'), fs.readFileSync(p('a.txt'), { encoding: 'utf8' }));
print('read hex', fs.readFileSync(p('a.txt'), 'hex'), fs.readFileSync(p('a.txt'), 'base64'));
fs.appendFileSync(p('a.txt'), ' world');
fs.appendFileSync(p('a.txt'), Buffer.from('!'));
print('appended', fs.readFileSync(p('a.txt'), 'utf8'));
fs.writeFileSync(p('b.txt'), 'café', 'latin1');
print('latin1 bytes', fs.readFileSync(p('b.txt')).length, fs.readFileSync(p('b.txt'), 'latin1'));
fs.writeFileSync(p('c.txt'), new Uint16Array([0x4241, 0x4443]));
print('typed array write', fs.readFileSync(p('c.txt'), 'utf8'));
fs.writeFileSync(p('x.txt'), 'first', { flag: 'wx' });
err('wx on existing', () => fs.writeFileSync(p('x.txt'), 'again', { flag: 'wx' }));
print('exists', fs.existsSync(p('a.txt')), fs.existsSync(p('nope')), fs.existsSync(), fs.existsSync(123), fs.existsSync(T));

// Binary round trip through Buffer: every byte value.
const bin = Buffer.alloc(256);
for (let i = 0; i < 256; i++) bin[i] = i;
fs.writeFileSync(p('bin'), bin);
const back = fs.readFileSync(p('bin'));
let same = back.length === 256;
for (let i = 0; i < 256; i++) same = same && back[i] === i;
print('binary round trip', same, back.equals(bin));

// Stats.
{
  const s = fs.statSync(p('a.txt'));
  print('stat file', s instanceof fs.Stats, s.isFile(), s.isDirectory(), s.isSymbolicLink(), s.size,
        (s.mode & 0o170000).toString(8), typeof s.mtimeMs, s.mtime instanceof Date,
        Math.abs(s.mtimeMs - Date.now()) < 60000, s.mtime.getTime() === Math.round(s.mtimeMs), s.nlink,
        s.blksize > 0, s.ino > 0, typeof s.dev);
  print('stat keys', Object.keys(s).join(','));
  const d = fs.statSync(T);
  print('stat dir', d.isFile(), d.isDirectory(), (d.mode & 0o170000).toString(8));
  const b = fs.statSync(p('a.txt'), { bigint: true });
  print('bigint stat', typeof b.size, b.size, typeof b.mtimeNs, b.isFile());
  print('throwIfNoEntry', fs.statSync(p('nope'), { throwIfNoEntry: false }), fs.lstatSync(p('nope'), { throwIfNoEntry: false }));
  fs.symlinkSync(p('a.txt'), p('link'));
  print('lstat link', fs.lstatSync(p('link')).isSymbolicLink(), fs.statSync(p('link')).isSymbolicLink(),
        fs.statSync(p('link')).size, rel(fs.readlinkSync(p('link'))));
  print('realpath', rel(fs.realpathSync(p('link'))), rel(fs.realpathSync.native(p('link'))), rel(fs.realpathSync(p('.', 'a.txt'))));
}

// Directories: mkdir (recursive), readdir (withFileTypes, recursive), rm, rmdir.
fs.mkdirSync(p('d'));
err('mkdir existing', () => fs.mkdirSync(p('d')));
print('mkdir recursive', rel(fs.mkdirSync(p('d', 'e', 'f'), { recursive: true })));
print('mkdir recursive existing', fs.mkdirSync(p('d', 'e'), { recursive: true }));
err('mkdir recursive over file', () => fs.mkdirSync(p('a.txt'), { recursive: true }));
err('mkdir recursive under file', () => fs.mkdirSync(p('a.txt', 'sub'), { recursive: true }));
err('mkdir missing parent', () => fs.mkdirSync(p('nope', 'x')));
fs.writeFileSync(p('d', 'e', 'f', 'deep.txt'), 'deep');
fs.writeFileSync(p('d', 'top.txt'), 'top');
print('readdir', fs.readdirSync(T).join(','));
print('readdir d', fs.readdirSync(p('d')).join(','));
print('readdir recursive', fs.readdirSync(p('d'), { recursive: true }).join(','));
print('readdir types', fs.readdirSync(T, { withFileTypes: true })
  .map((e) => `${e.name}:${e.isFile() ? 'f' : ''}${e.isDirectory() ? 'd' : ''}${e.isSymbolicLink() ? 'l' : ''}:${rel(e.parentPath)}`).join(','));
print('readdir types recursive', fs.readdirSync(p('d'), { withFileTypes: true, recursive: true })
  .map((e) => `${e.name}@${rel(e.parentPath)}`).join(','));
print('dirent', fs.readdirSync(p('d'), { withFileTypes: true })[0] instanceof fs.Dirent);
print('readdir buffer', Buffer.isBuffer(fs.readdirSync(p('d'), 'buffer')[0]));
err('readdir file', () => fs.readdirSync(p('a.txt')));
err('readdir missing', () => fs.readdirSync(p('nope')));
err('rmdir non-empty', () => fs.rmdirSync(p('d')));
err('rmdir file', () => fs.rmdirSync(p('a.txt')));
err('rm dir without recursive', () => fs.rmSync(p('d')));
err('rm missing', () => fs.rmSync(p('nope')));
err('rm missing force', () => fs.rmSync(p('nope'), { force: true }));
fs.rmSync(p('d'), { recursive: true });
print('rm recursive', fs.existsSync(p('d')));
fs.mkdirSync(p('empty'));
fs.rmdirSync(p('empty'));
print('rmdir', fs.existsSync(p('empty')));
err('rm bad option', () => fs.rmSync(p('a.txt'), { force: 'yes' }));

// unlink, rename, copyFile, access.
fs.writeFileSync(p('u.txt'), 'u');
fs.unlinkSync(p('u.txt'));
print('unlink', fs.existsSync(p('u.txt')));
err('unlink missing', () => fs.unlinkSync(p('u.txt')));
fs.mkdirSync(p('dir2'));
err('unlink dir', () => fs.unlinkSync(p('dir2')));
fs.renameSync(p('x.txt'), p('y.txt'));
print('rename', fs.existsSync(p('x.txt')), fs.readFileSync(p('y.txt'), 'utf8'));
err('rename missing', () => fs.renameSync(p('x.txt'), p('z.txt')));
fs.copyFileSync(p('a.txt'), p('copy.txt'));
print('copyFile', fs.readFileSync(p('copy.txt'), 'utf8'));
err('copyFile excl', () => fs.copyFileSync(p('a.txt'), p('copy.txt'), fs.constants.COPYFILE_EXCL));
err('copyFile missing', () => fs.copyFileSync(p('nope'), p('copy2.txt')));
err('copyFile dir', () => fs.copyFileSync(p('dir2'), p('copy3.txt')));
err('copyFile bad mode', () => fs.copyFileSync(p('a.txt'), p('copy4.txt'), 8));
err('access ok', () => fs.accessSync(p('a.txt'), fs.constants.R_OK | fs.constants.W_OK));
err('access missing', () => fs.accessSync(p('nope')));
fs.chmodSync(p('copy.txt'), 0o444);
print('chmod', (fs.statSync(p('copy.txt')).mode & 0o777).toString(8));
fs.chmodSync(p('copy.txt'), '644');
print('chmod string', (fs.statSync(p('copy.txt')).mode & 0o777).toString(8));
fs.truncateSync(p('copy.txt'), 3);
print('truncate', fs.readFileSync(p('copy.txt'), 'utf8'));
fs.utimesSync(p('copy.txt'), 1000, new Date(2000000));
print('utimes', fs.statSync(p('copy.txt')).mtimeMs, fs.statSync(p('copy.txt')).atimeMs);
fs.linkSync(p('copy.txt'), p('hard.txt'));
print('link', fs.statSync(p('copy.txt')).nlink, fs.readFileSync(p('hard.txt'), 'utf8'));
const tmp = fs.mkdtempSync(p('tmp-'));
print('mkdtemp', /^<tmp>\/tmp-[A-Za-z0-9]{6}$/.test(rel(tmp)), fs.statSync(tmp).isDirectory());

// Errors on missing paths and file-versus-directory mixups.
err('read missing', () => fs.readFileSync(p('nope')));
err('read dir', () => fs.readFileSync(T));
err('write into dir', () => fs.writeFileSync(T, 'x'));
err('write missing dir', () => fs.writeFileSync(p('nope', 'f'), 'x'));
err('stat missing', () => fs.statSync(p('nope')));
err('stat under file', () => fs.statSync(p('a.txt', 'x')));
err('lstat missing', () => fs.lstatSync(p('nope')));
err('realpath missing', () => fs.realpathSync(p('nope', 'deeper')));
err('realpath native missing', () => fs.realpathSync.native(p('nope')));
err('readlink not a link', () => fs.readlinkSync(p('a.txt')));
err('open wx existing', () => fs.openSync(p('a.txt'), 'wx'));
err('open dir for write', () => fs.openSync(T, 'w'));

// Argument validation.
err('bad path type', () => fs.readFileSync(42.5));
err('bad path null', () => fs.statSync(null));
err('null byte', () => fs.statSync('a\u0000b'));
err('bad flag', () => fs.openSync(p('a.txt'), 'bogus'));
err('bad encoding', () => fs.readFileSync(p('a.txt'), 'bogus'));
err('bad mode', () => fs.mkdirSync(p('m'), { mode: 'rwx' }));
err('bad data', () => fs.writeFileSync(p('w'), 42));
err('bad fd', () => fs.closeSync(-1));
err('bad options', () => fs.readFileSync(p('a.txt'), 42));

// File descriptors: open, read, write, positioned I/O, fstat, close.
{
  const fd = fs.openSync(p('fd.txt'), 'w+');
  print('fd', typeof fd, fd > 2);
  print('writeSync buffer', fs.writeSync(fd, Buffer.from('abcdef')));
  print('writeSync string', fs.writeSync(fd, 'XYZ', 1));
  print('writeSync string enc', fs.writeSync(fd, '4142', null, 'hex'));
  const buf = Buffer.alloc(10);
  print('readSync at 0', fs.readSync(fd, buf, 0, 10, 0), buf.toString('utf8', 0, 8));
  const b2 = Buffer.alloc(4);
  print('readSync options', fs.readSync(fd, b2, { position: 2, length: 3 }), b2.toString('utf8', 0, 3));
  print('readSync eof', fs.readSync(fd, Buffer.alloc(4), 0, 4, 100));
  print('fstat', fs.fstatSync(fd).size, fs.fstatSync(fd).isFile());
  fs.ftruncateSync(fd, 2);
  print('ftruncate', fs.fstatSync(fd).size);
  fs.fsyncSync(fd);
  fs.closeSync(fd);
  err('read closed', () => fs.readSync(fd, Buffer.alloc(1), 0, 1, 0));
  err('close closed', () => fs.closeSync(fd));
  err('readSync out of range', () => fs.readSync(0, Buffer.alloc(2), 0, 5, 0));
  const afd = fs.openSync(p('fd.txt'), 'a');
  fs.writeSync(afd, 'Z', 0);
  fs.closeSync(afd);
  print('append fd ignores position', fs.readFileSync(p('fd.txt'), 'utf8'));
  const rfd = fs.openSync(p('a.txt'));
  print('readFileSync fd', fs.readFileSync(rfd, 'utf8'));
  fs.closeSync(rfd);
  const wfd = fs.openSync(p('w.txt'), 'w');
  fs.writeFileSync(wfd, 'via fd');
  fs.appendFileSync(wfd, '+more');
  fs.closeSync(wfd);
  print('writeFileSync fd', fs.readFileSync(p('w.txt'), 'utf8'));
}

// URLs and Buffers as paths.
print('url path', fs.readFileSync(new URL('file://' + p('a.txt')), 'utf8'));
print('buffer path', fs.readFileSync(Buffer.from(p('a.txt')), 'utf8'));

// Constants and the not-implemented stream API.
print('constants', fs.constants.F_OK, fs.constants.R_OK, fs.constants.W_OK, fs.constants.X_OK, fs.constants.COPYFILE_EXCL,
      fs.F_OK === fs.constants.F_OK, typeof fs.constants.O_CREAT);
print('stubs', typeof fs.createReadStream, typeof fs.createWriteStream);
