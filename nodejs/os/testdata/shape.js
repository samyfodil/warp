// os's shape (each export's name, length, constructibility and own keys, the property attributes of
// constants / EOL / devNull), Symbol.toPrimitive on the exports that have one, validation, and the
// SystemError setPriority throws for a process that does not exist. The error's own keys leave out
// "stack": V8 owns it on each error, this engine on Error.prototype (an open engine decision).
const os = require('os');
// freemem and uptime move between the two reads of a comparison on a busy machine (the test
// packages running beside this one allocate and free hundreds of megabytes; 5 tries in a row
// differed by over 1% on a Windows runner), so a number converts when it is within 10% of the call's.
const converts = (v) => [0, 1, 2, 3, 4].some(() => {
  const s = `${v}`, w = v();
  return s === String(w) || typeof w === 'number' && Math.abs(Number(s) - w) <= Math.abs(w) / 10;
});
print(Object.keys(os).join());
for (const k of Object.keys(os)) {
  const v = os[k];
  if (typeof v !== 'function') continue;
  print(k, JSON.stringify(v.name), v.length, 'prototype' in v, Reflect.ownKeys(v).map(String).join());
  const prim = v[Symbol.toPrimitive];
  if (prim) print('  toPrimitive', JSON.stringify(prim.name), prim.length, 'prototype' in prim, typeof `${v}`, converts(v));
}
print(os.homedir.withoutStackTrace.name, os.homedir.withoutStackTrace.length, typeof os.homedir.withoutStackTrace());
for (const k of ['constants', 'EOL', 'devNull']) print(k, JSON.stringify(Object.getOwnPropertyDescriptor(os, k), (key, val) => key === 'value' && typeof val === 'object' ? '[object]' : val));
print(os.endianness(), `${os.endianness}`, os.devNull, JSON.stringify(os.EOL), os.loadavg().length, Array.isArray(os.cpus()));
print(Object.keys(os.userInfo()).join(), typeof os.userInfo({ encoding: 'buffer' }).username, Buffer.isBuffer(os.userInfo({ encoding: 'buffer' }).homedir));
for (const args of [[999999, 0], [0, 20], [0, -21], ['1'], [1.5, 0], [2 ** 31, 0], [0, 'x']]) {
  try { os.setPriority(...args); print('setPriority ok', args); } catch (e) {
    print(e.name, e.code, e.message);
    if (e.code === 'ERR_SYSTEM_ERROR') print(Reflect.ownKeys(e).filter((k) => k !== 'stack').map(String).join(), JSON.stringify(e.info), e.errno, e.syscall, String(e), e.constructor.name, e instanceof Error);
  }
}
for (const pid of [999999, 'x', 1.5]) {
  try { os.getPriority(pid); } catch (e) { print(e.name, e.code, e.message); }
}
print(typeof os.getPriority(), typeof os.getPriority(0));
const ni = os.networkInterfaces();
const lo = Object.values(ni).flat().find((e) => e.internal && e.family === 'IPv4');
print('loopback', lo && Object.keys(lo).join(), lo && lo.cidr);
