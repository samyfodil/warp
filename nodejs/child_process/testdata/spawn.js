// child_process's async API against /bin/sh and friends: spawn with piped stdio (reading stdout
// and stderr, writing stdin, the exit / close / spawn event order, exit codes), signals (kill,
// SIGTERM by default, a named signal, signalCode and killed), a missing command's ENOENT 'error',
// cwd and env, stdio 'ignore' and 'inherit' and fds, exec with a shell (callback, error.code,
// stdout / stderr, encoding, maxBuffer, timeout), execFile, the promisified forms, AbortSignal,
// argument validation, ref / unref, and ChildProcess's shape.
const cp = require('child_process');
const util = require('util');
const { Readable, Writable } = require('stream');

const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

task('spawn echo', (done) => {
  const child = cp.spawn('echo', ['hello', 'world']);
  const events = [];
  let out = '';
  child.stdout.on('data', (d) => { out += d; });
  child.on('spawn', () => events.push('spawn'));
  child.on('exit', (code, sig) => events.push(`exit:${code}:${sig}`));
  child.on('close', (code, sig) => {
    events.push(`close:${code}:${sig}`);
    print('echo', JSON.stringify(out), events.join(' '), typeof child.pid, child.pid > 0,
          child.exitCode, child.signalCode, child.killed, child.spawnfile, JSON.stringify(child.spawnargs));
    done();
  });
  print('streams', child.stdin instanceof Writable, child.stdout instanceof Readable,
        child.stderr instanceof Readable, child.stdio.length, child.stdio[1] === child.stdout);
});

// The stdio streams are net.Sockets over Pipe handles: the parent writes one and reads the others.
task('pipe sockets', (done) => {
  const net = require('net');
  const child = cp.spawn('sh', ['-c', 'read x; echo "got $x"; echo "err $x" >&2']);
  const shape = (s) => [s instanceof net.Socket, s._handle?.constructor.name, s.readable, s.writable,
                        s.allowHalfOpen, s.connecting, s.pending, typeof s._handle?.fd].join(',');
  print('pipe sockets', shape(child.stdin), shape(child.stdout), shape(child.stderr));
  let out = '', err = '';
  child.stdout.on('data', (d) => { out += d; });
  child.stderr.on('data', (d) => { err += d; });
  child.stdin.on('finish', () => print('stdin finish', child.stdin.writableFinished));
  child.on('close', (code) => {
    print('pipe sockets close', JSON.stringify(out), JSON.stringify(err), code, child.stdin.destroyed, child.stdout.destroyed,
          child.stdout._handle, child.stdout.bytesRead, child.stdin.bytesWritten);
    done();
  });
  child.stdin.end('hi\n');
});

task('stdin to stdout', (done) => {
  const child = cp.spawn('sh', ['-c', 'tr a-z A-Z; echo err >&2; exit 3']);
  let out = '', err = '';
  child.stdout.setEncoding('utf8');
  child.stdout.on('data', (d) => { out += d; });
  child.stderr.on('data', (d) => { err += d; });
  child.on('close', (code) => {
    print('tr', JSON.stringify(out), JSON.stringify(err), code);
    done();
  });
  child.stdin.write('first ');
  child.stdin.end('second\n');
});

task('big output', (done) => {
  const child = cp.spawn('sh', ['-c', 'i=0; while [ $i -lt 2000 ]; do echo "line $i of the output"; i=$((i+1)); done']);
  let bytes = 0, lines = 0;
  child.stdout.on('data', (d) => { bytes += d.length; lines += String(d).split('\n').length - 1; });
  child.on('close', (code) => { print('big', bytes, lines, code); done(); });
});

task('kill', (done) => {
  const child = cp.spawn('sleep', ['10']);
  child.on('exit', (code, sig) => {
    print('killed', code, sig, child.killed, child.signalCode, child.exitCode);
    done();
  });
  setTimeout(() => print('kill returns', child.kill()), 20);
});

task('kill named signal', (done) => {
  // The signal goes once the shell says its trap is set: a fixed delay lost that race on slow
  // runners, and the shell died of the signal.
  const child = cp.spawn('sh', ['-c', 'trap "echo got USR1; exit 7" USR1; echo ready; while :; do sleep 0.01; done']);
  let out = '';
  let sent = false;
  child.stdout.on('data', (d) => {
    out += d;
    if (!sent && out.startsWith('ready\n')) {
      sent = true;
      out = out.slice('ready\n'.length);
      child.kill('SIGUSR1');
    }
  });
  child.on('close', (code, sig) => {
    print('SIGUSR1', JSON.stringify(out), code, sig);
    done();
  });
});

task('bad signal', (done) => {
  const child = cp.spawn('sleep', ['10']);
  try {
    child.kill('SIGNOPE');
  } catch (e) {
    print('bad signal', e.code, e.message);
  }
  child.kill('SIGKILL');
  child.on('exit', (code, sig) => { print('SIGKILL', sig); done(); });
});

task('ENOENT', (done) => {
  const child = cp.spawn('definitely-not-a-command-warp', ['x']);
  child.on('error', (err) => {
    print('enoent', err.code, err.errno < 0, err.syscall, err.path, JSON.stringify(err.spawnargs), err.message);
  });
  child.on('close', (code) => { print('enoent close', code, child.pid); done(); });
});

task('cwd and env', (done) => {
  const child = cp.spawn('sh', ['-c', 'pwd; echo "$WARP_TEST_VAR"'], { cwd: '/', env: { ...process.env, WARP_TEST_VAR: 'from env' } });
  let out = '';
  child.stdout.on('data', (d) => { out += d; });
  child.on('close', () => { print('cwd env', JSON.stringify(out)); done(); });
});

task('bad cwd', (done) => {
  const child = cp.spawn('sh', ['-c', 'true'], { cwd: '/no/such/dir' });
  child.on('error', (err) => { print('bad cwd', err.code, err.syscall); done(); });
});

task('stdio ignore and inherit', (done) => {
  const child = cp.spawn('sh', ['-c', 'echo to-ignored; echo to-stderr >&2'], { stdio: ['ignore', 'ignore', 'pipe'] });
  let err = '';
  print('ignored stdout', child.stdout, child.stdin);
  child.stderr.on('data', (d) => { err += d; });
  child.on('close', (code) => {
    print('stderr only', JSON.stringify(err), code);
    const c2 = cp.spawn('true', [], { stdio: 'inherit' });
    print('inherit streams', c2.stdin, c2.stdout, c2.stderr);
    c2.on('close', (code) => { print('inherit close', code); done(); });
  });
});

task('exec', (done) => {
  cp.exec('echo out; echo err 1>&2', (err, stdout, stderr) => {
    print('exec', err, JSON.stringify(stdout), JSON.stringify(stderr));
    cp.exec('exit 4', (err, stdout, stderr) => {
      print('exec fail', err.code, err.killed, err.signal, err.cmd, err.message.split('\n')[0]);
      cp.exec('printf abc', { encoding: 'buffer' }, (err, stdout) => {
        print('exec buffer', Buffer.isBuffer(stdout), stdout.toString('hex'));
        done();
      });
    });
  });
});

task('exec maxBuffer and timeout', (done) => {
  cp.exec('yes | head -c 5000', { maxBuffer: 100 }, (err, stdout) => {
    print('maxBuffer', err.code, err.message, stdout.length);
    const start = Date.now();
    cp.exec('sleep 5', { timeout: 50 }, (err) => {
      print('timeout', err.killed, err.signal, err.code, Date.now() - start < 3000);
      done();
    });
  });
});

task('execFile', (done) => {
  cp.execFile('sh', ['-c', 'echo "$0 $1"', 'a b', 'c'], (err, stdout) => {
    print('execFile', err, JSON.stringify(stdout));
    cp.execFile('definitely-not-a-command-warp', (err) => {
      print('execFile enoent', err.code, err.syscall);
      done();
    });
  });
});

task('promisified', async (done) => {
  const exec = util.promisify(cp.exec);
  const { stdout, stderr } = await exec('echo promised');
  print('promisified exec', JSON.stringify(stdout), JSON.stringify(stderr));
  try {
    await util.promisify(cp.execFile)('sh', ['-c', 'echo partial; exit 2']);
  } catch (err) {
    print('promisified reject', err.code, JSON.stringify(err.stdout));
  }
  done();
});

task('abort signal', (done) => {
  const ac = new AbortController();
  const child = cp.spawn('sleep', ['10'], { signal: ac.signal });
  child.on('error', (err) => print('abort error', err.name, err.code));
  child.on('close', (code, sig) => { print('abort close', code, sig); done(); });
  setTimeout(() => ac.abort(), 20);
});

task('validation', (done) => {
  for (const args of [[], [42], ['echo', 'notarray'], ['echo', [], { stdio: 'bogus' }], ['echo', [], { cwd: 42 }]]) {
    try {
      cp.spawn(...args);
      print('no throw', JSON.stringify(args));
    } catch (e) {
      print('spawn throws', e.code, e.name);
    }
  }
  done();
});

task('unref', (done) => {
  const child = cp.spawn('sleep', ['0.05']);
  child.unref();
  child.ref();
  child.on('exit', (code) => { print('ref/unref exit', code); done(); });
});

task('shape', (done) => {
  print('exports', Object.keys(cp).sort().join(','));
  const child = cp.spawn('true');
  print('instance', child instanceof cp.ChildProcess, child instanceof require('events'),
        typeof child.kill, typeof child.ref, typeof child.unref, child.connected);
  child.on('close', done);
});

(async () => {
  for (const [name, fn] of tasks) {
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
