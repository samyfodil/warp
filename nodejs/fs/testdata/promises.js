// fs.promises and FileHandle. TMP is a fresh empty directory.
const fs = require('fs');
const fsp = require('fs/promises');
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
  if (v && typeof v === 'object') return `{${Object.keys(v).map((k) => `${k}:${fmt(v[k])}`).join(',')}}`;
  return String(v);
}

async function t(label, f) {
  try {
    print(label, 'ok', fmt(await f()));
  } catch (e) {
    print(label, 'rejected', fmt(e));
  }
}

async function main() {
  print('same object', fsp === fs.promises, require('node:fs/promises') === fsp, typeof fsp.constants);
  await t('writeFile', () => fsp.writeFile(p('a.txt'), 'hello'));
  await t('readFile', () => fsp.readFile(p('a.txt')));
  await t('readFile utf8', () => fsp.readFile(p('a.txt'), 'utf8'));
  await t('appendFile', () => fsp.appendFile(p('a.txt'), '!'));
  await t('readFile appended', () => fsp.readFile(p('a.txt'), { encoding: 'utf8' }));
  await t('readFile missing', () => fsp.readFile(p('nope')));
  await t('stat', () => fsp.stat(p('a.txt')));
  await t('stat missing', () => fsp.stat(p('nope')));
  await t('lstat', () => fsp.lstat(T));
  await t('access', () => fsp.access(p('a.txt')));
  await t('access missing', () => fsp.access(p('nope')));
  await t('mkdir recursive', async () => rel(await fsp.mkdir(p('d', 'e'), { recursive: true })));
  await t('mkdir existing', () => fsp.mkdir(p('d')));
  await t('writeFile nested', () => fsp.writeFile(p('d', 'e', 'x'), Buffer.from([1, 2, 3])));
  await t('readdir', () => fsp.readdir(T));
  await t('readdir types', () => fsp.readdir(p('d'), { withFileTypes: true }));
  await t('readdir recursive', () => fsp.readdir(p('d'), { recursive: true }));
  await t('copyFile', () => fsp.copyFile(p('a.txt'), p('b.txt')));
  await t('copyFile excl', () => fsp.copyFile(p('a.txt'), p('b.txt'), fs.constants.COPYFILE_EXCL));
  await t('rename', () => fsp.rename(p('b.txt'), p('c.txt')));
  await t('unlink', () => fsp.unlink(p('c.txt')));
  await t('unlink missing', () => fsp.unlink(p('c.txt')));
  await t('symlink', () => fsp.symlink(p('a.txt'), p('l')));
  await t('readlink', () => fsp.readlink(p('l')));
  await t('realpath', () => fsp.realpath(p('l')));
  await t('chmod', () => fsp.chmod(p('a.txt'), 0o640));
  await t('mode', async () => ((await fsp.stat(p('a.txt'))).mode & 0o777).toString(8));
  await t('truncate', () => fsp.truncate(p('a.txt'), 2));
  await t('utimes', () => fsp.utimes(p('a.txt'), 1, 2));
  await t('mtime', async () => (await fsp.stat(p('a.txt'))).mtimeMs);
  await t('mkdtemp', async () => /^<tmp>\/x-.{6}$/.test(rel(await fsp.mkdtemp(p('x-')))));
  await t('rm dir', () => fsp.rm(p('d')));
  await t('rm recursive', () => fsp.rm(p('d'), { recursive: true }));
  await t('rmdir missing', () => fsp.rmdir(p('d')));
  await t('rm force', () => fsp.rm(p('d'), { force: true }));
  await t('bad arg rejects', () => fsp.readFile(42.5));
  await t('bad flag rejects', () => fsp.open(p('a.txt'), 'bogus'));

  // FileHandle.
  const fh = await fsp.open(p('fh.txt'), 'w+');
  print('filehandle', typeof fh.fd, fh.fd > 2, fh instanceof require('events'));
  await t('fh.write', () => fh.write(Buffer.from('hello world')));
  await t('fh.write string', () => fh.write('HE', 0));
  await t('fh.read', () => fh.read(Buffer.alloc(5), 0, 5, 0));
  await t('fh.read options', () => fh.read({ buffer: Buffer.alloc(3), position: 6 }));
  await t('fh.readFile', async () => {
    const other = await fsp.open(p('fh.txt'));
    try { return await other.readFile('utf8'); } finally { await other.close(); }
  });
  await t('fh.stat', () => fh.stat());
  await t('fh.truncate', () => fh.truncate(4));
  await t('fh.sync', () => fh.sync());
  await t('fh.close', () => fh.close());
  await t('fh.fd after close', () => fh.fd);
  await t('fh.close twice', () => fh.close());
  await t('fh.read closed', () => fh.read(Buffer.alloc(1), 0, 1, 0));
  const w = await fsp.open(p('w.txt'), 'w');
  await t('fh.writeFile', () => w.writeFile('written via handle'));
  await w.close();
  await t('readFile w', () => fsp.readFile(p('w.txt'), 'utf8'));
  await t('open missing', () => fsp.open(p('nope', 'x')));

  // Many at once.
  await t('all', async () => {
    await Promise.all(Array.from({ length: 16 }, (_, i) => fsp.writeFile(p(`n${i}`), 'v' + i)));
    return (await Promise.all(Array.from({ length: 16 }, (_, i) => fsp.readFile(p(`n${i}`), 'utf8')))).join(',');
  });
}

main().then(() => print('done'), (e) => print('main failed', e.stack));
