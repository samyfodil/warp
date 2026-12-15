// The node frames of a Dir: what its methods throw and reject with, where its callbacks run, the
// operations it queues behind a read, and its async iteration.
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
const shown = (x) => (x instanceof Error ? `${head(x)} | ${frames(x)}` : x === null ? 'null' : typeof x);

const dir = `${TMP}/d`;
fs.mkdirSync(`${dir}/sub`, { recursive: true });
fs.writeFileSync(`${dir}/a`, 'a');
fs.writeFileSync(`${dir}/sub/b`, 'b');

const throws = (label, f) => {
  try {
    f();
    print(label, 'no throw');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};

const rejects = async (label, f) => {
  try {
    await f();
    print(label, 'no rejection');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};

// called is a callback printing what it gets and where it runs, resolving done.
const called = (label, done) => (e, x) => {
  print(label, shown(e), shown(x), '|', here());
  done();
};

const run = (label, f) => new Promise((resolve) => f(called(label, resolve)));

(async () => {
  const closed = fs.opendirSync(dir);
  closed.closeSync();
  throws('readSync closed', () => closed.readSync());
  throws('closeSync closed', () => closed.closeSync());
  throws('read closed', () => closed.read(() => {}));
  throws('read closed promise', () => closed.read());
  await rejects('close closed promise', () => closed.close());
  await run('close closed cb', (cb) => closed.close(cb));

  const d = fs.opendirSync(dir);
  throws('read bad cb', () => d.read(1));
  throws('close bad cb', () => d.close(1));
  await new Promise((resolve) => {
    let n = 0;
    const both = () => ++n === 2 && resolve();
    d.read(called('read cb', both));
    throws('readSync concurrent', () => d.readSync());
    throws('closeSync concurrent', () => d.closeSync());
    d.read(called('read queued cb', both));
  });
  await run('read buffered cb', (cb) => d.read(cb));
  await new Promise((resolve) => {
    d.read(called('read before close cb', () => {}));
    d.close(called('close queued cb', resolve));
  });

  const p = fs.opendirSync(dir);
  print('read promise', shown(await p.read()));
  await p.close();

  const r = fs.opendirSync(dir, { recursive: true });
  for (let e = r.readSync(); e !== null; e = r.readSync());
  r.closeSync();

  await run('opendir cb', (cb) => fs.opendir(dir, (e, x) => {
    if (x) x.closeSync();
    cb(e, x);
  }));
  throws('opendirSync bufferSize', () => fs.opendirSync(dir, { bufferSize: 0 }));
  // The Dir that opendir makes for its callback throws there, uncaught.
  await new Promise((resolve) => {
    process.once('uncaughtException', (e) => {
      print('opendir bufferSize', head(e), '|', frames(e));
      resolve();
    });
    fs.opendir(dir, { bufferSize: 0 }, () => print('opendir bufferSize called'));
  });
  // fs.promises.opendir is opendir promisified: the same throw, its promise never settled.
  await new Promise((resolve) => {
    process.once('uncaughtException', (e) => {
      print('promises opendir bufferSize', head(e), '|', frames(e));
      resolve();
    });
    fs.promises.opendir(dir, { bufferSize: 0 }).then(() => print('promises opendir bufferSize settled'));
  });

  const it = fs.opendirSync(dir);
  await rejects('iterate closed', async () => {
    for await (const e of it) {
      print('iterate', typeof e, '|', here());
      it.closeSync();
    }
  });
  const it2 = fs.opendirSync(dir);
  await rejects('iterate throw', async () => {
    for await (const e of it2) {
      throw new Error(`stop ${typeof e}`);
    }
  });
  throws('iterate throw closed', () => it2.readSync());
})();
