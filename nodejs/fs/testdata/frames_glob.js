// The node frames of glob: what globSync throws, what glob's callback and fs.promises.glob's
// iteration get, and where an exclude function runs.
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

// g holds sub/b alone, so a walk meets one entry at each level. An exclude function runs on what a
// globstar meets (`**`) and on a directory a pattern goes on into (`*/b`).
const g = `${TMP}/g`;
fs.mkdirSync(`${g}/sub`, { recursive: true });
fs.writeFileSync(`${g}/sub/b`, 'b');

const throws = (label, f) => {
  try {
    f();
    print(label, 'no throw');
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};

const run = (label, f) => new Promise((resolve) => {
  f((e, x) => {
    print(label, head(e), '|', e ? frames(e) : x.length, '|', here());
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

const iterate = async (it) => {
  for await (const x of it) print('iterated', typeof x);
};

// exclude prints where it runs the first two times it does, and excludes nothing.
const exclude = (label) => {
  let calls = 0;
  return () => {
    if (calls++ < 2) print(label, calls, '|', here());
    return false;
  };
};
const thrower = () => {
  throw new Error('excluded');
};

(async () => {
  throws('globSync pattern type', () => fs.globSync(1));
  throws('globSync patterns array', () => fs.globSync(['a', 1]));
  throws('globSync options', () => fs.globSync('*', 1));
  throws('globSync exclude type', () => fs.globSync('*', { exclude: 1 }));
  throws('globSync exclude array', () => fs.globSync('*', { exclude: ['a', 1] }));
  throws('globSync exclude throws', () => fs.globSync('**', { cwd: g, exclude: thrower }));
  throws('globSync exclude sub throws', () => fs.globSync('*/b', { cwd: g, exclude: thrower }));
  throws('globSync cwd number', () => fs.globSync('*', { cwd: 5 }));
  throws('globSync cwd number exclude', () => fs.globSync('*', { cwd: 5, exclude: ['a'] }));
  fs.globSync('**', { cwd: g, exclude: exclude('globSync exclude') });
  fs.globSync('**', { cwd: g, withFileTypes: true, exclude: exclude('globSync exclude types') });
  fs.globSync('*/b', { cwd: g, exclude: exclude('globSync exclude sub') });
  fs.globSync('*/b', { cwd: g, withFileTypes: true, exclude: exclude('globSync exclude sub types') });

  await run('glob', (cb) => fs.glob('*', { cwd: g }, cb));
  await run('glob pattern type', (cb) => fs.glob(1, cb));
  await run('glob exclude throws', (cb) => fs.glob('**', { cwd: g, exclude: thrower }, cb));
  await run('glob exclude', (cb) => fs.glob('**', { cwd: g, exclude: exclude('glob exclude') }, cb));
  await run('glob exclude sub', (cb) => fs.glob('*/b', { cwd: g, exclude: exclude('glob exclude sub') }, cb));
  throws('glob no callback', () => fs.glob('*'));

  await rejects('promises glob pattern type', () => iterate(fs.promises.glob(1)));
  await rejects('promises glob exclude throws', () => iterate(fs.promises.glob('**', { cwd: g, exclude: thrower })));
  await iterate(fs.promises.glob('**', { cwd: g, exclude: exclude('promises glob exclude') }));
  await iterate(fs.promises.glob('*/b', { cwd: g, exclude: exclude('promises glob exclude sub') }));
})();
