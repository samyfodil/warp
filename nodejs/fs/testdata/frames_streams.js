// The node frames of fs streams: where each event's listener runs, where a stream calls the
// operations of its fs option, what its constructor throws, and the errors it emits.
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
const head = (e) => (e ? String(e.stack).split('\n')[0].split(TMP).join('<tmp>') : String(e));
const here = () => frames(new Error());

const dir = `${TMP}/d`;
fs.mkdirSync(dir);
const file = `${dir}/f`;
fs.writeFileSync(file, 'hello');
const missing = `${dir}/nope/x`;

// watch prints each of names' events of stream, with where its listener runs, until close.
const watch = (label, stream, names) => new Promise((resolve) => {
  for (const name of names) {
    stream.on(name, (x) => {
      print(label, name, x instanceof Error ? `${head(x)} | ${frames(x)}` : '', '|', here());
      if (name === 'close') resolve();
    });
  }
});

// logged is fs with each of names printing where the stream calls it.
const logged = (label, ...names) => {
  const o = {};
  for (const name of names) {
    o[name] = (...args) => {
      print(label, `fs.${name}`, '|', here());
      return fs[name](...args);
    };
  }
  return o;
};

const throws = (label, f) => {
  try {
    f();
    print(label, 'no throw');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};

(async () => {
  const all = ['open', 'ready', 'data', 'end', 'finish', 'error', 'close'];
  await watch('read', fs.createReadStream(file), all);
  await watch('read missing', fs.createReadStream(missing), all);
  await watch('read fd', fs.createReadStream(null, { fd: fs.openSync(file, 'r') }), all);
  await watch('read range', fs.createReadStream(file, { start: 1, end: 2 }), all);
  const fh = await fs.promises.open(file, 'r');
  await watch('read handle', fh.createReadStream(), all);
  await watch('read fs', fs.createReadStream(file, { fs: logged('read fs', 'open', 'read', 'close') }), all);
  await watch('read fs fd', fs.createReadStream(null, { fd: fs.openSync(file, 'r'), fs: logged('read fs fd', 'read', 'close') }), all);

  const out = `${dir}/out`;
  const ws = fs.createWriteStream(out);
  const wrote = watch('write', ws, all);
  ws.write('ab', () => print('write cb', '|', here()));
  ws.end('c', () => print('write end cb', '|', here()));
  await wrote;
  const wsv = fs.createWriteStream(out, { fs: logged('writev fs', 'open', 'write', 'writev', 'close') });
  const wrotev = watch('writev', wsv, all);
  wsv.once('open', () => {
    wsv.cork();
    wsv.write('a');
    wsv.write('b');
    process.nextTick(() => wsv.uncork());
    wsv.end();
  });
  await wrotev;
  const wsf = fs.createWriteStream(out, { flush: true, fs: logged('flush fs', 'open', 'write', 'fsync', 'close') });
  const flushed = watch('flush', wsf, all);
  wsf.end('x');
  await flushed;
  await watch('write dir', fs.createWriteStream(dir), all);
  const fhw = await fs.promises.open(out, 'w');
  const wsh = fhw.createWriteStream();
  const wroteh = watch('write handle', wsh, all);
  wsh.end('x', () => print('write handle end cb', '|', here()));
  await wroteh;
  const wsd = fs.createWriteStream(out);
  const destroyed = watch('write destroyed', wsd, all);
  wsd.once('open', () => {
    wsd.write('x', (e) => print('write destroyed cb', head(e), '|', here()));
    wsd.destroy();
  });
  await destroyed;
  const wsc = fs.createWriteStream(out);
  await new Promise((resolve) => wsc.once('open', resolve));
  for (const label of ['write close cb', 'write close closed cb']) {
    await new Promise((resolve) => {
      wsc.close(() => {
        print(label, '|', here());
        resolve();
      });
    });
  }
  const rsc = fs.createReadStream(file);
  await new Promise((resolve) => {
    rsc.once('open', () => rsc.close((e) => {
      print('read close cb', head(e), '|', here());
      resolve();
    }));
  });

  class Patched extends fs.ReadStream {
    open() {
      fs.open(this.path, 'r', (e, fd) => {
        this.fd = fd;
        this.emit('open', fd);
      });
    }
  }
  await watch('read patched', new Patched(file), all);

  throws('read start', () => fs.createReadStream(file, { start: -1 }));
  throws('read end', () => fs.createReadStream(file, { end: 'x' }));
  throws('read start end', () => fs.createReadStream(file, { start: 3, end: 1 }));
  throws('read fs open', () => fs.createReadStream(file, { fs: { open: 1 } }));
  throws('read fs read', () => fs.createReadStream(file, { fs: { open() {}, read: 1 } }));
  throws('read fd type', () => fs.createReadStream(null, { fd: 'x' }));
  throws('read fd range', () => fs.createReadStream(null, { fd: -2 }));
  throws('read path', () => fs.createReadStream(1));
  throws('read call', () => fs.ReadStream(1));
  throws('read new', () => new fs.ReadStream(1));
  throws('read handle fs', () => fs.createReadStream(null, { fd: fh, fs: {} }));
  throws('write flush', () => fs.createWriteStream(out, { flush: 'x' }));
  throws('write fs write', () => fs.createWriteStream(out, { fs: { open() {} } }));
  throws('write fs fsync', () => fs.createWriteStream(out, { flush: true, fs: { open() {}, write() {}, close() {} } }));
  throws('write start', () => fs.createWriteStream(out, { start: 'x' }));
  throws('write encoding', () => fs.createWriteStream(out, { encoding: 'bogus' }));
  await fh.close();
  await fhw.close().catch(() => {});
})();
