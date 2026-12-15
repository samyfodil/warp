// internal/fs/sync_write_stream, the class of process.stdout and stderr on a file: its shape, its
// options, writes through the fs.writeSync it took as it loaded, autoClose, destroy and destroySoon,
// and failing writes. Under node it runs with --expose-internals; warp's test hands it the module.
const fs = require('fs');
const path = require('path');
const { Writable } = require('stream');
const SyncWriteStream = globalThis.SyncWriteStream ?? require('internal/fs/sync_write_stream');

const desc = (o) => Reflect.ownKeys(o).map((k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const kind = 'value' in d ? typeof d.value : 'accessor';
  return `${String(k)}:${kind}${d.enumerable ? 'e' : ''}${d.writable ? 'w' : ''}${d.configurable ? 'c' : ''}`;
}).join(' ');
const P = SyncWriteStream.prototype;
print('ctor', SyncWriteStream.name, SyncWriteStream.length, desc(SyncWriteStream));
print('chain', Object.getPrototypeOf(SyncWriteStream) === Writable, Object.getPrototypeOf(P) === Writable.prototype);
print('proto', desc(P), P.constructor === SyncWriteStream);
print('methods', JSON.stringify(P._write.name), P._write.length, JSON.stringify(P._destroy.name), P._destroy.length,
  P.destroySoon === Writable.prototype.destroy);

const file = (n) => path.join(TMP, n);
const state = (fd) => {
  try {
    fs.fstatSync(fd);
    return 'open';
  } catch (e) {
    return e.code;
  }
};
const own = (s) => Object.keys(s).filter((k) => ['fd', 'readable', 'autoClose'].includes(k)).join(',');

// run makes a stream on fd, lets body use it, and prints its events and what is left at 'close'.
function run(name, fd, options, body) {
  return new Promise((resolve) => {
    const s = new SyncWriteStream(fd, options);
    const events = [];
    s.on('error', (e) => events.push(`error ${e.code ?? e.message}`));
    s.on('finish', () => events.push('finish'));
    s.on('close', () => {
      print(name, events.join(' '), 'fd', s.fd, 'descriptor', state(fd), 'destroyed', s.destroyed);
      resolve();
    });
    body(s);
  });
}

async function main() {
  fs.writeFileSync(file('ro'), 'ro');
  let fd = fs.openSync(file('a'), 'w');
  await run('write', fd, undefined, (s) => {
    print('fields', own(s), s.fd === fd, s.readable, s.writable, s.autoClose);
    print('returns', s.write('ab'), s.write(Buffer.from('cd')), s.write(new Uint8Array([101])));
    print('written', fs.readFileSync(file('a'), 'utf8'));
    s.end('f');
  });
  print('file', fs.readFileSync(file('a'), 'utf8'));

  fd = fs.openSync(file('b'), 'w');
  await run('keep open', fd, { autoClose: false }, (s) => s.end('x'));
  print('still', state(fd), fs.readFileSync(file('b'), 'utf8'));
  fs.closeSync(fd);

  for (const [name, options] of [['null', null], ['zero', 0], ['empty string', ''], ['autoClose 0', { autoClose: 0 }],
    ['autoClose undefined', { autoClose: undefined }], ['autoClose string', { autoClose: 'no' }]]) {
    fd = fs.openSync(file('c'), 'w');
    const s = new SyncWriteStream(fd, options);
    print('options', name, JSON.stringify(s.autoClose));
    s.destroy();
    if (state(fd) === 'open') fs.closeSync(fd);
  }
  let gets = 0;
  fd = fs.openSync(file('c'), 'w');
  const g = new SyncWriteStream(fd, { get autoClose() { gets++; return undefined; } });
  print('options getter', gets, g.autoClose);
  g.destroy();

  // writeSync is the one fs had when the module loaded.
  const writeSync = fs.writeSync;
  fs.writeSync = () => print('patched writeSync');
  fd = fs.openSync(file('d'), 'w');
  await run('patched', fd, undefined, (s) => s.end('y'));
  fs.writeSync = writeSync;
  print('file', fs.readFileSync(file('d'), 'utf8'));

  fd = fs.openSync(file('ro'), 'r');
  await run('read-only kept', fd, { autoClose: false }, (s) => print('write returns', s.write('x')));
  fs.closeSync(fd);
  fd = fs.openSync(file('ro'), 'r');
  await run('read-only closed', fd, undefined, (s) => s.write('x'));

  fd = fs.openSync(file('e'), 'w');
  // A throw reading this.fd goes to the write's callback, and _destroy's to destroy's.
  await run('fd getter', fd, { autoClose: false }, (s) => {
    let fail = true;
    Object.defineProperty(s, 'fd', {
      get() {
        if (fail) throw new Error('fd getter');
        return 'getter';
      },
      configurable: true,
    });
    s.on('error', () => { fail = false; });
    s.write('x');
  });
  fs.closeSync(fd);

  fd = fs.openSync(file('f'), 'w');
  await run('destroySoon', fd, undefined, (s) => {
    s.write('z');
    s.destroySoon();
  });
  print('file', fs.readFileSync(file('f'), 'utf8'));

  fd = fs.openSync(file('g'), 'w');
  await run('destroy error', fd, undefined, (s) => s.destroy(new Error('boom')));

  // _destroy on a stream whose fd is gone calls back at once with the error.
  fd = fs.openSync(file('h'), 'w');
  const h = new SyncWriteStream(fd);
  h.destroy();
  P._destroy.call(h, new Error('again'), (...a) => print('again', a.length, a[0].message));
  P._destroy.call({ fd: null }, null, (...a) => print('null', a.length, a[0]));
  try {
    P._destroy.call({ fd: 123456, autoClose: true }, null, () => print('bad fd called back'));
  } catch (e) {
    print('bad fd threw', e.code, e.syscall);
  }
  P._write.call({ fd: 123456 }, Buffer.from('q'), 'buffer', (...a) => print('bad fd write', a.length, a[0]?.code));
  const fdi = fs.openSync(file('i'), 'w');
  P._write.call({ fd: fdi }, { length: 0 }, 'buffer', (...a) => print('object chunk', a.length, a[0]?.code));
  fs.closeSync(fdi);

  try {
    SyncWriteStream(fd);
    print('plain call returned');
  } catch (e) {
    print('plain call', e.name, e.message);
  }
  print('done');
}
main();
