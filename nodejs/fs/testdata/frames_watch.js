// The node frames of the watchers: what fs.watch and fs.watchFile throw, where their listeners run,
// and what fs.promises.watch rejects with.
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
fs.mkdirSync(`${dir}/sub`, { recursive: true });
const file = `${dir}/f`;
fs.writeFileSync(file, 'hello');
const missing = `${dir}/nope`;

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

// changing writes to path every 20ms until stop() is called.
const changing = (path) => {
  let n = 0;
  const t = setInterval(() => fs.writeFileSync(path, String(n++)), 20);
  return () => clearInterval(t);
};

(async () => {
  throws('watch missing', () => fs.watch(missing));
  throws('watch path type', () => fs.watch(1));
  throws('watch options', () => fs.watch(file, 1));
  throws('watch encoding', () => fs.watch(file, { encoding: 'bogus' }));
  throws('watch signal', () => fs.watch(file, { signal: 1 }));
  throws('watch recursive missing', () => fs.watch(missing, { recursive: true }));
  throws('watch recursive option', () => fs.watch(file, { recursive: true, persistent: 1 }).close());

  await new Promise((resolve) => {
    const stop = changing(file);
    let seen = false;
    const w = fs.watch(file, () => {
      if (seen) return;
      seen = true;
      stop();
      print('watch change', '|', here());
      w.close();
    });
    w.on('close', () => {
      print('watch close', '|', here());
      resolve();
    });
  });

  await new Promise((resolve) => {
    const ac = new AbortController();
    const w = fs.watch(file, { signal: ac.signal });
    w.on('close', () => {
      print('watch abort close', '|', here());
      resolve();
    });
    ac.abort();
  });

  await new Promise((resolve) => {
    const w = fs.watch(file, { signal: AbortSignal.abort() });
    w.on('close', () => {
      print('watch aborted close', '|', here());
      resolve();
    });
  });

  await new Promise((resolve) => {
    const stop = changing(`${dir}/r`);
    let seen = false;
    const w = fs.watch(dir, { recursive: true }, () => {
      if (seen) return;
      seen = true;
      stop();
      print('watch recursive change', '|', here());
      w.close();
      resolve();
    });
  });

  throws('watchFile listener', () => fs.watchFile(file, {}, 1));
  throws('watchFile no listener', () => fs.watchFile(file));
  throws('watchFile path type', () => fs.watchFile(1, () => {}));
  throws('unwatchFile path type', () => fs.unwatchFile(1));
  throws('watchFile interval', () => fs.watchFile(missing, { interval: -1 }, () => {}));
  await new Promise((resolve) => {
    const stop = changing(file);
    const listener = () => {
      stop();
      fs.unwatchFile(file, listener);
      print('watchFile change', '|', here());
      resolve();
    };
    fs.watchFile(file, { interval: 10 }, listener);
  });

  await rejects('promises watch missing', async () => {
    for await (const e of fs.promises.watch(missing)) print('event', typeof e);
  });
  await rejects('promises watch options', async () => {
    for await (const e of fs.promises.watch(file, 1)) print('event', typeof e);
  });
  await rejects('promises watch encoding', async () => {
    for await (const e of fs.promises.watch(file, { encoding: 'bogus' })) print('event', typeof e);
  });
  await rejects('promises watch persistent', async () => {
    for await (const e of fs.promises.watch(file, { persistent: 1 })) print('event', typeof e);
  });
  await rejects('promises watch recursive missing', async () => {
    for await (const e of fs.promises.watch(missing, { recursive: true })) print('event', typeof e);
  });
  await rejects('promises watch aborted', async () => {
    for await (const e of fs.promises.watch(file, { signal: AbortSignal.abort() })) print('event', typeof e);
  });
  await rejects('promises watch abort', async () => {
    const ac = new AbortController();
    setTimeout(() => ac.abort(), 20);
    for await (const e of fs.promises.watch(file, { signal: ac.signal })) print('event', typeof e);
  });
  const ac = new AbortController();
  const stop = changing(file);
  for await (const e of fs.promises.watch(file, { signal: ac.signal })) {
    stop();
    print('promises watch event', typeof e, '|', here());
    break;
  }
  ac.abort();
})();
