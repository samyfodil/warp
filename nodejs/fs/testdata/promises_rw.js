// fs.promises' readFile, writeFile and appendFile as node's lib runs them: a path, a FileHandle or
// (refused) an fd; strings, views and iterables (arrays, generators, async generators, streams)
// written chunk by chunk, an iterable that throws or a signal aborted midway leaving what was
// written; flush; and every FileHandle method on a closed handle, including a read the close waits
// for.
'use strict';
const fs = require('fs');
const fsp = fs.promises;
const path = require('path');
const util = require('util');
const { Readable } = require('stream');

const dir = fs.mkdtempSync(path.join(TMP, 'prw-'));
const f = path.join(dir, 'f');
const mask = (s) => String(s).split(dir).join('<tmp>');
const show = (e) => mask(`${e.name} ${e.code} ${e.syscall}: ${e.message}`);
const content = (p) => { try { return JSON.stringify(fs.readFileSync(p, 'latin1')); } catch (e) { return show(e); } };
const aborted = AbortSignal.abort('why');
const out = (...a) => print(a.filter((x) => x !== '').join(' '));

async function step(name, fn, file) {
  try {
    const v = await fn();
    out(name, 'ok', v === undefined ? '' : mask(util.inspect(v)), file ? content(file) : '');
  } catch (e) {
    out(name, show(e), file ? content(file) : '');
  }
}

(async () => {
  out(util.inspect(fsp.readFile).replace('AsyncFunction', 'Function'), fsp.readFile.length, fsp.writeFile.length,
    fsp.appendFile.length);
  fs.writeFileSync(f, 'abc');
  const fd = fs.openSync(f, 'r');
  const fdMasked = (p) => p.catch((e) => { e.message = e.message.replace(`(${fd})`, '(<fd>)'); throw e; });
  await step('readFile fd', () => fdMasked(fsp.readFile(fd)));
  await step('readFile aborted', () => fsp.readFile(f, { signal: aborted }));
  await step('readFile missing', () => fsp.readFile(path.join(dir, 'nope')));
  await step('readFile dir', () => fsp.readFile(dir));
  await step('readFile bad enc', () => fsp.readFile(f, 'bogus'));
  await step('readFile buffer enc', () => fsp.readFile(f, 'buffer'));
  await step('readFile opts 5', () => fsp.readFile(f, 5));
  await step('readFile flag 1.5', () => fsp.readFile(f, { flag: 1.5 }));
  await step('readFile flag bad', () => fsp.readFile(f, { flag: 'q' }));
  await step('readFile hex', () => fsp.readFile(f, 'hex'));
  await step('readFile signal 1', () => fsp.readFile(f, { signal: 1 }));
  await step('readFile signal', () => fsp.readFile(f, { signal: new AbortController().signal, encoding: 'utf8' }));
  await step('readFile signal dir', () => fsp.readFile(dir, { signal: new AbortController().signal }));
  await step('writeFile array', () => fsp.writeFile(f, ['a', 'b', Buffer.from('c')]), f);
  await step('writeFile gen', () => fsp.writeFile(f, (function* () { yield 'x'; yield new Uint8Array([65]); })()), f);
  await step('writeFile agen', () => fsp.writeFile(f, (async function* () { yield 'y'; yield 'z'; })()), f);
  await step('writeFile stream', () => fsp.writeFile(f, Readable.from(['r1', 'r2'])), f);
  await step('writeFile latin1 iter', () => fsp.writeFile(f, ['\xe9'], 'latin1'), f);
  await step('writeFile view', () => fsp.writeFile(f, new Uint16Array([0x6261, 0x6463])), f);
  await step('writeFile empty', () => fsp.writeFile(f, ''), f);
  await step('writeFile num', () => fsp.writeFile(f, 123), f);
  await step('writeFile obj', () => fsp.writeFile(f, {}), f);
  await step('writeFile flush yes', () => fsp.writeFile(f, 'q', { flush: 'yes' }), f);
  await step('writeFile flush', () => fsp.writeFile(f, 'fl', { flush: true }), f);
  await step('writeFile signal flush', () => fsp.writeFile(f, 'sf', { flush: true, signal: new AbortController().signal }), f);
  await step('writeFile signal 1', () => fsp.writeFile(f, 'q', { signal: 1 }), f);
  await step('writeFile aborted new', () => fsp.writeFile(path.join(dir, 'g'), 'q', { signal: aborted }), path.join(dir, 'g'));
  await step('writeFile iter num', () => fsp.writeFile(f, ['a', 5]), f);
  await step('writeFile iter throws', () => fsp.writeFile(f, (function* () { yield 'part'; throw new Error('boom'); })()), f);
  {
    const ac = new AbortController();
    await step('writeFile abort mid', () => fsp.writeFile(f, (function* () { yield 'one'; ac.abort(); yield 'two'; })(),
      { signal: ac.signal }), f);
  }
  {
    let closed = false;
    const it = { [Symbol.iterator]() { return { next: () => ({ value: 7 }), return() { closed = true; return {}; } }; } };
    await step('writeFile iter closed', async () => { try { await fsp.writeFile(f, it); } finally { out('closed', closed); } });
  }
  await step('writeFile fd', () => fdMasked(fsp.writeFile(fd, 'x')));
  await step('writeFile mode bad', () => fsp.writeFile(f, 'x', { mode: 'zz' }));
  await step('writeFile dir', () => fsp.writeFile(dir, 'x'));
  await step('appendFile', () => fsp.appendFile(f, 'Z'), f);
  await step('appendFile flag w', () => fsp.appendFile(f, 'W', { flag: 'w' }), f);
  await step('appendFile latin1', () => fsp.appendFile(f, '\xe9', 'latin1'), f);
  await step('appendFile iter', () => fsp.appendFile(f, ['i', 'j']), f);
  fs.writeFileSync(f, 'hello');
  await step('truncate', () => fsp.truncate(f, 2), f);
  await step('truncate len bad', () => fsp.truncate(f, 'x'), f);
  await step('readdir recursive', async () => {
    for (const d of ['a/x', 'b/y', 'c']) fs.mkdirSync(path.join(dir, 'tree', d), { recursive: true });
    fs.writeFileSync(path.join(dir, 'tree', 'a', 'x', 'f1'), '');
    fs.writeFileSync(path.join(dir, 'tree', 'b', 'f2'), '');
    const names = await fsp.readdir(path.join(dir, 'tree'), { recursive: true });
    const dirents = await fsp.readdir(path.join(dir, 'tree'), { recursive: true, withFileTypes: true });
    return [names.join(), dirents.map((d) => path.relative(dir, path.join(d.parentPath, d.name))).join()];
  });

  const h = await fsp.open(f, 'r+');
  out('own', Object.getOwnPropertyNames(h).join(), typeof h.close, h.close.name, Object.hasOwn(h, 'close'));
  out('proto', Object.getOwnPropertyNames(Object.getPrototypeOf(h)).join());
  await step('fh readFile hex', () => h.readFile({ encoding: 'hex' }));
  await step('fh readFile again', () => h.readFile('utf8'));
  await step('fh readFile aborted', () => h.readFile({ signal: aborted }));
  await step('fh writeFile iter', async () => { await h.truncate(0); await h.writeFile(['p', 'q']); }, f);
  await step('fh appendFile', () => h.appendFile('A'), f);
  await step('fh stat', async () => (await h.stat()).size);
  await step('fh stat null', () => h.stat(null));
  await step('fh write string', async () => { const r = await h.write('st', 0); return r.bytesWritten; }, f);
  await step('fh write hex odd', () => h.write('abc', null, 'hex'));
  await step('fh write bad enc', async () => (await h.write('zz', 0, 'bogus')).bytesWritten, f);
  await step('fh write offset str', () => h.write(Buffer.from('x'), '0'));
  await step('fh read empty', () => h.read(Buffer.alloc(0), 0, 0, 0));
  await step('fh read params', async () => { const r = await h.read({ buffer: Buffer.alloc(2), position: 0 }); return [r.bytesRead, r.buffer.toString()]; });
  await step('fh readv', async () => { const a = Buffer.alloc(1), b = Buffer.alloc(2); const r = await h.readv([a, b], 0); return [r.bytesRead, a + '|' + b]; });
  await step('fh writev', async () => (await h.writev([Buffer.from('V'), Buffer.from('W')], 1)).bytesWritten, f);
  {
    const b = Buffer.alloc(3);
    const p = h.read(b, 0, 3, 0);
    const c = h.close();
    await step('read across close', async () => { const r = await p; await c; return [r.bytesRead, b.toString()]; });
  }
  for (const [m, args] of [['readFile', []], ['writeFile', ['x']], ['appendFile', ['x']], ['read', [1, 2, 3]], ['write', [5]],
    ['stat', []], ['truncate', []], ['sync', []], ['datasync', []], ['chmod', [0o644]], ['chown', [1, 1]],
    ['utimes', [1, 1]], ['readv', [[]]], ['writev', [[]]]]) {
    await step(`closed ${m}`, () => h[m](...args));
  }
  await step('closed close', () => h.close());
  await step('promises.readFile closed', () => fsp.readFile(h));
  await step('promises.writeFile closed', () => fsp.writeFile(h, 'x'));
  await step('promises.appendFile closed', () => fsp.appendFile(h, 'x'));
  await step('read on plain object', () => Object.getPrototypeOf(h).read.call({}));
  fs.closeSync(fd);
})();
