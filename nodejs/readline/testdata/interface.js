// readline's Interface over plain streams (not a terminal): 'line' events across chunk splits
// and \r\n, async iteration, question() with the prompt written to the output, pause / resume /
// close events, history off a terminal, readline/promises, and the cursor helpers' escapes.
const readline = require('readline');
const rlp = require('readline/promises');
const { PassThrough, Writable } = require('stream');

function sink() {
  const out = [];
  const w = new Writable({ write(c, e, cb) { out.push(String(c)); cb(); } });
  w.out = out;
  return w;
}

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('line events', (done) => {
  const input = new PassThrough();
  const rl = readline.createInterface({ input, crlfDelay: Infinity });
  const lines = [];
  rl.on('line', (l) => lines.push(JSON.stringify(l)));
  rl.on('close', () => { print('lines', lines.join(','), rl.terminal, rl.closed); done(); });
  input.write('al');
  input.write('pha\nbeta\r\ngam');
  input.write('ma\r');
  input.end('\ndelta');
});

task('async iterator', async (done) => {
  const input = new PassThrough();
  const rl = readline.createInterface({ input });
  setImmediate(() => input.end('one\ntwo\nthree\n'));
  const got = [];
  for await (const line of rl) got.push(line);
  print('iterated', got.join('|'));
  done();
});

task('question', (done) => {
  const input = new PassThrough();
  const output = sink();
  const rl = readline.createInterface({ input, output, terminal: false });
  rl.question('name? ', (answer) => {
    print('answer', JSON.stringify(answer), JSON.stringify(output.out.join('')));
    rl.close();
    done();
  });
  input.write('Ada\n');
});

task('events', (done) => {
  const input = new PassThrough();
  const rl = readline.createInterface({ input, output: sink() });
  const ev = [];
  rl.on('pause', () => ev.push('pause'));
  rl.on('resume', () => ev.push('resume'));
  rl.on('close', () => { ev.push('close'); print('events', ev.join(','), rl.line); done(); });
  rl.pause();
  rl.resume();
  rl.setPrompt('> ');
  print('prompt', rl.getPrompt());
  rl.close();
});

task('promises question', async (done) => {
  const input = new PassThrough();
  const output = sink();
  const rl = rlp.createInterface({ input, output });
  setImmediate(() => input.write('42\n'));
  const a = await rl.question('n? ');
  print('promises answer', a, JSON.stringify(output.out.join('')));
  const ac = new AbortController();
  const q = rl.question('never? ', { signal: ac.signal });
  ac.abort();
  try {
    await q;
  } catch (err) {
    print('question aborted', err.name);
  }
  rl.close();
  done();
});

task('cursor helpers', (done) => {
  const out = sink();
  readline.cursorTo(out, 3);
  readline.cursorTo(out, 1, 2);
  readline.moveCursor(out, -2, 1);
  readline.clearLine(out, 0);
  readline.clearScreenDown(out, () => {
    print('escapes', JSON.stringify(out.out.join('')));
    done();
  });
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
