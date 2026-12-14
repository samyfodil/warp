// dns.Resolver against a DNS server this test runs (UDP, and TCP for a truncated answer): every
// record type, the ANY answer, NXDOMAIN, SERVFAIL, a timeout, TTLs, servers, reverse, and lookup of
// numeric addresses.
const dgram = require('dgram');
const net = require('net');
const dns = require('dns');
const log = [];

function name(parts) {
  const out = [];
  for (const p of parts.split('.').filter(Boolean)) out.push(Buffer.from([p.length]), Buffer.from(p));
  out.push(Buffer.from([0]));
  return Buffer.concat(out);
}
function u16(n) { const b = Buffer.alloc(2); b.writeUInt16BE(n); return b; }
function u32(n) { const b = Buffer.alloc(4); b.writeUInt32BE(n); return b; }
function str(s) { return Buffer.concat([Buffer.from([s.length]), Buffer.from(s)]); }
function rr(owner, type, ttl, data) {
  return Buffer.concat([name(owner), u16(type), u16(1), u32(ttl), u16(data.length), data]);
}

const T = { A: 1, NS: 2, CNAME: 5, SOA: 6, PTR: 12, MX: 15, TXT: 16, AAAA: 28, SRV: 33, NAPTR: 35, CAA: 257, ANY: 255 };
function records(qname, qtype) {
  const all = {
    'example.test': [
      [T.A, 300, Buffer.from([10, 0, 0, 1])], [T.A, 60, Buffer.from([10, 0, 0, 2])],
      [T.AAAA, 120, Buffer.from([0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1])],
      [T.MX, 3600, Buffer.concat([u16(10), name('mail.example.test')])],
      [T.MX, 3600, Buffer.concat([u16(20), name('mx2.example.test')])],
      [T.TXT, 30, Buffer.concat([str('v=spf1'), str(' -all')])], [T.TXT, 30, str('hello')],
      [T.NS, 86400, name('ns1.example.test')],
      [T.SOA, 900, Buffer.concat([name('ns1.example.test'), name('admin.example.test'), u32(2024010101), u32(7200),
        u32(3600), u32(1209600), u32(300)])],
      [T.CAA, 300, Buffer.concat([Buffer.from([0, 5]), Buffer.from('issue'), Buffer.from('ca.test')])],
    ],
    '_sip._tcp.example.test': [[T.SRV, 60, Buffer.concat([u16(1), u16(5), u16(5060), name('sip.example.test')])]],
    'naptr.example.test': [[T.NAPTR, 60, Buffer.concat([u16(100), u16(10), str('S'), str('SIP+D2U'), str(''),
      name('_sip._udp.example.test')])]],
    'www.example.test': [[T.CNAME, 50, name('example.test')]],
    '1.0.0.10.in-addr.arpa': [[T.PTR, 60, name('host.example.test')]],
  };
  if (qname === 'www.example.test' && qtype !== T.CNAME) {
    return [['www.example.test', T.CNAME, 50, name('example.test')],
      ...records('example.test', qtype).map((r) => r)];
  }
  const list = all[qname] || null;
  if (!list) return null;
  return list.filter(([t]) => qtype === T.ANY || t === qtype).map(([t, ttl, d]) => [qname, t, ttl, d]);
}

function answer(q) {
  const id = q.readUInt16BE(0);
  let off = 12; const labels = [];
  while (q[off]) { labels.push(q.slice(off + 1, off + 1 + q[off]).toString()); off += q[off] + 1; }
  const qname = labels.join('.');
  const qtype = q.readUInt16BE(off + 1);
  const question = q.slice(12, off + 5);
  if (qname === 'drop.example.test') return null;
  let rcode = 0, ans = [];
  const big = qname === 'big.example.test';
  if (big) ans = Array.from({ length: 40 }, (_, i) => rr(qname, T.TXT, 1, str('x'.repeat(40) + i)));
  else if (qname === 'fail.example.test') rcode = 2;
  else {
    const rs = records(qname, qtype);
    if (rs === null) rcode = 3; else ans = rs.map(([o, t, ttl, d]) => rr(o, t, ttl, d));
  }
  const flags = 0x8180 | rcode;
  return { id, flags, question, ans, big };
}
function encode({ id, flags, question, ans }, truncate) {
  return Buffer.concat([u16(id), u16(truncate ? flags | 0x0200 : flags), u16(1), u16(truncate ? 0 : ans.length), u16(0), u16(0),
    question, ...(truncate ? [] : ans)]);
}

let udp;
const tcp = net.createServer((s) => {
  let buf = Buffer.alloc(0);
  s.on('data', (d) => {
    buf = Buffer.concat([buf, d]);
    if (buf.length >= 2 && buf.length >= 2 + buf.readUInt16BE(0)) {
      const a = answer(buf.slice(2, 2 + buf.readUInt16BE(0)));
      const m = encode(a, false);
      s.end(Buffer.concat([u16(m.length), m]));
    }
  });
});
// The server takes one port number for UDP and TCP. Another process may hold the TCP port of the
// number UDP was given, or the system reserve it (Windows' excluded port ranges answer EACCES), so a
// refused listen tries a new pair.
function listen() {
  udp = dgram.createSocket('udp4');
  udp.on('message', (q, rinfo) => {
    const a = answer(q);
    if (a) udp.send(encode(a, a.big), rinfo.port, rinfo.address);
  });
  udp.bind(0, '127.0.0.1', () => {
    // listen's callback is a 'listening' listener: a refused port's must not run at the next one's.
    const listening = () => {
      tcp.removeListener('error', retry);
      run();
    };
    const retry = (err) => {
      if (err.code !== 'EADDRINUSE' && err.code !== 'EACCES') throw err;
      tcp.removeListener('listening', listening);
      udp.close();
      listen();
    };
    tcp.once('error', retry);
    tcp.listen(udp.address().port, '127.0.0.1', listening);
  });
}
listen();

const p = (fn) => new Promise((res) => fn((err, v, extra) => res(err ? 'error ' + err.code + ' ' + err.syscall + ' ' + err.hostname : JSON.stringify(v))));

async function run() {
  const r = new dns.Resolver({ timeout: 2000, tries: 1 });
  r.setServers(['127.0.0.1:' + udp.address().port]);
  // A short timeout only where the test waits on it: the server drops that query.
  const quick = new dns.Resolver({ timeout: 100, tries: 1 });
  quick.setServers(['127.0.0.1:' + udp.address().port]);
  log.push('servers ' + JSON.stringify(r.getServers().map((s) => s.replace(/:\d+$/, ':PORT'))));
  log.push('A ' + await p((cb) => r.resolve4('example.test', cb)));
  log.push('A ttl ' + await p((cb) => r.resolve4('example.test', { ttl: true }, cb)));
  log.push('AAAA ' + await p((cb) => r.resolve6('example.test', { ttl: true }, cb)));
  log.push('MX ' + await p((cb) => r.resolveMx('example.test', cb)));
  log.push('TXT ' + await p((cb) => r.resolveTxt('example.test', cb)));
  log.push('NS ' + await p((cb) => r.resolveNs('example.test', cb)));
  log.push('SOA ' + await p((cb) => r.resolveSoa('example.test', cb)));
  log.push('CAA ' + await p((cb) => r.resolveCaa('example.test', cb)));
  log.push('SRV ' + await p((cb) => r.resolveSrv('_sip._tcp.example.test', cb)));
  log.push('NAPTR ' + await p((cb) => r.resolveNaptr('naptr.example.test', cb)));
  log.push('CNAME ' + await p((cb) => r.resolveCname('www.example.test', cb)));
  log.push('A via CNAME ' + await p((cb) => r.resolve4('www.example.test', { ttl: true }, cb)));
  log.push('PTR ' + await p((cb) => r.resolvePtr('1.0.0.10.in-addr.arpa', cb)));
  log.push('reverse ' + await p((cb) => r.reverse('10.0.0.1', cb)));
  log.push('ANY ' + await p((cb) => r.resolveAny('example.test', cb)));
  log.push('NXDOMAIN ' + await p((cb) => r.resolve4('missing.example.test', cb)));
  log.push('NODATA ' + await p((cb) => r.resolveSrv('example.test', cb)));
  log.push('SERVFAIL ' + await p((cb) => r.resolve4('fail.example.test', cb)));
  log.push('timeout ' + await p((cb) => quick.resolve4('drop.example.test', cb)));
  log.push('truncated ' + await p((cb) => r.resolveTxt('big.example.test', cb)).then((s) => s.length + ' ' + s.slice(0, 60)));
  const rp = new dns.promises.Resolver({ timeout: 2000, tries: 1 });
  rp.setServers(['127.0.0.1:' + udp.address().port]);
  log.push('promises ' + JSON.stringify(await rp.resolve('example.test', 'MX')));
  log.push('lookup ' + await new Promise((res) => dns.lookup('127.0.0.1', (e, a, f) => res(e ? e.code : a + ' ' + f))));
  log.push('lookup all ' + JSON.stringify(await dns.promises.lookup('::1', { all: true })));
  quick.resolve4('drop.example.test', (e) => { log.push('cancelled ' + e.code); finish(); });
  quick.cancel();
  function finish() { udp.close(); tcp.close(); print(log.join('\n')); }
}
