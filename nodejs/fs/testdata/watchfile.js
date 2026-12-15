// fs.watchFile and fs.unwatchFile (node's StatWatcher over libuv's fs-poll): argument checks, the
// watcher's shape and its handle's, one watcher per resolved path, the reference counts behind
// ref and unref, and the change events of a file created, grown, removed and made again, with
// node's stats for each side (zeroed for a missing file), BigIntStats, and the stop event.
'use strict';
const fs = require('fs');
const path = require('path');
const EventEmitter = require('events');

const dir = fs.mkdtempSync(path.join(TMP, 'wf-'));
const f = path.join(dir, 'a.txt');
const show = (e) => `${e.name} ${e.code} ${e.message}`;
const t = (n, fn) => {
  try {
    const v = fn();
    print(n, 'ok', typeof v);
  } catch (e) {
    print(n, 'throws', show(e));
  }
};
const syms = (o) => Object.getOwnPropertySymbols(o).map((s) => `${String(s)}=${typeof o[s] === 'function' ? 'fn' : String(o[s])}`).join(',');
// put writes a watched file at once: a poll between writeFileSync's truncate and its write would
// see it empty.
const put = (p, s) => {
  fs.writeFileSync(`${p}.tmp`, s);
  fs.renameSync(`${p}.tmp`, p);
};
const st = (s) => [s.constructor.name, s.size, s.nlink, s.isFile(), s.mtimeMs > 0, s.mode > 0].join(' ');

print(fs.watchFile.name, fs.watchFile.length, fs.unwatchFile.name, fs.unwatchFile.length);
t('no listener', () => fs.watchFile(f));
t('bad listener', () => fs.watchFile(f, {}, 5));
t('number path', () => fs.watchFile(1, () => {}));
t('nul path', () => fs.watchFile('a\0b', () => {}));
t('interval -1', () => fs.watchFile(f, { interval: -1 }, () => {}));
t('interval str', () => fs.watchFile(f, { interval: 'x' }, () => {}));
t('interval 1.5', () => fs.watchFile(f, { interval: 1.5 }, () => {}));
t('unwatch none', () => fs.unwatchFile(path.join(dir, 'zzz')));
t('unwatch number', () => fs.unwatchFile(1));

const next = (w, ev = 'change') => new Promise((resolve) => w.once(ev, (...a) => resolve(a)));
// The first poll stats the file off the loop; a change before it completes would be no change.
const settle = () => new Promise((resolve) => setTimeout(resolve, 100));

(async () => {
  const l1 = () => {};
  const w = fs.watchFile(f, { interval: 20 }, l1);
  print('ctor', w.constructor.name, w.constructor.length, Object.getPrototypeOf(w.constructor) === EventEmitter,
        Object.getPrototypeOf(Object.getPrototypeOf(w)) === EventEmitter.prototype, w instanceof EventEmitter);
  print('own', Object.keys(w).join(','), syms(w));
  const proto = Object.getPrototypeOf(w);
  print('proto', Object.keys(proto).join(','), syms(proto));
  for (const k of ['start', 'stop', 'ref', 'unref']) {
    const fn = proto[k];
    print(k, JSON.stringify(fn.name), fn.length, typeof fn.prototype);
  }
  print('start()', w.start());
  const h = w._handle;
  let p = Object.getPrototypeOf(h);
  const chain = [];
  while (p && p !== Object.prototype) {
    chain.push(`${p.constructor.name}:${Object.getOwnPropertyNames(p).filter((k) => k !== 'constructor').sort().join('/')}`);
    p = Object.getPrototypeOf(p);
  }
  print('handle', chain.join(' > '), Object.keys(h).join(','), typeof h.onchange, h.hasRef(),
        typeof h.getAsyncId(), Object.getOwnPropertySymbols(h).length);
  const l2 = () => {};
  print('same', fs.watchFile(path.join(dir, '.', 'a.txt'), l2) === w, fs.watchFile(f, { interval: 5 }, l1) === w);
  print('counts', syms(w), w.listenerCount('change'));
  w.unref();
  print('unref', syms(w), h.hasRef());
  w.unref();
  w.unref();
  w.unref();
  print('unref x4', syms(w), h.hasRef());
  w.ref();
  print('ref', syms(w), h.hasRef());
  w.ref();
  w.ref();
  print('ref x3', syms(w), h.hasRef());
  fs.unwatchFile(f, () => {});
  print('unwatch other', syms(w), w.listenerCount('change'), h.hasRef());
  fs.unwatchFile(f, l2);
  print('unwatch l2', syms(w), w.listenerCount('change'), h.hasRef());
  w.ref();

  let [curr, prev] = await next(w);
  print('missing', st(curr), '|', st(prev), syms(w));
  put(f, 'abc');
  [curr, prev] = await next(w);
  print('created', st(curr), '|', st(prev));
  fs.appendFileSync(f, 'def');
  [curr, prev] = await next(w);
  print('grown', st(curr), '|', st(prev));
  fs.unlinkSync(f);
  [curr, prev] = await next(w);
  print('removed', st(curr), '|', st(prev));
  put(f, 'x');
  [curr, prev] = await next(w);
  print('again', st(curr), '|', st(prev));
  const stopped = next(w, 'stop');
  fs.unwatchFile(f);
  print('unwatched', w._handle, w.listenerCount('change'), syms(w));
  await stopped;
  print('stop event');
  w.stop();
  print('stop again', w._handle);
  print('new watcher', fs.watchFile(f, () => {}) !== w);
  fs.unwatchFile(require('url').pathToFileURL(f));

  const g = path.join(dir, 'b.txt');
  fs.writeFileSync(g, '12');
  const wb = fs.watchFile(g, { bigint: true, interval: 20 }, () => {});
  await settle();
  put(g, '12345');
  [curr, prev] = await next(wb);
  print('bigint', st(curr), typeof curr.size, typeof curr.mtimeNs, '|', st(prev));
  t('unwatch buffer', () => fs.unwatchFile(Buffer.from(g)));
  t('watch buffer', () => fs.watchFile(Buffer.from(g), () => {}));
  fs.unwatchFile(g);
  const w1 = fs.watchFile(g, { bigint: 1, interval: 20 }, () => {});
  await settle();
  put(g, '1');
  [curr, prev] = await next(w1);
  print('bigint 1', st(curr), typeof curr.size, '|', st(prev));
  fs.unwatchFile(g);

  // An unpersistent watcher does not keep the program running.
  const wp = fs.watchFile(g, { persistent: false, interval: 20 }, () => {});
  print('unpersistent', wp._handle.hasRef(), syms(wp));
  setTimeout(() => print('done'), 50);
})();
