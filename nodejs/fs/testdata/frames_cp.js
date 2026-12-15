// The node frames of cp: what cpSync throws, what cp's callback and fs.promises.cp's rejection get,
// and where a filter runs.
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
const src = `${dir}/src`;
fs.mkdirSync(`${src}/sub`, { recursive: true });
fs.writeFileSync(`${src}/sub/b`, 'b');
// one is a tree of a single file, so that a filter runs at the same depth whatever readdir's order
const one = `${dir}/one`;
fs.mkdirSync(one);
fs.writeFileSync(`${one}/a`, 'a');
const file = `${one}/a`;
const existing = `${dir}/existing`;
fs.writeFileSync(existing, 'e');
const missing = `${dir}/nope`;
let n = 0;
const dest = () => `${dir}/out${n++}`;

const throws = (label, f) => {
  try {
    f();
    print(label, 'no throw');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};

const run = (label, f) => new Promise((resolve) => {
  f((e) => {
    print(label, head(e), '|', e ? frames(e) : '', '|', here());
    resolve();
  });
});

const rejects = async (label, f) => {
  try {
    await f();
    print(label, 'no rejection');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};

// filter prints where it runs the first two times it does, and keeps everything.
const filter = (label) => {
  let calls = 0;
  return () => {
    if (calls++ < 2) print(label, calls, '|', here());
    return true;
  };
};
const thrower = () => {
  throw new Error('filtered');
};

(async () => {
  throws('cpSync missing', () => fs.cpSync(missing, dest()));
  throws('cpSync same', () => fs.cpSync(src, src, { recursive: true }));
  throws('cpSync dir', () => fs.cpSync(src, dest()));
  throws('cpSync exists', () => fs.cpSync(file, existing, { force: false, errorOnExist: true }));
  throws('cpSync into self', () => fs.cpSync(src, `${src}/sub/inner`, { recursive: true }));
  throws('cpSync filter throws', () => fs.cpSync(one, dest(), { recursive: true, filter: thrower }));
  throws('cpSync filter value', () => fs.cpSync(one, dest(), { recursive: true, filter: () => 1 }));
  throws('cpSync filter option', () => fs.cpSync(one, dest(), { filter: 1 }));
  throws('cpSync mode option', () => fs.cpSync(one, dest(), { mode: -1 }));
  throws('cpSync src type', () => fs.cpSync(1, dest()));
  fs.cpSync(one, dest(), { recursive: true, filter: filter('cpSync filter') });

  await run('cp', (cb) => fs.cp(file, dest(), cb));
  await run('cp missing', (cb) => fs.cp(missing, dest(), cb));
  await run('cp dir', (cb) => fs.cp(src, dest(), cb));
  await run('cp exists', (cb) => fs.cp(file, existing, { force: false, errorOnExist: true }, cb));
  await run('cp into self', (cb) => fs.cp(src, `${src}/sub/inner`, { recursive: true }, cb));
  await run('cp filter throws', (cb) => fs.cp(one, dest(), { recursive: true, filter: thrower }, cb));
  await run('cp filter', (cb) => fs.cp(one, dest(), { recursive: true, filter: filter('cp filter') }, cb));
  throws('cp filter option', () => fs.cp(one, dest(), { filter: 1 }, () => {}));
  throws('cp no callback', () => fs.cp(one, dest()));

  await rejects('promises cp missing', () => fs.promises.cp(missing, dest()));
  await rejects('promises cp dir', () => fs.promises.cp(src, dest()));
  await rejects('promises cp exists', () => fs.promises.cp(file, existing, { force: false, errorOnExist: true }));
  await rejects('promises cp into self', () => fs.promises.cp(src, `${src}/sub/inner`, { recursive: true }));
  await rejects('promises cp filter throws', () => fs.promises.cp(one, dest(), { recursive: true, filter: thrower }));
  await rejects('promises cp filter option', () => fs.promises.cp(one, dest(), { filter: 1 }));
  await fs.promises.cp(one, dest(), { recursive: true, filter: filter('promises cp filter') });
})();
