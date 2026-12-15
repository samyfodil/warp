// fs's exports as node's startup leaves them: every key in order with its attributes, and each
// function's name, length, own keys and whether it constructs; fs.promises' the same (and
// require('fs/promises') the same object); the constants' keys; the stream accessors' classes; and
// the prototypes of the classes fs exports.
const fs = require('fs');
const fsp = require('fs/promises');

function isConstructor(f) {
  try {
    Reflect.construct(String, [], f);
    return true;
  } catch {
    return false;
  }
}

function shape(v) {
  if (typeof v !== 'function') return v === null ? 'null' : typeof v;
  const keys = Reflect.ownKeys(v).map(String).join(',');
  return `fn ${JSON.stringify(v.name)}/${v.length}${isConstructor(v) ? ' new' : ''} [${keys}]`;
}

function describe(o, k) {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const attrs = `${d.enumerable ? 'e' : '-'}${'value' in d ? (d.writable ? 'w' : '-') : ''}${d.configurable ? 'c' : '-'}`;
  if ('value' in d) return `${String(k)} ${attrs} ${shape(d.value)}`;
  return `${String(k)} ${attrs} get ${shape(d.get)} set ${shape(d.set)}`;
}

const all = (o) => Reflect.ownKeys(o).map((k) => describe(o, k));

print('fs', Reflect.ownKeys(fs).length);
for (const line of all(fs)) print(' ', line);
print('fs/promises is fs.promises', fsp === fs.promises);
print('promises', Reflect.ownKeys(fsp).length);
for (const line of all(fsp)) print(' ', line);
print('constants', Object.keys(fs.constants).join(' '));
print('constants frozen', Object.isFrozen(fs.constants), Object.getPrototypeOf(fs.constants) === null);
print('realpath.native', shape(fs.realpath.native), shape(fs.realpathSync.native));

const classes = { Stats: fs.Stats, Dirent: fs.Dirent, Dir: fs.Dir, ReadStream: fs.ReadStream, WriteStream: fs.WriteStream };
print('file streams', fs.FileReadStream === fs.ReadStream, fs.FileWriteStream === fs.WriteStream);
for (const [name, C] of Object.entries(classes)) {
  print(name, shape(C), Object.getPrototypeOf(C) === Function.prototype ? 'base' : Object.getPrototypeOf(C).name);
  for (const line of all(C.prototype)) print(' ', line);
}

// A write to a stream accessor replaces the class, and a read gives it back.
const RS = fs.ReadStream;
fs.ReadStream = function Mine() {};
print('replaced', fs.ReadStream.name, describe(fs, 'ReadStream'));
fs.ReadStream = RS;
print('restored', fs.ReadStream === RS);

const nullProto = (o) => Object.getPrototypeOf(o) === null;
const os = require('os');
print('other constants', nullProto(os.constants), nullProto(os.constants.signals), nullProto(os.constants.errno),
  nullProto(require('zlib').constants), nullProto(require('crypto').constants));

// What the marks are for: util.promisify's forms of exists, read, readv, write and writev.
const util = require('util');
const custom = util.promisify.custom;
print('custom', typeof fs.exists[custom], fs.promises.opendir[custom] === fs.promises.opendir,
  fs.promises.opendir.prototype === fs.opendir.prototype, util.promisify(fs.promises.opendir) === fs.promises.opendir);
(async () => {
  print('promisify exists', await util.promisify(fs.exists)(__filename), await util.promisify(fs.exists)(`${__filename}x`));
  const fd = fs.openSync(__filename, 'r');
  const r = await util.promisify(fs.read)(fd, Buffer.alloc(5), 0, 5, 0);
  print('promisify read', Object.keys(r).join(), r.bytesRead, JSON.stringify(r.buffer.toString()));
  const rv = await util.promisify(fs.readv)(fd, [Buffer.alloc(2), Buffer.alloc(3)], 0);
  print('promisify readv', Object.keys(rv).join(), rv.bytesRead, rv.buffers.map(String).join('|'));
  fs.closeSync(fd);
  const wfd = fs.openSync(`${TMP}/w`, 'w');
  const w = await util.promisify(fs.write)(wfd, Buffer.from('abc'));
  print('promisify write', Object.keys(w).join(), w.bytesWritten, String(w.buffer));
  const wv = await util.promisify(fs.writev)(wfd, [Buffer.from('de'), Buffer.from('f')]);
  print('promisify writev', Object.keys(wv).join(), wv.bytesWritten, wv.buffer.map(String).join('|'));
  fs.closeSync(wfd);
  print('written', fs.readFileSync(`${TMP}/w`, 'utf8'));
  const saved = fs.exists;
  fs.exists = 1;
  await util.promisify(saved)('.').then((v) => print('exists replaced', v), (e) => print('exists replaced', e.message));
  fs.exists = saved;
})();
