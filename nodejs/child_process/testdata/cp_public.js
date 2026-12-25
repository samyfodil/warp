// child_process beyond spawn.js, sync.js and fork.js: its exports and shapes, what each function
// reads of its options and in what order, what each throws and the frames it throws from, the
// properties a ChildProcess has, the errors exec and the sync forms make, and the frames the
// listeners of its events run in.
'use strict';
const cp = require('child_process');
const path = require('path');
const util = require('util');
const EventEmitter = require('events');

const child = path.join(__dirname, 'fork_child.js');
const keyName = (k) => (typeof k === 'symbol' ? `[${k.description}]` : k);
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const flags = `${d.enumerable ? 'e' : '-'}${d.configurable ? 'c' : '-'}${'value' in d ? (d.writable ? 'w' : '-') : ''}`;
  if ('value' in d) {
    const v = d.value;
    if (typeof v === 'function') return `fn ${JSON.stringify(v.name)}/${v.length} ${flags}${'prototype' in v ? ' proto' : ''}`;
    if (v && typeof v === 'object') return `${v.constructor?.name} ${flags}`;
    return `${typeof v} ${flags}`;
  }
  return `accessor get=${d.get && JSON.stringify(d.get.name)} set=${d.set && JSON.stringify(d.set.name)} ${flags}`;
};
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('node:internal/modules/') || l.includes('node:internal/main/')) break;
    if (l.includes('cp_public.js')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
// The frames a listener runs in: node's, under it, up to the first that is not.
// upToClose cuts them after maybeClose: whether the exit or the last stdio stream comes last, and so
// what is under it, is a race in node too.
const upToClose = (s) => s.replace(/(maybeClose \([^)]*\)).*/, '$1');
const here = () => {
  const out = [];
  for (const l of String(new Error().stack).split('\n').slice(3).map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    if (l.includes('cp_public.js')) continue;
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const fmtErr = (e) => `${e && e.name} ${e && e.code} ${JSON.stringify(e && e.message)}`;
const show = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', typeof v);
    if (v instanceof cp.ChildProcess) v.on('error', (e) => print(label, 'error event', fmtErr(e)));
  } catch (e) {
    print(label, fmtErr(e), frames(e));
  }
};
const tracing = (o) => {
  const reads = [];
  const p = new Proxy(o, {
    get(t, k) {
      reads.push(keyName(k));
      return t[k];
    },
  });
  return [p, reads];
};

// Exports and shapes.
for (const k of Reflect.ownKeys(cp)) print('cp', keyName(k), desc(cp, k));
print('ChildProcess', cp.ChildProcess.name, cp.ChildProcess.length, Object.getPrototypeOf(cp.ChildProcess) === EventEmitter,
  Object.getPrototypeOf(cp.ChildProcess.prototype) === EventEmitter.prototype);
for (const k of Reflect.ownKeys(cp.ChildProcess.prototype)) print('proto', keyName(k), desc(cp.ChildProcess.prototype, k));
for (const name of ['exec', 'execFile']) {
  const c = cp[name][util.promisify.custom];
  print('promisify', name, typeof c, c && c.name, c && c.length);
}
{
  const c = new cp.ChildProcess();
  print('new ChildProcess', Reflect.ownKeys(c).map(keyName).join(' '));
  for (const k of Reflect.ownKeys(c)) print('own', keyName(k), desc(c, k));
}

// What each reads of its options, in order.
{
  const [o, reads] = tracing({ cwd: undefined, env: process.env, stdio: 'pipe' });
  const c = cp.spawn('true', [], o);
  print('spawn reads', reads.join(' '));
  c.on('close', () => {});
}
{
  const [o, reads] = tracing({ env: process.env });
  cp.spawnSync('true', [], o);
  print('spawnSync reads', reads.join(' '));
}
{
  const [o, reads] = tracing({ env: process.env });
  cp.execFile('true', [], o, () => {});
  print('execFile reads', reads.join(' '));
}
{
  const [o, reads] = tracing({ env: process.env });
  cp.exec('true', o, () => {});
  print('exec reads', reads.join(' '));
}
{
  const [o, reads] = tracing({ env: process.env, silent: true });
  const c = cp.fork(child, ['exit', '0'], o);
  print('fork reads', reads.join(' '));
  c.on('close', () => {});
}
{
  const [o, reads] = tracing({ env: process.env });
  cp.execFileSync('true', [], o);
  print('execFileSync reads', reads.join(' '));
}
{
  const [o, reads] = tracing({ env: process.env });
  cp.execSync('true', o);
  print('execSync reads', reads.join(' '));
}

// What they throw.
show('spawn no file', () => cp.spawn());
show('spawn number', () => cp.spawn(123));
show('spawn empty', () => cp.spawn(''));
show('spawn nul', () => cp.spawn('a\u0000b'));
show('spawn args string', () => cp.spawn('true', 'x', {}));
show('spawn args nul', () => cp.spawn('true', ['a\u0000']));
show('spawn options', () => cp.spawn('true', [], 'x'));
show('spawn cwd', () => cp.spawn('true', [], { cwd: 5 }));
show('spawn cwd nul', () => cp.spawn('true', [], { cwd: 'a\u0000' }));
show('spawn detached', () => cp.spawn('true', [], { detached: 1 }));
show('spawn uid', () => cp.spawn('true', [], { uid: 1.5 }));
show('spawn gid', () => cp.spawn('true', [], { gid: 'x' }));
show('spawn shell', () => cp.spawn('true', [], { shell: 1 }));
show('spawn argv0', () => cp.spawn('true', [], { argv0: 1 }));
show('spawn windowsHide', () => cp.spawn('true', [], { windowsHide: 1 }));
show('spawn windowsVerbatimArguments', () => cp.spawn('true', [], { windowsVerbatimArguments: 1 }));
show('spawn env value nul', () => cp.spawn('true', [], { env: { A: 'a\u0000' } }));
show('spawn stdio', () => cp.spawn('true', [], { stdio: 'bad' }));
show('spawn stdio entry', () => cp.spawn('true', [], { stdio: [{}] }));
show('spawn stdio sync', () => cp.spawn('true', [], { stdio: [1.5] }));
show('spawn timeout', () => cp.spawn('true', [], { timeout: -1 }));
show('spawn killSignal', () => cp.spawn('true', [], { killSignal: 'SIGNOPE' }));
show('spawn killSignal number', () => cp.spawn('true', [], { killSignal: 1000 }));
show('spawn signal', () => cp.spawn('true', [], { signal: {} }));
show('spawnSync number', () => cp.spawnSync(5));
show('spawnSync maxBuffer', () => cp.spawnSync('true', [], { maxBuffer: -1 }));
show('spawnSync input', () => cp.spawnSync('true', [], { input: 5 }));
show('spawnSync timeout', () => cp.spawnSync('true', [], { timeout: 'x' }));
show('spawnSync encoding', () => cp.spawnSync('true', [], { encoding: 5 }));
show('execFile cb', () => cp.execFile('true', [], {}, 5));
show('execFile args', () => cp.execFile('true', 'x', {}, () => {}));
show('execFile maxBuffer', () => cp.execFile('true', [], { maxBuffer: -1 }, () => {}));
show('execFile timeout', () => cp.execFile('true', [], { timeout: 1.5 }, () => {}));
show('exec number', () => cp.exec(5));
show('exec options', () => cp.exec('true', 5));
show('fork number', () => cp.fork(5));
show('fork args', () => cp.fork(child, 'x'));
show('fork options', () => cp.fork(child, [], 'x'));
show('fork stdio', () => cp.fork(child, [], { stdio: 'pipe' }));
show('fork execArgv', () => cp.fork(child, [], { execArgv: 'x' }));
show('fork serialization', () => cp.fork(child, [], { serialization: 'yaml' }));
show('execFileSync ENOENT', () => cp.execFileSync('/nonexistent/command'));
show('execFileSync status', () => cp.execFileSync('sh', ['-c', 'echo out; echo err >&2; exit 3'], { stdio: 'pipe' }));
show('execSync status', () => cp.execSync('exit 4', { stdio: 'pipe' }));
show('execSync signal', () => cp.execSync('kill -TERM $$', { stdio: 'pipe' }));
show('execSync timeout', () => cp.execSync('sleep 5', { timeout: 50, stdio: 'pipe' }));
{
  try {
    cp.execFileSync('sh', ['-c', 'echo out; exit 2'], { stdio: 'pipe', encoding: 'utf8' });
  } catch (e) {
    print('execFileSync error keys', Reflect.ownKeys(e).map(keyName).join(' '));
    print('execFileSync error', e.status, e.signal, JSON.stringify(e.stdout), JSON.stringify(e.stderr), e.output.length,
          e.pid > 0, e.error, JSON.stringify(e.message));
  }
}

// A ChildProcess's methods.
{
  const c = new cp.ChildProcess();
  show('ref unspawned', () => c.ref());
  show('unref unspawned', () => c.unref());
  show('spawn no options', () => c.spawn());
  show('spawn bad options', () => c.spawn(5));
  show('spawn bad file', () => c.spawn({ file: 5 }));
  show('send unconnected', () => c.send);
}

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('spawned', (done) => {
  const c = cp.spawn('sh', ['-c', 'exit 0']);
  for (const k of Reflect.ownKeys(c)) print('spawned', keyName(k), desc(c, k));
  show('kill bad signal', () => c.kill('SIGNOPE'));
  show('kill bad type', () => c.kill({}));
  c.on('spawn', () => print('spawn listener', here()));
  c.on('exit', () => print('exit listener', here()));
  c.on('close', () => {
    print('close listener', upToClose(here()));
    done();
  });
});

task('enoent', (done) => {
  const c = cp.spawn('/nonexistent/command');
  c.on('error', (e) => {
    print('error listener', fmtErr(e), here());
    print('enoent error', Reflect.ownKeys(e).map(keyName).join(' '), e.errno, e.syscall, e.path, JSON.stringify(e.spawnargs));
    print('enoent frames', frames(e));
  });
  c.on('close', (code) => {
    print('enoent close', code, c.pid, c.exitCode);
    done();
  });
});

task('exec errors', (done) => {
  cp.exec('echo out; echo err >&2; exit 5', (e, stdout, stderr) => {
    print('exec cb', upToClose(here()));
    print('exec error', Reflect.ownKeys(e).map(keyName).join(' '), e.code, e.killed, e.signal, JSON.stringify(e.cmd),
          JSON.stringify(stdout), JSON.stringify(stderr), JSON.stringify(e.message));
    print('exec frames', upToClose(frames(e)));
    cp.execFile('sh', ['-c', 'sleep 5'], { timeout: 50 }, (e2) => {
      print('execFile timeout', e2.code, e2.killed, e2.signal, JSON.stringify(e2.cmd));
      cp.execFile('/nonexistent/command', (e3) => {
        print('execFile enoent', fmtErr(e3), e3.errno, e3.syscall, JSON.stringify(e3.cmd), frames(e3));
        done();
      });
    });
  });
});

task('maxBuffer', (done) => {
  cp.exec('yes | head -c 2000', { maxBuffer: 100 }, (e, stdout) => {
    print('maxBuffer', fmtErr(e), stdout.length, e.killed, e.signal, frames(e));
    done();
  });
});

task('abort', (done) => {
  const ac = new AbortController();
  const c = cp.spawn('sleep', ['5'], { signal: ac.signal });
  c.on('error', (e) => print('abort error', fmtErr(e), e.cause, frames(e), here()));
  c.on('close', (code, sig) => {
    print('abort close', code, sig, c.killed);
    done();
  });
  ac.abort();
});

task('promisified', (done) => {
  util.promisify(cp.exec)('exit 6').catch((e) => {
    print('promisified exec', fmtErr(e), e.code, JSON.stringify(e.stdout), JSON.stringify(e.stderr), typeof e.child);
    const p = util.promisify(cp.execFile)('echo', ['hi']);
    print('promisified child', p.child instanceof cp.ChildProcess);
    p.then((r) => {
      print('promisified execFile', JSON.stringify(r));
      done();
    });
  });
});

task('fork listeners', (done) => {
  const c = cp.fork(child, ['echo'], { silent: true });
  c.once('message', (m) => {
    print('message listener', typeof m, here());
    show('send no message', () => c.send());
    show('send bad handle', () => c.send('m', {}));
    show('send bad options', () => c.send('m', null, 'x'));
    show('send function', () => c.send(() => {}));
    c.on('disconnect', () => print('disconnect listener', here()));
    c.on('error', (e) => print('fork error listener', fmtErr(e), frames(e), here()));
    c.disconnect();
    c.disconnect();
  });
  c.on('close', () => {});
  c.on('exit', () => {
    print('fork exit', c.connected);
    done();
  });
});

(async () => {
  while (tasks.length) {
    const [, fn] = tasks.shift();
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
