// _http_agent's frames, as node's stack traces show them: the errors Agent throws, and the frames
// around the calls it makes of requests, sockets, handles, listeners and the agent's own methods.
const http = require('http');
const EE = require('events');
const { AsyncLocalStorage } = require('async_hooks');

process.noDeprecation = true;

const keep = (l) => l.includes('node:_http_agent') || l.includes('node:events') || l.includes('node:internal/util:');
const where = (l) => l.trim().replace(/^at /, '').replace(/ \(node:/, ' (node:');
const frames = () => new Error().stack.split('\n').slice(1).filter(keep).map(where).join(' | ');
const log = [];
const at = (label) => log.push(`${label}: ${frames()}`);
const flush = (title) => {
  print(title);
  for (const l of log.splice(0)) print('  ' + l);
};
const err = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message.split('\n')[0], '|',
      e.stack.split('\n').slice(1).filter(keep).map(where).join(' | '));
  }
};

err('scheduling', () => new http.Agent({ scheduling: 'x' }));
err('maxTotalSockets', () => new http.Agent({ maxTotalSockets: 0 }));
err('options getter', () => new http.Agent({ get keepAlive() { throw new Error('opt'); } }));

class Sub extends http.Agent {
  constructor(o) {
    super(o);
  }
}
err('subclass scheduling', () => new Sub({ scheduling: 'y' }));
err('call scheduling', () => http.Agent.call(Object.create(http.Agent.prototype), { scheduling: 'z' }));
err('plain call', () => http.Agent({ scheduling: 'w' }));

const a = new http.Agent({ keepAlive: true, maxSockets: 1 });
a.on('newListener', (name) => {
  if (name === 'zz') log.push('newListener zz');
});
a.on('zz', () => {});
flush('listeners');

class Sock extends EE {
  constructor(id, handle) {
    super();
    this.id = id;
    this.writable = true;
    this.destroyed = false;
    this._httpMessage = null;
    this._handle = handle || null;
  }
  destroy() { at(`s${this.id}.destroy`); this.destroyed = true; this.writable = false; }
  setKeepAlive() { at(`s${this.id}.setKeepAlive`); }
  unref() { at(`s${this.id}.unref`); }
  ref() { at(`s${this.id}.ref`); }
  setTimeout() { at(`s${this.id}.setTimeout`); }
}
const handle = {
  asyncReset() { at('handle.asyncReset'); },
  getProviderType() { at('handle.getProviderType'); return 1; },
  getAsyncId() { at('handle.getAsyncId'); return 7; },
};
const req = (id, headers = {}) => ({
  id,
  shouldKeepAlive: true,
  getHeader(n) { at(`r${id}.getHeader`); return headers[n]; },
  onSocket(s, e) { at(`r${id}.onSocket`); if (s) s._httpMessage = this; },
});

let n = 0;
a.createConnection = (options, cb) => {
  at('createConnection');
  return new Sock(++n, handle);
};
const r1 = req(1, { host: 'abc:1' });
a.addRequest(r1, { host: 'h', port: 1 });
flush('addRequest new socket');
const s1 = a.sockets['h:1:'][0];

const r2 = req(2);
a.addRequest(r2, { host: 'h', port: 1 });
const store = new AsyncLocalStorage();
const r3 = req(3);
store.run('ctx', () => a.addRequest(r3, { host: 'h', port: 1 }));
flush('addRequest queued');

s1._httpMessage = { shouldKeepAlive: true };
s1.emit('free');
flush('free hand over');
s1.emit('free');
flush('free hand over async scope');

s1._httpMessage = { shouldKeepAlive: true, res: { headers: { 'keep-alive': 'timeout=5' } } };
s1.emit('free');
flush('free kept');

a.addRequest(req(4), { host: 'h', port: 1 });
flush('reuse free socket');

s1.emit('close');
flush('close');

const b = new http.Agent({ keepAlive: true });
b.createConnection = (options, cb) => {
  at('createConnection');
  const s = new Sock(++n);
  setImmediate(() => cb(null, s));
};
b.addRequest(req(5), { host: 'h', port: 2 });
flush('async create');

const c = new http.Agent({ keepAlive: true });
c.createConnection = (options, cb) => {
  at('createConnection');
  cb(new Error('boom'));
};
c.addRequest(req(6), { host: 'h', port: 3 });
flush('create error');

// overridden methods are called through the property, with node's frames
const d = new http.Agent({ keepAlive: true });
d.createConnection = () => new Sock(++n);
d.getName = function getName(o) { at('getName'); return http.Agent.prototype.getName.call(this, o); };
d.keepSocketAlive = function keepSocketAlive(s) { at('keepSocketAlive'); return http.Agent.prototype.keepSocketAlive.call(this, s); };
d.reuseSocket = function reuseSocket(s, r) { at('reuseSocket'); return http.Agent.prototype.reuseSocket.call(this, s, r); };
d.removeSocket = function removeSocket(s, o) { at('removeSocket'); return http.Agent.prototype.removeSocket.call(this, s, o); };
d.createSocket = function createSocket(r, o, cb) { at('createSocket'); return http.Agent.prototype.createSocket.call(this, r, o, cb); };
d.addRequest(req(7), { host: 'd', port: 1 });
flush('overridden new');
const ds = d.sockets['d:1:'][0];
ds._httpMessage = { shouldKeepAlive: true };
ds.emit('free');
flush('overridden free');
d.addRequest(req(8), { host: 'd', port: 1 });
flush('overridden reuse');
ds._httpMessage = { shouldKeepAlive: true };
ds.emit('free');
flush('overridden free again');
ds.emit('error', new Error('free error'));
flush('free socket error');
ds.emit('close');
flush('overridden close');
d.addRequest(req(9), { host: 'd', port: 2 });
d.maxSockets = 1;
d.addRequest(req(10), { host: 'd', port: 3 });
const [ds2] = d.sockets['d:2:'];
ds2.emit('close');
flush('removeSocket makes a socket for a queued request');
ds2.emit('agentRemove');
d.destroy();
flush('destroy');

err('legacy bad header', () => d.addRequest(req(11, { host: 5 }), { host: 'x', port: 1 }));
err('bad socket free', () => d.emit('free', undefined, {}));

const e = new http.Agent();
e.createConnection = () => new Sock(++n);
e.on('keylog', () => at('keylog listener'));
e.addRequest(req(12), { host: 'k', port: 1 });
e.sockets['k:1:'][0].emit('keylog', 'line');
flush('keylog');
const f = new http.Agent();
f.createConnection = () => new Sock(++n);
f.addRequest(req(13), { host: 'k', port: 2 });
try {
  f.on('keylog', () => {});
} catch (e) {
  print('keylog late', e.name, e.message, '|',
    e.stack.split('\n').slice(1).filter((l) => l.includes('node:_http_agent')).map(where).join(' | '));
}

// errors of bad arguments to the methods, in the method's frame
err('getName null', () => a.getName(null));
err('reuseSocket no request', () => a.reuseSocket(new Sock(99), undefined));
{
  const g = new http.Agent({ keepAlive: true });
  g.createConnection = () => new Sock(++n);
  g.addRequest(req(20), { host: 'g', port: 1 });
  const gs = g.sockets['g:1:'][0];
  gs._httpMessage = { shouldKeepAlive: true };
  gs.emit('free');
  log.splice(0);
  err('free socket error without error', () => gs.emit('error'));
}

// internal/util's once wrapper is oncreate's frame, its receiver the arrow's
const h = new http.Agent();
h.createConnection = (options, cb) => {
  const s = new Sock(++n);
  cb.call(s, null, s);
};
h.addRequest(req(21), { host: 'o', port: 1 });
flush('oncreate with a receiver');
