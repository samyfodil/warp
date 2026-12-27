'use strict';
// cluster, with this file as its workers (which report to the primary in messages): the primary's
// and a worker's module and Worker shapes, setupPrimary's settings and 'setup', fork and the events
// in their order (fork, online, listening, message, disconnect, exit), the connections a round-robin
// handle hands the workers in turn, worker.send and process.send, disconnect from either side,
// destroy from either side, a worker that exits, a UDP socket's shared handle, cluster.disconnect,
// and the errors the modules throw with their frames. Events whose order the OS decides (a killed
// or exiting worker's disconnect and exit) print sorted.
process.env.NODE_CLUSTER_SCHED_POLICY ??= 'rr';
const cluster = require('cluster');
const net = require('net');
const dgram = require('dgram');

const keys = (o) => Object.keys(o).join(',');
const frames = (stack) => stack.split('\n').slice(1)
  .filter((l) => l.includes('node:internal/cluster') || l.includes('node:cluster'))
  .map((l) => l.trim()).slice(0, 4).join(' | ');

if (cluster.isWorker) runWorker(); else runPrimary();

function runWorker() {
  const w = cluster.worker;
  const report = (...a) => process.send({ report: a.map(String).join(' ') });
  report('shape', w.id, w.state, cluster.isWorker, cluster.isMaster, cluster.isPrimary, keys(cluster), keys(w),
    w.process === process, w.isConnected(), w.isDead(), w.exitedAfterDisconnect, w instanceof cluster.Worker,
    'NODE_UNIQUE_ID' in process.env, process.env.EXTRA, JSON.stringify(process.argv.slice(2)));
  // After the channel's end the worker lives until the primary, told of that end, closes its stdin:
  // otherwise a busy primary can read the end after the worker's exit and emit 'exit' first.
  w.on('disconnect', () => process.stdin.resume());
  let server, udp;
  process.on('message', (m) => {
    switch (m.do) {
      case 'listen':
        server = net.createServer((s) => {
          s.end(`w${w.id}`);
          report('conn', w.state);
        });
        if (m.max !== undefined) server.maxConnections = m.max;
        server.listen(0, '127.0.0.1', () => report('listening', w.state, server.address().address,
          typeof server.address().port));
        break;
      case 'port':
        report('port', server.address().port);
        break;
      case 'echo':
        process.send({ echo: m.v });
        break;
      case 'udp':
        udp = dgram.createSocket('udp4');
        udp.on('message', (msg) => {
          report('udp got', msg);
          udp.close(() => report('udp closed'));
        });
        udp.bind(0, '127.0.0.1', () => report('udp port', udp.address().port));
        break;
      case 'disconnect':
        w.disconnect();
        report('disconnecting', w.state, w.exitedAfterDisconnect);
        break;
      case 'destroy':
        w.destroy();
        break;
      case 'exit':
        process.exit(m.code);
        break;
      case 'errors': {
        const t = (label, f) => {
          try {
            report(label, 'ok', f());
          } catch (e) {
            report(label, e.name, e.code, e.message, '|', frames(e.stack));
          }
        };
        t('worker kill', () => new cluster.Worker().kill());
        t('getServer', () => cluster._getServer(null, { port: 1 }, () => {}));
        report('errors done');
        break;
      }
    }
  });
}

function runPrimary() {
  const fmt = (v) => (v instanceof cluster.Worker ? `w${v.id}` :
    v && typeof v === 'object' ? JSON.stringify(v, (k, x) => (k === 'port' && x > 0 ? 'P' : x)) : String(v));
  // Each line's event waits for an until() that asks for it, one asked before or after it came.
  let held = null;
  const waiters = [];
  const unclaimed = [];
  const matches = (w, kind, worker) => w.kind === kind && (!w.worker || !worker || w.worker === worker);
  const line = (kind, worker, text) => {
    const shown = text.replace(/port \d+/, 'port P');
    if (held && worker && held.has(worker.id)) held.get(worker.id).push(shown);
    else print(shown);
    const i = waiters.findIndex((w) => matches(w, kind, worker));
    if (i < 0) unclaimed.push({ kind, worker, text });
    else waiters.splice(i, 1)[0].resolve(text);
  };
  const until = (kind, worker) => new Promise((resolve) => {
    const i = unclaimed.findIndex((e) => matches({ kind, worker }, e.kind, e.worker));
    if (i < 0) waiters.push({ kind, worker, resolve });
    else resolve(unclaimed.splice(i, 1)[0].text);
  });
  const t = (label, f) => {
    try {
      print(label, 'ok', fmt(f()));
    } catch (e) {
      print(label, e.name, e.code, e.message, '|', frames(e.stack));
    }
  };

  print('primary', keys(cluster), cluster.isPrimary, cluster.isMaster, cluster.isWorker, cluster.schedulingPolicy,
    cluster.SCHED_NONE, cluster.SCHED_RR, JSON.stringify(cluster.settings), cluster.setupMaster === cluster.setupPrimary);
  print('Worker', cluster.Worker.name, cluster.Worker.length, keys(cluster.Worker.prototype),
    Object.getPrototypeOf(cluster.Worker) === require('events'));
  print('fns', ['fork', 'disconnect', 'setupPrimary', 'setupMaster'].map((k) =>
    `${k}:${JSON.stringify(cluster[k].name)}/${cluster[k].length}`).join(' '));
  const bare = new cluster.Worker();
  print('bare', keys(bare), bare.state, bare.id, bare.exitedAfterDisconnect, cluster.Worker({ id: 7.9, state: 's' }).id,
    new cluster.Worker(null).state);
  t('bare isDead', () => bare.isDead());
  t('bare isConnected', () => bare.isConnected());
  t('bare send', () => bare.send('x'));
  t('bare kill', () => bare.kill());
  t('bare disconnect', () => bare.disconnect());

  cluster.on('disconnect', (worker) => worker.process.stdin.end());
  for (const ev of ['fork', 'online', 'listening', 'disconnect']) {
    cluster.on(ev, (worker, ...a) => line(ev, worker, [ev, ...[worker, ...a].map(fmt)].join(' ')));
  }
  cluster.on('exit', (worker, code, signal) => line('exit', worker, `exit ${fmt(worker)} ${signal || code}`));
  cluster.on('setup', (s) => line('setup', null, ['setup', keys(s), s.exec === __filename, JSON.stringify(s.args),
    JSON.stringify(s.execArgv), s.silent].join(' ')));
  cluster.on('message', (worker, m, handle) => {
    if (m.report) line(m.report.split(' ')[0], worker, `w${worker.id} ${m.report}`);
    else line('message', worker, `message w${worker.id} ${JSON.stringify(m)} ${handle}`);
  });
  const value = async (worker, what) => {
    worker.send({ do: what });
    return (await until(what, worker)).split(' ').pop();
  };
  const fetch = (port) => new Promise((resolve) => {
    let got = '';
    net.connect(port, '127.0.0.1').on('data', (d) => { got += d; }).on('end', () => resolve(got));
  });
  const start = async (env) => {
    const w = cluster.fork(env);
    print('forked', fmt(w), w.state, keys(w), w.isConnected(), w.isDead(), keys(cluster.workers),
      cluster.workers[w.id] === w, typeof w.process.pid);
    await until('shape', w);
    return w;
  };

  (async () => {
    cluster.setupPrimary({ exec: __filename, args: ['worker-arg'], stdio: ['pipe', 'inherit', 'inherit', 'ipc'] });
    print('settings', keys(cluster.settings));
    await until('setup');

    const w1 = await start({ EXTRA: 'one' });
    w1.send({ do: 'listen' });
    await until('listening', w1);
    const p1 = await value(w1, 'port');
    const w2 = await start();
    w2.send({ do: 'listen' });
    await until('listening', w2);
    const p2 = await value(w2, 'port');
    const original = process._debugProcess;
    let pending = null;
    process._debugProcess = (pid) => print('debugProcess', pid === w1.process.pid ? 'w1' : pid === pending?.process.pid ? 'pending' : 'other');
    pending = cluster.fork();
    process.emit('internalMessage', { cmd: 'NODE_DEBUG_ENABLED' });
    process.emit('internalMessage', { cmd: 'NODE_OTHER' });
    await until('shape', pending);
    process._debugProcess = original;
    pending.send({ do: 'disconnect' });
    await until('exit', pending);
    print('same port', p1 === p2, w1.state, w2.state);
    const served = [];
    for (let i = 0; i < 4; i++) {
      const done = until('conn');
      served.push(await fetch(+p1));
      await done;
    }
    print('round robin', served.join(' '));

    w1.send({ do: 'echo', v: [1, 'two', { three: 3 }, null] });
    await until('message', w1);
    print('send', w1.send({ do: 'echo', v: 'cb' }, () => print('send cb')), typeof w1.send);
    await until('message', w1);

    w2.send({ do: 'disconnect' });
    await until('exit', w2);
    print(fmt(w2), w2.state, w2.exitedAfterDisconnect, w2.isDead(), w2.isConnected(), keys(cluster.workers));
    served.length = 0;
    for (let i = 0; i < 2; i++) {
      const done = until('conn');
      served.push(await fetch(+p1));
      await done;
    }
    print('one worker', served.join(' '));
    const full = await start();
    full.send({ do: 'listen', max: 0 });
    // The worker's report, then the primary's 'listening', which w1's connections must not pass.
    await until('listening', full);
    await until('listening', full);
    served.length = 0;
    for (let i = 0; i < 3; i++) {
      const done = until('conn');
      served.push(await fetch(+p1));
      await done;
    }
    print('full worker', served.join(' '));
    full.send({ do: 'disconnect' });
    await until('exit', full);

    if (process.platform === 'win32') {
      print('udp skipped');
    } else {
      const w = await start();
      const port = await value(w, 'udp');
      await until('listening', w);
      const s = dgram.createSocket('udp4');
      s.send('ping', +port, '127.0.0.1', () => s.close());
      await until('udp', w);
      await until('udp', w);
      w.send({ do: 'disconnect' });
      await until('exit', w);
    }

    const w3 = await start();
    // The worker's destroy() exits right after disconnecting, so node too emits the two in either order.
    held = new Map([[w3.id, []]]);
    const gone3 = Promise.all([until('disconnect', w3), until('exit', w3)]);
    w3.send({ do: 'destroy' });
    await gone3;
    print(...held.get(w3.id).sort());
    print(fmt(w3), w3.state, w3.exitedAfterDisconnect);

    const w4 = await start();
    held = new Map([[w4.id, []]]);
    const gone4 = Promise.all([until('disconnect', w4), until('exit', w4)]);
    w4.destroy();
    await gone4;
    print(...held.get(w4.id).sort());
    print(fmt(w4), w4.state, w4.exitedAfterDisconnect, w4.process.killed);

    const w5 = await start();
    held = new Map([[w5.id, []]]);
    const gone5 = Promise.all([until('disconnect', w5), until('exit', w5)]);
    w5.send({ do: 'exit', code: 3 });
    await gone5;
    print(...held.get(w5.id).sort());
    held = null;
    print(fmt(w5), w5.state, w5.exitedAfterDisconnect, keys(cluster.workers));

    w1.send({ do: 'errors' });
    await until('errors', w1);
    t('send symbol', () => w1.send(Symbol('s')));

    const exited = until('exit', w1);
    cluster.disconnect(() => print('disconnect cb', w1.state, keys(cluster.workers)));
    print('disconnecting', w1.state, w1.exitedAfterDisconnect, keys(cluster.workers));
    await exited;
    cluster.disconnect(() => print('empty disconnect cb'));

    cluster.setupPrimary({ inspectPort: null });
    t('fork bad inspect port', () => cluster.fork());
    for (const execArgv of [['--prof'], ['--prof', '--logfile=x.log'], ['--inspect'], new Set(['--prof']),
      { length: 1, 0: { toString: () => '--prof-process' } }]) {
      t('setupPrimary execArgv', () => {
        cluster.setupPrimary({ execArgv });
        return cluster.settings.execArgv;
      });
    }
  })();
}
