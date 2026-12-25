// internal/js_stream_socket: JSStreamSocket's shape, the handle it makes and the listeners it puts on
// its stream, data both ways through it with end, shutdown and close, a write's error, a write
// pending at a destroy, a shutdown waiting for a write, the stream's error, a string chunk and an
// object-mode stream, its kBoundSession, and each throw's frames: bad streams, a stream that calls a
// listener before super, the methods on other receivers, a stream whose methods throw, and the
// handle's callbacks without their socket. Under node it runs with --expose-internals; warp's test
// hands it the module.
'use strict';
const JSStreamSocket = globalThis.JSStreamSocket ?? require('internal/js_stream_socket');
const net = require('net');
const { Duplex } = require('stream');

// frames are a stack's frames from the first that is not this file's to the next that is, or to the
// module loader's.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('node:internal/modules/')) break;
    if (l.includes('js_stream_socket.js')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const show = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, JSON.stringify(e.message), frames(e));
  }
};
const names = (o) => Reflect.ownKeys(o).map(String);
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (d.get || d.set) {
    return `get:${d.get && `${d.get.name}/${d.get.length}`} set:${d.set && `${d.set.name}/${d.set.length}`}/${d.enumerable}/${d.configurable}`;
  }
  return `${typeof d.value}/${d.value.length}/${d.writable}/${d.enumerable}/${d.configurable}`;
};
const settle = () => new Promise((resolve) => setTimeout(resolve, 20));
const duplex = (log, opts = {}) => new Duplex({
  read() {},
  write(chunk, enc, cb) {
    log.push(`wrote ${chunk}`);
    cb();
  },
  final(cb) {
    log.push('final');
    cb();
  },
  ...opts,
});
const events = (s, log, label) => {
  for (const ev of ['end', 'finish', 'close']) s.on(ev, () => log.push(`${label} ${ev}`));
  s.on('error', (e) => log.push(`${label} error ${e.code} ${e.message}`));
};

print('class', JSStreamSocket.name, JSStreamSocket.length, Object.getPrototypeOf(JSStreamSocket) === net.Socket,
  Object.getPrototypeOf(JSStreamSocket.prototype) === net.Socket.prototype, names(JSStreamSocket));
for (const k of Reflect.ownKeys(JSStreamSocket.prototype)) {
  if (k !== 'constructor') print(String(k), desc(JSStreamSocket.prototype, k));
}
print('StreamWrap', desc(JSStreamSocket, 'StreamWrap'), JSStreamSocket.StreamWrap === JSStreamSocket,
  Object.getOwnPropertyDescriptor(JSStreamSocket, 'StreamWrap').get.call(5) === JSStreamSocket);
show('call', () => JSStreamSocket());
const kBoundSession = Object.getOwnPropertySymbols(JSStreamSocket.prototype)[0];

{
  const d = duplex([]);
  const s = new JSStreamSocket(d);
  const h = s._handle;
  const fns = ['close', 'isClosing', 'onreadstart', 'onreadstop', 'onshutdown', 'onwrite'];
  print('handle', h.constructor.name, Object.keys(h), fns.map((k) => `${k}:${JSON.stringify(h[k].name)}/${h[k].length}/${typeof h[k].prototype}`));
  const h2 = new JSStreamSocket(duplex([]))._handle;
  print('handle shared', fns.map((k) => h[k] === h2[k]));
  print('socket', s.stream === d, s.readable, s.writable, s.connecting, s.pending, s.isClosing(), s.readStart(), s.readStop());
  print('listeners', ['error', 'data', 'end', 'close'].map((ev) => `${ev}:${d.listenerCount(ev)}:${JSON.stringify(d.listeners(ev).at(-1).name)}`),
    d.readableFlowing);
  const syms = Object.getOwnPropertySymbols(s).filter((k) => /Current|Pending/.test(String(k)));
  print('state', syms.map((k) => `${String(k)}=${s[k]}`));
  s[kBoundSession] = 'session';
  print('kBoundSession', d[kBoundSession], s[kBoundSession], Object.hasOwn(s, kBoundSession));
}

async function flows() {
  {
    const log = [];
    const d = duplex(log);
    const s = new JSStreamSocket(d);
    events(s, log, 's');
    events(d, log, 'd');
    s.on('data', (c) => log.push(`read ${c}`));
    d.push('from stream');
    s.write('to stream', () => log.push('write cb'));
    await settle();
    s.end();
    await settle();
    d.push(null);
    await settle();
    print('flow', log, s.destroyed, d.destroyed, s._handle);
  }
  {
    const log = [];
    const d = duplex(log, {
      write(chunk, enc, cb) {
        cb(Object.assign(new Error('boom'), { code: 'ECONNRESET' }));
      },
    });
    const s = new JSStreamSocket(d);
    events(s, log, 's');
    s.write('x', (e) => log.push(`write cb ${e && e.code}`));
    await settle();
    print('write error', log);
  }
  {
    const log = [];
    const d = duplex(log, {
      write(chunk, enc, cb) {
        log.push(`wrote ${chunk}`);
      },
    });
    const s = new JSStreamSocket(d);
    events(s, log, 's');
    s.write('stuck', (e) => log.push(`write cb ${e && e.code}`));
    await settle();
    s.destroy();
    await settle();
    print('pending at destroy', log, d.destroyed);
  }
  {
    const log = [];
    const d = duplex(log, {
      write(chunk, enc, cb) {
        log.push(`wrote ${chunk}`);
        setTimeout(cb, 5);
      },
    });
    const s = new JSStreamSocket(d);
    events(s, log, 's');
    s.write('a', () => log.push('write cb'));
    s.end(() => log.push('end cb'));
    // The timed write ends 5ms after the stream gets it, which a loaded machine can put past any
    // fixed wait.
    await new Promise((resolve) => s.once('finish', resolve));
    await settle();
    print('shutdown after write', log);
    s.destroy();
  }
  {
    const log = [];
    const d = duplex(log);
    const s = new JSStreamSocket(d);
    events(s, log, 's');
    d.destroy(new Error('stream err'));
    await settle();
    print('stream error', log, s.destroyed);
  }
  {
    const log = [];
    const d = duplex(log);
    const s = new JSStreamSocket(d);
    s.on('error', (e) => log.push(`${e.code} ${e.name} ${frames(e)}`));
    d.emit('data', 'a string');
    print('string chunk', log, d.listenerCount('data'), d.readableFlowing);
    s.destroy();
  }
  {
    const log = [];
    const d = duplex(log, { objectMode: true });
    const s = new JSStreamSocket(d);
    s.on('error', (e) => log.push(e.code));
    d.push(Buffer.from('obj'));
    await settle();
    print('object mode', log, d.listenerCount('data'));
    s.destroy();
  }
}

show('no stream', () => new JSStreamSocket());
show('no on', () => new JSStreamSocket({ pause() {} }));
show('no once', () => new JSStreamSocket({ pause() {}, on() {} }));
show('listener before super', () => new JSStreamSocket({
  pause() {},
  on(ev, fn) {
    if (ev === 'error') fn(new Error('early'));
  },
  once() {},
}));
const early = (ev, ...args) => ({
  pause() {},
  removeListener() {},
  on(e, fn) {
    if (e === ev) fn(...args);
  },
  once(e, fn) {
    if (e === ev) fn(...args);
  },
});
show('data before super', () => new JSStreamSocket(early('data', Buffer.from('x'))));
show('string before super', () => new JSStreamSocket(early('data', 'x')));
show('end before super', () => new JSStreamSocket(early('end')));
show('close before super', () => new JSStreamSocket(early('close')));
show('data no length', () => new JSStreamSocket(duplex([])).stream.emit('data', null));
show('readable getter', () => {
  const d = duplex([]);
  Object.defineProperty(d, 'readable', { get() { throw new Error('readable'); } });
  return new JSStreamSocket(d);
});
const P = JSStreamSocket.prototype;
const s0 = new JSStreamSocket(duplex([]));
const [kCW, kCS, kPS, kPC] = Object.getOwnPropertySymbols(s0).filter((k) => /Current|Pending/.test(String(k)));
show('isClosing on {}', () => P.isClosing.call({}));
show('readStart on {}', () => P.readStart.call({}));
show('readStop on {}', () => P.readStop.call({}));
show('doShutdown on {}', () => {
  const o = {};
  return `${P.doShutdown.call(o, 'req')} ${o[kPS]}`;
});
show('doShutdown current', () => P.doShutdown.call({ [kCW]: null, [kCS]: 'x' }, 'req'));
show('doShutdown no handle', () => P.doShutdown.call({ [kCW]: null, [kCS]: null, [kPC]: false, _handle: null }, 'req'));
show('doShutdown pending close', () => {
  const o = { [kCW]: null, [kCS]: null, [kPC]: true };
  return `${P.doShutdown.call(o, 'req')} ${o[kCS]}`;
});
show('finishShutdown cancelled', () => P.finishShutdown.call({ [kCS]: null }, null, 0));
show('finishShutdown no handle', () => P.finishShutdown.call({ [kCS]: 'req' }, undefined, 0));
show('doWrite on {}', () => P.doWrite.call({}));
show('doWrite no handle', () => P.doWrite.call({ [kCW]: null, [kCS]: null, [kPC]: false, _handle: null }, 'req', []));
show('doWrite pending close', () => {
  const o = { [kCW]: null, [kCS]: null, [kPC]: true };
  return `${P.doWrite.call(o, 'req', [])} ${o[kCW]}`;
});
const writeTo = (stream, bufs) => {
  const o = { [kCW]: null, [kCS]: null, [kPC]: false, _handle: {}, stream };
  try {
    return P.doWrite.call(o, 'req', bufs);
  } finally {
    print('  current', o[kCW]);
  }
};
show('doWrite bufs null', () => writeTo({ cork() {} }, null));
show('doWrite no cork', () => writeTo({}, ['a']));
show('doWrite write throws', () => writeTo({ cork() {}, write() { throw new Error('write'); } }, ['a']));
show('doWrite no uncork', () => writeTo({ cork() {}, write() {} }, ['a']));
show('doWrite bufs 5', () => writeTo({ cork() {}, write() {}, uncork() {} }, 5));
const failing = (code) => ({
  cork() {},
  uncork() {},
  write(b, cb) {
    cb(Object.assign(new Error('w'), { code }));
  },
});
show('done symbol code', () => writeTo(failing(Symbol('s')), ['a']));
show('done code toString', () => writeTo(failing({ toString() { throw new Error('code toString'); } }), ['a']));
show('finishWrite cancelled', () => P.finishWrite.call({ [kCW]: null }, null, 0));
show('finishWrite no handle', () => P.finishWrite.call({ [kCW]: 'req' }, undefined, 0));
show('finishWrite pending shutdown', () => {
  const got = [];
  const o = { [kCW]: 'req', [kPS]: 'sreq', doShutdown(r) { got.push(`shutdown ${r}`); } };
  P.finishWrite.call(o, { finishWrite(r, code) { got.push(`finish ${r} ${code}`); } }, 7);
  return `${got} ${o[kCW]} ${o[kPS]}`;
});
show('doClose on {}', () => P.doClose.call({}));
show('get kBoundSession on {}', () => Object.getOwnPropertyDescriptor(P, kBoundSession).get.call({}));
show('set kBoundSession on {}', () => Object.getOwnPropertyDescriptor(P, kBoundSession).set.call({}, 1));
{
  const h = s0._handle;
  for (const k of ['isClosing', 'onreadstart', 'onreadstop', 'onshutdown', 'onwrite']) {
    show(`${k} on {}`, () => h[k].call({}, 'req', []));
  }
  show('handle close throws', () => {
    s0.doClose = () => { throw new Error('doClose'); };
    h.close(() => {});
  });
  delete s0.doClose;
  show('handle onwrite throws', () => {
    s0.doWrite = () => { throw new Error('doWrite'); };
    h.onwrite('req', []);
  });
  delete s0.doWrite;
  show('error listener throws', () => {
    s0.on('error', () => { throw new Error('in listener'); });
    s0.stream.emit('error', new Error('e'));
  });
  s0.removeAllListeners('error');
  show('end listener', () => {
    s0.stream.emit('end');
    return s0.stream.listenerCount('end');
  });
}

// callbacks are the module's callbacks that nextTick, setImmediate and a stream's end run: their
// throws are uncaught, of which the first frames are the module's.
async function callbacks() {
  const caught = [];
  const head = (e, n) => frames(e).split(' | ').slice(0, n).join(' | ');
  const onUncaught = (e) => caught.push(`${e.name} ${e.code} ${JSON.stringify(e.message)} ${head(e, 2)}`);
  process.on('uncaughtException', onUncaught);
  const base = () => ({ [kCW]: null, [kCS]: null, [kPC]: false, _handle: 'h' });
  P.doShutdown.call({ ...base(), stream: { end() { throw new Error('end'); } } }, 'req');
  await settle();
  P.doShutdown.call({
    ...base(),
    stream: { end(cb) { cb(); } },
    finishShutdown(h, code) { throw new Error(`finishShutdown ${h} ${code}`); },
  }, 'req');
  await settle();
  const results = [];
  for (const code of ['EPIPE', 'ECONNRESET', 'ENOPE', undefined]) {
    const o = {
      ...base(),
      stream: failing(code),
      finishWrite(h, c) { results.push(`${code} ${h} ${c}`); },
    };
    P.doWrite.call(o, 'req', ['a', 'b']);
  }
  let twoDone;
  const two = new Promise((resolve) => { twoDone = resolve; });
  {
    const o = {
      ...base(),
      stream: { cork() {}, uncork() {}, write(b, cb) { setTimeout(cb, 1); } },
      finishWrite(h, c) {
        results.push(`two ${h} ${c}`);
        twoDone();
      },
    };
    P.doWrite.call(o, 'req', ['a', 'b']);
  }
  P.doWrite.call({
    ...base(),
    stream: failing('EPIPE'),
    finishWrite(h, code) { throw new Error(`finishWrite ${h} ${code}`); },
  }, 'req', ['a']);
  await settle();
  await two;
  print('done', results);
  {
    const o = {
      ...base(),
      [kCW]: 'wreq',
      [kCS]: 'sreq',
      stream: { destroy() { results.push('destroy'); } },
      finishWrite(h, c) { results.push(`finishWrite ${h} ${c}`); },
      finishShutdown(h, c) { results.push(`finishShutdown ${h} ${c}`); },
    };
    results.length = 0;
    P.doClose.call(o, () => results.push(`cb ${o[kPC]}`));
    o._handle = null;
    results.push(`pending ${o[kPC]}`);
    await settle();
    print('doClose', results, o[kPC]);
  }
  P.doClose.call({ stream: { destroy() {} }, _handle: 'h' }, () => {});
  await settle();
  process.off('uncaughtException', onUncaught);
  for (const c of caught) print('uncaught', c);
}

flows().then(callbacks);
