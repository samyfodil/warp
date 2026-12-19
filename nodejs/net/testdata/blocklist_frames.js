'use strict';
// net.SocketAddress and net.BlockList as classes: their shapes, the order a SocketAddress reads its
// options in, what a getter or method does on another receiver, inspect at each depth, a replaced
// URL.parse, and the errors both throw with the frames of internal/socketaddress and
// internal/blocklist.
const { BlockList, SocketAddress } = require('net');
const { inspect } = require('util');

const frames = (stack) => stack.split('\n').slice(1)
  .filter((l) => l.includes('node:internal/socketaddress') || l.includes('node:internal/blocklist'))
  .map((l) => l.trim()).join(' | ');
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message, '|', frames(e.stack));
  }
};
const shape = (C) => [C.name, C.length, Object.getOwnPropertyNames(C).join(','),
  ...Reflect.ownKeys(C.prototype).map((k) => {
    const d = Object.getOwnPropertyDescriptor(C.prototype, k);
    const f = d.value ?? d.get;
    return `${String(k)}:${typeof f === 'function' ? `${f.name}/${f.length}` : f}:${d.enumerable}:${d.writable}`;
  })].join(' ');
print(shape(SocketAddress));
print(shape(BlockList));
for (const f of [SocketAddress.isSocketAddress, SocketAddress.parse, BlockList.isBlockList]) {
  print(f.name, f.length, typeof f.prototype);
}
t('call', () => SocketAddress());
t('call bl', () => BlockList());

const seen = [];
const spy = (o) => new Proxy(o, {
  get(target, k, r) {
    seen.push(String(k));
    return Reflect.get(target, k, r);
  },
});
for (const o of [{ family: 'ipv6', address: '::1', port: 1, flowlabel: 2 }, {}, { family: 'x' }, { family: 'IPV4', port: 'x' }]) {
  seen.length = 0;
  t(`reads ${JSON.stringify(o)}`, () => new SocketAddress(spy(o)).address);
  print(seen.join(','));
}
t('family object', () => new SocketAddress({ family: { toLowerCase() { return 'ipv6'; } } }).family);
t('family lower throws', () => new SocketAddress({ family: { toLowerCase() { throw new Error('lower'); } } }));
t('family lower 1', () => new SocketAddress({ family: { toLowerCase: 1 } }));
t('family null', () => new SocketAddress({ family: null }));
t('options null', () => new SocketAddress(null));
t('options fn', () => new SocketAddress(() => {}));
t('options array', () => new SocketAddress([]));
t('address num', () => new SocketAddress({ address: 1 }));
t('port str', () => new SocketAddress({ port: '80' }).port);
t('port float', () => new SocketAddress({ port: 1.5 }));
t('flowlabel big', () => new SocketAddress({ flowlabel: 2 ** 32 }));
t('flowlabel str', () => new SocketAddress({ flowlabel: '1' }));
t('bad address', () => new SocketAddress({ address: 'nope' }));
t('bad address6', () => new SocketAddress({ family: 'ipv6', address: 'nope' }));

const get = (C, k) => Object.getOwnPropertyDescriptor(C.prototype, k).get;
for (const k of ['address', 'port', 'family', 'flowlabel']) {
  t(`${k} of {}`, () => get(SocketAddress, k).call({}));
}
t('rules of {}', () => get(BlockList, 'rules').call({}));
t('toJSON of {}', () => SocketAddress.prototype.toJSON.call({}));
t('parse 1', () => SocketAddress.parse(1));
t('parse', () => JSON.stringify(SocketAddress.parse('[::1]:5')));

const sa = new SocketAddress({ address: '1.2.3.4', port: 5 });
print(inspect(sa, { depth: 0 }), inspect({ a: { b: sa } }, { depth: 1 }), inspect([sa], { depth: null }));
print(inspect({ a: { b: sa } }, { depth: 0 }));
const bl = new BlockList();
bl.addAddress('1.2.3.4');
print(inspect(bl, { depth: 0 }), inspect({ a: bl }, { depth: 0 }), inspect(bl, { depth: null }));

const parse = URL.parse;
URL.parse = () => ({ hostname: '[::2]', port: '7' });
t('parse replaced', () => JSON.stringify(SocketAddress.parse('x')));
URL.parse = () => ({ hostname: 'nope', port: '7' });
t('parse replaced bad', () => SocketAddress.parse('x'));
URL.parse = () => {
  throw new Error('boom');
};
t('parse throwing', () => SocketAddress.parse('1.2.3.4:5'));
URL.parse = parse;

t('addAddress 1', () => bl.addAddress(1));
t('addAddress family 4', () => bl.addAddress('1.2.3.4', 4));
t('addAddress bad', () => bl.addAddress('nope'));
t('addRange start', () => bl.addRange(1, '1.1.1.1'));
t('addRange end', () => bl.addRange('1.1.1.1', 1));
t('addRange family', () => bl.addRange('1.1.1.1', '1.1.1.2', 6));
t('addRange reversed', () => bl.addRange('1.1.1.2', '1.1.1.1'));
t('addSubnet str', () => bl.addSubnet('1.0.0.0', '8'));
t('addSubnet6', () => bl.addSubnet('::', 200, 'ipv6'));
t('addSubnet bad', () => bl.addSubnet('nope', 8));
t('check 1', () => bl.check(1));
t('check family 1', () => bl.check('1.1.1.1', 1));
t('check bad', () => bl.check('nope'));
t('check {}', () => BlockList.prototype.check.call({}, '1.1.1.1'));
t('addAddress {}', () => BlockList.prototype.addAddress.call({}, '1.1.1.1'));
t('addSubnet {}', () => BlockList.prototype.addSubnet.call({}, '1.1.1.0', 24));
const sub = new SocketAddress({ address: '10.0.0.0' });
Object.defineProperty(sub, 'family', { get: () => 'ipv6' });
t('subnet family', () => {
  bl.addSubnet(sub, 20);
  return bl.rules[0];
});
const odd = new SocketAddress({ address: '10.0.0.0' });
Object.defineProperty(odd, 'family', { get: () => 'other' });
t('subnet other family', () => {
  bl.addSubnet(odd, 8);
  return bl.rules[0];
});
const tricky = new Proxy({}, { get: (target, k) => String(k) });
t('isSocketAddress proxy', () => SocketAddress.isSocketAddress(tricky));
t('isBlockList proxy', () => BlockList.isBlockList(tricky));

// What a fast path must give way to: a patched handle detail, isSocketAddress or handle check, a
// detail property made an accessor or deleted, a subclass; and the symbols an instance owns.
const syms = (o) => Object.getOwnPropertySymbols(o);
const sa2 = new SocketAddress({ address: '10.0.0.5', port: 9 });
print('symbols', syms(sa2).map(String).join(','), syms(new BlockList()).map(String).join(','));
const hproto = Object.getPrototypeOf(sa2[syms(sa2)[0]]);
const origDetail = hproto.detail;
hproto.detail = function(o) {
  const d = origDetail.call(this, o);
  d.extra = 'patched';
  return d;
};
t('patched detail', () => JSON.stringify(new SocketAddress({ address: '10.0.0.6' })[syms(sa2)[1]]));
hproto.detail = origDetail;
const detail = sa2[syms(sa2)[1]];
Object.defineProperty(detail, 'port', { get: () => 42 });
print('accessor port', sa2.port, sa2.address);
delete detail.address;
print('deleted address', sa2.address);
Object.defineProperty(detail, 'family', { get() { throw new Error('fam'); } });
t('throwing family', () => sa2.family);
class Sub extends SocketAddress {}
const sub2 = new Sub({ address: '10.9.9.9' });
const bl2 = new BlockList();
bl2.addSubnet('10.0.0.0', 8);
print('sub', sub2 instanceof SocketAddress, sub2.address, bl2.check(sub2), bl2.check(sa), bl2.check('10.1.1.1'));
const isSA = SocketAddress.isSocketAddress;
SocketAddress.isSocketAddress = () => false;
t('patched isSocketAddress', () => bl2.check(sub2));
SocketAddress.isSocketAddress = isSA;
const lproto = Object.getPrototypeOf(bl2[syms(bl2)[0]]);
const origCheck = lproto.check;
lproto.check = () => 'yes';
t('patched check', () => bl2.check(new SocketAddress({ address: '1.1.1.1' })));
lproto.check = origCheck;
t('check after restore', () => bl2.check(new SocketAddress({ address: '1.1.1.1' })));
t('isSocketAddress fake', () => SocketAddress.isSocketAddress({ [syms(sa2)[0]]: {} }));
t('isBlockList fake', () => BlockList.isBlockList({ [syms(bl2)[0]]: 0 }));
t('family dotted I', () => new SocketAddress({ family: String.fromCharCode(0x130) + 'pv4' }));
t('family upper', () => new SocketAddress({ family: 'IPV6' }).address);
const lower = String.prototype.toLowerCase;
String.prototype.toLowerCase = function() {
  return 'ipv6';
};
t('patched toLowerCase', () => new SocketAddress({ family: 'x', address: '::1' }).family);
String.prototype.toLowerCase = lower;
t('options accessor', () => new SocketAddress({ get address() { return '10.1.1.1'; }, port: 3 }).address);
t('options inherited', () => new SocketAddress({ __proto__: { address: '10.2.2.2', port: 4 } }).port);
t('check throwing proxy', () => bl2.check(new Proxy({}, {
  get() {
    throw new Error('trap');
  },
})));
t('isBlockList throwing proxy', () => BlockList.isBlockList(new Proxy({}, {
  get() {
    throw new Error('trap');
  },
})));
