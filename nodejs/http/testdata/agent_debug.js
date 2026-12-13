// Run with NODE_DEBUG=http: an agent's debug lines through its pool's life, driven with stand-in
// requests and sockets. The lines are caught on process.stderr.write, without the pid.
const http = require('http');
const EE = require('events');

let lines = [];
process.stderr.write = (s) => {
  lines.push(String(s).trimEnd().replace(/^HTTP \d+: /, ''));
  return true;
};
const flush = (label) => {
  print(label, '|', lines.join(' / '));
  lines = [];
};

let socketId = 0;
class Sock extends EE {
  constructor() {
    super();
    this.id = ++socketId;
    this.writable = true;
    this.destroyed = false;
    this._httpMessage = null;
    this._handle = null;
  }
  destroy() { this.destroyed = true; this.writable = false; }
  setKeepAlive() {}
  unref() {}
  ref() {}
  setTimeout() {}
}
const req = () => ({
  shouldKeepAlive: true,
  getHeader() {},
  onSocket(s) { if (s) s._httpMessage = this; },
});

const a = new http.Agent({ keepAlive: true, maxSockets: 1 });
a.createConnection = () => new Sock();
a.addRequest(req(), { host: 'h', port: 1 });
flush('new socket');
const s1 = a.sockets['h:1:'][0];
a.addRequest(req(), { host: 'h', port: 1 });
flush('queued');
s1._httpMessage = { shouldKeepAlive: true };
s1.emit('free');
flush('hand over');
s1._httpMessage = { shouldKeepAlive: true };
s1.emit('free');
flush('kept');
a.addRequest(req(), { host: 'h', port: 1 });
flush('reused');
a.addRequest(req(), { host: 'h', port: 1 });
s1.emit('close');
flush('closed with a request waiting');
const s2 = a.sockets['h:1:'][0];
s2._httpMessage = { shouldKeepAlive: true };
s2.emit('free');
flush('kept again');
s2.emit('timeout');
flush('free timeout');
const e = new Error('gone');
e.stack = 'STACK';
s2.emit('error', e);
flush('free socket error');

const c = new http.Agent({ maxTotalSockets: 1 });
c.createConnection = () => new Sock();
c.addRequest(req(), { host: 'x', port: 1 });
c.addRequest(req(), { host: 'y', port: 2 });
flush('total reached');
c.sockets['x:1:'][0].emit('close');
flush('closed with another origin waiting');

const b = new http.Agent();
b.createConnection = () => new Sock();
b.addRequest(req(), { host: 'r', port: 3 });
b.sockets['r:3:'][0].emit('agentRemove');
flush('agentRemove');
