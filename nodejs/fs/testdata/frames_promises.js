// The node frames of what fs.promises' functions and FileHandle's methods reject with: their checks'
// errors, their binding's failures (async frames) and a closed handle's.
const fs = require('fs');
const fsp = require('fs/promises');

const lib = (l) => l.includes('node:') && !l.includes('node:internal/modules/');
const frames = (e) => {
  const lines = String(e && e.stack).split('\n').slice(1).map((l) => l.trim());
  let i = 0;
  while (i < lines.length && !lines[i].includes('node:')) i++;
  const out = [];
  for (; i < lines.length && lib(lines[i]); i++) out.push(lines[i].replace(/^at /, ''));
  return out.join(' | ');
};
const head = (e) => String(e.stack).split('\n')[0].split(TMP).join('<tmp>').replace(/\/t\w{6}'/, "/tXXXXXX'");

const dir = `${TMP}/d`;
fs.mkdirSync(dir);
const file = `${dir}/f`;
fs.writeFileSync(file, 'hello');
const missing = `${dir}/nope/x`;

const show = async (label, f) => {
  try {
    await f();
    print(label, 'ok');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};

(async () => {
  const h = await fsp.open(file, 'r+');
  const closed = await fsp.open(file);
  await closed.close();
  const dh = await fsp.open(dir);
  const cases = [
    ['access err', () => fsp.access(missing)],
    ['access badpath', () => fsp.access(1)],
    ['access badmode', () => fsp.access(file, 'x')],
    ['appendFile err', () => fsp.appendFile(missing, 'x')],
    ['appendFile baddata', () => fsp.appendFile(file, 1)],
    ['chmod err', () => fsp.chmod(missing, 0o644)],
    ['chmod badmode', () => fsp.chmod(file, 'x')],
    ['chown err', () => fsp.chown(missing, 1, 1)],
    ['chown baduid', () => fsp.chown(file, 'x', 1)],
    ['copyFile err', () => fsp.copyFile(missing, `${dir}/c`)],
    ['copyFile badmode', () => fsp.copyFile(file, `${dir}/c`, 'x')],
    ['lchown err', () => fsp.lchown(missing, 1, 1)],
    ['link err', () => fsp.link(missing, `${dir}/l`)],
    ['lstat err', () => fsp.lstat(missing)],
    ['lutimes err', () => fsp.lutimes(missing, 1, 1)],
    ['mkdir err', () => fsp.mkdir(missing)],
    ['mkdir recursive err', () => fsp.mkdir(`${file}/x`, { recursive: true })],
    ['mkdir badmode', () => fsp.mkdir(`${dir}/m`, { mode: 'x' })],
    ['mkdtemp err', () => fsp.mkdtemp(`${missing}/t`)],
    ['open err', () => fsp.open(missing)],
    ['open badflags', () => fsp.open(file, 'zz')],
    ['opendir err', () => fsp.opendir(missing)],
    ['readdir err', () => fsp.readdir(missing)],
    ['readdir recursive err', () => fsp.readdir(missing, { recursive: true })],
    ['readdir types err', () => fsp.readdir(missing, { withFileTypes: true })],
    ['readFile err', () => fsp.readFile(missing)],
    ['readFile utf8 err', () => fsp.readFile(missing, 'utf8')],
    ['readFile dir', () => fsp.readFile(dir)],
    ['readFile aborted', () => fsp.readFile(file, { signal: AbortSignal.abort() })],
    ['readFile abort later', () => {
      const ac = new AbortController();
      const p = fsp.readFile(file, { signal: ac.signal });
      ac.abort();
      return p;
    }],
    ['readlink err', () => fsp.readlink(missing)],
    ['realpath err', () => fsp.realpath(missing)],
    ['rename err', () => fsp.rename(missing, `${dir}/r`)],
    ['rm err', () => fsp.rm(missing)],
    ['rm dir', () => fsp.rm(dir)],
    ['rmdir err', () => fsp.rmdir(missing)],
    ['stat err', () => fsp.stat(missing)],
    ['statfs err', () => fsp.statfs(missing)],
    ['symlink err', () => fsp.symlink('f', missing)],
    ['symlink badtype', () => fsp.symlink('f', `${dir}/s`, 'x')],
    ['truncate err', () => fsp.truncate(missing)],
    ['unlink err', () => fsp.unlink(missing)],
    ['utimes err', () => fsp.utimes(missing, 1, 1)],
    ['writeFile err', () => fsp.writeFile(missing, 'x')],
    ['writeFile aborted', () => fsp.writeFile(file, 'x', { signal: AbortSignal.abort() })],
    ['writeFile baddata', () => fsp.writeFile(file, 1)],
    ['fh read closed', () => closed.read(Buffer.alloc(1), 0, 1, 0)],
    ['fh readv closed', () => closed.readv([Buffer.alloc(1)])],
    ['fh write closed', () => closed.write('x')],
    ['fh writev closed', () => closed.writev([Buffer.from('x')])],
    ['fh stat closed', () => closed.stat()],
    ['fh truncate closed', () => closed.truncate()],
    ['fh sync closed', () => closed.sync()],
    ['fh datasync closed', () => closed.datasync()],
    ['fh chmod closed', () => closed.chmod(0o644)],
    ['fh chown closed', () => closed.chown(1, 1)],
    ['fh utimes closed', () => closed.utimes(1, 1)],
    ['fh readFile closed', () => closed.readFile()],
    ['fh writeFile closed', () => closed.writeFile('x')],
    ['fh appendFile closed', () => closed.appendFile('x')],
    ['fh close closed', () => closed.close()],
    ['fh read badbuf', () => h.read('x', 0, 1)],
    ['fh read badoffset', () => h.read(Buffer.alloc(1), -1)],
    ['fh write badbuf', () => h.write(1)],
    ['fh truncate badlen', () => h.truncate('x')],
    ['fh chmod badmode', () => h.chmod('x')],
    ['fh utimes badtime', () => h.utimes('x', 1)],
    ['fh readFile aborted', () => h.readFile({ signal: AbortSignal.abort() })],
    ['fh writeFile aborted', () => h.writeFile('x', { signal: AbortSignal.abort() })],
    ['fh read dir', () => dh.read(Buffer.alloc(1), 0, 1, 0)],
    ['fh readFile dir', () => dh.readFile()],
    ['fh write dir', () => dh.write('x')],
  ];
  for (const [label, f] of cases) await show(label, f);
  await h.close();
  await dh.close();
})();
