// net's connect: Socket.prototype.connect's entries and checks, a custom lookup (so no resolver) and
// the lookup event, lookup results that are refused, an IP host, localAddress and localPort, the
// attempt events, refused, blocked and pipe connects, family autoselection over several addresses,
// the defaults' getters and setters, ref/unref before a handle, the write reset, and the timeout
// option.
const net = require('net');
const path = require('path');
const dns = require('dns');

const P = net.Socket.prototype;
const kRe = Object.getOwnPropertySymbols(P).find((s) => s.description === 'kReinitializeHandle');
for (const k of ['connect', 'ref', 'unref', '_handle', kRe]) {
  const d = Object.getOwnPropertyDescriptor(P, k);
  const f = d.value ?? d.get;
  print(String(k), JSON.stringify(f.name), f.length, d.enumerable, d.configurable, d.set ? JSON.stringify(d.set.name) : '');
}
for (const f of [net.getDefaultAutoSelectFamily, net.setDefaultAutoSelectFamily,
  net.getDefaultAutoSelectFamilyAttemptTimeout, net.setDefaultAutoSelectFamilyAttemptTimeout]) {
  print('fn', f.name, f.length);
}

const val = (v) => (v === null || typeof v !== 'object' && typeof v !== 'function') ? String(v) : typeof v;
const err = (f) => {
  try {
    return `ok ${val(f())}`;
  } catch (e) {
    return `${e.name} ${e.code} ${e.message}`;
  }
};
const e2s = (e) => e && `${e.name} ${e.code} ${e.syscall} ${e.address} ${typeof e.port} ${e.message.replace(/\d{4,5}/g, 'PORT')}`;

const family = net.getDefaultAutoSelectFamily();
const attempt = net.getDefaultAutoSelectFamilyAttemptTimeout();
print('defaults', family, attempt);
print('set family', err(() => net.setDefaultAutoSelectFamily('x')), err(() => net.setDefaultAutoSelectFamily(false)),
  net.getDefaultAutoSelectFamily());
print('set timeout', err(() => net.setDefaultAutoSelectFamilyAttemptTimeout(0)),
  err(() => net.setDefaultAutoSelectFamilyAttemptTimeout('x')), err(() => net.setDefaultAutoSelectFamilyAttemptTimeout(5)),
  net.getDefaultAutoSelectFamilyAttemptTimeout(), err(() => net.setDefaultAutoSelectFamilyAttemptTimeout(300)),
  net.getDefaultAutoSelectFamilyAttemptTimeout());
net.setDefaultAutoSelectFamily(family);
net.setDefaultAutoSelectFamilyAttemptTimeout(attempt);

// The checks connect makes before it connects; each socket is left connecting, and destroyed.
for (const o of [{}, { port: undefined, path: null }, { port: true }, { port: 70000 }, { port: -1 },
  { port: 1, host: 1 }, { port: 1, localAddress: 'x' }, { port: 1, localPort: 'x' },
  { port: 1, autoSelectFamily: 1 }, { port: 1, autoSelectFamilyAttemptTimeout: 0 },
  { port: 1, host: 'h', lookup: 1 }, { path: 1 }]) {
  const s = new net.Socket();
  print('check', JSON.stringify(o), err(() => s.connect(o)), s.connecting, typeof s._handle);
  s.destroy();
}

const once = (e, name) => new Promise((r) => e.once(name, (...a) => r(a)));
const listen = (s, ...a) => new Promise((r) => s.listen(...a, r));
const events = (s, tag) => {
  for (const name of ['lookup', 'connectionAttempt', 'connectionAttemptFailed', 'connectionAttemptTimeout',
    'connect', 'ready']) {
    s.on(name, (...a) => print(tag, name, a.map((x) => x instanceof Error ? e2s(x) : typeof x === 'number' && x > 1023 ? 'PORT' : String(x)).join(' ')));
  }
};
const hintNames = { [dns.ADDRCONFIG]: 'ADDRCONFIG', [dns.V4MAPPED]: 'V4MAPPED', [dns.ALL]: 'ALL' };
const lookup = (...results) => function lookup(host, opts, cb) {
  print('lookup called', host, JSON.stringify({ ...opts, hints: hintNames[opts.hints] ?? opts.hints }), typeof cb);
  cb(...results);
};
const run = async (tag, o, before) => {
  const s = new net.Socket(o.socket);
  events(s, tag);
  before?.(s);
  delete o.socket;
  s.connect({ port: PORT, ...o });
  const [e] = await Promise.race([once(s, 'error'), once(s, 'connect').then(() => [])]);
  print(tag, 'end', e2s(e), s.connecting, s.destroyed, s.remoteAddress ?? '', s.autoSelectFamilyAttemptedAddresses?.map((a) => a.replace(/\d+$/, 'PORT')).join(',') ?? '');
  s.destroy();
  await once(s, 'close');
};

let PORT;
async function main() {
  const srv = net.createServer((c) => c.end());
  await listen(srv, 0, '127.0.0.1');
  PORT = srv.address().port;
  // A port no one listens on, for connects that are refused.
  const closed = net.createServer();
  await listen(closed, 0, '127.0.0.1');
  const closedPort = closed.address().port;
  closed.close();
  await once(closed, 'close');

  await run('ip', { host: '127.0.0.1' });
  await run('lookup ok', { host: 'h1', lookup: lookup(null, '127.0.0.1', 4), autoSelectFamily: false });
  await run('lookup family', { host: 'h1', family: 'IPv4', hints: 0, lookup: lookup(null, '127.0.0.1', 4) });
  await run('lookup family6', { host: 'h1', family: 6, hints: dns.V4MAPPED, lookup: lookup(new Error('six'), undefined, undefined) });
  await run('lookup err', { host: 'h2', lookup: lookup(new Error('nope')), autoSelectFamily: false });
  await run('lookup bad ip', { host: 'h3', lookup: lookup(null, 'x', 4), autoSelectFamily: false });
  await run('lookup not string', { host: 'h3', lookup: lookup(null, 1, 4), autoSelectFamily: false });
  await run('lookup bad family', { host: 'h4', lookup: lookup(null, '127.0.0.1', 5), autoSelectFamily: false });
  await run('auto one', { host: 'h5', autoSelectFamily: true,
    lookup: lookup(null, [{ address: '127.0.0.1', family: 4 }, { address: '127.0.0.1', family: 4 }]) });
  await run('auto two', { host: 'h6', autoSelectFamily: true,
    lookup: lookup(null, [{ address: '::1', family: 6 }, { address: '127.0.0.1', family: 4 }]) });
  await run('auto all fail', { host: 'h7', port: closedPort, autoSelectFamily: true,
    lookup: lookup(null, [{ address: '127.0.0.1', family: 4 }, { address: '::1', family: 6 }]) });
  await run('auto err', { host: 'h8', autoSelectFamily: true, lookup: lookup(new Error('multi')) });
  await run('auto invalid', { host: 'h9', autoSelectFamily: true,
    lookup: lookup(null, [{ address: 'x', family: 4 }, { address: 'y', family: 4 }]) });
  await run('auto bad family', { host: 'h9', autoSelectFamily: true,
    lookup: lookup(null, [{ address: '127.0.0.1', family: 7 }]) });
  await run('auto local', { host: 'h10', autoSelectFamily: true, localAddress: '127.0.0.1',
    lookup: lookup(null, '127.0.0.1', 4) });

  const busy = net.createServer();
  await listen(busy, 0, '127.0.0.1');
  await run('local busy', { host: '127.0.0.1', localAddress: '127.0.0.1', localPort: busy.address().port });
  await run('local port', { host: '127.0.0.1', localPort: busy.address().port });
  busy.close();

  {
    const s = net.connect(closedPort, '127.0.0.1');
    events(s, 'refused');
    const [e] = await once(s, 'error');
    print('refused', e2s(e), e.port === closedPort, s.destroyed);
  }
  {
    const bl = new net.BlockList();
    bl.addAddress('127.0.0.1');
    await run('blocked', { host: '127.0.0.1', socket: { blockList: bl } });
  }
  {
    const s = net.connect(path.join(TMP, 'missing.sock'));
    const [e] = await once(s, 'error');
    print('pipe missing', e.code, e.syscall, path.basename(e.address));
  }
  {
    const s = new net.Socket();
    const r = s.ref(), u = s.unref();
    print('ref before', r === s, u === s, s.listenerCount('connect'), s.listeners('connect').map((f) => f.name).join());
    s.write = () => {};
    s.connect(PORT, '127.0.0.1');
    print('write reset', Object.hasOwn(s, 'write'), s.write === P.write);
    await once(s, 'connect');
    s.destroy();
  }
  {
    const s = net.connect({ port: PORT, host: '127.0.0.1', timeout: 1234 });
    print('timeout', s.timeout);
    await once(s, 'connect');
    s.destroy();
  }
  {
    const s = net.connect(PORT, '127.0.0.1', function cb() { print('cb', this === s); });
    await once(s, 'connect');
    await new Promise((r) => setImmediate(r));
    const again = s.connect(PORT, '127.0.0.1');
    print('connect again', again === s, s.connecting);
    s.destroy();
  }
  srv.close();
  print('done');
}
main();
