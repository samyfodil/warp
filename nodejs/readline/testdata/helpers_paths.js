// Paths of the cursor helpers (readline.cursorTo / moveCursor / clearLine / clearScreenDown) and of
// readline/promises' Readline: argument checks, null streams, callbacks, the written escapes, the
// pending list, autoCommit, commit and rollback.
const readline = require('readline');
const rlp = require('readline/promises');
const { Writable, Readable } = require('stream');

function sink() {
  const out = [];
  const w = new Writable({ write(c, e, cb) { out.push(String(c)); cb(); } });
  w.out = out;
  return w;
}

function attempt(label, fn) {
  try {
    const v = fn();
    print(label, 'ok', typeof v === 'boolean' ? v : typeof v);
  } catch (e) {
    print(label, e.name, e.code, e.message);
  }
}

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('names and lengths', (done) => {
  for (const n of ['cursorTo', 'moveCursor', 'clearLine', 'clearScreenDown']) {
    print(n, readline[n].name, readline[n].length, readline.promises === rlp, rlp[n]);
  }
  for (const n of ['cursorTo', 'moveCursor', 'clearLine', 'clearScreenDown', 'commit', 'rollback']) {
    print('Readline', n, rlp.Readline.prototype[n].name, rlp.Readline.prototype[n].length);
  }
  print(rlp.Readline.name, rlp.Readline.length, Object.getOwnPropertyNames(rlp.Readline.prototype));
  done();
});

task('cursorTo', (done) => {
  const out = sink();
  print('x only', readline.cursorTo(out, 4));
  print('x y', readline.cursorTo(out, 4, 7));
  print('x, y=null', readline.cursorTo(out, 0, null));
  attempt('y only', () => readline.cursorTo(out, undefined, 3));
  attempt('string x', () => readline.cursorTo(out, '3'));
  attempt('NaN x', () => readline.cursorTo(out, NaN));
  attempt('NaN y', () => readline.cursorTo(out, 1, NaN));
  attempt('bad cb', () => readline.cursorTo(out, 1, 2, 'cb'));
  print('null stream', readline.cursorTo(null, 1, 2));
  print('undefined stream', readline.cursorTo(undefined, 1));
  print('no x y', readline.cursorTo(out));
  print('written', JSON.stringify(out.out));
  let order = [];
  readline.cursorTo(null, 1, () => order.push('null cb'));
  readline.cursorTo(out, 1, 2, () => order.push('y cb'));
  readline.cursorTo(out, 'a', 'b', () => order.push('typeless cb'));
  readline.cursorTo(out, 2, () => order.push('x cb'));
  order.push('sync');
  setImmediate(() => { print('order', order.join(',')); done(); });
});

task('moveCursor', (done) => {
  const out = sink();
  readline.moveCursor(out, 0, 0);
  readline.moveCursor(out, -3, 0);
  readline.moveCursor(out, 3, 0);
  readline.moveCursor(out, 0, -2);
  readline.moveCursor(out, 0, 2);
  readline.moveCursor(out, 1, -1);
  readline.moveCursor(out, -1, 1);
  print('null', readline.moveCursor(null, 1, 1), readline.moveCursor(out, 0, 0));
  attempt('bad cb', () => readline.moveCursor(out, 1, 1, 5));
  print('written', JSON.stringify(out.out));
  const order = [];
  readline.moveCursor(null, 1, 1, () => order.push('null'));
  readline.moveCursor(out, 0, 0, () => order.push('zero'));
  readline.moveCursor(out, 1, 0, () => order.push('write'));
  order.push('sync');
  setImmediate(() => { print('order', order.join(',')); done(); });
});

task('clearLine and clearScreenDown', (done) => {
  const out = sink();
  readline.clearLine(out, -1);
  readline.clearLine(out, 1);
  readline.clearLine(out, 0);
  readline.clearLine(out);
  readline.clearLine(out, 'x');
  readline.clearScreenDown(out);
  print('null', readline.clearLine(null, 0), readline.clearLine(undefined, 0),
        readline.clearScreenDown(null), readline.clearScreenDown(undefined));
  attempt('bad cb line', () => readline.clearLine(out, 0, {}));
  attempt('bad cb down', () => readline.clearScreenDown(out, {}));
  print('written', JSON.stringify(out.out));
  const order = [];
  readline.clearLine(null, 0, () => order.push('line'));
  readline.clearScreenDown(null, () => order.push('down'));
  readline.clearLine(out, 0, () => order.push('written'));
  order.push('sync');
  setImmediate(() => { print('order', order.join(',')); done(); });
});

task('Readline arguments', (done) => {
  attempt('no stream', () => new rlp.Readline());
  attempt('readable', () => new rlp.Readline(new Readable({ read() {} })));
  attempt('plain', () => new rlp.Readline({ write() {} }));
  attempt('bad autoCommit', () => new rlp.Readline(sink(), { autoCommit: 1 }));
  attempt('null autoCommit', () => new rlp.Readline(sink(), { autoCommit: null }));
  attempt('call', () => rlp.Readline(sink()));
  const rl = new rlp.Readline(sink());
  attempt('x string', () => rl.cursorTo('1'));
  attempt('x float', () => rl.cursorTo(1.5));
  attempt('y float', () => rl.cursorTo(1, 1.5));
  attempt('y null', () => rl.cursorTo(1, null));
  attempt('dx float', () => rl.moveCursor(1.5, 0));
  attempt('dy string', () => rl.moveCursor(1, 'a'));
  attempt('dy missing', () => rl.moveCursor(1));
  attempt('zero zero', () => rl.moveCursor(0, 0));
  attempt('zero nan', () => rl.moveCursor(0, NaN));
  attempt('dir big', () => rl.clearLine(2));
  attempt('dir string', () => rl.clearLine('0'));
  attempt('dir missing', () => rl.clearLine());
  attempt('detached', () => rlp.Readline.prototype.cursorTo.call({}, 1));
  for (const n of ['moveCursor', 'clearLine', 'clearScreenDown', 'rollback']) {
    attempt('detached ' + n, () => rlp.Readline.prototype[n].call({}, 1, 1));
  }
  attempt('detached moveCursor zero', () => rlp.Readline.prototype.moveCursor.call(5, 0, 0));
  attempt('detached bad arg first', () => rlp.Readline.prototype.cursorTo.call({}, 'a'));
  print('chain', rl.cursorTo(1) === rl, rl.moveCursor(1, 1) === rl, rl.clearLine(0) === rl,
        rl.clearScreenDown() === rl, rl.rollback() === rl);
  print(Object.prototype.toString.call(rl), Object.keys(rl).length);
  done();
});

task('Readline pending list', async (done) => {
  const out = sink();
  const rl = new rlp.Readline(out);
  rl.cursorTo(2).cursorTo(3, 4).moveCursor(-1, 2).clearLine(-1).clearLine(1).clearLine(0).clearScreenDown();
  print('before commit', JSON.stringify(out.out));
  const p = rl.commit();
  print('commit', p instanceof Promise, JSON.stringify(out.out));
  print('resolved', await p);
  print('after commit', JSON.stringify(out.out));
  await rl.commit();
  rl.cursorTo(1).rollback().clearLine(0);
  await rl.commit();
  rlp.Readline.prototype.commit.call({}).then(() => print('detached commit resolved'),
    (e) => print('detached commit', e.name, e.message));
  await new Promise((r) => setImmediate(r));
  print('after rollback', JSON.stringify(out.out));
  done();
});

task('Readline autoCommit', async (done) => {
  const out = sink();
  const rl = new rlp.Readline(out, { autoCommit: true });
  rl.cursorTo(1, 1);
  rl.moveCursor(0, 0);
  rl.moveCursor(2, 0);
  rl.clearLine(1);
  rl.clearScreenDown();
  print('sync', JSON.stringify(out.out));
  await new Promise((r) => setImmediate(r));
  print('after tick', JSON.stringify(out.out));
  print('empty commit', await rl.commit(), JSON.stringify(out.out));
  const off = new rlp.Readline(out, { autoCommit: false });
  off.cursorTo(0);
  await new Promise((r) => setImmediate(r));
  print('off', JSON.stringify(out.out));
  done();
});

(async () => {
  for (const [name, fn] of tasks) {
    print('--', name);
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
