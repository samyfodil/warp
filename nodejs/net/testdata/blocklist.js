// net.SocketAddress and net.BlockList: addresses as node parses and prints them, the rules' matching
// across IPv4 and IPv6, their descriptions, inspect, clones (which share a BlockList's rules), and a
// connect a BlockList refuses.
const net = require('net');
const { inspect, format } = require('util');
const { BlockList, SocketAddress } = net;
const log = (...a) => print(format(...a));
const t = (n, f) => {
  try {
    log(n, f());
  } catch (e) {
    log(n, 'throws', e.name, e.code, e.message);
  }
};

const show = (a) => `${a.family} ${a.address} ${a.port} ${a.flowlabel}`;
for (const o of [undefined, {}, { family: 'ipv6' }, { family: 'IPv6', address: '::1.2.3.4', port: 80, flowlabel: 5 },
  { family: 'ipv6', address: '::ffff:1.2.3.4' }, { family: 'ipv6', address: '1::' }, { family: 'ipv6', address: '0:0:0:0:0:0:0:1' },
  { family: 'ipv6', address: 'ABCD:0:0:1:0:0:0:2' }, { family: 'ipv6', address: '1:0:0:2:0:0:0:3' }, { family: 'ipv6', address: '1:0:2:0:3:0:4:0' },
  { family: 'ipv6', address: '::0.0.0.1' }, { family: 'ipv6', address: '::2' }, { family: 'ipv6', address: '::ffff:0:1.2.3.4' },
  { family: 'ipv6', address: 'fe80::1%lo', port: 1 }, { family: 'ipv6', address: 'fe80::1%' }, { address: '1.2.3.4\0junk' },
  { address: '10.0.0.1', port: 65535, flowlabel: 9 }, { family: 'ipv6', address: '1:2:3:4:5:6:1.2.3.4' }]) {
  t(JSON.stringify(o), () => show(new SocketAddress(o)));
}
for (const o of [{ address: '01.2.3.4' }, { address: '1.2.3' }, { address: '::1' }, { family: 'ipv6', address: '1.2.3.4' },
  { family: 'ipv6', address: '1::2::3' }, { family: 'ipv6', address: '12345::' }, { address: '1.2.3.4%x' }, { family: 'ipv7' },
  { address: 1 }, { port: 65536 }, { port: -1 }, { flowlabel: -1 }, { flowlabel: 1.5 }, null, 'x']) {
  t(JSON.stringify(o), () => show(new SocketAddress(o)));
}
const sa = new SocketAddress({ family: 'ipv6', address: '::1', port: 8, flowlabel: 3 });
log(sa, inspect(sa, { depth: -1 }), JSON.stringify(sa), sa.toJSON());
log(SocketAddress.isSocketAddress(sa), SocketAddress.isSocketAddress({}), SocketAddress.isSocketAddress(null));
for (const s of ['1.2.3.4:80', '[::1]:443', '1.2.3.4', '[fe80::1]', 'x:1', '1.2.3.4:99999', '']) {
  log('parse', JSON.stringify(s), SocketAddress.parse(s));
}
const sc = structuredClone(sa);
log('clone', sc, sc instanceof SocketAddress, sc.flowlabel, Object.getPrototypeOf(sc) === SocketAddress.prototype);

const bl = new BlockList();
log(bl, BlockList.isBlockList(bl), BlockList.isBlockList({}), bl.rules);
bl.addAddress('1.2.3.4');
bl.addAddress('::ffff:5.6.7.8', 'ipv6');
bl.addAddress(new SocketAddress({ family: 'ipv6', address: '2001:db8::1' }));
bl.addRange('10.0.0.1', '10.0.0.10');
bl.addRange('::ffff:20.0.0.1', '::ffff:20.0.0.9', 'ipv6');
bl.addRange(new SocketAddress({ address: '30.0.0.1' }), new SocketAddress({ family: 'ipv6', address: '::ffff:30.0.0.5' }));
bl.addSubnet('192.168.0.0', 16);
bl.addSubnet('8000::', 1, 'ipv6');
bl.addSubnet('2001:db8:aa00::', 40, 'ipv6');
bl.addSubnet('::ffff:172.16.0.0', 108, 'ipv6');
bl.addSubnet('100.64.0.0', 10);
log(bl.rules);
log(bl);
for (const [a, f] of [['1.2.3.4'], ['::ffff:1.2.3.4', 'ipv6'], ['1.2.3.5'], ['5.6.7.8'], ['::ffff:5.6.7.8', 'ipv6'],
  ['2001:db8::1', 'ipv6'], ['2001:db8::2', 'ipv6'], ['10.0.0.1'], ['10.0.0.10'], ['10.0.0.11'], ['10.0.0.0'],
  ['::ffff:10.0.0.5', 'ipv6'], ['20.0.0.5'], ['20.0.0.10'], ['30.0.0.3'], ['30.0.0.6'], ['::ffff:30.0.0.2', 'ipv6'],
  ['192.168.255.255'], ['192.169.0.0'], ['::ffff:192.168.1.1', 'ipv6'], ['8000::1', 'ipv6'], ['ffff::', 'ipv6'],
  ['7fff::', 'ipv6'], ['2001:db8:aaff::', 'ipv6'], ['2001:db8:ab00::', 'ipv6'], ['172.16.1.1'], ['172.31.255.255'],
  ['172.32.0.0'], ['100.127.0.1'], ['100.128.0.1'], ['::ffff:100.100.0.1', 'ipv6'], ['nope'], ['1.2.3.4', 'ipv6'], ['::1', 'IPV6']]) {
  log('check', a, f, bl.check(a, f));
}
log('check address', bl.check(new SocketAddress({ family: 'ipv6', address: '::ffff:10.0.0.2' })), bl.check(sa));

const z = new BlockList();
z.addSubnet('0.0.0.0', 0);
z.addSubnet('::', 0, 'ipv6');
log(z.check('255.255.255.255'), z.check('::', 'ipv6'), z.rules);
const w = new BlockList();
w.addSubnet('1.2.3.4', 32);
w.addSubnet('::1', 128, 'ipv6');
w.addSubnet('::ffff:9.9.9.9', 128, 'ipv6');
w.addSubnet('9.9.9.0', 31);
log(w.check('1.2.3.4'), w.check('1.2.3.5'), w.check('::1', 'ipv6'), w.check('9.9.9.9'), w.check('::ffff:9.9.9.8', 'ipv6'), w.check('9.9.9.10'));
const u = new BlockList();
u.addRange('::1', '::5', 'ipv6');
u.addSubnet('7.7.7.0', 24);
log(u.check('0.0.0.3'), u.check('::3', 'ipv6'), u.check('::ffff:7.7.7.7', 'ipv6'), u.check('7.7.7.7'));

t('reversed', () => bl.addRange('10.0.0.10', '10.0.0.1'));
t('reversed6', () => bl.addRange('::2', '::1', 'ipv6'));
t('mixed', () => { const m = new BlockList(); m.addRange('9.9.9.9', '::1', 'ipv6'); return m.rules; });
t('mixedv6', () => { const m = new BlockList(); m.addRange(new SocketAddress({ address: '9.9.9.9' }), new SocketAddress({ family: 'ipv6', address: '::1' })); return m.rules; });
t('prefix33', () => bl.addSubnet('1.0.0.0', 33));
t('prefix129', () => bl.addSubnet('::', 129, 'ipv6'));
t('prefix-1', () => bl.addSubnet('1.0.0.0', -1));
t('prefix1.5', () => bl.addSubnet('1.0.0.0', 1.5));
t('badaddr', () => bl.addAddress('x'));
t('badtype', () => bl.addAddress(1));
t('badfamily', () => bl.addAddress('1.2.3.4', 'ipv5'));
t('checktype', () => bl.check(1));
t('badrange', () => bl.addRange('1.1.1.1', 'nope'));

const c = structuredClone(bl);
log('clone', c instanceof BlockList, BlockList.isBlockList(c), c.rules.length === bl.rules.length);
bl.addAddress('42.42.42.42');
log('shared', c.check('42.42.42.42'), c.rules[0]);
c.addAddress('43.43.43.43');
log('shared back', bl.check('43.43.43.43'));

const { port1, port2 } = new MessageChannel();
port2.once('message', (m) => {
  log('port', m.list instanceof BlockList, m.list.check('42.42.42.42'), m.addr.address, m.addr instanceof SocketAddress);
  port2.close();
  const block = new BlockList();
  block.addAddress('127.0.0.1');
  const server = net.createServer((s) => s.end());
  server.listen(0, '127.0.0.1', () => {
    const { port } = server.address();
    const sock = net.connect({ port, host: '127.0.0.1', blockList: block });
    sock.on('error', (e) => {
      log('connect', e.name, e.code, e.message);
      server.close();
    });
    sock.on('connect', () => log('connected'));
  });
  t('badopt', () => net.connect({ port: 1, blockList: {} }));
});
port1.postMessage({ list: bl, addr: sa });
