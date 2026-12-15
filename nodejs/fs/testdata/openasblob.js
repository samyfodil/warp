// fs.openAsBlob: argument checks, a file it cannot stat (a synchronous throw), the type as given,
// reads, slices and streams (a file is read 64 KiB at a time), and a file changed or removed
// after the blob was made.
'use strict';
const fs = require('fs');
const path = require('path');

const dir = fs.mkdtempSync(path.join(TMP, 'blob-'));
const f = path.join(dir, 'f.txt');
fs.writeFileSync(f, 'hello world');
const show = (e) => `${e.name} ${e.code} ${e.message}`;
const t = (n, fn) => {
  try {
    const v = fn();
    print(n, 'ok', Object.prototype.toString.call(v));
    return v;
  } catch (e) {
    print(n, 'throws', show(e));
  }
};

(async () => {
  print(fs.openAsBlob.name, fs.openAsBlob.length, typeof fs.openAsBlob.prototype);
  t('missing', () => fs.openAsBlob(path.join(dir, 'nope')));
  t('number', () => fs.openAsBlob(1));
  t('opts null', () => fs.openAsBlob(f, null));
  t('opts str', () => fs.openAsBlob(f, 'x'));
  t('opts array', () => fs.openAsBlob(f, []));
  t('type 5', () => fs.openAsBlob(f, { type: 5 }));
  t('type 0', () => fs.openAsBlob(f, { type: 0 }));
  t('url', () => fs.openAsBlob(require('url').pathToFileURL(f)));
  try {
    const b = await fs.openAsBlob(dir);
    print('dir blob', b.constructor.name);
    await b.text();
    print('dir text ok');
  } catch (e) {
    print('dir', show(e));
  }
  const b = await fs.openAsBlob(f, { type: 'Text/Plain' });
  print('blob', b.constructor.name, b.size, JSON.stringify(b.type), b instanceof Blob);
  print('text', await b.text());
  print('slice', await b.slice(6).text(), await b.slice(0, 5, 'x/y').text(), b.slice(1, 3).size);
  print('bytes', Buffer.from(await b.arrayBuffer()).toString('hex'));
  const s = b.slice(2, 4);
  const before = b.slice(0, 2);
  print('before', await before.text());
  fs.writeFileSync(f, 'HELLO WORLD!');
  for (const [n, x] of [['changed', b], ['changed slice', s]]) {
    try {
      await x.text();
      print(n, 'ok');
    } catch (e) {
      print(n, show(e));
    }
  }
  try {
    for await (const c of b.stream()) print('changed chunk', c.length);
  } catch (e) {
    print('changed stream', show(e));
  }
  const b2 = await fs.openAsBlob(f);
  fs.unlinkSync(f);
  try {
    await b2.text();
    print('removed ok');
  } catch (e) {
    print('removed', show(e));
  }
  fs.writeFileSync(f, '');
  const b4 = await fs.openAsBlob(f);
  print('empty', b4.size, JSON.stringify(await b4.text()), JSON.stringify(await b4.stream().getReader().read()));
  for (const n of [1, 65536, 65537, 300000]) {
    fs.writeFileSync(f, 'x'.repeat(n));
    const fb = await fs.openAsBlob(f);
    const sizes = [];
    for await (const c of fb.stream()) sizes.push(c.length);
    const mixed = new Blob(['ab', fb.slice(0, 70000), 'cd']);
    const ms = [];
    for await (const c of mixed.stream()) ms.push(c.length);
    print('chunks', n, sizes.join(','), '|', ms.join(','), (await fb.text()).length);
  }
  fs.rmSync(dir, { recursive: true });
})();
