// fs.watch and fs.promises.watch (node's FSWatcher over libuv's fs events): argument checks, the
// watcher's shape and its FSEvent handle's, the events of a directory's entries (made, grown,
// renamed, removed, a directory made, a file under it) and of a watched file, filename
// encodings, ref and unref, close and its event, AbortSignal, the async iterator, and recursive
// watching. Each step waits until the events stop (300ms without one) and prints them as a sorted
// set, the batching of events being the platform's. A new watcher gets a moment to arm (libuv
// arms a kqueue watch on its next loop turn, FSEvents its stream on a thread of its own). macOS's
// FSEvents keeps an entry's "created" flag on its later events and reports the watched directory
// itself, so there the steps print the entries named, not the kinds of event.
'use strict';
const fs = require('fs');
const fsp = require('fs/promises');
const path = require('path');
const EventEmitter = require('events');

const dir = fs.mkdtempSync(path.join(TMP, 'w-'));
const sub = (s) => String(s).split(dir).join('<dir>');
const show = (e) => `${e.name} ${e.code} ${e.syscall} ${sub(e.message)} ${e.filename === undefined ? '-' : sub(e.filename)}`;
const t = (n, fn) => {
  try {
    const v = fn();
    print(n, 'ok', v?.constructor?.name);
    v?.close?.();
  } catch (e) {
    print(n, 'throws', show(e));
  }
};
const syms = (o) => Object.getOwnPropertySymbols(o).map((s) => `${String(s)}=${typeof o[s] === 'function' ? 'fn' : String(o[s])}`).join(',');
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const quiet = 300;
const darwin = process.platform === 'darwin';
const armed = (w) => sleep(100).then(() => w);

// collect runs action and gathers w's change events until none came for quiet ms; given only, it
// keeps just the events of that type.
async function collect(w, action, only) {
  const seen = new Set();
  let last = Date.now();
  const on = (type, name) => {
    last = Date.now();
    if (only && type !== only) return;
    const n = Buffer.isBuffer(name) ? `<buffer ${name.toString()}>` : name;
    if (!darwin) {
      seen.add(`${type}:${n}`);
    } else if (n !== path.basename(dir)) {
      seen.add(n);
    }
  };
  w.on('change', on);
  action();
  last = Date.now();
  while (Date.now() - last < quiet) await sleep(50);
  w.off('change', on);
  return [...seen].sort().join(' ') || '(none)';
}

(async () => {
  print(fs.watch.name, fs.watch.length, typeof fsp.watch, fsp.watch.length);
  t('number', () => fs.watch(1));
  t('missing', () => fs.watch(path.join(dir, 'nope')));
  t('opts number', () => fs.watch(dir, 5));
  t('bad encoding', () => fs.watch(dir, 'nope'));
  t('bad signal', () => fs.watch(dir, { signal: 1 }));
  t('string opts', () => fs.watch(dir, 'utf8'));
  t('listener only', () => fs.watch(dir, () => {}));

  const w = fs.watch(dir);
  print('ctor', w.constructor.name, w.constructor.length, Object.getPrototypeOf(w.constructor) === EventEmitter, w instanceof EventEmitter);
  print('own', Object.keys(w).join(','), syms(w));
  const proto = Object.getPrototypeOf(w);
  print('proto', Object.keys(proto).join(','), syms(proto));
  for (const k of ['start', 'close', 'ref', 'unref']) {
    const fn = proto[k];
    print(k, JSON.stringify(fn.name), fn.length, typeof fn.prototype);
  }
  const h = w._handle;
  let p = Object.getPrototypeOf(h);
  const chain = [];
  while (p && p !== Object.prototype) {
    chain.push(`${p.constructor.name}:${Reflect.ownKeys(p).filter((k) => k !== 'constructor').map(String).sort().join('/')}`);
    p = Object.getPrototypeOf(p);
  }
  print('handle', chain.join(' > '), Object.keys(h).join(','), typeof h.onchange, h.initialized, h.owner === w, h.hasRef(),
        typeof h.getAsyncId());
  const fsEventProto = Object.getPrototypeOf(h);
  for (const k of ['initialized', 'owner']) {
    const d = Object.getOwnPropertyDescriptor(fsEventProto, k);
    print('accessor', k, typeof d.get, typeof d.set, d.enumerable, d.configurable);
  }
  w.unref();
  print('unref', h.hasRef());
  w.ref();
  print('ref', h.hasRef());

  const f = path.join(dir, 'a.txt');
  await armed(w);
  print('create', await collect(w, () => fs.writeFileSync(f, 'abc')));
  print('append', await collect(w, () => fs.appendFileSync(f, 'def')));
  // NTFS at times also reports the renamed entry as changed.
  print('rename', await collect(w, () => fs.renameSync(f, path.join(dir, 'b.txt')), process.platform === 'win32' && 'rename'));
  print('unlink', await collect(w, () => fs.unlinkSync(path.join(dir, 'b.txt'))));
  print('mkdir', await collect(w, () => fs.mkdirSync(path.join(dir, 'sub'))));
  print('nested', await collect(w, () => fs.writeFileSync(path.join(dir, 'sub', 'x'), 'x')));
  const closed = new Promise((resolve) => w.once('close', resolve));
  w.close();
  print('closed', w._handle, h.initialized);
  await closed;
  print('close event');
  w.close();
  print('after close', await collect(w, () => fs.writeFileSync(path.join(dir, 'c.txt'), 'c')));

  const g = path.join(dir, 'g.txt');
  fs.writeFileSync(g, 'g');
  const wf = await armed(fs.watch(g));
  print('file append', await collect(wf, () => fs.appendFileSync(g, 'h')));
  print('file chmod', await collect(wf, () => fs.chmodSync(g, 0o600)));
  wf.close();

  const wb = await armed(fs.watch(dir, { encoding: 'buffer' }));
  print('buffer', await collect(wb, () => fs.writeFileSync(path.join(dir, 'b1'), '')));
  wb.close();
  const wh = await armed(fs.watch(dir, 'hex'));
  print('hex', await collect(wh, () => fs.writeFileSync(path.join(dir, 'h1'), '')));
  wh.close();

  const wp = fs.watch(dir, { persistent: 1 });
  print('persistent 1', wp._handle.hasRef());
  wp.close();

  const ac = new AbortController();
  const ws = fs.watch(dir, { signal: ac.signal });
  const wsClosed = new Promise((resolve) => ws.once('close', resolve));
  ac.abort();
  await wsClosed;
  print('signal closed', ws._handle);
  const wa = fs.watch(dir, { signal: AbortSignal.abort() });
  print('aborted at once', wa._handle !== null);
  await new Promise((resolve) => wa.once('close', resolve));
  print('aborted closed', wa._handle);

  // The iterator: the first event, then an abort.
  for (const [n, opts] of [['persistent str', { persistent: 'x' }], ['recursive str', { recursive: 'x' }],
                           ['encoding bad', { encoding: 'nope' }], ['opts null', null], ['aborted', { signal: AbortSignal.abort() }]]) {
    try {
      const it = fsp.watch(dir, opts);
      print(n, 'iterator', typeof it.next);
      await it.next();
      print(n, 'next ok');
    } catch (e) {
      print(n, show(e));
    }
  }
  const pac = new AbortController();
  const it = fsp.watch(dir, { signal: pac.signal });
  const first = it.next();
  await sleep(100);
  fs.writeFileSync(path.join(dir, 'p1'), 'p');
  const r = await first;
  print('iterated', r.done, r.value.filename, typeof r.value.eventType);
  await sleep(quiet);
  pac.abort();
  try {
    print('after abort', JSON.stringify(await it.next()));
  } catch (e) {
    print('after abort', e.name, e.code);
  }

  // Recursive: a file made two levels down.
  const rd = path.join(dir, 'r');
  fs.mkdirSync(path.join(rd, 's'), { recursive: true });
  const wr = fs.watch(rd, { recursive: true });
  print('recursive', wr.constructor.name);
  await sleep(quiet);
  print('deep', await collect(wr, () => fs.writeFileSync(path.join(rd, 's', 'deep'), 'd')));
  print('new dir', await collect(wr, () => fs.mkdirSync(path.join(rd, 't'))));
  print('in new dir', await collect(wr, () => fs.writeFileSync(path.join(rd, 't', 'u'), 'u')));
  const wrClosed = new Promise((resolve) => wr.once('close', resolve));
  wr.close();
  await wrClosed;
  print('recursive closed');

  // An unreferenced watcher does not keep the program running.
  fs.watch(dir, { persistent: false });
  setTimeout(() => print('done'), 50);
})();
