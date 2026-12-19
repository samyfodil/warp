'use strict';
// A worker's process: its environment (a copy, its own, or SHARE_ENV), what it may not do
// (chdir, abort, umask, credentials), its working directory as the parent changes it, its stdio
// (stdout and stderr to the parent's, stdin from worker.stdin), and execArgv.
const { Worker, SHARE_ENV } = require('worker_threads');
const path = require('path');

function run(code, opts = {}, start) {
  return new Promise((resolve) => {
    const w = new Worker(code, { eval: true, ...opts });
    const msgs = [];
    w.on('message', (m) => msgs.push(m));
    w.on('error', (e) => msgs.push(['error', e.name, e.code, e.message]));
    w.on('exit', (code) => resolve({ w, msgs, code }));
    if (start) start(w);
  });
}

const post = `const post = (m) => require('worker_threads').parentPort.postMessage(m);`;

async function main() {
  process.env.WARP_W1 = 'parent';
  let r = await run(`${post}
    post([process.env.WARP_W1, process.env.WARP_W2]);
    process.env.WARP_W1 = 'worker'; process.env.WARP_W3 = 'x'; delete process.env.WARP_W2;
    post([process.env.WARP_W1, process.env.WARP_W3, 'WARP_W3' in process.env, Object.keys(process.env).includes('WARP_W3')]);
  `);
  console.log('1 copy', JSON.stringify(r.msgs), process.env.WARP_W1, process.env.WARP_W3);

  // node's own environment is a C++ hash map, its keys in the order of that platform's hashing.
  r = await run(`${post} post([Object.keys(process.env).sort(), process.env.A, process.env.B]); process.env.C = 3; post(Object.entries(process.env).sort());`,
    { env: { A: 1, B: 'two', [Symbol('s')]: 's' } });
  console.log('2 own', JSON.stringify(r.msgs));

  r = await run(`${post} process.env.WARP_W4 = 'from worker'; post(process.env.WARP_W1);`, { env: SHARE_ENV });
  console.log('3 shared', JSON.stringify(r.msgs), process.env.WARP_W4);
  delete process.env.WARP_W4;

  r = await run(`${post}
    for (const f of ['chdir', 'abort', 'setuid', 'setgid', 'initgroups']) {
      if (typeof process[f] !== 'function') { post([f, typeof process[f]]); continue; }
      try { process[f]('.'); } catch (e) { post([f, e.name, e.code, e.message, process[f].disabled, process[f].name]); }
    }
    try { process.umask(0o22); } catch (e) { post(['umask', e.code, e.message]); }
    post(['umask read', typeof process.umask()]);
  `);
  console.log('4 unavailable', JSON.stringify(r.msgs));

  {
    const before = process.cwd();
    let w;
    r = await run(`${post}
      const { parentPort } = require('worker_threads');
      post(process.cwd());
      parentPort.on('message', () => { post(process.cwd()); parentPort.close(); });
    `, {}, (worker) => {
      w = worker;
      worker.once('message', () => { process.chdir(path.dirname(before)); worker.postMessage('again'); });
    });
    console.log('5 cwd', JSON.stringify(r.msgs.map((d) => path.relative(before, d))));
    process.chdir(before);
  }

  r = await run(`
    console.log('worker stdout');
    console.error('worker stderr');
    process.stdout.write('no newline');
  `, { stdout: true, stderr: true }, (w) => {
    const chunks = [];
    w.stdout.on('data', (d) => chunks.push('out:' + d));
    w.stderr.on('data', (d) => chunks.push('err:' + d));
    w.on('exit', () => console.log('6 piped', JSON.stringify(chunks.sort())));
  });

  r = await run(`${post}
    let data = '';
    process.stdin.setEncoding('utf8');
    process.stdin.on('data', (d) => data += d);
    process.stdin.on('end', () => post(data));
  `, { stdin: true }, (w) => { w.stdin.write('hello '); w.stdin.end('stdin'); });
  console.log('7 stdin', JSON.stringify(r.msgs));

  r = await run(`${post} process.stdin.on('data', () => {}); process.stdin.on('end', () => post('stdin ended'));`);
  console.log('8 no stdin', JSON.stringify(r.msgs));

  r = await run(`${post} post([process.execArgv, process.argv.length]);`, { execArgv: ['--no-warnings', 'x', '--y'] });
  console.log('9 execArgv', JSON.stringify(r.msgs));
  r = await run(`${post} post(process.execArgv);`);
  console.log('10 inherited execArgv', JSON.stringify(r.msgs[0]) === JSON.stringify(process.execArgv));

  r = await run(`${post} post([typeof process.send, typeof process.channel, process.title === undefined, typeof process.pid, process.ppid === ${process.ppid}]);`);
  console.log('11', JSON.stringify(r.msgs));

  // The worker's own stdout reaches the parent's.
  await run(`console.log('to parent stdout')`);
  console.log('12 done');

  // A descriptor the worker opened is closed when it exits, unless it does not track them.
  for (const trackUnmanagedFds of [true, false]) {
    r = await run(`${post} post(require('fs').openSync(${JSON.stringify(__filename)}, 'r'))`, { trackUnmanagedFds });
    const fd = r.msgs[0];
    try {
      console.log('13', trackUnmanagedFds, require('fs').fstatSync(fd).isFile());
      require('fs').closeSync(fd);
    } catch (e) {
      console.log('13', trackUnmanagedFds, e.code);
    }
  }
}

main();
