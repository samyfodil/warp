// FileHandle.readableWebStream: a byte stream of the file in 16 KiB chunks, BYOB reads, the handle's
// states (locked, closing, closed), the options check and its warning, a close or a cancel while
// streaming, an empty file, and a read the program replaced. TMP is a fresh empty directory. A
// handle whose stream errored stays referenced and its close is never called: it would cancel the
// errored stream, which rejects with nothing to handle it, and node warns as it collects an open
// one. Its descriptor is closed at the end all the same, as Windows deletes no open file.
const fs = require('fs');
const fsp = require('fs/promises');
const path = require('path');
const p = (n) => path.join(TMP, n);

const tasks = [];
const open = [];
function task(name, fn) { tasks.push([name, fn]); }

function errStr(e) {
  return `${e.name} ${e.code} ${e.message}`;
}

function codeOf(fn) {
  try {
    fn();
    return 'no throw';
  } catch (e) {
    return errStr(e);
  }
}

const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name} ${w.code} ${w.message}`));
const flushWarnings = () => new Promise((resolve) => setImmediate(() => {
  for (const w of warnings.splice(0)) print('warning', w);
  resolve();
}));

const data = Buffer.alloc(40000);
for (let i = 0; i < data.length; i++) data[i] = (i * 7) & 0xff;
fs.writeFileSync(p('data.bin'), data);
fs.writeFileSync(p('empty.bin'), '');

async function drain(reader) {
  const sizes = [];
  const chunks = [];
  for (;;) {
    const { value, done } = await reader.read();
    if (done) return { sizes, buf: Buffer.concat(chunks) };
    sizes.push(`${value.constructor.name}:${value.byteLength}`);
    chunks.push(value);
  }
}

task('shape', async (done) => {
  const fh = await fsp.open(p('data.bin'));
  const proto = Object.getPrototypeOf(fh);
  const f = proto.readableWebStream;
  const d = Object.getOwnPropertyDescriptor(proto, 'readableWebStream');
  print(f.name, f.length, d.enumerable, d.writable, d.configurable);
  await fh.close();
  done();
});

task('read all', async (done) => {
  const fh = await fsp.open(p('data.bin'));
  const rs = fh.readableWebStream();
  print(rs.constructor.name, rs.locked, Object.prototype.toString.call(rs));
  const { sizes, buf } = await drain(rs.getReader());
  print(sizes.join(), buf.equals(data), typeof fh.fd, fh.fd > 0);
  print('again', codeOf(() => fh.readableWebStream()));
  const closing = fh.close();
  print('closed', fh.fd);
  print('after close', codeOf(() => fh.readableWebStream()));
  await closing;
  done();
});

task('byob', async (done) => {
  const fh = await fsp.open(p('data.bin'));
  const reader = fh.readableWebStream().getReader({ mode: 'byob' });
  const a = await reader.read(new Uint8Array(10));
  print('byob', a.done, a.value.byteLength, a.value.buffer.byteLength, Buffer.from(a.value).equals(data.subarray(0, 10)));
  const b = await reader.read(new Uint16Array(4));
  print('byob u16', b.value.constructor.name, b.value.length, Buffer.from(b.value.buffer).equals(data.subarray(10, 18)));
  await reader.read(new Uint8Array(new ArrayBuffer(20), 5, 10)).then(
    (r) => print('offset view', r.done, r.value.byteLength),
    (e) => print('offset view', errStr(e)));
  await reader.closed.catch((e) => print('reader closed', errStr(e)));
  open.push(fh);
  done();
});

task('empty', async (done) => {
  const fh = await fsp.open(p('empty.bin'));
  const { sizes } = await drain(fh.readableWebStream().getReader());
  print('empty', sizes.length, typeof fh.fd);
  await fh.close();
  print('empty closed', fh.fd);
  done();
});

task('close while streaming', async (done) => {
  const fh = await fsp.open(p('data.bin'));
  const reader = fh.readableWebStream().getReader();
  const first = await reader.read();
  print('first', first.value.byteLength);
  fh.on('close', () => print('close event'));
  const closing = fh.close().then(() => print('close resolved', fh.fd));
  print('closing', codeOf(() => fh.readableWebStream()));
  const next = await reader.read();
  print('next', next.done, next.value);
  await closing;
  await reader.closed.then(() => print('reader closed'));
  done();
});

task('cancel', async (done) => {
  const fh = await fsp.open(p('data.bin'));
  const reader = fh.readableWebStream().getReader();
  await reader.read();
  await reader.cancel('enough');
  print('canceled', typeof fh.fd);
  await fh.close();
  print('cancel closed', fh.fd);
  done();
});

task('options', async (done) => {
  for (const options of [{ type: 'bytes' }, {}, { type: 'other' }, 'bytes', { type: 5 }, null]) {
    const fh = await fsp.open(p('data.bin'));
    print(JSON.stringify(options), codeOf(() => fh.readableWebStream(options)));
    await flushWarnings();
    print('then', codeOf(() => fh.readableWebStream()));
    await fh.close();
  }
  done();
});

task('replaced read', async (done) => {
  const fh = await fsp.open(p('data.bin'));
  const own = fh.read;
  fh.read = function(...args) {
    print('read', args.length, args[0].constructor.name, args[0].byteLength, args[1], args[2]);
    return own.apply(this, args);
  };
  const rs = fh.readableWebStream();
  fh.read = () => { throw new Error('not this one'); };
  const reader = rs.getReader();
  const r = await reader.read();
  print('got', r.value.byteLength);
  await reader.cancel();
  await fh.close();
  done();
});

task('read rejects', async (done) => {
  for (const [label, read] of [['rejects', () => Promise.reject(new RangeError('read failed'))],
    ['throws', () => { throw new TypeError('read threw'); }], ['undefined', () => undefined], ['number', () => 5]]) {
    const fh = await fsp.open(p('data.bin'));
    fh.read = read;
    open.push(fh);
    await fh.readableWebStream().getReader().read().then(
      (r) => print(label, 'read', r.done, r.value && r.value.byteLength),
      (e) => print(label, errStr(e)));
  }
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
  for (const fh of open) fs.closeSync(fh.fd);
  print('all done');
})();
