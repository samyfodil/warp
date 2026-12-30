// dgram over loopback, beyond udp.js: its exports and shapes, what Socket reads of its options and
// in what order, the state it keeps, what each method throws and the frames it throws from, the
// send queue before a bind, custom lookups (failing, throwing), block lists, the deprecated
// accessors and their one warning, and the frames a listener runs in.
'use strict';
const dgram = require('dgram');
const net = require('net');
const EventEmitter = require('events');

const keyName = (k) => (typeof k === 'symbol' ? `[${k.description}]` : k);
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const flags = `${d.enumerable ? 'e' : '-'}${d.configurable ? 'c' : '-'}${'value' in d ? (d.writable ? 'w' : '-') : ''}`;
  if ('value' in d) {
    const v = d.value;
    if (typeof v === 'function') return `fn ${JSON.stringify(v.name)}/${v.length} ${flags}${'prototype' in v ? ' proto' : ''}`;
    return `${typeof v} ${flags}`;
  }
  return `accessor get=${d.get && JSON.stringify(d.get.name)}/${d.get && d.get.length} set=${d.set && JSON.stringify(d.set.name)}/${d.set && d.set.length} ${flags}`;
};
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('node:internal/modules/') || l.includes('node:internal/process/')) break;
    if (l.includes('dgram_public.js')) {
      if (out.length) break;
      continue;
    }
    out.push(l.slice(3));
  }
  return out.join(' | ');
};
const fmtErr = (e) => `${e && e.name} ${e && e.code} ${JSON.stringify(e && e.message)}`;
const show = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', typeof v);
  } catch (e) {
    print(label, fmtErr(e), frames(e));
  }
};
const stateOf = (s) => s[Object.getOwnPropertySymbols(s).find((k) => k.description === 'state symbol')];
function failNowhere(address, family, cb) {
  if (address === 'nowhere') process.nextTick(cb, new Error('nowhere has no address'));
  else process.nextTick(cb, null, family === 6 ? '::1' : '127.0.0.1', family);
}
const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name} ${w.code} ${w.message}`));

// Exports and shapes.
for (const k of Reflect.ownKeys(dgram)) print('dgram', keyName(k), desc(dgram, k));
print('Socket', dgram.Socket.name, dgram.Socket.length, Object.getPrototypeOf(dgram.Socket) === EventEmitter,
  Object.getPrototypeOf(dgram.Socket.prototype) === EventEmitter.prototype);
for (const k of Reflect.ownKeys(dgram.Socket.prototype)) print('proto', keyName(k), desc(dgram.Socket.prototype, k));

// What Socket reads of its options, in order.
{
  const reads = [];
  const opts = new Proxy({ type: 'udp4', recvBufferSize: 0, reuseAddr: true }, {
    get(t, k) {
      reads.push(keyName(k));
      return t[k];
    },
  });
  const s = dgram.createSocket(opts, function listener() {});
  print('option reads', reads.join(' '));
  const st = stateOf(s);
  print('state', Reflect.ownKeys(st).map((k) => `${k}=${typeof st[k] === 'object' && st[k] ? st[k].constructor.name : st[k]}`).join(' '));
  print('socket keys', Reflect.ownKeys(s).map(keyName).join(' '), s.type, s.listenerCount('message'));
  print('owner', st.handle.owner === s, typeof st.handle.lookup, st.handle.lookup.name);
  print('ref', s.ref() === s, s.unref() === s);
  s.close();
  print('closed handle', st.handle, s.ref() === s);
}
{
  const s = dgram.createSocket('udp6');
  const h = stateOf(s).handle;
  print('udp6', h.bind === h.bind6, h.connect === h.connect6, h.send === h.send6, s.type);
  s.close();
}

// What creating one throws.
show('bad type', () => dgram.createSocket('udp5'));
show('no type', () => dgram.createSocket({}));
show('bad lookup', () => dgram.createSocket({ type: 'udp4', lookup: 1 }));
show('bad recvBufferSize', () => dgram.createSocket({ type: 'udp4', recvBufferSize: -1 }));
show('bad sendBufferSize', () => dgram.createSocket({ type: 'udp4', sendBufferSize: 1.5 }));
show('bad receiveBlockList', () => dgram.createSocket({ type: 'udp4', receiveBlockList: {} }));
show('bad sendBlockList', () => dgram.createSocket({ type: 'udp4', sendBlockList: [] }));
show('bad signal', () => dgram.createSocket({ type: 'udp4', signal: 'x' }));
show('without new', () => dgram.Socket('udp4'));
{
  const h = dgram._createSocketHandle('127.0.0.1', 0, 'udp4');
  print('_createSocketHandle', h.constructor.name, typeof h.lookup);
  h.close();
  const u = dgram._createSocketHandle('', 0, 'udp6');
  print('_createSocketHandle unbound', u.constructor.name, u.bind === u.bind6);
  u.close();
  show('_createSocketHandle bad type', () => dgram._createSocketHandle('', 0, 'udp7'));
}
{
  const ac = new AbortController();
  ac.abort();
  const s = dgram.createSocket({ type: 'udp4', signal: ac.signal });
  print('aborted signal', stateOf(s).handle);
}

// What the methods throw on a fresh, unbound socket.
{
  const s = dgram.createSocket('udp4');
  show('connect port 0', () => s.connect(0));
  show('connect bad address', () => s.connect(41234, 5));
  show('disconnect', () => s.disconnect());
  show('remoteAddress', () => s.remoteAddress());
  show('sendto offset', () => s.sendto('x', '0', 1, 1, 'a'));
  show('sendto address', () => s.sendto('x', 0, 1, 1, 5));
  show('send bad buffer', () => s.send(123, 0, 1, 41234, '127.0.0.1'));
  show('send offset out', () => s.send('abc', 5, 1, 41234, '127.0.0.1'));
  show('send length out', () => s.send('abc', 1, 5, 41234, '127.0.0.1'));
  show('send bad list', () => s.send([1, 2], 41234));
  show('send bad item', () => s.send(5, 41234));
  show('send port 0', () => s.send('x', 0));
  show('send port big', () => s.send('x', 70000));
  show('send bad address', () => s.send('x', 41234, 5));
  show('setTTL', () => s.setTTL('x'));
  show('setMulticastTTL', () => s.setMulticastTTL({}));
  show('setMulticastInterface', () => s.setMulticastInterface(5));
  show('addMembership', () => s.addMembership());
  show('dropMembership', () => s.dropMembership(''));
  show('addSourceSpecificMembership', () => s.addSourceSpecificMembership(1));
  show('dropSourceSpecificMembership', () => s.dropSourceSpecificMembership('a', 2));
  show('setRecvBufferSize', () => s.setRecvBufferSize(-1));
  show('setSendBufferSize', () => s.setSendBufferSize('1'));
  show('getRecvBufferSize', () => s.getRecvBufferSize());
  show('address', () => s.address());
  print('queue sizes', s.getSendQueueSize(), s.getSendQueueCount());
  s.close();
  show('close again', () => s.close());
  show('bind closed', () => s.bind(0));
  show('send closed', () => s.send('x', 41234, '127.0.0.1'));
  show('address closed', () => s.address());
  show('setBroadcast closed', () => s.setBroadcast(true));
  show('getSendQueueSize closed', () => s.getSendQueueSize());
  show('_healthCheck', () => s._healthCheck());
  print('_stopReceiving', s._stopReceiving());
  print('warnings', warnings.join(' / '));
}

(async () => {
  // Deprecated accessors.
  {
    const s = dgram.createSocket('udp4');
    print('legacy', typeof s._handle, s._receiving, s._bindState, s._queue, s._reuseAddr);
    s._reuseAddr = 7;
    s._bindState = 0;
    print('legacy set', stateOf(s).reuseAddr, stateOf(s).bindState);
    s.close();
  }

  // Bind: its callback, a second bind, the queue a send before it builds.
  await new Promise((resolve) => {
    const s = dgram.createSocket('udp4');
    const events = [];
    s.on('listening', () => events.push('listening'));
    s.send('early', 9, '127.0.0.1', (err, n) => events.push(`early sent ${err} ${n}`));
    print('queued', stateOf(s).bindState, Array.isArray(stateOf(s).queue), stateOf(s).queue.length);
    show('bind while binding', () => s.bind(0));
    s.close(() => {
      events.push('closed');
      print('queue', events.join(', '));
      resolve();
    });
    print('close queued', stateOf(s).queue.length);
  });
  await new Promise((resolve) => {
    const s = dgram.createSocket('udp4');
    const r = s.bind({ port: 0, address: '127.0.0.1', exclusive: true }, function cb(...args) {
      print('bind cb', this === s, args.length, s.address().address, s.address().family, stateOf(s).bindState, stateOf(s).receiving);
      show('bind twice', () => s.bind(0));
      s.close(resolve);
    });
    print('bind returns', r === s);
  });

  // Custom lookups.
  await new Promise((resolve) => {
    const calls = [];
    const s = dgram.createSocket({
      type: 'udp4',
      lookup(address, family, cb) {
        calls.push(`${address} ${family} ${typeof cb}`);
        process.nextTick(cb, Object.assign(new Error('no such host'), { code: 'ENOTFOUND' }));
      },
    });
    s.on('error', (e) => {
      print('lookup error', calls.join(' / '), fmtErr(e), stateOf(s).bindState);
      s.close(resolve);
    });
    s.bind(0, 'nowhere');
  });
  await new Promise((resolve) => {
    const s = dgram.createSocket({ type: 'udp4', lookup() { throw new Error('lookup threw'); } });
    show('lookup throws', () => s.bind(0));
    s.close(resolve);
  });
  await new Promise((resolve) => {
    const s = dgram.createSocket({ type: 'udp6', lookup(address, family, cb) { cb(null, '::1', 6); } });
    s.bind(0, 'anything', () => {
      print('udp6 lookup', s.address().address, s.address().family);
      s.close(resolve);
    });
  });
  await new Promise((resolve) => {
    const s = dgram.createSocket({
      type: 'udp4',
      lookup(address, family, cb) {
        if (address === '127.0.0.1') cb(null, address, 4);
        else cb(new Error(`cannot look up ${address}`));
      },
    });
    s.bind(0, '127.0.0.1', () => {
      s.send('x', 9, 'nowhere', (err) => {
        print('send lookup', fmtErr(err));
        s.close(resolve);
      });
    });
  });

  // Block lists.
  await new Promise((resolve) => {
    const blocked = new net.BlockList();
    blocked.addAddress('127.0.0.1');
    const a = dgram.createSocket({ type: 'udp4', receiveBlockList: blocked });
    const b = dgram.createSocket({ type: 'udp4', sendBlockList: blocked });
    const out = [];
    a.on('message', (m) => out.push(`a got ${m}`));
    a.bind(0, '127.0.0.1', () => {
      const pa = a.address().port;
      b.send('blocked', pa, '127.0.0.1', (err) => {
        out.push(`b send ${fmtErr(err)}`);
        b.connect(pa, '127.0.0.1', (err2) => {
          out.push(`b connect ${fmtErr(err2)}`);
          const c = dgram.createSocket('udp4');
          c.send('to blocked receiver', pa, '127.0.0.1', () => {
            setTimeout(() => {
              print('blocklists', out.join(' / '));
              let n = 0;
              const done = () => { if (++n === 3) resolve(); };
              a.close(done);
              b.close(done);
              c.close(done);
            }, 50);
          });
        });
      });
    });
  });

  // Connected sockets.
  await new Promise((resolve) => {
    const a = dgram.createSocket('udp4');
    a.bind(0, '127.0.0.1', () => {
      const b = dgram.createSocket('udp4');
      b.connect(a.address().port, '127.0.0.1', () => {
        show('connect again', () => b.connect(a.address().port, '127.0.0.1'));
        show('send connected with port', () => b.send('x', 0, 1, a.address().port));
        print('remote', b.remoteAddress().address, b.remoteAddress().family);
        b.disconnect();
        show('remote after disconnect', () => b.remoteAddress());
        let n = 0;
        const done = () => { if (++n === 2) resolve(); };
        a.close(done);
        b.close(done);
      });
    });
  });
  await new Promise((resolve) => {
    const b = dgram.createSocket({ type: 'udp4', lookup: failNowhere });
    b.on('error', (e) => {
      print('connect lookup error', fmtErr(e), b.listenerCount('connect'));
      b.close(resolve);
    });
    b.connect(9, 'nowhere');
  });
  await new Promise((resolve) => {
    const b = dgram.createSocket({ type: 'udp4', lookup: failNowhere });
    b.bind({ port: 0, address: '127.0.0.1' }, () => {
      b.connect(9, 'nowhere', (e) => {
        print('connect cb error', fmtErr(e), b.listenerCount('connect'));
        b.close(resolve);
      });
    });
  });

  // The frames a listener runs in.
  await new Promise((resolve) => {
    const a = dgram.createSocket('udp4');
    const b = dgram.createSocket('udp4');
    const c = dgram.createSocket('udp4');
    const d = dgram.createSocket('udp4');
    const seen = [];
    // The sockets close once the four listeners before close have run: a datagram on a slow host
    // can take longer than any fixed wait.
    let closing = false;
    const h = (e) => {
      seen.push(`${e.message}: ${frames(e)}`);
      if (seen.length === 4) closeAll();
    };
    process.on('uncaughtException', h);
    a.on('message', function onMessage() { throw new Error('in message'); });
    a.bind(0, '127.0.0.1', () => {
      b.send('ping', a.address().port, '127.0.0.1', function onSent() { throw new Error('in send callback'); });
    });
    c.on('listening', function onListening() { throw new Error('in listening'); });
    c.bind(0, '127.0.0.1');
    d.bind(0, '127.0.0.1', function bindCb() { throw new Error('in bind callback'); });
    const fallback = setTimeout(closeAll, 10000);
    function closeAll() {
      if (closing) return;
      closing = true;
      clearTimeout(fallback);
      a.close(function onClose() { throw new Error('in close'); });
      b.close();
      c.close();
      d.close();
      setTimeout(() => {
        process.off('uncaughtException', h);
        print('listener frames', seen.sort().join(' / '));
        resolve();
      }, 30);
    }
  });

  // asyncDispose.
  {
    const s = dgram.createSocket('udp4');
    const p = s[Symbol.asyncDispose]();
    print('asyncDispose', p instanceof Promise, await p, stateOf(s).handle);
    print('asyncDispose again', await s[Symbol.asyncDispose]());
  }
  print('warnings', warnings.join(' / '));
  print('done');
})();
