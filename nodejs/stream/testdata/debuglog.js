// Run with NODE_DEBUG=stream: readable's debug lines, in order, for each of the paths that log one.
// The lines are caught on process.stderr.write (debuglog writes each there), without the pid.
const { Readable, Writable } = require('stream');

let lines = [];
const write = process.stderr.write;
process.stderr.write = (s) => {
  lines.push(String(s).trimEnd().replace(/^STREAM \d+: /, ''));
  return true;
};
const tick = () => new Promise((r) => setImmediate(r));
const flush = (label) => {
  print(label, '|', lines.join(' / '));
  lines = [];
};

function sink(hwm, log) {
  return new Writable({
    highWaterMark: hwm,
    write(chunk, enc, cb) {
      if (log) log.push(String(chunk));
      setImmediate(cb);
    },
  });
}

async function main() {
  const a = new Readable({ read() {} });
  a.push('x');
  a.unshift('y');
  flush('push unshift');
  a.read();
  a.read(0);
  flush('read');
  a.push(null);
  flush('eof');
  await tick();
  flush('after eof');
  a.on('data', () => {});
  await tick();
  flush('end');

  const b = new Readable({ read() {} });
  b.on('readable', () => {});
  await tick();
  flush('on readable');
  b.push('z');
  await tick();
  flush('readable push');

  const c = new Readable({ read() {} });
  c.resume();
  c.pause();
  c.pause();
  await tick();
  flush('resume pause');

  const d = new Readable({ read() {} });
  const got = [];
  const w = sink(1, got);
  d.pipe(w);
  d.push('a');
  d.push('b');
  await tick();
  await tick();
  flush('pipe');
  d.push(null);
  await tick();
  await tick();
  flush('pipe end');

  const e = new Readable({ read() {} });
  const w1 = sink(1);
  const w2 = sink(1);
  e.pipe(w1);
  e.pipe(w2);
  e.push('p');
  await tick();
  await tick();
  flush('two pipes');
  e.unpipe(w1);
  await tick();
  flush('unpipe');

  const f = new Readable({ read() {} });
  const bad = new Writable({ write(chunk, enc, cb) { cb(); } });
  bad.on('error', () => {});
  f.pipe(bad);
  const er = new Error('dest');
  er.stack = 'Error: dest';
  bad.emit('error', er);
  await tick();
  flush('dest error');

  const g = new Readable({ read() {} });
  const h = sink(16);
  g.pipe(h, { end: false });
  h.end();
  await tick();
  await tick();
  flush('dest finish');

  process.stderr.write = write;
  print('got', got.join(''));
}
main();
