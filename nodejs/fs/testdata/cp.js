// fs.cpSync, fs.cp and fs.promises.cp (node's internal/fs/cp: the sync form's checks are the
// binding's cpSyncCheckPaths, the others' cp.js's): argument checks, a file, a tree, overwriting
// (force, errorOnExist), filters (their calls, false, a promise, a throw, an async one), symbolic
// links (resolved, verbatim, dereferenced, copied again, a destination reached through one),
// preserveTimestamps, a missing parent, Buffer and URL paths, and each refusal: the same path, a
// directory into itself, a directory over a file, a file over a directory, a missing source, a
// directory without recursive. Errors print their shape: SystemErrors their info.
'use strict';
const fs = require('fs');
const fsp = require('fs/promises');
const path = require('path');
const { pathToFileURL } = require('url');

const root = fs.mkdtempSync(path.join(TMP, 'cp-'));
const sub = (s) => String(s).split(root).join('<dir>').split(path.sep).join('/');
const show = (e) => {
  if (!(e instanceof Error)) return `non-error ${String(e)}`;
  const info = e.info ? ` info=${Object.keys(e.info).join(',')}` : '';
  const reason = 'reason' in e ? ` reason=${String(e.reason)}` : '';
  return `${e.name} ${e.code} errno=${e.errno} syscall=${e.syscall} path=${sub(e.path)} dest=${sub(e.dest)} ` +
    `keys=${Object.keys(e).join(',')}${info}${reason} | ${sub(e.message)} | ${sub(String(e))}`;
};
let n = 0;
const fresh = () => {
  const d = path.join(root, `c${n++}`);
  fs.mkdirSync(d);
  return d;
};
const file = (f, s, mode = 0o644) => {
  fs.writeFileSync(f, s);
  fs.chmodSync(f, mode);
};

// tree lists d: each entry's type, a file's content and mode, a link's target.
function tree(d) {
  const out = [];
  const walk = (p, rel) => {
    for (const name of fs.readdirSync(p).sort()) {
      const f = path.join(p, name);
      const r = rel ? `${rel}/${name}` : name;
      const st = fs.lstatSync(f);
      if (st.isSymbolicLink()) {
        out.push(`${r}->${sub(fs.readlinkSync(f))}`);
      } else if (st.isDirectory()) {
        out.push(`${r}/`);
        walk(f, r);
      } else {
        out.push(`${r}=${fs.readFileSync(f, 'utf8')}(${(st.mode & 0o777).toString(8)})`);
      }
    }
  };
  try {
    walk(d, '');
  } catch (e) {
    return `(${e.code})`;
  }
  return out.join(' ') || '(empty)';
}

// source makes a tree: a.txt, sub/b.txt, sub/deep/c.txt, and where links can be made, link ->
// a.txt and dlink -> sub, both relative.
let links = true;
function source(d) {
  const s = path.join(d, 'src');
  fs.mkdirSync(path.join(s, 'sub', 'deep'), { recursive: true });
  file(path.join(s, 'a.txt'), 'A');
  file(path.join(s, 'sub', 'b.txt'), 'B', 0o640);
  file(path.join(s, 'sub', 'deep', 'c.txt'), 'C');
  try {
    fs.symlinkSync('a.txt', path.join(s, 'link'));
    fs.symlinkSync('sub', path.join(s, 'dlink'));
  } catch {
    links = false;
  }
  return s;
}

const sync = (name, fn) => {
  try {
    const v = fn();
    print(name, 'ok', v === undefined ? '' : String(v));
  } catch (e) {
    print(name, 'throws', show(e));
  }
};

// Each form: name, cp(src, dest, options) settling as a promise.
const forms = [
  ['sync', (s, d, o) => new Promise((resolve) => resolve(fs.cpSync(s, d, o)))],
  ['cb', (s, d, o) => new Promise((resolve, reject) => {
    const cb = (err, v) => (err ? reject(err) : resolve(v));
    if (o === undefined) fs.cp(s, d, cb);
    else fs.cp(s, d, o, cb);
  })],
  ['promise', (s, d, o) => fsp.cp(s, d, o)],
];

// node 23's libuv on Windows reads GetFileInformationByName's FILE_STAT_BASIC_INFORMATION in the
// wrong layout, so a path's stat has dev 0 (and a symbolic link's target its volume's serial).
// cp.js's areIdentical wants a dev, so there it copies a file over itself (unlinking it first) and
// a directory into itself through a link until the path is too long. The cases that need it are
// left out of the cp.js forms there.
const devless = (form) => process.platform === 'win32' && form[0] !== 'sync';

async function step(form, name, s, d, o, after) {
  try {
    const v = await form[1](s, d, o);
    print(form[0], name, 'ok', v === undefined ? '' : String(v), after ? after() : '');
  } catch (e) {
    print(form[0], name, 'fails', show(e), after ? after() : '');
  }
}

(async () => {
  print('cp', typeof fs.cp, fs.cp.length, 'cpSync', fs.cpSync.length, 'promises.cp', fsp.cp.length, fsp.cp.name);

  // Arguments: the options first, then src and dest.
  const bad = [
    ['src number', 1, 'x', undefined],
    ['dest number', 'x', 2, undefined],
    ['options string', 'x', 'y', 'z'],
    ['options null', 'x', 'y', null],
    ['dereference 1', 'x', 'y', { dereference: 1 }],
    ['errorOnExist str', 'x', 'y', { errorOnExist: 'x' }],
    ['force null', 'x', 'y', { force: null }],
    ['recursive 0', 'x', 'y', { recursive: 0 }],
    ['preserveTimestamps 1', 'x', 'y', { preserveTimestamps: 1 }],
    ['verbatimSymlinks str', 'x', 'y', { verbatimSymlinks: 's' }],
    ['mode str', 'x', 'y', { mode: 'x' }],
    ['mode 8', 'x', 'y', { mode: 8 }],
    ['mode 1.5', 'x', 'y', { mode: 1.5 }],
    ['deref+verbatim', 'x', 'y', { dereference: true, verbatimSymlinks: true }],
    ['filter 1', 'x', 'y', { filter: 1 }],
    ['http url', new URL('http://x/y'), 'y', undefined],
    ['nul byte', 'x\0', 'y', undefined],
  ];
  for (const form of forms) {
    for (const [name, s, d, o] of bad) await step(form, name, s, d, o);
  }
  sync('cp no callback', () => fs.cp('x', 'y'));
  sync('cp options no callback', () => fs.cp('x', 'y', {}));

  for (const form of forms) {
    const d = fresh();
    const s = source(d);
    const a = path.join(s, 'a.txt');
    const out = path.join(d, 'out');
    print(form[0], 'links', links);

    await step(form, 'file', a, path.join(out, 'a.txt'), undefined, () => tree(out));
    file(path.join(out, 'a.txt'), 'old');
    await step(form, 'file over', a, path.join(out, 'a.txt'), undefined, () => tree(out));
    file(path.join(out, 'a.txt'), 'old');
    await step(form, 'force false', a, path.join(out, 'a.txt'), { force: false }, () => tree(out));
    await step(form, 'errorOnExist', a, path.join(out, 'a.txt'), { force: false, errorOnExist: true }, () => tree(out));
    await step(form, 'missing parent', a, path.join(out, 'x', 'y', 'a.txt'), undefined, () => tree(out));
    await step(form, 'dir no recursive', s, path.join(d, 'nr'), undefined, () => tree(path.join(d, 'nr')));
    await step(form, 'dir recursive', s, path.join(d, 'tree'), { recursive: true }, () => tree(path.join(d, 'tree')));
    file(path.join(d, 'tree', 'a.txt'), 'old');
    file(path.join(d, 'tree', 'extra.txt'), 'E');
    await step(form, 'dir again', s, path.join(d, 'tree'), { recursive: true, verbatimSymlinks: true },
               () => tree(path.join(d, 'tree')));
    fs.rmSync(path.join(d, 'tree'), { recursive: true });
    await step(form, 'verbatim', s, path.join(d, 'tree'), { recursive: true, verbatimSymlinks: true },
               () => tree(path.join(d, 'tree')));
    await step(form, 'deref', s, path.join(d, 'deref'), { recursive: true, dereference: true },
               () => tree(path.join(d, 'deref')));
    await step(form, 'resolved', s, path.join(d, 'res'), { recursive: true }, () => tree(path.join(d, 'res')));
    if (links) fs.unlinkSync(path.join(d, 'res', 'link')); // one conflict, whatever the readdir order
    await step(form, 'resolved again', s, path.join(d, 'res'), { recursive: true });
    if (links) {
      await step(form, 'link itself', path.join(s, 'link'), path.join(d, 'l2'), undefined, () => tree(d).split(' ').filter((x) => x.startsWith('l2')).join(' '));
      await step(form, 'link deref', path.join(s, 'link'), path.join(d, 'l3'), { dereference: true }, () => tree(d).split(' ').filter((x) => x.startsWith('l3')).join(' '));
      fs.symlinkSync(s, path.join(d, 'via'));
      if (!devless(form)) {
        await step(form, 'through link', s, path.join(d, 'via', 'x'), { recursive: true }, () => tree(s).includes('x/') ? 'copied' : 'not copied');
      }
    }

    if (!devless(form)) {
      await step(form, 'same file', a, a);
      await step(form, 'same dir', s, s, { recursive: true });
    }
    await step(form, 'into itself', s, path.join(s, 'sub', 'x'), { recursive: true }, () => tree(path.join(s, 'sub')));
    file(path.join(d, 'f.txt'), 'F');
    await step(form, 'dir over file', s, path.join(d, 'f.txt'), { recursive: true });
    await step(form, 'file over dir', a, path.join(d, 'tree'));
    await step(form, 'missing src', path.join(d, 'nope'), path.join(d, 'n2'));
    await step(form, 'missing src deref', path.join(d, 'nope'), path.join(d, 'n2'), { dereference: true });

    const calls = [];
    const rel = (p) => path.relative(d, p).split(path.sep).join('/');
    await step(form, 'filter', s, path.join(d, 'fil'), {
      recursive: true,
      filter(from, to) {
        calls.push(`${rel(from)}>${rel(to)}`);
        return !from.endsWith('b.txt') && !from.endsWith('deep');
      },
    }, () => `${tree(path.join(d, 'fil'))} calls=${calls.sort().join(',')}`);
    await step(form, 'filter root false', s, path.join(d, 'fil2'), { recursive: true, filter: () => false },
               () => tree(path.join(d, 'fil2')));
    await step(form, 'filter promise', a, path.join(d, 'fil3'), { filter: () => Promise.resolve(false) },
               () => tree(path.join(d, 'fil3')));
    await step(form, 'filter throws', a, path.join(d, 'fil4'), { filter() { throw new RangeError('no'); } });
    await step(form, 'filter rejects null', a, path.join(d, 'fil5'), {
      filter() {
        const p = Promise.reject(null);
        p.catch(() => {}); // the sync form refuses the promise, which no one else awaits
        return p;
      },
    });
    await step(form, 'filter 0', a, path.join(d, 'fil6'), { filter: () => 0 }, () => tree(path.join(d, 'fil6')));

    file(path.join(d, 'ro.txt'), 'R', 0o444);
    fs.utimesSync(path.join(d, 'ro.txt'), 1000000000, 1000000000);
    await step(form, 'preserveTimestamps', path.join(d, 'ro.txt'), path.join(d, 'ts.txt'), { preserveTimestamps: true },
               () => `mtime=${fs.statSync(path.join(d, 'ts.txt')).mtimeMs} ${tree(d).split(' ').filter((x) => x.startsWith('ts')).join(' ')}`);
    fs.chmodSync(path.join(d, 'ro.txt'), 0o644);
    fs.chmodSync(path.join(d, 'ts.txt'), 0o644);

    await step(form, 'buffer file', Buffer.from(a), path.join(d, 'buf.txt'), undefined, () => tree(d).split(' ').filter((x) => x.startsWith('buf')).join(' '));
    await step(form, 'buffer dir', Buffer.from(s), path.join(d, 'bufdir'), { recursive: true }, () => tree(path.join(d, 'bufdir')));
    await step(form, 'buffer dest', a, Buffer.from(path.join(d, 'bd.txt')), undefined, () => tree(d).split(' ').filter((x) => x.startsWith('bd')).join(' '));
    await step(form, 'url', pathToFileURL(a), pathToFileURL(path.join(d, 'url.txt')), undefined, () => tree(d).split(' ').filter((x) => x.startsWith('url')).join(' '));
  }
  print('done');
})();
