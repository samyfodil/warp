'use strict';
// internal/net: its exports' shapes; isIP, isIPv4 and isIPv6 (net's too) of addresses and of values
// they convert, and the frames of a conversion that throws; isLoopback; makeSyncWrite's writer and
// its frames; with RegExp.prototype.exec or global replaced, the regexps they get (node's own) from
// isIP and a resolver's setServers; and a regexp the replaced exec recompiled. Under node it runs
// with --expose-internals; warp's test hands the module over.
const fs = require('fs');
const path = require('path');
const net = require('net');
const dns = require('dns');
const inet = globalThis.InternalNet ?? require('internal/net');

const frames = (stack) => stack.split('\n').slice(1)
  .filter((l) => l.includes('node:internal/net') || l.includes('node:internal/dns') || l.includes('(<anonymous>)'))
  .map((l) => l.trim()).slice(0, 4).join(' | ');
const t = (label, f) => {
  try {
    print(label, 'ok', JSON.stringify(f()));
  } catch (e) {
    print(label, e.name, e.code, e.message, '|', frames(e.stack));
  }
};
const desc = (o) => Reflect.ownKeys(o).map((k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const v = d.value;
  const s = typeof v === 'function' ? `${v.name}/${v.length}` : typeof v === 'symbol' ? v.toString() : typeof v;
  return `${String(k)}:${s}:${d.enumerable ? 'e' : ''}${d.writable ? 'w' : ''}${d.configurable ? 'c' : ''}`;
}).join(' ');

print('exports', desc(inet));
print('net', net.isIP === inet.isIP, net.isIPv4 === inet.isIPv4, net.isIPv6 === inet.isIPv6);
for (const f of [inet.isIP, inet.isIPv4, inet.isIPv6, inet.makeSyncWrite, inet.isLoopback]) {
  print('fn', f.name, Reflect.ownKeys(f).join(','), desc(f.prototype), Object.getPrototypeOf(f) === Function.prototype);
}

const addrs = ['1.2.3.4', '0.0.0.0', '255.255.255.255', '256.1.1.1', '01.2.3.4', '1.2.3', '1.2.3.4.', ' 1.2.3.4',
  '1.2.3.4\n', '1.2.3.04', '::', '::1', '1::', ':::', '1:::2', '1::2::3', 'fe80::1%eth0', 'fe80::1%', 'fe80::1%a%b',
  '::1%a-b.c:d', '::1%a_b', '::ffff:1.2.3.4', '::1.2.3.4', '1:2:3:4:5:6:7:8', '1:2:3:4:5:6:7:8:9', '1:2:3:4:5:6:7::',
  '1:2:3:4:5:6::7', '1:2:3:4:5:6::', '1:2:3:4:5:6:1.2.3.4', '1:2:3:4:5::1.2.3.4', '1:2:3:4:5:6::1.2.3.4',
  '1:2:3:4:5:6:7:1.2.3.4', '::a:b:c:d:e:1.2.3.4', '::a:b:c:d:e:f:1.2.3.4', '12345::', 'g::1', 'ABCD::ef', '[::1]',
  '::1\n', '', 'localhost', '１.2.3.4', '١.2.3.4', '1.2.3.4%x', ':1:2:3:4:5:6:7', '1:2:3:4:5:6:7:',
  '1::1.2.3.4', '1.2.3.4::', '0000:0000::', '00000::'];
print('ip', addrs.map((a) => `${JSON.stringify(a)}=${inet.isIP(a)}${+inet.isIPv4(a)}${+inet.isIPv6(a)}`).join(' '));

print('loopback', ['localhost', 'LocalHost', '127.0.0.1', '127.', '[::1]:80', '[0:0:0:0:0:0:0:1]', '::1',
  'example.com', ''].map((h) => inet.isLoopback(h)).join(' '));
t('loopback number', () => inet.isLoopback(5));
t('loopback undefined', () => inet.isLoopback());
t('loopback object', () => inet.isLoopback({ toLowerCase: () => ({ startsWith: (p) => (p === '[::1]' ? 'yes' : 0) }) }));
t('loopback last', () => inet.isLoopback({ toLowerCase: () => ({ startsWith: (p) => (p === '127.' ? 0 : '') }) }));

const file = path.join(TMP, 'sync.txt');
const fd = fs.openSync(file, 'w');
const write = inet.makeSyncWrite(fd);
print('writer', JSON.stringify(write.name), write.length, Reflect.ownKeys(write).join(','), desc(write.prototype),
  write !== inet.makeSyncWrite(fd));
const stream = { _handle: { bytesWritten: 0 }, _write: write };
stream._write('héllo', 'utf8', (...a) => print('cb', a.length, a[0]));
stream._write(Buffer.from(' world'), 'buffer', (...a) => print('cb', a.length));
stream._write('6869', 'hex', () => {});
print('written', stream._handle.bytesWritten, JSON.stringify(fs.readFileSync(file, 'utf8')));
t('no handle', () => ({ w: write }).w('x', 'buffer', () => {}));
t('call', () => write.call({}, 'x', 'buffer', () => {}));
t('bad encoding', () => stream._write('x', 'nope', () => {}));
t('cb throws', () => stream._write('', 'utf8', () => { throw new RangeError('in cb'); }));
fs.closeSync(fd);
const closed = { _handle: { bytesWritten: 0 }, _write: inet.makeSyncWrite(fd) };
closed._write('x', 'utf8', (e) => print('closed', e.name, e.code, typeof e.errno, e.syscall, e.message,
  closed._handle.bytesWritten));

for (const v of [undefined, null, 1234, 1.5, true, 0x01020304, 1n, [1, 2, 3, 4], ['::1'], Object('1.2.3.4'),
  { toString: () => '::1' }]) {
  print('convert', String(v), inet.isIP(v), inet.isIPv4(v), inet.isIPv6(v), net.isIP(v));
}
t('symbol', () => inet.isIP(Symbol('s')));
t('symbol v6', () => net.isIPv6(Symbol('s')));
t('throwing', () => inet.isIP({ toString() { throw new RangeError('no'); } }));
t('throwing v6', () => inet.isIP({ n: 0, toString() { if (this.n++) throw new RangeError('second'); return 'x'; } }));
print('after', inet.isIP('1.2.3.4'), inet.isIP('::1'), inet.isIP('x'));

const exec = RegExp.prototype.exec;
const seen = [];
const sources = new Map();
const tag = (re) => {
  if (!sources.has(re.source)) sources.set(re.source, `r${sources.size}`);
  return sources.get(re.source);
};
const resolver = new dns.Resolver();
resolver.setServers(['9.9.9.9']);
RegExp.prototype.exec = function(s) {
  seen.push(`${tag(this)}:${this.flags}:${s}`);
  return exec.call(this, s);
};
print('patched', inet.isIP('1.2.3.4'), inet.isIP('::1'), inet.isIP('x'), net.isIPv6('::1'), inet.isIPv4('1.2.3.4'));
print('seen', seen.splice(0).join(' '));
resolver.setServers(['[::1]:5353', '1.2.3.4:53', '5.6.7.8', '[fe80::1]', '[::2]:0']);
print('seen', seen.splice(0).join(' '));
print('servers', resolver.getServers().join(' '));
print('seen', seen.splice(0).join(' '));
RegExp.prototype.exec = function() { return null; };
print('null exec', inet.isIP('1.2.3.4'), inet.isIP('::1'));
t('null exec servers', () => resolver.setServers(['1.2.3.4']));
RegExp.prototype.exec = function() { throw new TypeError('exec'); };
t('throwing exec', () => inet.isIP('1.2.3.4'));
t('throwing exec servers', () => resolver.setServers(['1.2.3.4']));
RegExp.prototype.exec = exec;
const global = Object.getOwnPropertyDescriptor(RegExp.prototype, 'global');
Object.defineProperty(RegExp.prototype, 'global', {
  get() {
    seen.push(`global:${tag(this)}`);
    return global.get.call(this);
  },
  configurable: true,
});
resolver.setServers(['[::1]:5353', '1.2.3.4']);
print('global', seen.splice(0).join(' '), resolver.getServers().join(' '));
Object.defineProperty(RegExp.prototype, 'global', global);
print('restored', inet.isIP('1.2.3.4'), inet.isIP('::1'), inet.isIP('[::1]'));
print('sources', [...sources].map(([s, k]) => `${k}=${s}`).join(' '));

RegExp.prototype.exec = function(s) {
  if (sources.get(this.source) === 'r0') this.compile('^1');
  return exec.call(this, s);
};
print('compiled', inet.isIP('1.2.3.4'));
RegExp.prototype.exec = exec;
print('recompiled', inet.isIP('1abc'), inet.isIPv4('2.3.4.5'), inet.isIP('::1'), net.isIPv4('1'));
