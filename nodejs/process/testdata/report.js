'use strict';
// process.report: its properties (their defaults, setters and validation); getReport's report (its
// sections, the header against what process and os say, the JavaScript stack of the call or of an
// error and the error's properties, the heap's spaces, the native stack, resource usage, the
// environment and the limits); writeReport to a file by name, in a directory and by its default name,
// of an error, compact, without the environment or the network, and its validation; the libuv
// handles of a TCP server, a UDP socket, a pipe server, a timer, fs.watch, fs.watchFile, a signal
// listener and a MessageChannel; and a worker's sub-report, idle and busy. The glibc versions node
// puts in the header on a glibc build are left out: warp links no glibc, as a musl build of node
// leaves them out.
const fs = require('fs');
const os = require('os');
const path = require('path');
const net = require('net');
const v8 = require('v8');
const dgram = require('dgram');
const { Worker, MessageChannel } = require('worker_threads');
const { once } = require('events');
const r = process.report;
const t = (label, f) => {
  try {
    print(label, '->', String(f()));
  } catch (e) {
    print(label, 'threw', e?.name, e?.code, e?.message);
  }
};
const at = (s) => String(s).split(__filename).join('<file>');
const norm = (v) => JSON.stringify(v, (k, x) => {
  if (typeof x === 'number') return 'n';
  if (k === 'address') return /^0x[0-9a-f]{16}$/.test(x) ? 'addr' : x;
  if (typeof x === 'string') return x.split(TMP).join('<TMP>');
  return x;
});
const keys = (o) => JSON.stringify(Object.keys(o).filter((k) => !k.startsWith('glibc')));

print('own', JSON.stringify(Reflect.ownKeys(r)));
for (const k of Reflect.ownKeys(r)) {
  const d = Object.getOwnPropertyDescriptor(r, k);
  print(' ', k, typeof d.get, typeof d.set, typeof d.value, d.enumerable, d.configurable,
    typeof d.value === 'function' ? `${d.value.name}/${d.value.length}` : JSON.stringify(r[k]));
}
t('directory=1', () => { r.directory = 1; });
t('filename=null', () => { r.filename = null; });
t('compact="x"', () => { r.compact = 'x'; });
t('excludeNetwork=0', () => { r.excludeNetwork = 0; });
t('excludeEnv=0', () => { r.excludeEnv = 0; });
t('signal=1', () => { r.signal = 1; });
t('signal=SIGFOO', () => { r.signal = 'SIGFOO'; });
t('reportOnFatalError=1', () => { r.reportOnFatalError = 1; });
t('reportOnSignal=1', () => { r.reportOnSignal = 1; });
t('reportOnUncaughtException=1', () => { r.reportOnUncaughtException = 1; });
t('signal=SIGUSR1', () => { r.signal = 'SIGUSR1'; return r.signal; });
t('reportOnSignal=true', () => { r.reportOnSignal = true; return `${r.reportOnSignal} ${process.listenerCount('SIGUSR1')}`; });
t('signal=SIGUSR2 while on', () => { r.signal = 'SIGUSR2'; return `${process.listenerCount('SIGUSR1')} ${process.listenerCount('SIGUSR2')}`; });
t('reportOnSignal=false', () => { r.reportOnSignal = false; return process.listenerCount('SIGUSR2'); });
t('reportOnFatalError=true', () => { r.reportOnFatalError = true; const v = r.reportOnFatalError; r.reportOnFatalError = false; return v; });
t('reportOnUncaughtException=true', () => { r.reportOnUncaughtException = true; const v = r.reportOnUncaughtException; r.reportOnUncaughtException = false; return v; });
t('getReport(1)', () => r.getReport(1));
t('getReport(null)', () => r.getReport(null));
t('writeReport(1)', () => r.writeReport(1));
t('writeReport("f", 1)', () => r.writeReport('f', 1));
t('writeReport("a\\0b")', () => r.writeReport('a\0b'));

const rep = r.getReport();
print('sections', keys(rep));
const h = rep.header;
print('header', keys(h));
print('values', h.reportVersion, h.event, h.trigger, h.filename, typeof h.dumpEventTime, typeof h.dumpEventTimeStamp,
  h.processId === process.pid, h.threadId, h.cwd === process.cwd(), Array.isArray(h.commandLine),
  h.nodejsVersion === process.version, h.wordSize, h.arch === process.arch, h.platform === process.platform);
const same = (a, b) => Object.keys(a).every((k) => typeof a[k] === 'object' || a[k] === b[k]);
print('components', keys(h.componentVersions) === JSON.stringify(Object.keys(process.versions).sort()),
  same(h.componentVersions, process.versions));
print('release', keys(h.release), same(h.release, process.release));
print('os', h.osName === os.type(), h.osRelease === os.release(), h.osVersion === os.version(),
  h.osMachine === os.machine(), h.host === os.hostname());
print('cpus', h.cpus.length === os.cpus().length, keys(h.cpus[0]), norm(Object.values(h.cpus[0]).map((v) => typeof v)));
print('networkInterfaces', Array.isArray(h.networkInterfaces), h.networkInterfaces.length > 0 ? keys(h.networkInterfaces[0]) : '-');
print('stack', rep.javascriptStack.message, at(rep.javascriptStack.stack[0]), JSON.stringify(rep.javascriptStack.errorProperties));
const heap = rep.javascriptHeap;
print('heap', keys(heap), JSON.stringify(Object.keys(heap.heapSpaces)) === JSON.stringify(v8.getHeapSpaceStatistics().map((s) => s.space_name)),
  keys(Object.values(heap.heapSpaces)[0]));
print('native', Array.isArray(rep.nativeStack), rep.nativeStack.length > 0, keys(rep.nativeStack[0]), /^0x[0-9a-f]+$/.test(rep.nativeStack[0].pc));
print('usage', keys(rep.resourceUsage), norm(Object.values(rep.resourceUsage).map((v) => typeof v)));
print('uvthread', keys(rep.uvthreadResourceUsage));
print('env', JSON.stringify(rep.environmentVariables) === JSON.stringify({ ...process.env }));
print('limits', keys(rep.userLimits), norm(rep.userLimits.open_files));
print('shared', Array.isArray(rep.sharedObjects), rep.sharedObjects.every((s) => typeof s === 'string'));
print('workers', JSON.stringify(rep.workers));

function named() { return r.getReport(); }
print('frame', at(named().javascriptStack.stack[0]));
const e = new TypeError('bad');
e.code = 'E_X';
e.extra = { deep: [1, 'two'] };
const er = r.getReport(e);
print('err', er.javascriptStack.message, at(er.javascriptStack.stack[0]), JSON.stringify(er.javascriptStack.errorProperties));
const noStack = { message: 'plain', name: 'N' };
const nr = r.getReport(noStack);
print('plain', JSON.stringify(nr.javascriptStack));

r.directory = TMP;
const read = (name) => JSON.parse(fs.readFileSync(path.join(TMP, name), 'utf8'));
t('write named', () => {
  const name = r.writeReport('one.json');
  const j = read('one.json');
  return `${name} ${j.header.event} ${j.header.trigger} ${j.header.filename} ${j.javascriptStack.message} ${at(j.javascriptStack.stack[0])}`;
});
t('write err', () => {
  const name = r.writeReport('two.json', e);
  return `${name} ${read('two.json').javascriptStack.message} ${JSON.stringify(read('two.json').javascriptStack.errorProperties)}`;
});
t('write err only', () => {
  r.filename = 'three.json';
  const name = r.writeReport(new RangeError('r'));
  return `${name} ${read('three.json').javascriptStack.message}`;
});
t('write default name', () => {
  r.filename = '';
  const name = r.writeReport();
  return `${/^report\.\d{8}\.\d{6}\.\d+\.0\.\d{3}\.json$/.test(name)} ${fs.existsSync(path.join(TMP, name))}`;
});
t('write compact', () => {
  r.compact = true;
  r.writeReport('compact.json');
  r.compact = false;
  const s = fs.readFileSync(path.join(TMP, 'compact.json'), 'utf8');
  return `${s.split('\n').length} ${s.endsWith('\n')} ${JSON.parse(s).header.event}`;
});
t('write excludes', () => {
  r.excludeEnv = true;
  r.excludeNetwork = true;
  r.writeReport('ex.json');
  const g = r.getReport();
  r.excludeEnv = false;
  r.excludeNetwork = false;
  const j = read('ex.json');
  return `${'environmentVariables' in j} ${'networkInterfaces' in j.header} ${'environmentVariables' in g} ${'networkInterfaces' in g.header}`;
});
t('write absolute', () => r.writeReport(path.join(TMP, 'abs.json')).split(TMP).join('<TMP>'));
t('pretty', () => fs.readFileSync(path.join(TMP, 'one.json'), 'utf8').split('\n').slice(0, 4).join('|'));

const uv = (type, pick) => r.getReport().libuv.filter((x) => x.type === type && pick(x));
(async () => {
  const srv = net.createServer().listen(0, '127.0.0.1');
  await once(srv, 'listening');
  const port = srv.address().port;
  const [tcp] = uv('tcp', (x) => x.localEndpoint?.port === port);
  print('tcp', norm(tcp), tcp.localEndpoint.host, tcp.localEndpoint.ip4);
  const conn = net.connect(port, '127.0.0.1');
  await once(conn, 'connect');
  const [cli] = uv('tcp', (x) => x.remoteEndpoint?.port === port);
  print('tcp client', norm(cli), cli.remoteEndpoint.ip4);
  r.excludeNetwork = true;
  const [cliNoNet] = uv('tcp', (x) => x.remoteEndpoint?.port === port);
  r.excludeNetwork = false;
  print('tcp client excludeNetwork', norm(cliNoNet));
  conn.destroy();
  srv.close();
  const udp = dgram.createSocket('udp4');
  udp.bind(0, '127.0.0.1');
  await once(udp, 'listening');
  const [u] = uv('udp', (x) => x.localEndpoint?.port === udp.address().port);
  print('udp', norm(u));
  udp.close();
  const sock = path.join(TMP, 's.sock');
  const ps = net.createServer().listen(sock);
  await once(ps, 'listening');
  print('pipe', norm(uv('pipe', (x) => x.localEndpoint === sock || JSON.stringify(x).includes('s.sock'))));
  ps.close();
  const timer = setTimeout(() => {}, 1e6);
  print('timer', norm(uv('timer', (x) => x.is_referenced)[0]));
  timer.unref();
  const [envTimer] = uv('timer', () => true);
  print('timer unref', envTimer.is_active, envTimer.is_referenced);
  clearTimeout(timer);
  const watcher = fs.watch(TMP);
  print('fs_event', norm(uv('fs_event', () => true)));
  watcher.close();
  const listener = () => {};
  fs.watchFile(path.join(TMP, 'one.json'), { interval: 1e5 }, listener);
  print('fs_poll', norm(uv('fs_poll', () => true)));
  fs.unwatchFile(path.join(TMP, 'one.json'), listener);
  const before = uv('signal', () => true).length;
  const onHup = () => {};
  process.on('SIGHUP', onHup);
  print('signal', uv('signal', () => true).length - before, norm(uv('signal', (x) => x.signal === 'SIGHUP')));
  process.off('SIGHUP', onHup);
  const asyncs = uv('async', () => true).length;
  const { port1, port2 } = new MessageChannel();
  print('message ports', uv('async', () => true).length - asyncs);
  port1.close();
  port2.close();

  const idle = new Worker(`require('worker_threads').parentPort.once('message', () => {});`, { eval: true });
  await once(idle, 'online');
  const wr = r.getReport();
  const s = wr.workers[0];
  print('worker', wr.workers.length, keys(s), keys(s.header));
  print('worker header', s.header.event, s.header.trigger, s.header.threadId === idle.threadId, s.header.filename,
    s.header.processId === process.pid, s.workers.length);
  print('worker stack', JSON.stringify(s.javascriptStack));
  print('worker write', (() => {
    r.writeReport('w.json');
    const j = read('w.json');
    return `${j.workers.length} ${j.workers[0].header.trigger} ${j.workers[0].header.event}`;
  })());
  idle.postMessage(0);
  await once(idle, 'exit');
  print('worker gone', r.getReport().workers.length);
  const busy = new Worker('function spin() { for (;;); } spin();', { eval: true });
  await once(busy, 'online');
  const bs = r.getReport().workers[0].javascriptStack;
  print('busy', bs.message, JSON.stringify(bs.stack.slice(0, 2)));
  await busy.terminate();
  const blocked = new Worker(`require('worker_threads').parentPort.postMessage(0);
    function block() { Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0); } block();`, { eval: true });
  await once(blocked, 'message');
  await new Promise((res) => setTimeout(res, 50));
  const ws = r.getReport().workers[0].javascriptStack;
  print('blocked', ws.message, JSON.stringify(ws.stack.slice(0, 1)));
  print('terminate', await blocked.terminate(), r.getReport().workers.length);
})();
