// readline/promises' Readline at its edges: commit with a write that is no function or a getter that
// queues more, the callbacks helpers as plain functions, the coded cursor error, private state,
// thenables and late callbacks, the class's shape, structuredClone, and the autoCommit job's throw.
const readline = require('readline');
const rlp = require('readline/promises');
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
const tick = () => new Promise((r) => setImmediate(r));
(async () => {
  // A: commit with a non-function write
  const a = sink();
  const ra = new rlp.Readline(a);
  ra.cursorTo(1);
  a.write = 5;
  await ra.commit().then((v) => print('A resolved', v), (e) => print('A rejected', e.name, e.message));
  // C: join order vs the write getter
  const c = sink();
  const rc = new rlp.Readline(c);
  rc.cursorTo(1);
  let first = true;
  Object.defineProperty(c, 'write', { configurable: true, get() {
    if (first) { first = false; rc.cursorTo(8); }
    return function (d, cb) { print('C wrote', JSON.stringify(d)); cb(); return true; };
  } });
  await rc.commit();
  const c2 = sink();
  const rc2 = new rlp.Readline(c2);
  rc2.cursorTo(1);
  Object.defineProperty(c2, 'write', { configurable: true, get() {
    rc2.rollback();
    return function (d, cb) { print('C2 wrote', JSON.stringify(d)); cb(); return true; };
  } });
  await rc2.commit();
  // D: the callbacks functions are ordinary functions
  for (const n of ['clearLine', 'clearScreenDown', 'cursorTo', 'moveCursor']) {
    const f = readline[n];
    print('D', n, typeof f.prototype, JSON.stringify(Object.getOwnPropertyNames(f)));
    attempt('D new ' + n, () => new f(null));
  }
  // E: ERR_INVALID_CURSOR_POS shape
  try { readline.cursorTo(sink(), 'a', 1); } catch (e) {
    print('E', String(e), JSON.stringify(Object.keys(e)), e.stack.split('\n')[0], e instanceof TypeError);
  }
  // F: own keys of an instance
  const rf = new rlp.Readline(sink());
  print('F', Reflect.ownKeys(rf).length, Object.getOwnPropertySymbols(rf).length);
  // G: a proxy of an instance as this
  const rg = new rlp.Readline(sink());
  const pg = new Proxy(rg, {});
  attempt('G cursorTo', () => rlp.Readline.prototype.cursorTo.call(pg, 1));
  attempt('G rollback', () => pg.rollback());
  await rlp.Readline.prototype.commit.call(pg).then(() => print('G commit resolved'), (e) => print('G commit rejected', e.name, e.message));
  // H: the resolver follows thenables
  const h = sink();
  h.write = function (d, cb) { cb({ then(res) { res(42); } }); return true; };
  print('H', await new rlp.Readline(h).commit());
  // I: the write callback called later, after garbage
  const i = sink();
  let held;
  i.write = function (d, cb) { held = cb; return true; };
  const pi = new rlp.Readline(i).cursorTo(3).commit();
  let junk = [];
  for (let k = 0; k < 200000; k++) { junk.push({ k, s: 'x' + k }); if (junk.length > 1000) junk = []; }
  await tick();
  held('late');
  print('I', await pi);
  // J: a Symbol from the default hint
  attempt('J', () => readline.moveCursor(sink(), { [Symbol.toPrimitive](hint) { return hint === 'default' ? Symbol('q') : 3; } }, 0));
  // K: write found on a primitive's prototype
  String.prototype.write = function (d, cb) { 'use strict'; print('K this', typeof this, JSON.stringify(d), typeof cb); return 'kr'; };
  attempt('K', () => readline.cursorTo('abc', 1));
  delete String.prototype.write;
  // S: class shape
  print('S', rlp.Readline.name, rlp.Readline.length, JSON.stringify(Object.getOwnPropertyNames(rlp.Readline)), JSON.stringify(Object.getOwnPropertyNames(rlp.Readline.prototype)));
  const cd = Object.getOwnPropertyDescriptor(rlp.Readline.prototype, 'constructor');
  print('S ctor desc', cd.writable, cd.enumerable, cd.configurable);
  const md = Object.getOwnPropertyDescriptor(rlp.Readline.prototype, 'commit');
  print('S method desc', md.writable, md.enumerable, md.configurable, typeof md.value.prototype);
  // W: structuredClone of an instance
  try { const w = structuredClone(new rlp.Readline(sink())); print('W', JSON.stringify(w), Object.getPrototypeOf(w) === Object.prototype); }
  catch (e) { print('W', e.name, e.message); }
  // B: the autoCommit job with a non-function write
  const b = sink();
  const rb = new rlp.Readline(b, { autoCommit: true });
  rb.cursorTo(1);
  b.write = 'nope';
  process.once('uncaughtException', (e) => print('B uncaught', e.name, e.message));
  await tick();
  await tick();
  print('done');
})();
