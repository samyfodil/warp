// The os module's shape: every export and its type, what each function returns (types, array
// lengths, object keys, invariants that hold on any host) rather than the host's own values; the
// fixed values (EOL, devNull, endianness on little-endian hosts, platform and arch agreeing with
// process); os.constants in full (the recording is node's on linux); userInfo's encodings;
// get/setPriority and their validation; and the Symbol.toPrimitive conversions.
const os = require('os');

const t = (v) => (v === null ? 'null' : Array.isArray(v) ? 'array' : typeof v);
print('exports', Object.keys(os).sort().map((k) => `${k}:${t(os[k])}`).join(' '));
print('EOL', JSON.stringify(os.EOL), 'devNull', os.devNull, 'endianness', os.endianness());
print('platform', os.platform() === process.platform, 'arch', os.arch() === process.arch);
print('type', os.type(), 'release', t(os.release()), /^\d+\.\d+/.test(os.release()), 'version', t(os.version()),
      'machine', t(os.machine()), os.machine().length > 0);
print('hostname', t(os.hostname()), os.hostname().length > 0);
print('homedir', t(os.homedir()), require('path').isAbsolute(os.homedir()));
print('tmpdir', t(os.tmpdir()), require('path').isAbsolute(os.tmpdir()), !os.tmpdir().endsWith('/') || os.tmpdir() === '/');
const tmpVars = ['TMPDIR', 'TEMP', 'TMP'];
const saved = tmpVars.map((k) => process.env[k]);
for (const k of tmpVars) process.env[k] = '/some/where/';
print('tmpdir from TMPDIR', os.tmpdir());
tmpVars.forEach((k, i) => { if (saved[i] === undefined) delete process.env[k]; else process.env[k] = saved[i]; });

const total = os.totalmem(), free = os.freemem();
print('memory', t(total), t(free), Number.isInteger(total), total > 0, free > 0, free <= total);
print('uptime', t(os.uptime()), os.uptime() > 0);
const la = os.loadavg();
print('loadavg', t(la), la.length, la.every((x) => typeof x === 'number' && x >= 0));
print('availableParallelism', t(os.availableParallelism()), os.availableParallelism() >= 1);

const cpus = os.cpus();
print('cpus', t(cpus), cpus.length >= os.availableParallelism());
const c = cpus[0];
print('cpu keys', Object.keys(c).join(','), Object.keys(c.times).join(','), t(c.model), t(c.speed),
      Object.values(c.times).every((x) => typeof x === 'number' && x >= 0), c.times.user + c.times.idle > 0);

const nets = os.networkInterfaces();
const all = Object.values(nets).flat();
print('networkInterfaces', t(nets), all.length > 0);
const lo = all.filter((e) => e.internal && e.family === 'IPv4');
print('loopback v4', lo.length >= 1, lo[0] && Object.keys(lo[0]).join(','), lo[0] && lo[0].address,
      lo[0] && lo[0].netmask, lo[0] && lo[0].cidr, lo[0] && lo[0].mac);
const v6 = all.find((e) => e.family === 'IPv6');
print('v6 entry', v6 === undefined || Object.keys(v6).join(','));
print('entry types', all.every((e) => typeof e.address === 'string' && typeof e.netmask === 'string' &&
  (e.family === 'IPv4' || e.family === 'IPv6') && /^([0-9a-f]{2}:){5}[0-9a-f]{2}$/.test(e.mac) &&
  typeof e.internal === 'boolean' && (e.cidr === null || e.cidr.startsWith(e.address + '/'))));

const u = os.userInfo();
print('userInfo', Object.keys(u).join(','), t(u.uid), t(u.gid), t(u.username), t(u.homedir), t(u.shell));
const ub = os.userInfo({ encoding: 'buffer' });
print('userInfo buffer', Buffer.isBuffer(ub.username), Buffer.isBuffer(ub.homedir), ub.username.toString() === u.username);
print('userInfo hex', os.userInfo({ encoding: 'hex' }).username === Buffer.from(u.username).toString('hex'));
print('userInfo bad encoding falls back', os.userInfo({ encoding: 'nope' }).username === u.username);

const prio = os.getPriority();
print('getPriority', t(prio), prio === os.getPriority(0), prio === os.getPriority(process.pid));
os.setPriority(prio);
print('setPriority same', os.getPriority() === prio);
for (const bad of [[0, 20], [0, -21], ['x', 0], [0, 1.5]]) {
  try {
    os.setPriority(...bad);
  } catch (e) {
    print('setPriority', JSON.stringify(bad), e.code, e.message);
  }
}
try {
  os.getPriority('1');
} catch (e) {
  print('getPriority bad', e.code);
}
try {
  os.getPriority(2 ** 31 - 1);
} catch (e) {
  print('getPriority no such pid', e.name, e.code, e.info.code, e.info.syscall);
}

print('toPrimitive', `${os.hostname}` === os.hostname(), `${os.type}` === os.type(), +os.totalmem === os.totalmem(),
      `${os.platform}` === process.platform, `${os.endianness}`, `${os.tmpdir}` === os.tmpdir());

print('constants keys', Object.keys(os.constants).join(','));
print('signals', JSON.stringify(os.constants.signals));
print('errno', JSON.stringify(os.constants.errno));
print('priority', JSON.stringify(os.constants.priority));
print('dlopen', JSON.stringify(os.constants.dlopen), os.constants.UV_UDP_REUSEADDR);
print('constants frozen?', Object.isFrozen(os.constants), Object.getOwnPropertyDescriptor(os, 'constants').writable);
