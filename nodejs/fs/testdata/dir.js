// fs.Dir as node makes it: opendir in its three forms, the class's shape, reads in each form
// (sync, callback, promise, for await, entries), an operation queued behind one in flight, the
// closed and concurrent-operation errors, bufferSize and encoding, and recursive reads. Entries come
// in the directory's own order, so what is printed of a listing is sorted.
'use strict';
const fs = require('fs');
const path = require('path');
const util = require('util');

const dir = fs.mkdtempSync(path.join(TMP, 'dir-'));
const mask = (s) => String(s).split(path.toNamespacedPath(dir)).join('<dir>').split(dir).join('<dir>');
const show = (e) => mask(`${e.name} ${e.code}${e.syscall ? ' ' + e.syscall : ''}: ${e.message}`);
const sorted = (ds) => ds.map((d) => `${path.relative(dir, d.parentPath).split(path.sep).join('/') || '.'}:${d.name}:${d.isDirectory() ? 'd' : 'f'}`).sort().join(' ');
function trySync(name, fn) {
  try {
    const v = fn();
    print(name, 'ok', v === undefined ? '' : mask(util.inspect(v)));
  } catch (e) {
    print(name, 'throws', show(e));
  }
}
async function step(name, fn) {
  try {
    const v = await fn();
    print(name, 'ok', v === undefined ? '' : mask(util.inspect(v)));
  } catch (e) {
    print(name, 'rejects', show(e));
  }
}
const cb = (name, done) => (err, v) => {
  print(name, err ? show(err) : 'ok', v === undefined ? '' : mask(util.inspect(v)));
  done?.();
};

for (const n of ['a', 'b', 'c']) fs.writeFileSync(path.join(dir, n), n);
fs.mkdirSync(path.join(dir, 'sub', 'deep'), { recursive: true });
fs.writeFileSync(path.join(dir, 'sub', 'x'), 'x');
fs.writeFileSync(path.join(dir, 'sub', 'deep', 'y'), 'y');
fs.mkdirSync(path.join(dir, 'one'));
fs.writeFileSync(path.join(dir, 'one', 'only'), '');

(async () => {
  const { Dir } = fs;
  print(typeof Dir, Dir.name, Dir.length, typeof fs.opendir, fs.opendir.length, fs.opendirSync.length, fs.promises.opendir.length);
  print(Object.getOwnPropertyNames(Dir.prototype).join());
  for (const k of Object.getOwnPropertyNames(Dir.prototype)) {
    const d = Object.getOwnPropertyDescriptor(Dir.prototype, k);
    print(k, d.get ? 'get' : typeof d.value, d.value?.length ?? '', d.enumerable, d.writable, d.configurable);
  }
  const ai = Object.getOwnPropertyDescriptor(Dir.prototype, Symbol.asyncIterator);
  print('asyncIterator', ai.value === Dir.prototype.entries, ai.enumerable, ai.writable, ai.configurable,
    Dir.prototype.entries.name, typeof Dir.prototype.entries.prototype);
  for (const m of ['readSync', 'closeSync', 'read', 'processReadResult']) {
    trySync(`${m} on {}`, () => Dir.prototype[m].call({}, '', []));
  }
  trySync('path on {}', () => Object.getOwnPropertyDescriptor(Dir.prototype, 'path').get.call({}));
  await step('close on {}', () => Dir.prototype.close.call({}));
  await step('entries on {}', () => Dir.prototype.entries.call({}).next());
  trySync('new Dir()', () => new Dir());
  trySync('new Dir(null)', () => new Dir(null));
  trySync('Dir()', () => Dir({}));
  trySync('opendirSync missing', () => fs.opendirSync(path.join(dir, 'nope')));
  trySync('opendirSync file', () => fs.opendirSync(path.join(dir, 'a')));
  trySync('opendirSync 1', () => fs.opendirSync(1));
  trySync('opendirSync bufferSize 0', () => fs.opendirSync(dir, { bufferSize: 0 }));
  trySync('opendirSync bufferSize x', () => fs.opendirSync(dir, { bufferSize: 'x' }));
  trySync('opendirSync bufferSize 1.5', () => fs.opendirSync(dir, { bufferSize: 1.5 }));
  trySync('opendirSync options 5', () => fs.opendirSync(dir, 5));
  trySync('opendirSync encoding bad', () => fs.opendirSync(dir, 'bogus'));
  trySync('opendir no callback', () => fs.opendir(dir));
  trySync('opendir bad path cb', () => fs.opendir(1, () => {}));
  await new Promise((r) => fs.opendir(path.join(dir, 'nope'), cb('opendir missing', r)));
  await new Promise((r) => fs.opendir(path.join(dir, 'a'), cb('opendir file', r)));
  await step('promises.opendir missing', () => fs.promises.opendir(path.join(dir, 'nope')));
  await step('promises.opendir 1', () => fs.promises.opendir(1));

  {
    const d = fs.opendirSync(dir);
    print('sync', util.inspect(d).replace(/\s+/g, ' '), mask(d.path), Object.keys(d).length);
    const got = [];
    let e;
    while ((e = d.readSync()) !== null) got.push(e);
    print('readSync', sorted(got), d.readSync());
    d.closeSync();
    trySync('readSync closed', () => d.readSync());
    trySync('closeSync closed', () => d.closeSync());
    trySync('read closed', () => d.read());
    trySync('read cb closed', () => d.read(() => {}));
    await step('close closed', () => d.close());
    await new Promise((r) => d.close(cb('close cb closed', r)));
    trySync('close bad cb', () => d.close(5));
  }
  {
    const d = fs.opendirSync(path.join(dir, 'one'), { bufferSize: 1 });
    const e = d.readSync();
    print('dirent', e instanceof fs.Dirent, e.name, mask(e.parentPath), mask(e.path), e.isFile());
    print('end', d.readSync(), d.readSync());
    d.closeSync();
  }
  {
    const d = fs.opendirSync(path.join(dir, 'one'), { encoding: 'buffer' });
    const e = d.readSync();
    print('buffer', Buffer.isBuffer(e.name), e.name.toString(), mask(d.path));
    d.closeSync();
  }
  {
    const d = fs.opendirSync(path.join(dir, 'one'), 'latin1');
    print('latin1', d.readSync().name);
    d.closeSync();
  }
  {
    const d = await new Promise((res, rej) => fs.opendir(dir, { bufferSize: 2 }, (err, d) => (err ? rej(err) : res(d))));
    print('callback dir', d instanceof fs.Dir, mask(d.path));
    const got = [];
    await new Promise((done) => {
      const next = () => d.read((err, e) => {
        if (err) { print('read err', show(err)); return done(); }
        if (e === null) return done();
        got.push(e);
        next();
      });
      next();
    });
    print('read cb', sorted(got));
    trySync('read bad cb', () => d.read(5));
    await new Promise((r) => d.close(cb('close cb', r)));
  }
  {
    const d = fs.opendirSync(dir);
    const order = [];
    const p1 = d.read().then((e) => order.push('p1:' + (e && 'entry')));
    d.read((err, e) => order.push('cb:' + (err ? err.code : e && 'entry')));
    trySync('readSync during read', () => d.readSync());
    trySync('closeSync during read', () => d.closeSync());
    const pc = d.close().then(() => order.push('closed'));
    await Promise.all([p1, pc]);
    await new Promise((r) => setImmediate(r));
    print('queued', order.join());
  }
  {
    const d = await fs.promises.opendir(dir);
    const got = [];
    for await (const e of d) got.push(e);
    print('for await', sorted(got));
    trySync('readSync after for await', () => d.readSync());
  }
  {
    const d = fs.opendirSync(dir);
    const it = d.entries();
    print('entries', util.inspect(it), Object.prototype.toString.call(it));
    const first = await it.next();
    print('first', first.done, first.value instanceof fs.Dirent);
    print('return', util.inspect(await it.return(7)));
    trySync('readSync after return', () => d.readSync());
  }
  {
    const d = fs.opendirSync(dir, { recursive: true, bufferSize: 1 });
    const got = [];
    let e;
    while ((e = d.readSync()) !== null) got.push(e);
    print('recursive sync', sorted(got));
    d.closeSync();
  }
  {
    const d = await fs.promises.opendir(dir, { recursive: true });
    const got = [];
    for await (const e of d) got.push(e);
    print('recursive for await', sorted(got));
  }
  {
    const d = fs.opendirSync(dir, { recursive: true });
    const got = [];
    await new Promise((done) => {
      const next = () => d.read((err, e) => {
        if (err || e === null) return done();
        got.push(e);
        next();
      });
      next();
    });
    print('recursive cb', sorted(got));
    await d.close();
  }
})();
