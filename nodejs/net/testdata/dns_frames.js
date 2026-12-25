'use strict';
// dns and dns/promises: the modules' shapes, the errors their validation throws and the frames
// they are thrown in, lookups of numeric addresses and of localhost, lookupService, a resolver
// whose server never answers (timeout, cancel) and the frames its callbacks and rejections show,
// setServers and getServers' formats, the default result order, DEP0118 and the 'dns' perf entries.
const util = require('util');
const dgram = require('dgram');
const dns = require('dns');
const { PerformanceObserver } = require('perf_hooks');

const internal = (stack) => stack.split('\n').slice(1)
  .filter((l) => !l.includes(__filename) && (l.includes('node:dns') || l.includes('node:internal/dns')))
  .map((l) => l.trim()).slice(0, 5).join(' | ');
const desc = (o) => Reflect.ownKeys(o).map((k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  const v = 'value' in d ? d.value : d.get;
  const fn = typeof v === 'function' ? `${v.name}/${v.length}` : typeof v === 'object' ? JSON.stringify(v) : typeof v;
  return `${String(k)}:${fn}:${d.enumerable ? 'e' : ''}${d.writable ? 'w' : ''}${d.configurable ? 'c' : ''}`;
}).join(' ');
const t = (label, f) => {
  try {
    const v = f();
    print(label, 'ok', v && typeof v.then === 'function' ? 'promise' : util.inspect(v));
  } catch (e) {
    print(label, e.name, e.code, e.message, '|', internal(e.stack));
  }
};
const cb = () => {};

print('dns', desc(dns));
print('Resolver', desc(dns.Resolver), '|', desc(dns.Resolver.prototype));
const Base = Object.getPrototypeOf(dns.Resolver);
print('ResolverBase', Base.name, desc(Base), '|', desc(Base.prototype));
print('lookup symbols', desc(dns.lookup).split(' ').filter((s) => s.startsWith('Symbol')).join(' '),
  desc(dns.lookupService).split(' ').filter((s) => s.startsWith('Symbol')).join(' '));
print('inspect', util.inspect(new dns.Resolver()), util.inspect(dns.resolve4));
print('order', dns.getDefaultResultOrder());

t('lookup number', () => dns.lookup(1, cb));
t('lookup no callback', () => dns.lookup('x'));
t('lookup string options', () => dns.lookup('x', 'y', cb));
t('lookup string options 2', () => dns.lookup('x', 'y'));
t('lookup family 5', () => dns.lookup('x', 5, cb));
t('lookup family object', () => dns.lookup('x', { family: 'IPv7' }, cb));
t('lookup hints', () => dns.lookup('x', { hints: 'a' }, cb));
t('lookup bad hints', () => dns.lookup('x', { hints: 1 << 20 }, cb));
t('lookup all', () => dns.lookup('x', { all: 1 }, cb));
t('lookup verbatim', () => dns.lookup('x', { verbatim: 1 }, cb));
t('lookup order', () => dns.lookup('x', { order: 'any' }, cb));
t('lookup getter', () => dns.lookup('x', { get hints() { throw new Error('hints getter'); } }, cb));
t('lookupService args', () => dns.lookupService('127.0.0.1', 22));
t('lookupService address', () => dns.lookupService('host', 22, cb));
t('lookupService port', () => dns.lookupService('127.0.0.1', 70000, cb));
t('lookupService callback', () => dns.lookupService('127.0.0.1', 22, 1));
t('resolve rrtype', () => dns.resolve('x', 1, cb));
t('resolve unknown', () => dns.resolve('x', 'BOGUS', cb));
t('resolve4 name', () => dns.resolve4(1, cb));
t('resolve4 callback', () => dns.resolve4('x'));
t('Resolver timeout', () => new dns.Resolver({ timeout: 'x' }));
t('Resolver tries', () => new dns.Resolver({ tries: 0 }));
t('Resolver call', () => dns.Resolver());
t('setServers array', () => dns.setServers('1.2.3.4'));
t('setServers element', () => dns.setServers(['1.2.3.4', 5]));
t('setServers address', () => dns.setServers(['1.2.3.4', 'nope']));
t('setLocalAddress', () => new dns.Resolver().setLocalAddress(1));
t('setLocalAddress v6', () => new dns.Resolver().setLocalAddress('0.0.0.0', 1));
t('setDefaultResultOrder', () => dns.setDefaultResultOrder('any'));
t('promises lookup', () => dns.promises.lookup(1));
t('promises lookup options', () => dns.promises.lookup('x', 'y'));
t('promises lookupService', () => dns.promises.lookupService('127.0.0.1'));
t('promises resolve', () => dns.promises.resolve('x', 1));
t('promises resolve unknown', () => dns.promises.resolve('x', 'BOGUS'));
t('promises resolve4', () => dns.promises.resolve4(1));

const r = new dns.Resolver();
const servers = r.getServers();
r.setServers(['1.2.3.4', '[::1]:5353', '5.6.7.8:53', '[fe80::1]', '9.9.9.9:1000', '::2']);
print('servers', r.getServers().join(' '));
r.setServers(servers);

let step = 0;
const steps = [];
const next = () => { const f = steps[step++]; if (f) f(); };

steps.push(() => {
  const order = [];
  dns.lookup('127.0.0.1', (err, a, f) => { order.push(`v4 ${err} ${a} ${f}`); });
  dns.lookup('::1', { all: true }, (err, a) => { order.push(`all ${err} ${JSON.stringify(a)}`); });
  dns.lookup('::1', 4, (err, a, f) => { order.push(`v6 as 4 ${err} ${a} ${f}`); });
  const req = dns.lookup('127.0.0.1', cb);
  print('numeric return', util.inspect(req), 'sync', order.length);
  process.once('warning', (w) => print('warning', w.code, w.message, internal(w.stack)));
  dns.lookup('', { all: true }, (err, a) => order.push(`empty all ${err} ${JSON.stringify(a)}`));
  dns.lookup('', 6, (err, a, f) => order.push(`empty ${err} ${a} ${f}`));
  setImmediate(() => { print('numeric', order.join(' ; ')); next(); });
});

steps.push(() => {
  const obs = new PerformanceObserver((list) => {
    for (const e of list.getEntries()) {
      print('perf', e.entryType, e.name, Object.keys(e.detail).join(','));
    }
  });
  obs.observe({ entryTypes: ['dns'] });
  const req = dns.lookup('localhost', { all: true }, function(err, addresses) {
    print('localhost', err, Array.isArray(addresses), typeof addresses[0].address, internal(new Error().stack));
    print('localhost this', this === undefined, req.constructor.name, Object.keys(req).join(','));
    dns.lookupService('127.0.0.1', 22, function(err, hostname, service) {
      print('lookupService', err, typeof hostname, typeof service, internal(new Error().stack));
      setImmediate(() => { obs.disconnect(); next(); });
    });
  });
});

steps.push(() => {
  const sock = dgram.createSocket('udp4');
  sock.bind(0, '127.0.0.1', () => {
    const port = sock.address().port;
    const silent = new dns.Resolver({ timeout: 50, tries: 1 });
    silent.setServers([`127.0.0.1:${port}`]);
    print('silent servers', silent.getServers().length);
    const req = silent.resolve4('example.test', { ttl: true }, (err, res) => {
      print('timeout', err.code, err.syscall, err.hostname, err.message, res, internal(err.stack));
      print('timeout cb', internal(new Error().stack));
      silent.resolveTxt('a.test', (err) => {
        print('cancel', err.code, err.message, internal(err.stack));
        const p = new dns.promises.Resolver({ timeout: 50, tries: 1 });
        p.setServers([`127.0.0.1:${port}`]);
        p.resolveMx('example.test').catch((err) => {
          print('promise timeout', err.code, err.syscall, internal(err.stack));
          print('promise timeout reaction', internal(new Error().stack));
          sock.close();
          next();
        });
      });
      silent.cancel();
    });
    print('query req', req.constructor.name, Object.keys(req).join(','), req.bindingName, req.ttl);
  });
});

steps.push(() => {
  const old4 = dns.resolve4;
  const oldP = dns.promises.resolve4;
  const before = dns.getServers();
  dns.setServers(before);
  print('rebound', old4 !== dns.resolve4, oldP !== dns.promises.resolve4, dns.resolve4.name, dns.getServers().length === before.length);
  dns.setDefaultResultOrder('ipv4first');
  print('order set', dns.getDefaultResultOrder(), dns.promises.getDefaultResultOrder());
  dns.setDefaultResultOrder('verbatim');
  dns.promises.lookup('::1', { all: true }).then((a) => {
    print('promise lookup', JSON.stringify(a));
    return dns.promises.lookup('');
  }).then((a) => {
    print('promise empty', JSON.stringify(a));
    return dns.promises.lookupService('127.0.0.1', 22);
  }).then((a) => {
    print('promise lookupService', Object.keys(a).join(','));
    next();
  });
});

next();
