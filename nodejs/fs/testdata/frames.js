// The node frames of what fs throws and calls: the errors of the sync functions, from their binding
// call or their argument checks; the errors the callback functions throw at once and pass to their
// callback, and the frames a callback runs under; the rejections of fs.promises and of a
// FileHandle's methods; and the 'error' of a stream on a missing file.
const fs = require('fs');
const fsp = fs.promises;

// The node frames under the fixture's own innermost frames, up to the next of the fixture's or the
// module loader's.
const lib = (l) => l.includes('node:') && !l.includes('node:internal/modules/');
const frames = (e) => {
  const lines = String(e && e.stack).split('\n').slice(1).map((l) => l.trim());
  let i = 0;
  while (i < lines.length && !lines[i].includes('node:')) i++;
  const out = [];
  for (; i < lines.length && lib(lines[i]); i++) out.push(lines[i].replace(/^at /, ''));
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0].split(process.cwd()).join('<cwd>');
const here = () => frames(new Error());

function sync(label, f) {
  try {
    f();
    print(label, 'no throw');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
}

const missing = 'nope/x';
const file = `${TMP}/f.txt`;
fs.writeFileSync(file, 'hello');

sync('openSync', () => fs.openSync(missing));
sync('openSync flags', () => fs.openSync(file, 'zz'));
sync('openSync path type', () => fs.openSync({}));
sync('readFileSync', () => fs.readFileSync(missing));
sync('readFileSync encoding', () => fs.readFileSync(file, { encoding: 'bogus' }));
sync('readFileSync path type', () => fs.readFileSync(1.5));
sync('statSync', () => fs.statSync(missing));
sync('lstatSync', () => fs.lstatSync(missing));
sync('fstatSync', () => fs.fstatSync(99999));
sync('readdirSync', () => fs.readdirSync(missing));
sync('mkdirSync', () => fs.mkdirSync(`${missing}/y`));
sync('mkdirSync mode', () => fs.mkdirSync(`${TMP}/m`, { mode: 'z' }));
sync('rmdirSync', () => fs.rmdirSync(missing));
sync('rmSync', () => fs.rmSync(missing));
sync('unlinkSync', () => fs.unlinkSync(missing));
sync('renameSync', () => fs.renameSync(missing, 'nope/r'));
sync('copyFileSync', () => fs.copyFileSync(missing, 'nope/c'));
sync('writeFileSync', () => fs.writeFileSync(`${missing}/y`, 'a'));
sync('writeFileSync data', () => fs.writeFileSync(`${TMP}/w`, 5));
sync('appendFileSync', () => fs.appendFileSync(`${missing}/y`, 'a'));
sync('accessSync', () => fs.accessSync(missing));
sync('realpathSync', () => fs.realpathSync(missing));
// Called on fs: node 26's V8 names a function receiver by its name ("realpathSync.native"), node 23's
// "Function"; the runtime's frames are node 26's.
sync('realpathSync.native', () => fs.realpathSync.native.call(fs, missing));
sync('readlinkSync', () => fs.readlinkSync(missing));
sync('chmodSync', () => fs.chmodSync(missing, 0o644));
sync('truncateSync', () => fs.truncateSync(missing));
sync('utimesSync', () => fs.utimesSync(missing, 1, 1));
sync('mkdtempSync', () => fs.mkdtempSync(`${missing}/y`));
sync('opendirSync', () => fs.opendirSync(missing));
sync('closeSync', () => fs.closeSync(99999));
sync('closeSync type', () => fs.closeSync('x'));
sync('readSync', () => fs.readSync(99999, Buffer.alloc(1)));
sync('writeSync', () => fs.writeSync(99999, 'a'));
sync('ftruncateSync', () => fs.ftruncateSync(99999));
sync('fsyncSync', () => fs.fsyncSync(99999));
sync('readFile cb type', () => fs.readFile(missing));
sync('stat path type', () => fs.stat({}, () => {}));

const cb = (label) => new Promise((resolve) => {
  const f = fs[label];
  f(missing, (e) => {
    print(label, head(e), '|', frames(e), '|', here());
    resolve();
  });
});

(async () => {
  for (const label of ['readFile', 'stat', 'lstat', 'open', 'readdir', 'access', 'unlink', 'rmdir', 'readlink', 'realpath', 'opendir']) {
    await cb(label);
  }
  await new Promise((resolve) => fs.readFile(file, (e, d) => {
    print('readFile ok', String(d), '|', here());
    resolve();
  }));
  await new Promise((resolve) => fs.stat(file, (e, s) => {
    print('stat ok', s.size, '|', here());
    resolve();
  }));
  for (const [label, f] of [
    ['promises.readFile', () => fsp.readFile(missing)],
    ['promises.stat', () => fsp.stat(missing)],
    ['promises.open', () => fsp.open(missing)],
    ['promises.readdir', () => fsp.readdir(missing)],
    ['promises.mkdir', () => fsp.mkdir(`${missing}/y`)],
    ['promises.writeFile', () => fsp.writeFile(`${missing}/y`, 'a')],
    ['promises.access', () => fsp.access(missing)],
    ['promises.unlink', () => fsp.unlink(missing)],
    ['promises.rm', () => fsp.rm(missing)],
    ['promises.copyFile', () => fsp.copyFile(missing, 'nope/c')],
    ['promises.readFile type', () => fsp.readFile({})],
  ]) {
    try {
      await f();
      print(label, 'resolved');
    } catch (e) {
      print(label, head(e), '|', frames(e));
    }
  }
  const h = await fsp.open(file);
  await h.close();
  for (const [label, f] of [
    ['handle.read closed', () => h.read(Buffer.alloc(1), 0, 1, 0)],
    ['handle.stat closed', () => h.stat()],
    ['handle.readFile closed', () => h.readFile()],
  ]) {
    try {
      await f();
      print(label, 'resolved');
    } catch (e) {
      print(label, head(e), '|', frames(e));
    }
  }
  await new Promise((resolve) => {
    const s = fs.createReadStream(missing);
    s.on('error', (e) => {
      print('stream error', head(e), '|', frames(e), '|', here());
      resolve();
    });
  });
  await new Promise((resolve) => {
    const s = fs.createReadStream(file);
    s.on('open', () => print('stream open', here()));
    s.on('data', (d) => print('stream data', String(d), here()));
    s.on('end', () => {
      print('stream end', here());
      resolve();
    });
  });
})();
