// fs.promises' functions check their arguments in their own order, which is not always their
// callback form's: each function with a bad argument in each place (and two at once), the error it
// rejects with; then the functions fs gained with it (fchown, lutimes, readv, statfs, fdatasync,
// lchmod) in their callback and sync forms. node 23 aborts on promises.statfs of a non-path (it skips
// getValidatedPath); warp checks the path as the callback form does, so that call is left out.
'use strict';
const fs = require('fs');
const fsp = fs.promises;
const path = require('path');
const util = require('util');

const dir = fs.mkdtempSync(path.join(TMP, 'pa-'));
const mask = (s) => String(s).split(path.toNamespacedPath(dir)).join('<dir>').split(dir).join('<dir>');
const f = path.join(dir, 'f');
const g = path.join(dir, 'g');
const link = path.join(dir, 'link');
fs.writeFileSync(f, 'abc');
fs.symlinkSync('f', link);
const show = (e) => mask(`${e.name} ${e.code}${e.syscall ? ' ' + e.syscall : ''}: ${e.message}`);
const value = (v) => mask(util.inspect(typeof v === 'string' ? mask(v) : v, { depth: 0, breakLength: Infinity }));

async function step(name, fn) {
  try {
    print(`${name}: ok ${value(await fn())}`);
  } catch (e) {
    print(`${name}: ${show(e)}`);
  }
}

function callback(name, fn) {
  return new Promise((resolve) => {
    try {
      fn((e, ...rest) => {
        print(`${name}: ${e ? show(e) : 'ok ' + rest.map((v) => value(v)).join(' ')}`);
        resolve();
      });
    } catch (e) {
      print(`${name}: throws ${show(e)}`);
      resolve();
    }
  });
}

function sync(name, fn) {
  try {
    print(`${name}: ok ${value(fn())}`);
  } catch (e) {
    print(`${name}: throws ${show(e)}`);
  }
}

(async () => {
  print(Object.keys(fsp).filter((k) => !['cp', 'glob', 'opendir', 'watch'].includes(k)).map((k) =>
    `${k}:${typeof fsp[k] === 'function' ? fsp[k].length : typeof fsp[k]}`).join(' '));

  await step('access path', () => fsp.access(1));
  await step('access mode', () => fsp.access(f, 'x'));
  await step('access mode 8', () => fsp.access(f, 8));
  await step('access both', () => fsp.access(1, 'x'));
  await step('access ok', () => fsp.access(f, fs.constants.R_OK));
  await step('copyFile src', () => fsp.copyFile(1, g));
  await step('copyFile dest', () => fsp.copyFile(f, 1));
  await step('copyFile mode', () => fsp.copyFile(f, g, 'x'));
  await step('copyFile mode 9', () => fsp.copyFile(f, g, 9));
  await step('copyFile all', () => fsp.copyFile(1, 2, 'x'));
  await step('open path', () => fsp.open(1));
  await step('open flags', () => fsp.open(f, 'q'));
  await step('open flags 1.5', () => fsp.open(f, 1.5));
  await step('open mode', () => fsp.open(f, 'r', 'z'));
  await step('open all', () => fsp.open(1, 'q', 'z'));
  await step('rename old', () => fsp.rename(1, g));
  await step('rename new', () => fsp.rename(f, 1));
  await step('truncate path', () => fsp.truncate(1));
  await step('truncate len', () => fsp.truncate(f, 'x'));
  await step('truncate missing len', () => fsp.truncate(g, 'x'));
  await step('truncate ok', async () => { await fsp.truncate(f, 2); return fs.readFileSync(f, 'latin1'); });
  await step('rm path', () => fsp.rm(1));
  await step('rm options', () => fsp.rm(g, 1));
  await step('rm force', () => fsp.rm(g, { force: 'x' }));
  await step('rmdir path', () => fsp.rmdir(1));
  await step('rmdir options', () => fsp.rmdir(g, 1));
  await step('rmdir retryDelay', () => fsp.rmdir(g, { retryDelay: -1 }));
  await step('rmdir both', () => fsp.rmdir(1, 1));
  await step('mkdir path', () => fsp.mkdir(1));
  await step('mkdir recursive', () => fsp.mkdir(g, { recursive: 'x' }));
  await step('mkdir mode', () => fsp.mkdir(g, { mode: 'z' }));
  await step('mkdir mode string', () => fsp.mkdir(g, 'z'));
  await step('mkdir all', () => fsp.mkdir(1, { recursive: 'x', mode: 'z' }));
  await step('mkdir recursive ok', () => fsp.mkdir(path.join(dir, 'd', 'e'), { recursive: true }));
  await step('readdir path', () => fsp.readdir(1));
  await step('readdir options', () => fsp.readdir(dir, 1));
  await step('readdir encoding', () => fsp.readdir(dir, 'bogus'));
  await step('readdir recursive yes', async () => (await fsp.readdir(dir, { recursive: 'yes' })).sort());
  await step('readdir types', async () => (await fsp.readdir(dir, { withFileTypes: true })).map((d) => d.name).sort());
  await step('readlink path', () => fsp.readlink(1));
  await step('readlink options', () => fsp.readlink(link, 1));
  await step('readlink buffer', () => fsp.readlink(link, 'buffer'));
  await step('symlink type', () => fsp.symlink(f, g, 'x'));
  await step('symlink target', () => fsp.symlink(1, g));
  await step('symlink path', () => fsp.symlink(f, 1));
  await step('symlink all', () => fsp.symlink(1, 2, 'x'));
  await step('lstat path', () => fsp.lstat(1));
  await step('lstat null', () => fsp.lstat(link, null));
  await step('lstat both', () => fsp.lstat(1, null));
  await step('stat null', () => fsp.stat(f, null));
  await step('stat bigint', async () => typeof (await fsp.stat(f, { bigint: true })).size);
  await step('statfs null', () => fsp.statfs(f, null));
  await step('statfs', async () => Object.entries(await fsp.statfs(f)).map(([k, v]) => `${k}:${typeof v}`).join());
  await step('statfs bigint', async () => Object.entries(await fsp.statfs(f, { bigint: true })).map(([k, v]) => `${k}:${typeof v}`).join());
  await step('statfs class', async () => (await fsp.statfs(f)).constructor.name);
  await step('link existing', () => fsp.link(1, g));
  await step('link new', () => fsp.link(f, 1));
  await step('unlink path', () => fsp.unlink(1));
  await step('chmod path', () => fsp.chmod(1, 0o644));
  await step('chmod mode', () => fsp.chmod(f, 'z'));
  await step('chmod both', () => fsp.chmod(1, 'z'));
  await step('lchmod', () => fsp.lchmod(link, 0o644));
  await step('lchown path', () => fsp.lchown(1, 0, 0));
  await step('lchown uid', () => fsp.lchown(link, 'x', 0));
  await step('lchown gid', () => fsp.lchown(link, -1, -2));
  await step('chown both', () => fsp.chown(1, 'x', 0));
  await step('chown uid', () => fsp.chown(f, 2 ** 32, 0));
  await step('utimes path', () => fsp.utimes(1, 0, 0));
  await step('utimes atime', () => fsp.utimes(f, 'x', 0));
  await step('utimes mtime', () => fsp.utimes(f, 0, {}));
  await step('lutimes path', () => fsp.lutimes(1, 0, 0));
  await step('lutimes atime', () => fsp.lutimes(link, 'x', 0));
  await step('lutimes ok', async () => {
    await fsp.lutimes(link, 1000, 2000);
    const s = fs.lstatSync(link);
    return [s.atimeMs, s.mtimeMs];
  });
  await step('lutimes missing', () => fsp.lutimes(g, 1, 1));
  await step('realpath path', () => fsp.realpath(1));
  await step('realpath options', () => fsp.realpath(link, 1));
  await step('realpath encoding', () => fsp.realpath(link, 'bogus'));
  await step('mkdtemp prefix', () => fsp.mkdtemp(1));
  await step('mkdtemp options', () => fsp.mkdtemp(path.join(dir, 't-'), 1));
  await step('mkdtemp both', () => fsp.mkdtemp(1, 1));

  await callback('fchown uid', (cb) => fs.fchown(0, 'x', 0, cb));
  await callback('fchown cb', (cb) => fs.fchown(0, 0, 0, 'x'));
  await callback('fchown fd', (cb) => fs.fchown('x', 0, 0, cb));
  sync('fchownSync gid', () => fs.fchownSync(0, 0, 'x'));
  sync('fchownSync fd', () => fs.fchownSync(-1, 0, 0));
  await callback('lutimes cb', (cb) => fs.lutimes(1, 0, 0, 'x'));
  await callback('lutimes path', (cb) => fs.lutimes(1, 0, 0, cb));
  await callback('lutimes time', (cb) => fs.lutimes(link, 'x', 0, cb));
  await callback('lutimes missing', (cb) => fs.lutimes(g, 1, 1, cb));
  sync('lutimesSync', () => { fs.lutimesSync(link, 3000, 4000); const s = fs.lstatSync(link); return [s.atimeMs, s.mtimeMs]; });
  sync('lutimesSync time', () => fs.lutimesSync(link, 0, 'x'));
  const fd = fs.openSync(f, 'r+');
  fs.writeFileSync(f, 'hello world');
  {
    const a = Buffer.alloc(3), b = Buffer.alloc(4);
    await callback('readv', (cb) => fs.readv(fd, [a, b], 0, (e, n, bufs) => cb(e, n, bufs === undefined ? 'none' : bufs.map(String))));
    await callback('readv no position', (cb) => fs.readv(fd, [Buffer.alloc(2)], (e, n, bufs) => cb(e, n, bufs.map(String))));
  }
  await callback('readv fd', (cb) => fs.readv('x', [], 0, cb));
  await callback('readv buffers', (cb) => fs.readv(fd, [1], 0, cb));
  await callback('readv cb', (cb) => fs.readv(fd, [], 0, 'x'));
  sync('readvSync', () => { const a = Buffer.alloc(5), b = Buffer.alloc(20); const n = fs.readvSync(fd, [a, b], 6); return [n, String(a), String(b.subarray(0, n - 5))]; });
  sync('readvSync buffers', () => fs.readvSync(fd, 'x'));
  sync('readvSync end', () => fs.readvSync(fd, [Buffer.alloc(4)], 100));
  await callback('fdatasync', (cb) => fs.fdatasync(fd, cb));
  await callback('fdatasync cb', (cb) => fs.fdatasync(fd));
  await callback('fdatasync fd', (cb) => fs.fdatasync('x', cb));
  sync('fdatasyncSync', () => fs.fdatasyncSync(fd));
  sync('fdatasyncSync fd', () => fs.fdatasyncSync(-1));
  print('distinct', fs.fdatasync !== fs.fsync, fs.fdatasync.name, fs.fdatasyncSync.name);
  await callback('statfs', (cb) => fs.statfs(f, (e, s) => cb(e, Object.keys(s).join())));
  await callback('statfs options', (cb) => fs.statfs(f, { bigint: true }, (e, s) => cb(e, typeof s.bsize)));
  await callback('statfs cb', (cb) => fs.statfs(f));
  await callback('statfs path', (cb) => fs.statfs(1, cb));
  await callback('statfs missing', (cb) => fs.statfs(g, cb));
  sync('statfsSync', () => { const s = fs.statfsSync(f); return [s.bsize > 0, s.blocks >= s.bfree, s.constructor.name]; });
  sync('statfsSync path', () => fs.statfsSync(1));
  sync('statfsSync null', () => fs.statfsSync(f, null));
  sync('statfsSync missing', () => fs.statfsSync(g));
  fs.closeSync(fd);
  print('lchmod', typeof fs.lchmod, typeof fs.lchmodSync, 'lchmod' in fs);
  fs.rmSync(dir, { recursive: true });
})();
