// fs.globSync, fs.glob and fs.promises.glob (node's internal/fs/glob): each form over one tree,
// patterns of every shape (globstar, braces, classes, .., ., absolute, trailing /, dot files, an
// array), cwd (relative, missing), exclude (patterns, a function, with withFileTypes), withFileTypes
// Dirents (readdir's and lstat's), symbolic links, argument checks, the experimental warnings, and
// the functions' shapes.
'use strict';
const fs = require('fs');
const fsp = require('fs/promises');
const path = require('path');

process.on('warning', (w) => print('warning', w.name, w.message));

const root = path.join(TMP, 'g');
fs.mkdirSync(root);
const sub = (s) => String(s).split(root).join('<dir>').split(TMP).join('<tmp>').split(path.sep).join('/');
const mk = (rel) => {
  const f = path.join(root, ...rel.split('/'));
  fs.mkdirSync(path.dirname(f), { recursive: true });
  fs.writeFileSync(f, rel);
};
for (const f of ['a/b/c.js', 'a/b/d.txt', 'a/b/deep/i.js', 'a/e.js', 'a/.dot.js', 'f.js', 'g.txt', '.hidden/h.js']) mk(f);
fs.mkdirSync(path.join(root, 'empty'));
let links = true;
try {
  fs.symlinkSync('a', path.join(root, 'dl'), 'dir');
  fs.symlinkSync('f.js', path.join(root, 'fl'), 'file');
} catch {
  links = false;
}

const show = (x) => {
  if (typeof x === 'string') return sub(x);
  if (x === null || typeof x !== 'object') return `${typeof x}:${x}`;
  const t = x.isDirectory() ? 'd' : x.isSymbolicLink() ? 'l' : x.isFile() ? 'f' : '?';
  return `${x.constructor.name}:${x.name}@${sub(x.parentPath)}:${t}`;
};
const err = (e) => (e instanceof Error ?
  `${e.name} ${e.code} | ${sub(e.message)}` : `non-error ${String(e)}`);

const forms = {
  sync: (p, o) => fs.globSync(p, o),
  callback: (p, o) => new Promise((resolve, reject) => {
    const cb = (e, r) => (e ? reject(e) : resolve(r));
    if (o === undefined) fs.glob(p, cb);
    else fs.glob(p, o, cb);
  }),
  promises: async (p, o) => {
    const out = [];
    try {
      for await (const x of fsp.glob(p, o)) out.push(x);
    } catch (e) {
      out.push(`threw ${err(e)}`);
    }
    return out;
  },
};

async function run(form, name, p, o) {
  try {
    const r = await forms[form](p, o);
    print(form, name, `[${r.map(show).join(' ')}]`);
  } catch (e) {
    print(form, name, 'threw', err(e));
  }
}

const patterns = [
  '**', '*', '**/*.js', 'a/**', 'a/**/*.js', 'a/*/c.js', '*.js', '*.JS', 'a/b/../e.js', 'a/b/deep/../*.js',
  'a/**/..', 'a/b/**/..', './a/*', `../${path.basename(root)}/f.js`, 'a/', 'a/b/', '{a,f.js}',
  'a/b/*.{js,txt}', '**/b', '**/b/*', '**/*.txt', 'nope/*', 'nope', 'f.js', '', '.', '..', '.hidden/*',
  '**/.dot.js', 'a/.*', 'a/[b-c]*', 'a/?.js', 'empty/**', ['a/*.js', 'f.js', 'a/*.js'], ['**/c.js', 'a/b/**'],
];
const linkPatterns = ['dl', 'dl/*', 'dl/**', '**/c.js', 'fl', 'fl/**', '*/c.js', '*/b/*'];

(async () => {
  print('shape', fs.glob.name, fs.glob.length, fs.globSync.name, fs.globSync.length,
        fsp.glob.name, fsp.glob.length, Object.getPrototypeOf(fsp.glob).constructor.name,
        'prototype' in fs.glob);

  const bad = [
    ['number', 1, undefined],
    ['array of number', ['a', 1], undefined],
    ['options', '*', 'x'],
    ['exclude', '*', { exclude: 1 }],
    ['exclude item', '*', { exclude: ['a', 2] }],
    ['cwd number', '*', { cwd: 5 }],
    ['cwd number exclude', '*', { cwd: 5, exclude: ['a'] }],
    ['cwd missing', '*', { cwd: path.join(root, 'missing') }],
    ['cwd missing dot', '.', { cwd: path.join(root, 'missing') }],
  ];
  for (const form of Object.keys(forms)) {
    for (const [name, p, o] of bad) await run(form, name, p, o);
  }
  try {
    fs.glob('*');
  } catch (e) {
    print('no callback', err(e));
  }
  try {
    fs.glob('*', {});
  } catch (e) {
    print('no callback options', err(e));
  }

  for (const form of Object.keys(forms)) {
    for (const p of patterns) await run(form, JSON.stringify(p), p, { cwd: root });
    if (links) {
      for (const p of linkPatterns) await run(form, JSON.stringify(p), p, { cwd: root });
    }
    await run(form, 'absolute', path.join(root, 'a', '*.js'));
    await run(form, 'absolute globstar', path.join(root, 'a', 'b', '**'));
    await run(form, 'cwd a', '**/*.js', { cwd: path.join(root, 'a') });
    await run(form, 'exclude', '**', { cwd: root, exclude: ['**/*.txt', 'a/b/deep'] });
    await run(form, 'exclude dir', '**', { cwd: root, exclude: ['a/b'] });
    await run(form, 'exclude types', '**', { cwd: root, exclude: ['**/*.js'], withFileTypes: true });
    let calls = [];
    await run(form, 'exclude fn', '**', { cwd: root, exclude: (x) => (calls.push(show(x)), x === 'b' || x === 'a/b') });
    print(form, 'exclude fn calls', calls.join(' '));
    calls = [];
    await run(form, 'exclude fn types', '**/*.js', {
      cwd: root, withFileTypes: true, exclude: (d) => (calls.push(show(d)), d.name === 'deep'),
    });
    print(form, 'exclude fn types calls', calls.join(' '));
    await run(form, 'types', '**', { cwd: root, withFileTypes: true });
    await run(form, 'types names', ['f.js', 'a/b/..', 'a/./e.js', 'a/b/c.js'], { cwd: root, withFileTypes: true });
    if (links) await run(form, 'types links', ['dl', 'fl', 'dl/*'], { cwd: root, withFileTypes: true });

    // the default cwd, and node's lookup of an excluded entry's Dirent by its relative path
    const cwd0 = process.cwd();
    process.chdir(root);
    try {
      await run(form, 'process cwd', '**/*.txt');
      calls = [];
      await run(form, 'chdir exclude fn types', 'a/**', {
        withFileTypes: true, exclude: (d) => (calls.push(show(d)), false),
      });
      print(form, 'chdir exclude fn types calls', calls.join(' '));
      calls = [];
      await run(form, 'chdir other cwd exclude fn types', 'b/**', {
        cwd: 'a', withFileTypes: true, exclude: (d) => (calls.push(show(d)), false),
      });
      print(form, 'chdir other cwd exclude fn types calls', calls.join(' '));
    } finally {
      process.chdir(cwd0);
    }
  }

  const g = fsp.glob('**', { cwd: root });
  print('generator', Object.prototype.toString.call(g), typeof g.next, typeof g[Symbol.asyncIterator]);
  print('first', JSON.stringify(await g.next()));
  print('return', JSON.stringify(await g.return('r')));
  print('after', JSON.stringify(await g.next()));
  const t = fsp.glob('**', { cwd: root });
  await t.next();
  try {
    await t.throw(new Error('boom'));
  } catch (e) {
    print('throw', err(e));
  }
  print('after throw', JSON.stringify(await t.next()));
  print('done');
})();
