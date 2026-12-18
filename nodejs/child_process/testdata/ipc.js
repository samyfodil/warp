'use strict';
// The IPC channel's internals: what a malformed message throws and the frames it shows, in both
// formats; the deprecated _channel; Control (channel.ref / unref / fd, its private fields); Symbol.dispose;
// ChildProcess's prototype and the constructor called without new; and the socket lists of a server whose
// sockets were sent to a child (getConnections, close).
const cp = require('child_process');
const net = require('net');
const fs = require('fs');

const mode = process.argv[2];
if (mode === 'bad') {
  fs.writeSync(3, process.argv[3] === 'advanced' ? Buffer.from([0, 0, 0, 2, 0xff, 0x0f]) : '{"a":1}\n{not json\n');
  setTimeout(() => {}, 300);
  return;
}
if (mode === 'child') {
  process.on('message', (m) => {
    if (m === 'sock') process.send('got sock');
  });
  process.send('ready');
  return;
}

// The error's message and its frames down to the first of this file's.
const frames = (e) => {
  const out = [];
  for (const l of e.stack.split('\n').map((s) => s.trim())) {
    if (l.includes('ipc.js')) break;
    out.push(l);
  }
  return out.join(' | ');
};

const tasks = [];
const task = (name, fn) => tasks.push([name, fn]);
const next = () => {
  const t = tasks.shift();
  if (t) t[1](next);
};

for (const serialization of ['json', 'advanced']) {
  task(`bad ${serialization}`, (done) => {
    const seen = [];
    const onError = (e) => seen.push(frames(e));
    process.on('uncaughtException', onError);
    const c = cp.fork(__filename, ['bad', serialization], { serialization });
    c.on('message', (m) => print(`bad ${serialization} message`, JSON.stringify(m)));
    c.on('exit', (code) => {
      process.removeListener('uncaughtException', onError);
      print(`bad ${serialization}`, code, JSON.stringify(seen));
      done();
    });
  });
}

task('channel', (done) => {
  const onWarning = (w) => print('warning', w.name, w.code, w.message);
  process.on('warning', onWarning);
  const c = cp.fork(__filename, ['child']);
  c.once('message', () => {
    print('_channel', c._channel === c.channel);
    const control = c.channel;
    c._channel = control;
    print('_channel set', c.channel === control, Object.getOwnPropertyDescriptor(c, '_channel').enumerable);
    const proto = Object.getPrototypeOf(control);
    print('control', control.constructor.name, JSON.stringify(Object.getOwnPropertyNames(proto)), typeof control.fd);
    print('control super', Object.getPrototypeOf(proto) === require('events').prototype);
    for (const name of ['ref', 'unref', 'refCounted', 'unrefCounted']) {
      try {
        proto[name].call({});
      } catch (e) {
        print(name, e.constructor.name, e.message);
      }
    }
    try {
      Object.getOwnPropertyDescriptor(proto, 'fd').get.call({});
    } catch (e) {
      print('fd', e.constructor.name, e.message);
    }
    control.unref();
    control.ref();
    c.on('exit', (code, sig) => {
      process.removeListener('warning', onWarning);
      print('channel exit', code, sig, c.channel, c.connected);
      done();
    });
    c.disconnect();
  });
});

task('dispose', (done) => {
  const c = cp.fork(__filename, ['child']);
  c.once('message', () => {
    c[Symbol.dispose]();
    c[Symbol.dispose]();
    c.on('exit', (code, sig) => {
      print('dispose', code, sig, c.killed);
      done();
    });
  });
});

task('prototype', (done) => {
  const { ChildProcess } = cp;
  const proto = ChildProcess.prototype;
  print('prototype', JSON.stringify(Object.keys(proto)), proto.spawn.name, proto.kill.name, ChildProcess.length);
  print('prototype dispose', typeof proto[Symbol.dispose], proto[Symbol.dispose].name,
        Object.getPrototypeOf(proto) === require('events').prototype);
  const o = {};
  ChildProcess.call(o);
  print('called', JSON.stringify(Object.keys(o)), o.connected, o._closesNeeded);
  o._handle.close();
  try {
    proto.spawn.call(new ChildProcess(), { file: 1 });
  } catch (e) {
    print('spawn', e.code, frames(e));
  }
  done();
});

task('sockets', (done) => {
  const c = cp.fork(__filename, ['child']);
  let client;
  const server = net.createServer((sock) => c.send('sock', sock));
  c.on('message', (m) => {
    if (m === 'ready') {
      server.listen(0, '127.0.0.1', () => {
        client = net.connect(server.address().port, '127.0.0.1');
      });
      return;
    }
    print('child says', m);
    server.getConnections((err, n) => {
      print('connections', err, n);
      client.end();
      server.close(() => {
        print('server closed');
        c.disconnect();
      });
    });
  });
  c.on('exit', (code) => {
    print('sockets exit', code);
    done();
  });
});

next();
