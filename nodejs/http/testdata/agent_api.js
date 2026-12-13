// _http_agent: the module's exports, Agent's shape and options, getName, and the pool's life driven
// through addRequest with stand-in requests and sockets: a new socket, a queued request, a free
// socket kept and reused, the keep-alive hint, close and agentRemove, destroy, keylog, errors.
const http = require('http');
const https = require('https');
const EE = require('events');
const util = require('util');
const { AsyncLocalStorage } = require('async_hooks');
const mod = require('_http_agent');

process.noDeprecation = true;

const { Agent } = http;
const desc = (s) => String(s.description);
const symbols = (o) => Object.getOwnPropertySymbols(o).map(desc).join(',');
const err = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message.split('\n')[0]);
  }
};
const state = (a) => {
  const lens = (o) => Object.keys(o).map((k) => `${k}=${o[k].length}`).join(',');
  return `sockets{${lens(a.sockets)}} free{${lens(a.freeSockets)}} requests{${lens(a.requests)}} total=${a.totalSocketCount}`;
};

print('exports', Object.keys(mod).join(','), mod.Agent === http.Agent, mod.globalAgent === http.globalAgent);
print('Agent', Agent.name, Agent.length, Object.getOwnPropertyNames(Agent).join(','), Agent.defaultMaxSockets);
print('proto', Object.getOwnPropertyNames(Agent.prototype).join(','));
for (const k of Object.getOwnPropertyNames(Agent.prototype)) {
  const d = Object.getOwnPropertyDescriptor(Agent.prototype, k);
  print(' ', k, typeof d.value, d.value.name, d.value.length, d.writable, d.enumerable, d.configurable);
}
print('chain', Object.getPrototypeOf(Agent) === EE, Object.getPrototypeOf(Agent.prototype) === EE.prototype,
  Agent.prototype.createConnection === require('net').createConnection);

const a = new Agent();
print('keys', Object.keys(a).join(','), '|', symbols(a));
print('values', a.defaultPort, a.protocol, a.keepAlive, a.keepAliveMsecs, a.maxSockets, a.maxFreeSockets,
  a.scheduling, a.maxTotalSockets, a.totalSocketCount, JSON.stringify(a.options));
print('options proto', Object.getPrototypeOf(a.options), Object.getPrototypeOf(a.sockets),
  Object.getPrototypeOf(a.freeSockets), Object.getPrototypeOf(a.requests));
print('events', a.eventNames().join(','), a.listenerCount('free'), a.listenerCount('newListener'),
  a.listeners('free')[0].name === '', a.listeners('newListener')[0].name);
print('inspect', util.inspect(a, { depth: 0 }).replace(/\n/g, ' '));
print('plain call', Agent({ keepAlive: true }) instanceof Agent, Agent().keepAlive);

const b = new Agent({ keepAlive: true, keepAliveMsecs: 50, maxSockets: 2, maxFreeSockets: 1, scheduling: 'fifo',
  maxTotalSockets: 5, timeout: 100, noDelay: false, foo: 1 });
print('custom', b.keepAlive, b.keepAliveMsecs, b.maxSockets, b.maxFreeSockets, b.scheduling, b.maxTotalSockets,
  JSON.stringify(b.options));
err('scheduling', () => new Agent({ scheduling: 'x' }));
err('maxTotalSockets 0', () => new Agent({ maxTotalSockets: 0 }));
err('maxTotalSockets str', () => new Agent({ maxTotalSockets: 'x' }));
err('maxTotalSockets inf', () => new Agent({ maxTotalSockets: Infinity }).maxTotalSockets);
err('zero options', () => new Agent({ keepAliveMsecs: 0, maxSockets: 0, maxFreeSockets: 0 }).maxSockets);
print('global', http.globalAgent.keepAlive, http.globalAgent.scheduling, http.globalAgent.options.timeout,
  Object.keys(http.globalAgent.options).join(','));

class Sub extends Agent {}
const sub = new Sub({ maxSockets: 3 });
print('subclass', sub instanceof Agent, sub.maxSockets, Object.keys(sub).join(','), sub.constructor.name);
const hs = new https.Agent({ maxSockets: 4 });
print('https', hs instanceof Agent, hs.protocol, hs.defaultPort, hs.maxSockets, Object.keys(hs).join(','));

print('getName', a.getName(), a.getName({}), a.getName(null === 1 ? 0 : undefined));
err('getName null', () => a.getName(null));
print('getName full', a.getName({ host: 'h', port: 80, localAddress: 'l', family: 4, socketPath: '/s' }));
print('getName family6', a.getName({ host: 'h', family: 6 }), a.getName({ host: 'h', family: 5 }),
  a.getName({ host: 'h', family: '4' }));
print('getName types', a.getName({ host: 1, port: '8', localAddress: { toString: () => 'obj' } }),
  a.getName({ host: 0, port: 0 }));
print('getName https', hs.getName({ host: 'h', port: 1 }), hs.getName());

// stand-in requests and sockets
let socketId = 0;
const log = [];
class FakeSocket extends EE {
  constructor() {
    super();
    this.id = ++socketId;
    this.writable = true;
    this.destroyed = false;
    this._httpMessage = null;
    this.timeout = undefined;
    this._handle = null;
  }
  destroy() {
    log.push(`s${this.id}.destroy`);
    this.destroyed = true;
    this.writable = false;
  }
  setKeepAlive(on, ms) { log.push(`s${this.id}.setKeepAlive(${on},${ms})`); }
  unref() { log.push(`s${this.id}.unref`); }
  ref() { log.push(`s${this.id}.ref`); }
  setTimeout(ms) { log.push(`s${this.id}.setTimeout(${ms})`); this.timeout = ms; }
}
let reqId = 0;
const makeReq = (headers = {}, extra = {}) => {
  const req = {
    id: ++reqId,
    getHeader(n) { return headers[n]; },
    onSocket(s, e) {
      log.push(`r${this.id}.onSocket(${s && 's' + s.id},${e && e.message})`);
      if (s) s._httpMessage = this;
    },
    shouldKeepAlive: true,
    ...extra,
  };
  return req;
};
const flush = (label) => {
  print(label, log.splice(0).join(' ') || '-');
};
const sockets = [];
const agentWith = (opts, create) => {
  const ag = new Agent(opts);
  ag.createConnection = (options, cb) => {
    log.push(`create(${options.host}:${options.port} ${options._agentKey} keepAlive=${options.keepAlive} ` +
      `delay=${options.keepAliveInitialDelay} enc=${options.encoding} sn=${JSON.stringify(options.servername)})`);
    if (create) return create(options, cb);
    const s = new FakeSocket();
    sockets.push(s);
    return s;
  };
  return ag;
};

{
  const ag = agentWith({ keepAlive: true, maxSockets: 1, keepAliveMsecs: 70, timeout: 900 });
  const r1 = makeReq({ host: 'abc:123' });
  ag.addRequest(r1, { host: 'h', port: 80 });
  flush('first');
  print(' ', state(ag), ag.sockets['h:80:'][0].id, symbols(r1) || '-');
  const s1 = ag.sockets['h:80:'][0];
  print(' listeners', s1.eventNames().join(','), s1.listenerCount('free'));

  const r2 = makeReq();
  ag.addRequest(r2, { host: 'h', port: 80 });
  flush('queued');
  print(' ', state(ag), symbols(r2), typeof r2[Object.getOwnPropertySymbols(r2)[0]]);

  const store = new AsyncLocalStorage();
  const r3 = makeReq({}, { onSocket(s) { log.push(`r3.onSocket(${store.getStore()})`); s._httpMessage = this; } });
  store.run('ctx3', () => ag.addRequest(r3, { host: 'h', port: 80 }));
  print(' ', state(ag));
  s1._httpMessage = { shouldKeepAlive: true };
  s1.emit('free');
  flush('hand over 1');
  print(' ', state(ag), symbols(r2) || '-');
  s1.emit('free');
  flush('hand over 2');
  print(' ', state(ag), symbols(r3) || '-');

  s1._httpMessage = { shouldKeepAlive: true, res: { headers: { 'keep-alive': 'timeout=5' } } };
  s1.emit('free');
  flush('kept');
  print(' ', state(ag), s1._httpMessage, s1.listenerCount('error'), Object.getOwnPropertySymbols(s1).length);

  const r4 = makeReq();
  ag.addRequest(r4, { host: 'h', port: 80 });
  flush('reused');
  print(' ', state(ag), r4.reusedSocket, s1.listenerCount('error'));

  s1.emit('close');
  flush('closed');
  print(' ', state(ag));
  s1.emit('close');
  print(' double close', state(ag));
}

{
  const ag = agentWith({ keepAlive: true, maxFreeSockets: 1, scheduling: 'fifo' });
  const reqs = [makeReq(), makeReq(), makeReq()];
  for (const r of reqs) ag.addRequest(r, { host: 'x', port: 1 });
  flush('three');
  const [s1, s2, s3] = ag.sockets['x:1:'];
  print(' ', state(ag));
  for (const s of [s1, s2, s3]) {
    s._httpMessage = { shouldKeepAlive: true };
    s.emit('free');
  }
  flush('free three');
  print(' ', state(ag), ag.freeSockets['x:1:'].map((s) => s.id).join(','));
  ag.addRequest(makeReq(), { host: 'x', port: 1 });
  flush('fifo reuse');
  print(' ', state(ag));
  s1.destroyed = true;
  ag.addRequest(makeReq(), { host: 'x', port: 1 });
  flush('skip destroyed');
  print(' ', state(ag));
  ag.destroy();
  flush('destroy');
}

{
  const ag = agentWith({ keepAlive: true });
  const s = [];
  for (let i = 0; i < 2; i++) ag.addRequest(makeReq(), { host: 'l', port: 2 });
  flush('lifo two');
  const [s1, s2] = ag.sockets['l:2:'];
  for (const x of [s1, s2]) {
    x._httpMessage = { shouldKeepAlive: true };
    x.emit('free');
  }
  flush('lifo free');
  const r = makeReq();
  ag.addRequest(r, { host: 'l', port: 2 });
  flush('lifo reuse');
  print(' lifo picks', r._httpMessage === undefined, ag.sockets['l:2:'][0].id === s2.id);
  s1.emit('timeout');
  flush('free timeout');
  s2.emit('timeout');
  flush('busy timeout');
  print(' ', state(ag));
}

{
  const ag = agentWith({ keepAlive: true });
  const check = (label, hint) => {
    const r = makeReq();
    ag.addRequest(r, { host: 'k', port: 3 });
    const s = ag.sockets['k:3:'].slice(-1)[0];
    flush(label + ' new');
    s._httpMessage = { shouldKeepAlive: true, res: { headers: { 'keep-alive': hint } } };
    s.emit('free');
    flush(label);
    print(' ', state(ag), s.timeout);
  };
  check('hint 1', 'timeout=1');
  check('hint 2', 'timeout=2');
  check('hint 0', 'timeout=0');
  check('hint junk', 'max=5');
  check('hint max', 'timeout=5, max=1000');
  check('hint huge', 'timeout=99999999999999999999999');
  check('hint no', '');
  const ag2 = agentWith({ keepAlive: true, timeout: 1500 });
  ag2.addRequest(makeReq(), { host: 'k', port: 4 });
  const s = ag2.sockets['k:4:'][0];
  flush('timeout agent new');
  s._httpMessage = { shouldKeepAlive: true, res: { headers: { 'keep-alive': 'timeout=2' } } };
  s.emit('free');
  flush('timeout agent');
  print(' ', state(ag2), s.timeout);
}

{
  const ag = agentWith({ keepAlive: false });
  ag.addRequest(makeReq(), { host: 'n', port: 5 });
  const s = ag.sockets['n:5:'][0];
  flush('nokeep new');
  s._httpMessage = { shouldKeepAlive: true };
  s.emit('free');
  flush('nokeep');
  s.writable = false;
  s.emit('free');
  flush('not writable');
  const ag2 = agentWith({ keepAlive: true });
  ag2.addRequest(makeReq(), { host: 'n', port: 6 });
  const s2 = ag2.sockets['n:6:'][0];
  flush('no msg new');
  s2._httpMessage = null;
  s2.emit('free');
  flush('no message');
  s2._httpMessage = { shouldKeepAlive: false };
  s2.emit('free');
  flush('no keep alive');
  err('free no socket', () => ag2.emit('free', undefined, {}));
}

{
  const ag = agentWith({ keepAlive: true, maxSockets: 1 });
  ag.addRequest(makeReq(), { host: 'a', port: 1 });
  ag.addRequest(makeReq(), { host: 'b', port: 2 });
  flush('two origins');
  print(' ', state(ag));
  const s = ag.sockets['a:1:'][0];
  s.destroyed = true;
  s.writable = false;
  s.emit('close');
  flush('origin freed');
  print(' ', state(ag));
  const sb = ag.sockets['b:2:'][0];
  ag.addRequest(makeReq(), { host: 'c', port: 3 });
  print(' ', state(ag));
  sb.emit('agentRemove');
  flush('agentRemove');
  print(' ', state(ag), sb.eventNames().join(','));
}

{
  const ag = agentWith({ maxTotalSockets: 1 });
  ag.addRequest(makeReq(), { host: 'a', port: 1 });
  ag.addRequest(makeReq(), { host: 'b', port: 2 });
  flush('total');
  print(' ', state(ag));
  ag.sockets['a:1:'][0].emit('close');
  flush('total close');
  print(' ', state(ag));
}

{
  const ag = agentWith({}, (options, cb) => {
    cb(new Error('boom'));
    cb(null, new FakeSocket());
  });
  const r = makeReq();
  ag.addRequest(r, { host: 'e', port: 1 });
  flush('create error');
  print(' ', state(ag));
  const ag2 = agentWith({}, (options, cb) => {
    const s = new FakeSocket();
    setImmediate(() => cb(null, s));
  });
  ag2.addRequest(makeReq(), { host: 'e', port: 2 });
  flush('async create');
  print(' ', state(ag2));
  setImmediate(() => {
    flush('async created');
    print(' ', state(ag2));
    next();
  });
}

function next() {
  const ag = agentWith({});
  ag.addRequest(makeReq(), 'legacy', 8080, '1.2.3.4');
  flush('legacy');
  print(' ', state(ag), Object.keys(ag.sockets).join(','));
  ag.addRequest(makeReq(), { socketPath: '/tmp/x' });
  flush('socketPath');
  print(' ', state(ag));
  for (const [label, header] of [['plain', 'abc'], ['port', 'abc:123'], ['v6', '[::1]:123'], ['v6 open', '[::1'],
    ['ip', '127.0.0.1:80'], ['empty', ''], ['v6 only', '[::1]']]) {
    ag.addRequest(makeReq({ host: header }), { host: 'sn' + label, port: 1 });
    print(' servername', label, log.splice(0).join(' '));
  }
  err('host number', () => ag.addRequest(makeReq({ host: 1 }), { host: 'x', port: 1 }));
  err('given servername', () => ag.addRequest(makeReq({ host: 'abc' }), { host: 'x', port: 7, servername: 'given' }));
  print(' ', log.splice(0).join(' '));
  err('empty servername', () => ag.addRequest(makeReq({ host: 'abc' }), { host: 'x', port: 8, servername: '' }));
  print(' ', log.splice(0).join(' '));

  const ag2 = agentWith({});
  const calls = [];
  ag2.on('keylog', (l) => calls.push('agent keylog ' + l));
  print(' keylog listeners', ag2.listenerCount('newListener'), symbols(ag2));
  ag2.addRequest(makeReq(), { host: 'kl', port: 1 });
  const ks = ag2.sockets['kl:1:'][0];
  print(' socket keylog', ks.listenerCount('keylog'));
  ks.emit('keylog', 'line');
  print(' ', calls.join('|'));
  const ag3 = agentWith({});
  ag3.addRequest(makeReq(), { host: 'kl', port: 2 });
  err('keylog late', () => ag3.on('keylog', () => {}));
  print(' ', ag3.listenerCount('newListener'), symbols(ag3), ag3.listenerCount('keylog'));
  const ag4 = agentWith({});
  ag4.on('keylog', () => {});
  ag4.addRequest(makeReq(), { host: 'kl', port: 3 });
  print(' keylog installed', ag4.sockets['kl:3:'][0].listenerCount('keylog'));

  const ag5 = agentWith({ keepAlive: true });
  ag5.addRequest(makeReq(), { host: 'd', port: 1 });
  ag5.addRequest(makeReq(), { host: 'd', port: 2 });
  const sd = ag5.sockets['d:1:'][0];
  sd._httpMessage = { shouldKeepAlive: true };
  sd.emit('free');
  flush('destroy setup');
  ag5.destroy();
  flush('destroy all');
  print(' ', state(ag5));
  err('removeSocket bad', () => ag5.removeSocket(undefined, {}));
  err('keepSocketAlive bad', () => ag5.keepSocketAlive(undefined));
  err('reuseSocket bad', () => ag5.reuseSocket(new FakeSocket(), undefined));
  err('addRequest bad', () => ag5.addRequest(undefined, { host: 'x' }));
  err('createSocket bad', () => ag5.createSocket(makeReq(), { host: 'x' }));
  flush('bad');

  // the TypeError of a call of what is no function names the callee as node's source writes it
  err('no onSocket', () => agentWith({}).addRequest({ getHeader() {} }, { host: 'm', port: 1 }));
  err('no getHeader', () => agentWith({}).addRequest({}, { host: 'm', port: 2 }));
  err('no createConnection', () => {
    const ag = new Agent();
    ag.createConnection = 1;
    ag.addRequest(makeReq(), { host: 'm', port: 3 });
  });
  err('no getName', () => {
    const ag = new Agent();
    ag.getName = null;
    ag.addRequest(makeReq(), {});
  });
  err('socket without on', () => agentWith({}, () => ({})).addRequest(makeReq(), { host: 'm', port: 4 }));
  err('keepSocketAlive plain', () => new Agent().keepSocketAlive({}));
  err('destroy plain', () => {
    const ag = new Agent();
    ag.sockets.x = [{}];
    ag.destroy();
  });
  flush('not functions');

  // oncreate is internal/util's once wrapper: no length, its first call's result is the callback's
  {
    const ag = agentWith({}, (options, cb) => {
      print(' oncreate', cb.name === '', cb.length, cb(null, new FakeSocket()), cb(null, new FakeSocket()));
    });
    ag.createSocket(makeReq(), { host: 'o', port: 1 }, () => 42);
    const ag2 = agentWith({}, (options, cb) => {
      print(' oncreate error', cb(new Error('e')), cb(new Error('again')));
    });
    ag2.createSocket(makeReq(), { host: 'o', port: 2 }, () => 43);
    flush('oncreate');
    print(' ', state(ag), state(ag2));
  }

  // freeLen >= maxFreeSockets is false for a maxFreeSockets that is no number: the socket is kept
  {
    const ag = agentWith({ keepAlive: true });
    ag.maxFreeSockets = undefined;
    ag.addRequest(makeReq(), { host: 'nf', port: 1 });
    const s = ag.sockets['nf:1:'][0];
    s._httpMessage = { shouldKeepAlive: true };
    s.emit('free');
    flush('maxFreeSockets undefined');
    print(' ', state(ag));
  }
  print('total counts', http.globalAgent.totalSocketCount);
}
