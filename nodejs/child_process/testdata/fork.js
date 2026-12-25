// fork and the IPC channel, with fork_child.js as the child: messages both ways in each
// serialization (json and advanced: what each carries), the events and their order (spawn, message,
// disconnect, exit, close), send's callback and return value, disconnect from either side, a send
// after it, internal (NODE_) messages, many and large messages, the channel's ref / unref, the
// options (args, cwd, env, silent, stdio with 'ipc', serialization), the errors (one 'ipc' only,
// none in spawnSync, a bad message or handle), and net servers, sockets and dgram sockets sent as
// handles.
const cp = require('child_process');
const net = require('net');
const dgram = require('dgram');
const path = require('path');

const child = path.join(__dirname, 'fork_child.js');
const tasks = [];
function task(name, fn) { tasks.push([name, fn]); }

// The child's stdout and stderr, piped (silent), printed when it closes.
function collect(c, name, done) {
  let out = '', err = '';
  c.stdout?.on('data', (d) => { out += d; });
  c.stderr?.on('data', (d) => { err += d; });
  c.on('close', (code, sig) => {
    if (out) print(name, 'stdout', JSON.stringify(out));
    if (err) print(name, 'stderr', JSON.stringify(err));
    print(name, 'close', code, sig);
    done();
  });
}

task('echo json', (done) => {
  const c = cp.fork(child, ['echo', 'a b'], { silent: true, env: { ...process.env, FORK_ENV: 'yes' } });
  const events = [];
  print('fork', c instanceof cp.ChildProcess, c.connected, typeof c.send, typeof c.disconnect,
        typeof c.channel, c.channel?.constructor.name, c.stdio.length, c.stdin !== null, c.stdio[3] === null);
  c.on('spawn', () => events.push('spawn'));
  const msgs = ['str', 42, 1.5, true, null, [1, [2, 'x']], { a: { b: [null, false] } }, { u: undefined, d: new Date(0) }, 'bye'];
  let i = 0;
  c.on('message', (m) => {
    events.push('message');
    print('echo json got', JSON.stringify(m));
    if (m.ready) {
      for (const x of msgs) print('send returns', c.send(x));
    }
  });
  c.on('disconnect', () => {
    events.push('disconnect');
    print('connected after disconnect', c.connected, c.channel);
    c.stdin.end();
  });
  c.on('exit', (code, sig) => events.push(`exit:${code}:${sig}`));
  collect(c, 'echo json', () => { print('events', events.filter((e, j) => e !== events[j - 1]).join(' ')); done(); });
});

task('types json', (done) => {
  const c = cp.fork(child, ['types'], { silent: true });
  const values = [new Map([[1, 2]]), new Set([1]), Buffer.from('hi'), new Uint16Array([1, 2]),
                  new Date(86400000), new Error('boom'), /re/g, 10, 'bye'];
  c.on('message', (m) => {
    if (m === 'ready') { for (const v of values) c.send(v); return; }
    print('types json', m);
  });
  collect(c, 'types json', done);
});

task('types advanced', (done) => {
  const c = cp.fork(child, ['types'], { silent: true, serialization: 'advanced' });
  const circ = { name: 'c' };
  circ.self = circ;
  const values = [new Map([[1, { x: 2 }]]), new Set(['a', 1]), Buffer.from('hi'), new Uint16Array([1, 2]),
                  new Float64Array([0.5]), new DataView(new ArrayBuffer(2)), new Date(86400000), new Error('boom'),
                  new RangeError('range'), /re/g, { big: 10n }, [undefined], [1, , 3], { u: undefined }, NaN, -0, 'bye'];
  let sent = false;
  c.on('message', (m) => {
    if (m === 'ready' && !sent) {
      sent = true;
      for (const v of values) c.send(v);
      return;
    }
    print('types advanced', m);
  });
  try {
    c.send(() => {});
  } catch (e) {
    print('function', e.name, e.message);
  }
  collect(c, 'types advanced', done);
});

task('flood', (done) => {
  for (const serialization of ['json', 'advanced']) {
    tasks.unshift([`flood ${serialization}`, (next) => {
      const c = cp.fork(child, ['flood'], { serialization });
      let count = 0, inOrder = true, big = 0;
      c.on('message', (m) => {
        if (typeof m === 'number') {
          inOrder &&= m === count;
          count++;
        } else {
          big = m.length;
        }
      });
      c.on('close', (code) => {
        print(`flood ${serialization}`, count, inOrder, big, code);
        next();
      });
      c.send({ n: 2000, size: 3 << 20 });
    }]);
  }
  done();
});

task('exit codes', (done) => {
  const c = cp.fork(child, ['exit', '3']);
  c.on('exit', (code, sig) => {
    print('exit', code, sig, c.exitCode, c.connected);
    const k = cp.fork(child, ['echo']);
    k.once('message', () => {
      print('kill', k.kill());
      // The channel's end and the exit both come while this runs: node reads the end first.
      for (const t = Date.now(); Date.now() - t < 30;);
      k.on('exit', (code, sig) => {
        print('killed', code, sig, k.killed, k.signalCode, k.connected);
        done();
      });
    });
  });
});

task('silent stdio', (done) => {
  const c = cp.fork(child, ['stdout'], { silent: true });
  c.on('message', (m) => print('stdout message', m));
  collect(c, 'silent', done);
});

task('stdio ipc', (done) => {
  const c = cp.spawn(process.execPath, [child, 'stdout'], { stdio: ['pipe', 'pipe', 'pipe', 'ipc'] });
  print('spawn ipc', c.connected, typeof c.send, c.stdio.length, c.stdio[3]);
  c.on('message', (m) => print('spawn ipc message', m));
  collect(c, 'spawn ipc', done);
});

task('errors', (done) => {
  const tries = {
    'two ipc': () => cp.spawn(process.execPath, [child], { stdio: ['ipc', 'ipc'] }),
    'sync ipc': () => cp.spawnSync(process.execPath, [child], { stdio: ['pipe', 'pipe', 'pipe', 'ipc'] }),
    'fork args': () => cp.fork(child, 'notarray'),
    'fork stdio no ipc': () => cp.fork(child, [], { stdio: ['pipe', 'pipe', 'pipe'] }),
    'fork serialization': () => cp.fork(child, [], { serialization: 'bad' }),
  };
  for (const [name, fn] of Object.entries(tries)) {
    try {
      const c = fn();
      print(name, 'no throw', typeof c);
      c?.kill?.();
    } catch (e) {
      print(name, e.name, e.code, e.message);
    }
  }
  const c = cp.fork(child, ['echo'], { silent: true });
  c.once('message', () => {
    for (const [name, args] of [['no message', []], ['bad handle', ['m', {}]], ['bad options', ['m', null, 'x']],
                                ['bad callback', ['m', null, {}, 1]]]) {
      try {
        print(name, 'returns', c.send(...args));
      } catch (e) {
        print(name, e.name, e.code, e.message);
      }
    }
    c.send('bye');
  });
  c.on('error', (e) => print('error event', e.code, e.message));
  c.on('disconnect', () => c.stdin.end());
  collect(c, 'errors', done);
});

task('disconnect', (done) => {
  const c = cp.fork(child, ['disconnect-events'], { silent: true });
  c.once('message', () => {
    c.disconnect();
    print('parent after disconnect', c.connected, c.channel);
    c.on('error', (e) => print('parent error', e.code, e.message));
    print('send after disconnect', c.send('late', (e) => print('send cb', e?.code)));
    try {
      c.disconnect();
    } catch (e) {
      print('second disconnect', e.code);
    }
  });
  c.on('disconnect', () => print('parent disconnect event'));
  // A disconnect the parent makes never counts the channel closed, so 'close' does not come.
  let out = '', left = 2;
  const finish = () => {
    if (--left === 0) {
      print('disconnect stdout', JSON.stringify(out), c.exitCode, c.signalCode);
      done();
    }
  };
  c.stdout.on('data', (d) => { out += d; });
  c.stdout.on('close', finish);
  c.on('exit', finish);
  c.on('close', () => print('disconnect close'));
});

task('send after disconnect in child', (done) => {
  const c = cp.fork(child, ['send-after-disconnect'], { silent: true });
  collect(c, 'child late send', done);
});

task('internal messages', (done) => {
  const c = cp.fork(child, ['internal']);
  c.on('internalMessage', (m) => print('parent internalMessage', JSON.stringify(m)));
  c.on('message', (m) => {
    print('parent message', JSON.stringify(m));
    if (m === 'ready') {
      c.send({ cmd: 'NODE_TEST', n: 1 });
      c.send({ cmd: 'NOT_NODE', n: 2 });
      c.send('bye');
    }
  });
  c.on('close', () => done());
});

task('unref', (done) => {
  const c = cp.fork(child, ['unref'], { silent: true });
  collect(c, 'unref', done);
});

task('handles', (done) => {
  const c = cp.fork(child, ['server']);
  const server = net.createServer();
  // join(n, fn) calls fn with what n events gave, once all came, in their own order.
  const join = (n, fn) => {
    const got = [];
    return (i) => (v) => {
      got[i] = v;
      if (--n === 0) fn(got);
    };
  };
  let serverStep, socketStep, dgramStep, client;
  const socketStage = () => {
    socketStep = join(3, ([cb, client, msg]) => {
      print('socket stage', cb, client, msg);
      dgramStage();
    });
    const srv = net.createServer((sock) => {
      c.send('socket', sock, (e) => {
        socketStep(0)(`${e} ${sock.destroyed}`);
        srv.close();
      });
    });
    srv.listen(0, '127.0.0.1', () => {
      // The client writes once the child has the socket: until then the parent's copy reads too.
      client = net.connect(srv.address().port, '127.0.0.1');
      let got = '';
      client.on('data', (d) => { got += d; });
      client.on('end', () => socketStep(1)(got));
    });
  };
  const dgramStage = () => {
    dgramStep = join(2, ([client, msg]) => {
      print('dgram stage', client, msg);
      c.send('bye');
    });
    const u = dgram.createSocket('udp4');
    u.bind(0, '127.0.0.1', () => {
      const uport = u.address().port;
      c.send({ cmd: 'dgram' }, u, (e) => {
        u.close();
        if (e) {
          // Windows sends only TCP handles.
          print('dgram send', e.code, e.syscall, e.message);
          c.send('bye');
          return;
        }
        const cl = dgram.createSocket('udp4');
        cl.on('message', (msg) => {
          dgramStep(0)(String(msg));
          cl.close();
        });
        cl.send('ping', uport, '127.0.0.1');
      });
    });
  };
  c.on('message', (m) => {
    if (m === 'server closed') return serverStep(1)(m);
    if (m === 'socket received') return client.end('hello');
    if (m.startsWith('socket ')) return socketStep(2)(m);
    if (m === 'dgram closed') return dgramStep(1)(m);
    print('handles', m);
    if (m === 'ready') {
      server.listen(0, '127.0.0.1', () => {
        c.send('server', server, (e) => print('server send cb', e));
      });
    } else if (m === 'server listening') {
      serverStep = join(2, ([client, msg]) => {
        print('server stage', client, msg);
        socketStage();
      });
      // The parent closes its copy; the child's keeps listening.
      const { port } = server.address();
      server.close(() => {
        const s = net.connect(port, '127.0.0.1');
        let got = '';
        s.on('data', (d) => { got += d; });
        s.on('end', () => serverStep(0)(got));
      });
    }
  });
  c.on('close', (code) => {
    print('handles close', code);
    done();
  });
});

// A net.Socket as a stdio entry ('wrap'): the child writes to the socket's descriptor itself. Windows
// passes no socket, and spawn throws.
task('stdio wrap', (done) => {
  const srv = net.createServer((sock) => {
    if (process.platform === 'win32') {
      try {
        cp.spawn(process.execPath, [child, 'exit', '0'], { stdio: [sock, sock, 'inherit'] });
      } catch (e) {
        print('wrap spawn', e.name, e.code, e.syscall, e.message);
      }
      sock.destroy();
      srv.close();
      return;
    }
    const c = cp.spawn('sh', ['-c', 'echo via socket; read x; echo "read $x"'], { stdio: [sock, sock, 'inherit'] });
    print('wrap stdio', c.stdin, c.stdout, c.stdio.length, sock.readable, sock.writable);
    c.on('close', (code) => {
      print('wrap close', code);
      sock.destroy();
      srv.close();
    });
  });
  srv.listen(0, '127.0.0.1', () => {
    const s = net.connect(srv.address().port, '127.0.0.1');
    let got = '';
    s.on('data', (d) => {
      got += d;
      if (got === 'via socket\n') s.write('back\n');
    });
    s.on('close', () => {
      print('wrap client got', JSON.stringify(got));
      done();
    });
  });
});

task('shape', (done) => {
  print('parent', typeof process.send, process.connected, typeof process.channel);
  print('fork', cp.fork.length, typeof cp._forkChild);
  done();
});

(async () => {
  while (tasks.length) {
    const [name, fn] = tasks.shift();
    await new Promise((resolve) => fn(resolve));
  }
  print('all done');
})();
