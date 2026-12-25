// tls.createSecurePair: SecurePair and DuplexSocket's shapes, the pair's defaults, a server pair and a
// client pair whose encrypted sides are piped to each other through a handshake and data both ways,
// and each throw's frames: bad arguments, options' getters, DuplexSocket's methods without their other
// side, and the pair's 'secure' listener.
'use strict';
const tls = require('tls');
const fs = require('fs');
const path = require('path');
const EventEmitter = require('events');
const { Duplex } = require('stream');

process.noDeprecation = true;
const read = (f) => fs.readFileSync(path.join(__dirname, f));
const key = read('server.key');
const cert = read('server.pem');
const ca = read('ca.pem');

// frames are a stack's frames from the first that is not this file's to the next that is, or to the
// module loader's.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    if (l.includes('node:internal/modules/')) break;
    if (l.includes('secure_pair.js')) {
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
  return `${typeof d.value}/${d.writable}/${d.enumerable}/${d.configurable}`;
};

const create = tls.createSecurePair;
print('createSecurePair', create.name, create.length);
const p = tls.createSecurePair();
const SecurePair = p.constructor;
print('SecurePair', SecurePair.name, SecurePair.length, Object.getPrototypeOf(SecurePair) === EventEmitter,
  p instanceof EventEmitter, names(SecurePair.prototype), desc(SecurePair.prototype, 'destroy'),
  SecurePair.prototype.destroy.length, 'prototype' in SecurePair.prototype.destroy);
show('SecurePair()', () => SecurePair());
const DuplexSocket = p.encrypted.constructor;
print('DuplexSocket', DuplexSocket.name, DuplexSocket.length, Object.getPrototypeOf(DuplexSocket) === Duplex,
  names(DuplexSocket.prototype), ['_read', '_write', '_final'].map((k) => `${k}:${DuplexSocket.prototype[k].length}:${desc(DuplexSocket.prototype, k)}`));
show('DuplexSocket()', () => DuplexSocket());
print('pair keys', Object.keys(p), p.server, p.credentials instanceof tls.SecureContext,
  p.cleartext instanceof tls.TLSSocket, p.encrypted instanceof DuplexSocket);
print('encrypted symbols', Object.getOwnPropertySymbols(p.encrypted).map(String).filter((s) => /Callback|Other/.test(s)));
print('defaults', p.cleartext._requestCert, p.cleartext._rejectUnauthorized, p.cleartext._tlsOptions.isServer,
  tls.createSecurePair(undefined, true).cleartext._requestCert,
  tls.createSecurePair(undefined, true, undefined, true, { server: new EventEmitter() }).server instanceof EventEmitter);
const ctx = tls.createSecureContext();
print('own context', tls.createSecurePair(ctx).credentials === ctx);

show('createSecurePair(5)', () => tls.createSecurePair(5));
show('options null', () => tls.createSecurePair(undefined, false, false, false, null));
show('options server getter', () => tls.createSecurePair(undefined, false, false, false, { get server() { throw new Error('server'); } }));
show('options spread getter', () => tls.createSecurePair(undefined, false, false, false, { get x() { throw new Error('spread'); } }));
{
  const common = require('_tls_common');
  const saved = common.createSecureContext;
  common.createSecureContext = () => { throw new Error('createSecureContext'); };
  show('default context', () => tls.createSecurePair());
  common.createSecureContext = saved;
}
const [kCallback, kOtherSide] = Object.getOwnPropertySymbols(p.encrypted).filter((s) => /Callback|Other/.test(String(s)));
show('_write undefined', () => p.encrypted._write(undefined));
show('_write alone', () => new DuplexSocket()._write(Buffer.from('x'), 'buffer', () => {}));
show('_final alone', () => new DuplexSocket()._final(() => {}));
show('_read on undefined', () => DuplexSocket.prototype._read.call(undefined));
show('_write push gone', () => {
  const a = new DuplexSocket();
  const b = new DuplexSocket();
  a[kOtherSide] = b;
  b.push = () => { a[kOtherSide] = null; return true; };
  a._write(Buffer.from('x'), 'buffer', () => {});
});
show('destroy on {}', () => SecurePair.prototype.destroy.call({}));
{
  const q = tls.createSecurePair();
  q.on('secure', () => { throw new Error('secure listener'); });
  show('secure listener', () => q.cleartext.emit('secure'));
  q.destroy();
}
{
  const a = new DuplexSocket();
  const b = new DuplexSocket();
  a[kOtherSide] = b;
  b[kOtherSide] = a;
  const order = [];
  a._write(Buffer.alloc(0), 'buffer', () => order.push('empty write done'));
  a._write(Buffer.from('ab'), 'buffer', () => order.push('write read'));
  order.push(`callback ${typeof b[kCallback]}`);
  b._read();
  order.push(`after read ${b[kCallback]}`);
  process.nextTick(() => print('duplex', order));
}
p.destroy();

async function live() {
  const server = tls.createSecurePair(tls.createSecureContext({ key, cert }), true, false, false);
  const client = tls.createSecurePair(tls.createSecureContext({ ca }), false, false, false, { servername: 'localhost' });
  client.encrypted.pipe(server.encrypted);
  server.encrypted.pipe(client.encrypted);
  // A client TLSSocket over a stream that is no net.Socket starts its handshake when told to, as
  // tls.connect tells it; SecurePair does not.
  client.cleartext._start();
  const secure = (pair) => new Promise((resolve) => pair.on('secure', resolve));
  await Promise.all([secure(server), secure(client)]);
  print('secure', client.cleartext.authorized, client.cleartext.getProtocol(), server.cleartext.encrypted,
    client.cleartext.getPeerCertificate().subject.CN);
  const got = (sock) => new Promise((resolve) => sock.once('data', (d) => resolve(d.toString())));
  client.cleartext.write('ping');
  print('server got', await got(server.cleartext));
  server.cleartext.write('pong');
  print('client got', await got(client.cleartext));
  const closed = (s) => new Promise((resolve) => s.on('close', resolve));
  const all = Promise.all([closed(client.cleartext), closed(client.encrypted)]);
  client.destroy();
  await all;
  print('destroyed', client.cleartext.destroyed, client.encrypted.destroyed);
  server.destroy();
}
live();
