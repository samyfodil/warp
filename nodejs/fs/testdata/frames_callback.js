// The node frames each callback function's callback runs under, on success and on failure, and the
// frames of the error it gets.
const fs = require('fs');

const lib = (l) => l.includes('node:') && !l.includes('node:internal/modules/');
// The V8 of node 23 names a method call on a function "Function" (at Function.concat); V8 14, whose
// stack traces warp's engine has, names it by the function's name (at Buffer.concat).
const v8Name = (l) => l.replace(/^Function\.(?=\S+ \(node:buffer:)/, 'Buffer.');
const frames = (e) => {
  const lines = String(e && e.stack).split('\n').slice(1).map((l) => l.trim());
  let i = 0;
  while (i < lines.length && !lines[i].includes('node:')) i++;
  const out = [];
  for (; i < lines.length && lib(lines[i]); i++) out.push(v8Name(lines[i].replace(/^at /, '')));
  return out.join(' | ');
};
const head = (e) => (e ? String(e.stack).split('\n')[0].split(TMP).join('<tmp>').replace(/\/t\w{6}'/, "/tXXXXXX'") : String(e));
const here = () => frames(new Error());

const dir = `${TMP}/d`;
fs.mkdirSync(dir);
const file = `${dir}/f`;
fs.writeFileSync(file, 'hello');
const missing = `${dir}/nope/x`;

// run calls f with a callback that prints what it gets and where it runs, and resolves once it ran.
const run = (label, f) => new Promise((resolve) => {
  f((e) => {
    print(label, head(e), '|', e ? frames(e) : '', '|', here());
    resolve();
  });
});

(async () => {
  const fd = fs.openSync(file, 'r+');
  const cases = [
    ['access', (cb) => fs.access(file, cb)],
    ['access err', (cb) => fs.access(missing, cb)],
    ['exists', (cb) => fs.exists(file, () => cb(null))],
    ['readFile', (cb) => fs.readFile(file, cb)],
    ['readFile err', (cb) => fs.readFile(missing, cb)],
    ['readFile dir', (cb) => fs.readFile(dir, cb)],
    ['readFile fd', (cb) => fs.readFile(fd, cb)],
    ['readFile utf8', (cb) => fs.readFile(file, 'utf8', cb)],
    ['readFile dir fd', (cb) => {
      const d = fs.openSync(dir, 'r');
      fs.readFile(d, (e) => {
        fs.closeSync(d);
        cb(e);
      });
    }],
    ['readFile abort later', (cb) => {
      const ac = new AbortController();
      fs.readFile(file, { signal: ac.signal }, cb);
      ac.abort();
    }],
    ['readFile fd aborted', (cb) => fs.readFile(fd, { signal: AbortSignal.abort() }, cb)],
    ['readFile fd abort later', (cb) => {
      const ac = new AbortController();
      fs.readFile(fd, { signal: ac.signal }, cb);
      ac.abort();
    }],
    ['readFile badfd', (cb) => fs.readFile(99999, cb)],
    ['read', (cb) => fs.read(fd, Buffer.alloc(1), 0, 1, 0, cb)],
    ['read empty', (cb) => fs.read(fd, Buffer.alloc(1), 0, 0, 0, cb)],
    ['read options', (cb) => fs.read(fd, { buffer: Buffer.alloc(1), position: 0 }, cb)],
    ['write', (cb) => fs.write(fd, Buffer.from('h'), 0, 1, 0, cb)],
    ['write string', (cb) => fs.write(fd, 'h', 0, cb)],
    ['readv', (cb) => fs.readv(fd, [Buffer.alloc(1)], 0, cb)],
    ['writev', (cb) => fs.writev(fd, [Buffer.from('h')], 0, cb)],
    ['writev empty', (cb) => fs.writev(fd, [], 0, cb)],
    ['open', (cb) => fs.open(file, (e, f) => {
      if (f !== undefined) fs.closeSync(f);
      cb(e);
    })],
    ['open err', (cb) => fs.open(missing, cb)],
    ['close err', (cb) => fs.close(99999, cb)],
    ['rename err', (cb) => fs.rename(missing, `${dir}/r`, cb)],
    ['ftruncate', (cb) => fs.ftruncate(fd, 5, cb)],
    ['truncate', (cb) => fs.truncate(file, 5, cb)],
    ['truncate err', (cb) => fs.truncate(missing, cb)],
    ['mkdir', (cb) => fs.mkdir(`${dir}/m`, cb)],
    ['mkdir err', (cb) => fs.mkdir(missing, cb)],
    ['mkdir recursive', (cb) => fs.mkdir(`${dir}/m2/a`, { recursive: true }, cb)],
    ['rmdir', (cb) => fs.rmdir(`${dir}/m`, cb)],
    ['rmdir err', (cb) => fs.rmdir(missing, cb)],
    ['rm', (cb) => fs.rm(`${dir}/m2`, { recursive: true }, cb)],
    ['rm err', (cb) => fs.rm(missing, cb)],
    ['rm file', (cb) => {
      fs.writeFileSync(`${dir}/rmf`, 'x');
      fs.rm(`${dir}/rmf`, cb);
    }],
    ['rm empty dir', (cb) => {
      fs.mkdirSync(`${dir}/rme`);
      fs.rm(`${dir}/rme`, { recursive: true }, cb);
    }],
    ['rm dir', (cb) => fs.rm(dir, cb)],
    ['rm force', (cb) => fs.rm(missing, { force: true }, cb)],
    ['fdatasync', (cb) => fs.fdatasync(fd, cb)],
    ['fsync', (cb) => fs.fsync(fd, cb)],
    ['readdir', (cb) => fs.readdir(dir, cb)],
    ['readdir err', (cb) => fs.readdir(missing, cb)],
    ['readdir types', (cb) => fs.readdir(dir, { withFileTypes: true }, cb)],
    ['readdir recursive', (cb) => fs.readdir(dir, { recursive: true }, cb)],
    ['fstat', (cb) => fs.fstat(fd, cb)],
    ['lstat', (cb) => fs.lstat(file, cb)],
    ['stat', (cb) => fs.stat(file, cb)],
    ['stat err', (cb) => fs.stat(missing, cb)],
    ['statfs', (cb) => fs.statfs(file, cb)],
    ['statfs err', (cb) => fs.statfs(missing, cb)],
    ['symlink', (cb) => fs.symlink('f', `${dir}/s`, cb)],
    ['symlink err', (cb) => fs.symlink('f', missing, cb)],
    ['readlink', (cb) => fs.readlink(`${dir}/s`, cb)],
    ['readlink err', (cb) => fs.readlink(missing, cb)],
    ['link err', (cb) => fs.link(missing, `${dir}/l`, cb)],
    ['unlink', (cb) => fs.unlink(`${dir}/s`, cb)],
    ['unlink err', (cb) => fs.unlink(missing, cb)],
    ['fchmod', (cb) => fs.fchmod(fd, 0o644, cb)],
    ['chmod', (cb) => fs.chmod(file, 0o644, cb)],
    ['chmod err', (cb) => fs.chmod(missing, 0o644, cb)],
    ['chown err', (cb) => fs.chown(missing, 1, 1, cb)],
    ['lchown err', (cb) => fs.lchown(missing, 1, 1, cb)],
    ['fchown err', (cb) => fs.fchown(99999, 1, 1, cb)],
    ['utimes', (cb) => fs.utimes(file, 1, 1, cb)],
    ['utimes err', (cb) => fs.utimes(missing, 1, 1, cb)],
    ['futimes', (cb) => fs.futimes(fd, 1, 1, cb)],
    ['lutimes', (cb) => fs.lutimes(file, 1, 1, cb)],
    ['writeFile', (cb) => fs.writeFile(file, 'hello', cb)],
    ['writeFile err', (cb) => fs.writeFile(missing, 'x', cb)],
    ['writeFile fd', (cb) => fs.writeFile(fd, 'h', cb)],
    ['writeFile flush', (cb) => fs.writeFile(file, 'hello', { flush: true }, cb)],
    ['writeFile fd flush', (cb) => fs.writeFile(fd, 'h', { flush: true }, cb)],
    ['writeFile signal', (cb) => fs.writeFile(file, 'hello', { signal: new AbortController().signal }, cb)],
    ['writeFile signal err', (cb) => fs.writeFile(missing, 'x', { signal: new AbortController().signal }, cb)],
    ['writeFile signal flush', (cb) => fs.writeFile(file, 'hello', { signal: new AbortController().signal, flush: true }, cb)],
    ['writeFile abort later', (cb) => {
      const ac = new AbortController();
      fs.writeFile(file, 'hello', { signal: ac.signal }, cb);
      ac.abort();
    }],
    ['appendFile', (cb) => fs.appendFile(`${dir}/a`, 'x', cb)],
    ['appendFile err', (cb) => fs.appendFile(missing, 'x', cb)],
    ['realpath', (cb) => fs.realpath(file, cb)],
    ['realpath err', (cb) => fs.realpath(missing, cb)],
    ['realpath dangling', (cb) => {
      fs.symlinkSync('nowhere', `${dir}/dl`);
      fs.realpath(`${dir}/dl`, cb);
    }],
    ['realpath.native', (cb) => fs.realpath.native(file, cb)],
    ['realpath.native err', (cb) => fs.realpath.native(missing, cb)],
    ['mkdtemp', (cb) => fs.mkdtemp(`${dir}/t`, cb)],
    ['mkdtemp err', (cb) => fs.mkdtemp(`${missing}/t`, cb)],
    ['copyFile', (cb) => fs.copyFile(file, `${dir}/c`, cb)],
    ['copyFile err', (cb) => fs.copyFile(missing, `${dir}/c`, cb)],
    ['opendir', (cb) => fs.opendir(dir, (e, d) => {
      if (d) d.closeSync();
      cb(e);
    })],
    ['opendir err', (cb) => fs.opendir(missing, cb)],
  ];
  for (const [label, f] of cases) await run(label, f);
  fs.closeSync(fd);
  await new Promise((resolve) => {
    process.once('uncaughtException', (e) => {
      print('readFile negfd', head(e), '|', frames(e));
      resolve();
    });
    fs.readFile(-1, () => {});
  });
})();
