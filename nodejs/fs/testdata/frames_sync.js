// The node frames of what each sync fs function throws, from its argument checks, the C++ checks of
// its binding and the calls a compound function (readFileSync, writeFileSync, truncateSync,
// realpathSync...) makes; and of what each callback function throws at once, or passes at once to
// its callback.
const fs = require('fs');

const lib = (l) => l.includes('node:') && !l.includes('node:internal/modules/');
const frames = (e) => {
  const lines = String(e && e.stack).split('\n').slice(1).map((l) => l.trim());
  let i = 0;
  while (i < lines.length && !lines[i].includes('node:')) i++;
  const out = [];
  for (; i < lines.length && lib(lines[i]); i++) out.push(lines[i].replace(/^at /, ''));
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0].split(TMP).join('<tmp>');
const show = (label, f) => {
  try {
    f();
    print(label, 'no throw');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};
const noop = () => {};

const dir = `${TMP}/d`;
fs.mkdirSync(dir);
const file = `${dir}/f`;
fs.writeFileSync(file, 'hi');

show('rf badfd', () => fs.readFileSync(99999));
show('rf badfd utf8', () => fs.readFileSync(99999, 'utf8'));
show('rf dir', () => fs.readFileSync(dir));
show('rf dir utf8', () => fs.readFileSync(dir, 'utf8'));
show('rf dir latin1', () => fs.readFileSync(dir, 'latin1'));
show('rf flags', () => fs.readFileSync(file, { flag: 'zz' }));
show('rf flags utf8', () => fs.readFileSync(file, { encoding: 'utf8', flag: 'zz' }));
show('rf flags num', () => fs.readFileSync(file, { flag: 1.5 }));
show('rf path utf8', () => fs.readFileSync({}, 'utf8'));
show('rf missing utf8', () => fs.readFileSync(`${dir}/nope`, 'utf8'));
show('rf symbol', () => fs.readFileSync(Symbol()));
show('rf bigint', () => fs.readFileSync(1n));
show('rf opts type', () => fs.readFileSync(file, 5));
show('rf signal', () => fs.readFileSync(file, { signal: 5 }));
show('rf wronly fd', () => {
  const fd = fs.openSync(`${dir}/w`, 'w');
  try {
    fs.readFileSync(fd);
  } finally {
    fs.closeSync(fd);
  }
});
show('wf dir', () => fs.writeFileSync(dir, 'x'));
show('wf dir buf', () => fs.writeFileSync(dir, Buffer.from('x')));
show('wf badfd buf', () => fs.writeFileSync(99999, Buffer.from('x')));
show('wf badfd empty', () => fs.writeFileSync(99999, ''));
show('wf badfd empty flush', () => fs.writeFileSync(99999, Buffer.alloc(0), { flush: true }));
show('wf negfd buf', () => fs.writeFileSync(-1, Buffer.from('x')));
show('wf negfd', () => fs.writeFileSync(-1, 'x'));
show('wf flags', () => fs.writeFileSync(`${dir}/g`, 'x', { flag: 'zz' }));
show('wf flags buf', () => fs.writeFileSync(`${dir}/g`, Buffer.from('x'), { flag: 'zz' }));
show('wf mode', () => fs.writeFileSync(`${dir}/g`, 'x', { mode: 'z' }));
show('wf mode buf', () => fs.writeFileSync(`${dir}/g`, Buffer.from('x'), { mode: 'z' }));
show('wf flush', () => fs.writeFileSync(`${dir}/g`, 'x', { flush: 5 }));
show('wf path', () => fs.writeFileSync({}, 'x'));
show('wf path buf', () => fs.writeFileSync({}, Buffer.from('x')));
show('wf enc', () => fs.writeFileSync(`${dir}/g`, 'x', { encoding: 'bogus' }));
show('wf rdonly fd', () => {
  const fd = fs.openSync(file, 'r');
  try {
    fs.writeFileSync(fd, Buffer.from('x'));
  } finally {
    fs.closeSync(fd);
  }
});
show('wf rdonly fd str', () => {
  const fd = fs.openSync(file, 'r');
  try {
    fs.writeFileSync(fd, 'x');
  } finally {
    fs.closeSync(fd);
  }
});
show('af dir', () => fs.appendFileSync(dir, 'x'));
show('af dir buf', () => fs.appendFileSync(dir, Buffer.from('x')));
show('af badfd buf', () => fs.appendFileSync(99999, Buffer.from('x')));
show('af data', () => fs.appendFileSync(`${dir}/g`, 5));
show('af opts', () => fs.appendFileSync(`${dir}/g`, 'x', 5));
show('trunc dir', () => fs.truncateSync(dir));
show('trunc len', () => fs.truncateSync(file, 'x'));
show('ftrunc len', () => fs.ftruncateSync(0, 'x'));
show('ftrunc type', () => fs.ftruncateSync('x'));
show('fstat type', () => fs.fstatSync('x'));
show('fstat null', () => fs.fstatSync(0, null));
show('fsync type', () => fs.fsyncSync('x'));
show('fdatasync type', () => fs.fdatasyncSync(-1));
show('fchmod type', () => fs.fchmodSync('x', 0o644));
show('fchmod mode', () => fs.fchmodSync(0, 'z'));
show('fchmod mode range', () => fs.fchmodSync(0, 1.5));
show('fchown type', () => fs.fchownSync('x', 1, 1));
show('fchown uid', () => fs.fchownSync(0, 'x', 1));
show('fchown gid', () => fs.fchownSync(0, 1, 'x'));
show('futimes type', () => fs.futimesSync('x', 1, 1));
show('futimes time', () => fs.futimesSync(0, 'x', 1));
show('readSync type', () => fs.readSync('x', Buffer.alloc(1)));
show('readSync buf', () => fs.readSync(0, 5));
show('readSync bigint', () => fs.readSync(0, Buffer.alloc(1), 0, 1n));
show('writeSync type', () => fs.writeSync('x', 'a'));
show('writeSync data', () => fs.writeSync(0, 5));
show('openSync mode', () => fs.openSync(file, 'r', 'z'));
show('openSync flags num', () => fs.openSync(file, 1.5));
show('closeSync type', () => fs.closeSync('x'));
show('closeSync range', () => fs.closeSync(-1));
show('existsSync', () => fs.existsSync({}));
show('accessSync mode', () => fs.accessSync(file, 'x'));
show('statSync opts', () => fs.statSync(file, 5));
show('statSync null', () => fs.statSync(file, null));
show('statSync path', () => fs.statSync({}));
show('lstatSync path', () => fs.lstatSync({}));
show('statfsSync null', () => fs.statfsSync(file, null));
show('mkdirSync rec', () => fs.mkdirSync(`${dir}/m`, { recursive: 5 }));
show('mkdirSync mode2', () => fs.mkdirSync(`${dir}/m`, 'z'));
show('readdirSync enc', () => fs.readdirSync(dir, { encoding: 'bogus' }));
show('readdirSync rec', () => fs.readdirSync(dir, { recursive: 5 }));
show('rmSync dir', () => fs.rmSync(dir));
show('rmSync opts', () => fs.rmSync(dir, { recursive: 5 }));
show('rmdirSync opts', () => fs.rmdirSync(dir, { maxRetries: 'x' }));
show('rmdirSync notempty', () => fs.rmdirSync(dir));
show('renameSync dest', () => fs.renameSync(file, {}));
show('linkSync', () => fs.linkSync(`${dir}/nope`, `${dir}/l`));
show('symlinkSync', () => fs.symlinkSync('x', file));
show('symlinkSync type', () => fs.symlinkSync('x', `${dir}/s`, 'bogus'));
show('symlinkSync target', () => fs.symlinkSync({}, `${dir}/s`));
show('chmodSync mode', () => fs.chmodSync(file, 'z'));
show('chmodSync path', () => fs.chmodSync({}, 0o644));
show('chownSync uid', () => fs.chownSync(file, 'x', 1));
show('lchownSync path', () => fs.lchownSync({}, 1, 1));
show('utimesSync time', () => fs.utimesSync(file, 'x', 1));
show('lutimesSync time', () => fs.lutimesSync(file, 1, 'x'));
show('mkdtempSync opts', () => fs.mkdtempSync(`${dir}/t`, { encoding: 'bogus' }));
show('copyFileSync mode', () => fs.copyFileSync(file, `${dir}/c`, 'x'));
show('readlinkSync notlink', () => fs.readlinkSync(file));
show('realpathSync loop', () => {
  fs.symlinkSync('a', `${dir}/b`);
  fs.symlinkSync('b', `${dir}/a`);
  fs.realpathSync(`${dir}/a`);
});
// on fs: see frames.js's realpathSync.native
show('realpathSync.native opts', () => fs.realpathSync.native.call(fs, dir, { encoding: 'bogus' }));
show('realpathSync opts', () => fs.realpathSync(dir, { encoding: 'bogus' }));
show('opendirSync', () => fs.opendirSync({}));
show('readvSync', () => fs.readvSync(0, 5));
show('readvSync type', () => fs.readvSync('x', []));
show('writevSync', () => fs.writevSync(99999, [Buffer.from('x')]));
show('writevSync bufs', () => fs.writevSync(0, [5]));

const fd = fs.openSync(file, 'r+');
show('access path', () => fs.access({}, noop));
show('access cb', () => fs.access(file, 5));
show('access mode', () => fs.access(file, 'x', noop));
show('exists cb', () => fs.exists(file));
show('exists cb throws', () => fs.exists({}, () => {
  throw new Error('from the callback');
}));
show('readFile cb', () => fs.readFile(file));
show('readFile opts', () => fs.readFile(file, 5, noop));
show('readFile bigint', () => fs.readFile(1n, noop));
show('readFile flags', () => fs.readFile(file, { flag: 'zz' }, noop));
show('readFile path', () => fs.readFile({}, noop));
show('read type', () => fs.read('x', Buffer.alloc(1), 0, 1, 0, noop));
show('read options', () => fs.read(fd, Buffer.alloc(1), 5, noop));
show('read buffer', () => fs.read(fd, 5, 0, 1, 0, noop));
show('read cb', () => fs.read(fd, Buffer.alloc(1), 0, 1, 0));
show('read offset', () => fs.read(fd, Buffer.alloc(1), 'x', 1, 0, noop));
show('read bigint', () => fs.read(fd, Buffer.alloc(1), 0, 1n, 0, noop));
show('read empty', () => fs.read(fd, Buffer.alloc(0), 0, 1, 0, noop));
show('read length', () => fs.read(fd, Buffer.alloc(1), 0, 5, 0, noop));
show('read position', () => fs.read(fd, Buffer.alloc(1), 0, 1, 'x', noop));
show('readv type', () => fs.readv('x', [], noop));
show('readv bufs', () => fs.readv(fd, 5, noop));
show('readv cb', () => fs.readv(fd, []));
show('writev type', () => fs.writev('x', [], noop));
show('writev bufs', () => fs.writev(fd, [5], noop));
show('writev cb', () => fs.writev(fd, []));
show('fstat cb', () => fs.fstat(fd));
show('fstat null', () => fs.fstat(fd, null, noop));
show('fstat fd', () => fs.fstat('x', noop));
show('lstat path', () => fs.lstat({}, noop));
show('lstat null', () => fs.lstat(file, null, noop));
show('stat cb', () => fs.stat(file));
show('stat null', () => fs.stat({}, null, noop));
show('stat path', () => fs.stat({}, noop));
show('statfs cb', () => fs.statfs(file));
show('statfs path', () => fs.statfs({}, noop));
show('statfs null', () => fs.statfs(file, null, noop));
show('rm path', () => fs.rm({}, noop));
show('rm opts', () => fs.rm(file, { recursive: 5 }, noop));
show('writeFile cb', () => fs.writeFile(file, 'x'));
show('writeFile opts', () => fs.writeFile(file, 'x', 5, noop));
show('writeFile flush', () => fs.writeFile(file, 'x', { flush: 5 }, noop));
show('writeFile data', () => fs.writeFile(file, 5, noop));
show('writeFile bigint', () => fs.writeFile(1n, 'x', noop));
show('writeFile negfd', () => fs.writeFile(-1, 'x', noop));
show('writeFile flags', () => fs.writeFile(file, 'x', { flag: 'zz' }, noop));
show('writeFile mode', () => fs.writeFile(file, 'x', { mode: 1.5 }, noop));
show('writeFile path', () => fs.writeFile({}, 'x', noop));
show('appendFile cb', () => fs.appendFile(file, 'x'));
show('appendFile opts', () => fs.appendFile(file, 'x', 5, noop));
show('appendFile path', () => fs.appendFile({}, 'x', noop));
show('appendFile negfd', () => fs.appendFile(-1, 'x', noop));
show('truncate len', () => fs.truncate(file, 'x', noop));
show('truncate cb', () => fs.truncate(file, 0));
show('truncate path', () => fs.truncate({}, noop));
show('ftruncate len', () => fs.ftruncate(fd, 'x', noop));
show('ftruncate cb', () => fs.ftruncate(fd, 0));
show('ftruncate fd', () => fs.ftruncate('x', 0, noop));
show('fsync cb', () => fs.fsync(fd));
show('fsync fd', () => fs.fsync('x', noop));
show('fdatasync cb', () => fs.fdatasync(fd));
show('fdatasync fd', () => fs.fdatasync(-1, noop));
show('chmod path', () => fs.chmod({}, 0o644, noop));
show('chmod mode', () => fs.chmod(file, 1.5, noop));
show('chmod cb', () => fs.chmod(file, 0o644));
show('fchmod mode', () => fs.fchmod(fd, 1.5, noop));
show('fchmod cb', () => fs.fchmod(fd, 0o644));
show('fchmod fd', () => fs.fchmod('x', 0o644, noop));
show('chown cb', () => fs.chown(file, 1, 1));
show('chown path', () => fs.chown({}, 1, 1, noop));
show('chown uid', () => fs.chown(file, 'x', 1, noop));
show('chown gid', () => fs.chown(file, 1, 'x', noop));
show('lchown path', () => fs.lchown({}, 1, 1, noop));
show('fchown uid', () => fs.fchown(fd, 'x', 1, noop));
show('fchown cb', () => fs.fchown(fd, 1, 1));
show('fchown fd', () => fs.fchown('x', 1, 1, noop));
show('utimes cb', () => fs.utimes(file, 1, 1));
show('utimes path', () => fs.utimes({}, 1, 1, noop));
show('utimes atime', () => fs.utimes(file, 'x', 1, noop));
show('utimes mtime', () => fs.utimes(file, 1, 'x', noop));
show('lutimes mtime', () => fs.lutimes(file, 1, 'x', noop));
show('futimes atime', () => fs.futimes(fd, 'x', 1, noop));
show('futimes cb', () => fs.futimes(fd, 1, 1));
show('futimes fd', () => fs.futimes('x', 1, 1, noop));
show('symlink cb', () => fs.symlink('x', `${dir}/s`, 5));
show('symlink type', () => fs.symlink('x', `${dir}/s`, 'bogus', noop));
show('symlink target', () => fs.symlink({}, `${dir}/s`, noop));
show('symlink path', () => fs.symlink('x', {}, noop));

const aborted = AbortSignal.abort();
const toCallback = (label) => (e) => print(label, head(e), '|', frames(e));
show('readFile aborted', () => fs.readFile(file, { signal: aborted }, toCallback('readFile aborted cb')));
show('writeFile aborted', () => fs.writeFile(file, 'x', { signal: aborted }, toCallback('writeFile aborted cb')));
show('writeFile fd aborted', () => fs.writeFile(fd, 'x', { signal: aborted }, toCallback('writeFile fd aborted cb')));
show('appendFile aborted', () => fs.appendFile(file, 'x', { signal: aborted }, toCallback('appendFile aborted cb')));
fs.closeSync(fd);
