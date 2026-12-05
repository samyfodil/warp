const readline = require('readline');
const rlp = require('readline/promises');
const util = require('util');
const { Writable } = require('stream');
function sink() {
  const out = [];
  const w = new Writable({ write(c, e, cb) { out.push(String(c)); cb(); } });
  w.out = out;
  return w;
}
function attempt(label, fn) {
  try { const v = fn(); print(label, 'ok', typeof v === 'boolean' ? v : typeof v); }
  catch (e) { print(label, e.name, e.code, e.message); }
}
(async () => {
  const out = sink();
  let n = 0;
  const vo = { valueOf() { n++; return 2; }, toString() { return 'S'; } };
  attempt('move valueOf', () => readline.moveCursor(out, vo, 0));
  print('valueOf calls', n);
  attempt('move neg valueOf', () => readline.moveCursor(out, { valueOf() { return -2; }, toString() { return 'S'; } }, 0));
  attempt('move bigint valueOf', () => readline.moveCursor(out, { valueOf() { return 3n; } }, 0));
  attempt('move bigint', () => readline.moveCursor(out, 4n, -5n));
  attempt('clearLine bigint valueOf', () => readline.clearLine(out, { valueOf() { return -1n; } }));
  attempt('move symbol', () => readline.moveCursor(out, Symbol('s'), 0));
  attempt('clearLine symbol', () => readline.clearLine(out, Symbol('s')));
  attempt('cursorTo prim stream', () => readline.cursorTo('str', 1));
  attempt('cursorTo num stream', () => readline.cursorTo(5, 1));
  attempt('cursorTo no write', () => readline.cursorTo({}, 1));
  attempt('move str', () => readline.moveCursor(out, ' 3 ', '-2'));
  await new Promise((r) => setImmediate(r));
  print('written', JSON.stringify(out.out));

  let g = 0;
  const seq = [1, true, 0];
  attempt('getter seq', () => new rlp.Readline(sink(), { get autoCommit() { return seq[g++]; } }));
  print('getter reads', g);
  g = 0;
  const seq2 = [true, true, false];
  const o2 = sink();
  try {
    const r2 = new rlp.Readline(o2, { get autoCommit() { return seq2[g++]; } });
    r2.cursorTo(1);
    await new Promise((r) => setImmediate(r));
    print('seq2 reads', g, JSON.stringify(o2.out));
  } catch (e) { print('seq2', e.name, e.message); }
  const fnOpts = Object.assign(function () {}, { autoCommit: 1 });
  attempt('fn options', () => new rlp.Readline(sink(), fnOpts));
  String.prototype.autoCommit = 1;
  attempt('string options', () => new rlp.Readline(sink(), 'abc'));
  delete String.prototype.autoCommit;

  class S extends rlp.Readline { extra() { return 'x'; } }
  const so = sink();
  try {
    const s = new S(so);
    s.cursorTo(3).clearScreenDown();
    await s.commit();
    print('subclass', s instanceof rlp.Readline, s.extra(), JSON.stringify(so.out));
  } catch (e) { print('subclass', e.name, e.message); }
  const ro = sink();
  try {
    const rr = Reflect.construct(rlp.Readline, [ro], Object);
    print('reflect', Object.getPrototypeOf(rr) === Object.prototype, typeof rlp.Readline.prototype.cursorTo.call(rr, 1));
  } catch (e) { print('reflect', e.name, e.message); }
  const rl = new rlp.Readline(sink());
  print('inspect', util.inspect(rl), util.inspect(rlp.Readline.prototype));
  const pd = Object.getOwnPropertyDescriptor(rlp.Readline, 'prototype');
  print('proto desc', pd.writable, pd.enumerable, pd.configurable);
  print('ctor', rlp.Readline.prototype.constructor === rlp.Readline);
  attempt('new method', () => new rl.cursorTo(1));
  for (const t of [5, undefined, null, 'x']) {
    await rlp.Readline.prototype.commit.call(t).then(() => print('commit', t, 'resolved'), (e) => print('commit', t, e.name, e.message));
  }
  const bad = { write() { throw new Error('wboom'); } };
  // isWritable requires a real Writable; use one with a throwing write
  const tw = sink();
  tw.write = () => { throw new Error('wboom'); };
  const rt = new rlp.Readline(tw);
  rt.cursorTo(1);
  await rt.commit().then(() => print('tw resolved'), (e) => print('tw rejected', e.message));
  tw.write = function (d, cb) { print('tw todo kept', JSON.stringify(d)); cb(7); return true; };
  print('tw resolve value', await rt.commit());
  // write callback called twice and with an argument
  const tw2 = sink();
  tw2.write = function (d, cb) { print('cb length', cb.length, JSON.stringify(cb.name)); cb('first'); cb('second'); return true; };
  print('twice', await new rlp.Readline(tw2).commit());
  // reentrant write: cursorTo during commit
  const tw3 = sink();
  let rr3;
  tw3.write = function (d, cb) { rr3.cursorTo(9); print('reentrant', JSON.stringify(d)); cb(); return true; };
  rr3 = new rlp.Readline(tw3);
  rr3.cursorTo(1);
  await rr3.commit();
  tw3.write = function (d, cb) { print('reentrant after', JSON.stringify(d)); cb(); return true; };
  await rr3.commit();
  // autoCommit: stream.write replaced before the tick
  const ao = sink();
  const ar = new rlp.Readline(ao, { autoCommit: true });
  ar.cursorTo(5);
  ao.write = function (...a) { print('late write', a.length, JSON.stringify(a[0])); return true; };
  await new Promise((r) => setImmediate(r));

  let reads = 0;
  const flip = { valueOf() { return ++reads === 1 ? 1 : -1; } };
  attempt('clearLine stateful', () => readline.clearLine(out, flip));
  print('clearLine reads', reads);
  reads = 0;
  attempt('move stateful', () => readline.moveCursor(out, { valueOf() { return ++reads === 1 ? -1 : 5; } }, 0));
  print('move reads', reads);
  reads = 0;
  attempt('move stateful pos', () => readline.moveCursor(out, { valueOf() { return ++reads <= 2 ? 7 : -7; } }, 0));
  print('move pos reads', reads);
  const hints = [];
  attempt('move hints', () => readline.moveCursor(out, { [Symbol.toPrimitive](h) { hints.push(h); return 2; } }, 0));
  print('hints', hints.join(','));
  hints.length = 0;
  attempt('move hints neg', () => readline.moveCursor(out, { [Symbol.toPrimitive](h) { hints.push(h); return -2; } }, 0));
  print('hints neg', hints.join(','));
  hints.length = 0;
  attempt('clear hints', () => readline.clearLine(out, { [Symbol.toPrimitive](h) { hints.push(h); return 0; } }));
  print('clear hints', hints.join(','));
  attempt('move string pos', () => readline.moveCursor(out, { valueOf() { return 2; }, toString() { return 'T'; } }, 0));
  attempt('move toString only', () => readline.moveCursor(out, { toString() { return '4'; } }, 0));
  attempt('move date', () => readline.moveCursor(out, Object.assign(new Date(5), { toString() { return 'D'; } }), 0));
  attempt('move array', () => readline.moveCursor(out, [3], 0));
  attempt('move bigint flip', () => { let k = 0; return readline.moveCursor(out, { valueOf() { return ++k === 1 ? 2n : -2n; } }, 0); });
  attempt('move bigint neg flip', () => { let k = 0; return readline.moveCursor(out, { valueOf() { return ++k === 1 ? -2n : 9n; } }, 0); });
  attempt('move nan', () => readline.moveCursor(out, NaN, 'x'));
  attempt('move throwing', () => readline.moveCursor(out, { valueOf() { throw new Error('vboom'); } }, 0));
  attempt('clear throwing', () => readline.clearLine(out, { get [Symbol.toPrimitive]() { throw new Error('gboom'); } }));
  attempt('cursorTo toPrim', () => readline.cursorTo(out, 1.5, 2));
  attempt('write getter throws', () => readline.cursorTo({ get write() { throw new Error('wgboom'); } }, 1));
  attempt('write non-function', () => readline.clearScreenDown({ write: 3 }));
  attempt('write non-function clearLine', () => readline.clearLine({ write: null }, 0));
  attempt('write non-function move', () => readline.moveCursor({ write: 'w' }, 1, 1));
  await new Promise((r) => setImmediate(r));
  print('written2', JSON.stringify(out.out));

  let ag = 0;
  const thirdObj = {};
  const aseq = [true, true, thirdObj];
  const ao2 = sink();
  const ar2 = new rlp.Readline(ao2, { get autoCommit() { return aseq[ag++]; } });
  ar2.cursorTo(2);
  await new Promise((r) => setImmediate(r));
  print('getter object reads', ag, JSON.stringify(ao2.out));
  ag = 0;
  const bseq = [true, 'no'];
  attempt('getter invalid', () => new rlp.Readline(sink(), { get autoCommit() { return bseq[ag++]; } }));
  print('getter invalid reads', ag);
  ag = 0;
  attempt('getter nullish', () => new rlp.Readline(sink(), { get autoCommit() { ag++; return null; } }));
  print('getter nullish reads', ag);
  attempt('getter throws', () => new rlp.Readline(sink(), { get autoCommit() { throw new Error('aboom'); } }));
  attempt('options null', () => new rlp.Readline(sink(), null));
  for (const m of ['cursorTo', 'clearScreenDown', 'rollback', 'clearLine', 'moveCursor', 'commit']) {
    for (const t of [undefined, null, 5]) {
      attempt('nullish this ' + m + ' ' + String(t), () => {
        const r = rlp.Readline.prototype[m].call(t, 1, 1);
        if (r instanceof Promise) r.catch((e) => print('nullish commit rejected', e.name, e.message));
        return r;
      });
    }
  }
  await new Promise((r) => setImmediate(r));
  const wp = Object.getOwnPropertyDescriptor(rlp.Readline, 'prototype');
  print('prototype desc', wp.writable, wp.enumerable, wp.configurable);
  (function () { 'use strict'; try { rlp.Readline.prototype = {}; print('prototype assign ok'); } catch (e) { print('prototype assign', e.name); } })();
  const rcb = [];
  const tw4 = sink();
  tw4.write = function (d, cb) { rcb.push(cb.length, cb.name, typeof cb.prototype, d); cb(); return true; };
  await new rlp.Readline(tw4).commit();
  print('resolver', JSON.stringify(rcb));
  const ticks = [];
  const origTick = process.nextTick;
  process.nextTick = function (...a) { ticks.push([this === process, a.length, typeof a[0], a[0] && a[0].length, a[0] && a[0].name]); return origTick.apply(this, a); };
  const tstream = sink();
  new rlp.Readline(tstream, { autoCommit: true }).cursorTo(1).moveCursor(1, 0).clearLine(0).clearScreenDown();
  readline.clearLine(null, 0, () => {});
  process.nextTick = origTick;
  print('tick shapes', JSON.stringify(ticks));
  await new Promise((r) => setImmediate(r));
  const m1 = sink();
  const m2 = sink();
  process.nextTick = undefined;
  attempt('nextTick missing helper', () => readline.cursorTo(null, 1, () => {}));
  attempt('nextTick missing class', () => new rlp.Readline(m2, { autoCommit: true }).cursorTo(1));
  process.nextTick = origTick;
  // nextTick monkeypatch
  const orig = process.nextTick;
  let patched = 0;
  process.nextTick = function (...a) { patched++; return orig.apply(this, a); };
  readline.cursorTo(null, 1, () => {});
  new rlp.Readline(sink(), { autoCommit: true }).clearScreenDown();
  process.nextTick = orig;
  print('patched nextTick calls', patched);
  await new Promise((r) => setImmediate(r));
  print('done');
})();
