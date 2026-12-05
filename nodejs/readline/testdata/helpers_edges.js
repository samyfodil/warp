// The helpers on wrapper objects, a call of the class without new, the arguments each helper passes
// to write, and the autoCommit job run twice.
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
(async () => {
  const s = sink();
  attempt('wrap x', () => readline.cursorTo(s, new Number(1)));
  attempt('wrap y', () => readline.cursorTo(s, 1, new Number(NaN)));
  attempt('wrap move', () => readline.moveCursor(s, new Number(-2), new String('3')));
  attempt('ctor call', () => rlp.Readline.call({}, s));
  attempt('bool wrapper', () => new rlp.Readline(s, { autoCommit: new Boolean(false) }));
  const args = [];
  const a = sink();
  a.write = function (...x) { args.push(x.length); return 'r'; };
  readline.cursorTo(a, 1); readline.moveCursor(a, 1, 1); readline.clearLine(a, 0); readline.clearScreenDown(a);
  print('arg counts', JSON.stringify(args));
  const p = sink();
  let job;
  const orig = process.nextTick;
  process.nextTick = (f) => { job = f; };
  new rlp.Readline(p, { autoCommit: true }).cursorTo(4);
  process.nextTick = orig;
  let junk = [];
  for (let k = 0; k < 200000; k++) { junk.push({ k }); if (junk.length > 1000) junk = []; }
  job(); job.call(5, 'x');
  await new Promise((r) => setImmediate(r));
  print('job twice', JSON.stringify(p.out));
  print('done');
})();
