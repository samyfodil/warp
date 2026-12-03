// The process object as node builds it: its own properties in node's order, with their attributes
// and function shapes (values that differ per run or per machine masked), and its members' argument
// checks.
// Not yet here: process.report. features.cached_builtins
// is warp's own (false: its builtins compile from source, with no code cache built in).
const { format } = require('util');
const log = (...a) => print(format(...a));
const masked = new Set(['pid', 'ppid', 'execPath', 'argv0', 'title', 'env', '_eventsCount', 'arch']);
for (const k of Reflect.ownKeys(process)) {
  if (k === 'report') continue;
  const d = Object.getOwnPropertyDescriptor(process, k);
  const f = (d.writable ? 'w' : '-') + (d.enumerable ? 'e' : '-') + (d.configurable ? 'c' : '-');
  let desc;
  if ('value' in d) {
    const v = d.value;
    if (typeof v === 'function') desc = `fn ${JSON.stringify(v.name)}/${v.length}${Object.hasOwn(v, 'prototype') ? ' proto' : ''}`;
    else if (masked.has(k)) desc = typeof v;
    else desc = v === null ? 'null' : Array.isArray(v) ? 'array' : typeof v === 'object' ? 'object' : typeof v + ' ' + JSON.stringify(v);
  } else desc = `accessor ${d.get && JSON.stringify(d.get.name)} ${d.set && JSON.stringify(d.set.name)}`;
  log(String(k), f, desc);
}
const tryit = (f) => { try { return f(); } catch (e) { return `${e.name} ${e.code} ${e.message}`; } };
// The recorder adds an 'exit' listener of its own.
log(Object.keys(process._events).filter((k) => k !== 'exit'), process.listeners('newListener').map((f) => f.name).at(-1), process.listeners('removeListener').map((f) => f.name).at(-1));
log(Object.getPrototypeOf(process).constructor.name, Object.getPrototypeOf(Object.getPrototypeOf(process)) === require('events').prototype);
log(process.release.name, Object.keys(process.release), Object.isFrozen(process.config), Object.isFrozen(process.config.variables), typeof process.config.variables.v8_enable_i18n_support);
log(Object.keys(process.features), process.features.typescript);
log(tryit(() => process.kill('x')), tryit(() => process.kill(process.pid, 'SIGNOPE')), tryit(() => process.kill(2 ** 22 + 12345, 0)));
log(tryit(() => process.hrtime([1])), tryit(() => process.hrtime('x')), process.hrtime([0, 0]).length, typeof process.hrtime.bigint());
log(tryit(() => process.cpuUsage({ user: -1, system: 0 })), tryit(() => process.cpuUsage({ user: 'a' })), Object.keys(process.cpuUsage()), Object.keys(process.resourceUsage()));
log(tryit(() => { process.exitCode = 'x'; }), tryit(() => { process.exitCode = 1.5; }), (process.exitCode = '7', process.exitCode), (process.exitCode = undefined, process.exitCode));
log(tryit(() => process.umask('9')), tryit(() => process.umask(-1)), typeof process.umask(), process.umask() === process.umask(process.umask()));
const flags = process.allowedNodeEnvironmentFlags;
log(flags.has('--max-old-space-size'), flags.has('max_old_space_size'), flags.has('--max-old-space-size=100'), flags.has('--no-warnings'), flags.has('--eval'), flags.has(1), flags.size > 100, Object.isFrozen(flags), flags.add('x') === flags, flags.delete('--no-warnings'), flags.has('--no-warnings'));
log(Object.getOwnPropertyDescriptor(process, 'allowedNodeEnvironmentFlags'));
log(typeof process.getBuiltinModule('fs').readFileSync, process.getBuiltinModule('node:fs') === process.getBuiltinModule('fs'), process.getBuiltinModule('nope'), process.getBuiltinModule('node:nope'), tryit(() => process.getBuiltinModule(1)));
log(tryit(() => process.setUncaughtExceptionCaptureCallback(1)), process.hasUncaughtExceptionCaptureCallback());
process.setUncaughtExceptionCaptureCallback(() => {});
log(tryit(() => process.setUncaughtExceptionCaptureCallback(() => {})), process.hasUncaughtExceptionCaptureCallback());
process.setUncaughtExceptionCaptureCallback(null);
log(process.hasUncaughtExceptionCaptureCallback(), process.sourceMapsEnabled, tryit(() => process.setSourceMapsEnabled('yes')));
log(process.debugPort, tryit(() => { process.debugPort = 80; }), (process.debugPort = 1234, process.debugPort), (process.debugPort = 'x', process.debugPort));
process.title = 42;
log(process.title, typeof process.ppid, (process.ppid = 1, process.ppid === 1));
require('fs').writeFileSync(`${TMP}/.env`, 'B=2\nA="multi\\nline"\nexport C = three # comment\nPATH=nope\n');
process.loadEnvFile(`${TMP}/.env`);
log(JSON.stringify([process.env.A, process.env.B, process.env.C]), process.env.PATH !== 'nope', tryit(() => process.loadEnvFile(`${TMP}/none.env`)).replace(TMP, '$TMP'));
log(tryit(() => process.dlopen({}, 'x')).split(':')[0], tryit(() => process.dlopen({ exports: {} })), typeof process.constrainedMemory(), typeof process.availableMemory());
log(Object.keys(process.finalization), process.getActiveResourcesInfo(), process._getActiveHandles().length, process._getActiveRequests().length);
// Windows has no user or group ids.
log(...(process.platform === 'win32'
  ? [typeof process.setuid, typeof process.setgroups, typeof process.getgid, typeof process.getgroups]
  : [tryit(() => process.setuid({})), tryit(() => process.setgroups('x')), typeof process.getgid(), Array.isArray(process.getgroups())]));
