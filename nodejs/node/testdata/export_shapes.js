// The shape of every function the public modules export, and of those on their exported objects:
// its own keys (a function declaration owns a prototype, an arrow function, a method, an async
// function and a binding's function do not), length, name, and its prototype's keys in order. A
// function reached twice prints once. The list is the modules warp has; process is fixture
// process's. AsyncLocalStorage's prototype is the async context frame one's, warp's default.
const modules = ['assert', 'assert/strict', 'async_hooks', 'buffer', 'child_process', 'cluster', 'console',
  'constants', 'crypto', 'dgram', 'diagnostics_channel', 'dns', 'dns/promises', 'events', 'fs', 'fs/promises',
  'http', 'https', 'module', 'net', 'os', 'path', 'path/posix', 'path/win32', 'perf_hooks', 'querystring',
  'readline', 'readline/promises', 'stream', 'stream/promises', 'stream/web', 'string_decoder', 'timers',
  'timers/promises', 'tls', 'tty', 'url', 'util', 'util/types', 'v8', 'vm', 'worker_threads', 'zlib'];
// What warp lacks yet (docs/87): crypto's Diffie-Hellman, ECDH, primes, Certificate, engines and
// FIPS mode and secure heap, undici's WebSocket and its events, and V8's coverage.
const lacking = new Set(['crypto.checkPrime', 'crypto.checkPrimeSync', 'crypto.createDiffieHellman',
  'crypto.createDiffieHellmanGroup', 'crypto.getDiffieHellman', 'crypto.createECDH', 'crypto.diffieHellman', 'crypto.generatePrime',
  'crypto.generatePrimeSync', 'crypto.setEngine', 'crypto.setFips', 'crypto.Certificate', 'crypto.DiffieHellman',
  'crypto.DiffieHellmanGroup', 'crypto.ECDH', 'crypto.secureHeapUsed', 'http.WebSocket', 'http.CloseEvent',
  'http.MessageEvent', 'v8.takeCoverage', 'v8.stopCoverage']);
// What the kind of descriptors 1 and 2 decides, which is the test's environment, not the case's: on
// Windows a pipe's stream owns a blocking _write (node's makeSyncWrite), a file's does not.
const environment = new Set(['console._stdout._write', 'console._stderr._write']);
const keys = (o) => Object.getOwnPropertyNames(o).join();
const seen = new Set();
function shape(path, f) {
  if (seen.has(f) || lacking.has(path) || environment.has(path)) return;
  seen.add(f);
  let line = `${path} ${keys(f)} ${f.length} ${JSON.stringify(f.name)}`;
  if (f.prototype && typeof f.prototype === 'object' && path !== 'async_hooks.AsyncLocalStorage') {
    line += ` [${keys(f.prototype)}]`;
  }
  print(line);
}
const read = (o, k) => { try { return o[k]; } catch { return undefined; } };
for (const m of modules) {
  const e = require(m);
  if (typeof e === 'function') shape(m, e);
  for (const k of Object.getOwnPropertyNames(e)) {
    const v = read(e, k);
    if (typeof v === 'function') {
      shape(`${m}.${k}`, v);
    } else if (v && typeof v === 'object' && !seen.has(v)) {
      seen.add(v);
      for (const k2 of Object.getOwnPropertyNames(v)) {
        const w = read(v, k2);
        if (typeof w === 'function') shape(`${m}.${k}.${k2}`, w);
      }
    }
  }
}
