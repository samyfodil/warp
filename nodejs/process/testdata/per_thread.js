'use strict';
// internal/process/per_thread: its exports' shapes and identities with process's methods;
// wrapProcessMethods over a binding that logs its reads (the order it destructures, what each
// wrapper reads and calls, the arrays it hands the binding, its errors and their frames); hrtime,
// ref and unref; buildAllowedFlags' set; the frames of process's own methods, which node's bootstrap
// takes from it. Under node it runs with --expose-internals; warp's test hands it the module.
const pt = globalThis.perThreadModule ?? require('internal/process/per_thread');
const dc = require('diagnostics_channel');
// The frames up to the n-th of this file's (the first by default), with its path as <file>. It
// makes no array with a Set, which a getter on Array.prototype would see.
const frames = (stack, n = 1) => {
  let out = '';
  for (const l of String(stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out += (out ? ' | ' : '') + f;
    if (f.includes('<file>') && --n === 0) break;
  }
  return out;
};
// The frames of the caller of here, up to the next of this file's.
const here = () => frames(new Error().stack, 3).split(' | ').slice(1).join(' | ');
const shape = (v) => typeof v !== 'function' ? `${typeof v} ${String(v)}` :
  `fn ${JSON.stringify(v.name)} ${v.length} [${Reflect.ownKeys(v).map(String).join(' ')}]`;
const show = (v) => {
  if (typeof v === 'bigint') return 'bigint';
  if (Array.isArray(v)) return `[${v.map(show).join(', ')}]`;
  if (typeof v === 'object' && v !== null) return `{${Object.keys(v).map((k) => `${k}: ${show(v[k])}`).join(', ')}}`;
  return String(v);
};
const t = (label, f, n) => {
  try {
    print(label, '->', show(f()));
  } catch (e) {
    print(label, 'threw', e?.name, e?.code, typeof e?.message === 'string' ? e.message.replace(/[A-Z]:\\/g, '<drive>\\') : e?.message);
    print('  ', frames(e?.stack, n));
  }
};

print('keys', Object.keys(pt).join(','));
for (const k of Object.keys(pt)) {
  if (k === 'arch' || k === 'platform' || k === 'version') print(k, pt[k] === process[k]);
  else print(k, shape(pt[k]), 'prototype' in pt[k] && Object.keys(pt[k].prototype).length);
}
print('same as process', pt.hrtime === process.hrtime, pt.hrtimeBigInt === process.hrtime.bigint,
  pt.ref === process.ref, pt.unref === process.unref);

// hrtime and hrtimeBigInt.
t('hrtime()', () => pt.hrtime().map((x) => typeof x));
t('hrtime(t)', () => {
  const [s, ns] = pt.hrtime(pt.hrtime());
  return [s >= 0 && s < 5, ns >= 0 && ns < 1e9];
});
t('hrtime([1])', () => pt.hrtime([1]));
t('hrtime(5)', () => pt.hrtime(5));
t('hrtime(arguments)', () => (function () { return pt.hrtime(arguments); })(1, 2));
t('hrtime getters', () => {
  const a = [0, 0];
  Object.defineProperty(a, 0, { get() { print('  get 0', here()); return 1; } });
  Object.defineProperty(a, 1, { get() { print('  get 1', here()); return 2; } });
  return pt.hrtime(a).map((x) => typeof x);
});
t('hrtime holes', () => {
  const a = [, ,];
  Object.defineProperty(Array.prototype, 1, { get() { print('  proto 1', here()); return 0; }, configurable: true });
  try {
    return pt.hrtime(a).map((x) => typeof x);
  } finally {
    delete Array.prototype[1];
  }
});
t('hrtime length getter', () => {
  const a = new Proxy([0, 0], { get(o, k) { print('  proxy get', String(k)); return o[k]; } });
  return pt.hrtime(a).map((x) => typeof x);
});
t('hrtime valueOf', () => pt.hrtime([1, { valueOf() { print('  valueOf', here()); return 0; } }])
  .map((x) => typeof x));
t('hrtime bigint', () => pt.hrtime([1n, 0]));
t('hrtime symbol', () => pt.hrtime([0, Symbol('s')]));
t('hrtimeBigInt', () => typeof pt.hrtimeBigInt());
t('hrtimeBigInt this', () => typeof pt.hrtimeBigInt.call(5));
t('process.hrtime', () => typeof process.hrtime.bigint());

// ref and unref: Symbol.for('nodejs.ref'), then Symbol.for('node:ref'), then ref, the first truthy.
const refable = (prefix, which) => {
  const o = {};
  for (const [k, name] of [[Symbol.for(`nodejs.${prefix}`), 'nodejs'], [Symbol.for(`node:${prefix}`), 'node'],
    [prefix, 'plain']]) {
    Object.defineProperty(o, k, {
      get() {
        print('  get', name);
        if (name !== which) return name === 'node' ? 0 : undefined;
        return function () { print('  called', name, this === o, arguments.length, here()); return 'r'; };
      },
    });
  }
  return o;
};
for (const which of ['nodejs', 'node', 'plain', 'none']) {
  t(`ref ${which}`, () => pt.ref(refable('ref', which)));
  t(`unref ${which}`, () => pt.unref(refable('unref', which)));
}
t('ref null', () => pt.ref(null));
t('ref undefined', () => pt.ref());
t('ref 5', () => pt.ref(5));
t('ref string', () => pt.ref('s'));
t('ref non-function', () => pt.ref({ ref: 5 }));
t('ref throws', () => pt.ref({ ref() { throw new Error('in ref'); } }), 2);
t('unref getter throws', () => process.unref({ get unref() { throw new Error('in get'); } }), 2);
t('ref proxy', () => pt.ref(new Proxy({}, { get(o, k) { print('  proxy get', String(k)); } })));

// wrapProcessMethods over a binding that logs.
const log = [];
const note = (s) => log.push(s);
const flush = (label) => {
  print(label, log.join(' '));
  log.length = 0;
};
let cpuArray, threadArray, memArray, resArray;
const fake = {
  cpuUsage(a) {
    note(`cpuUsage(${a.constructor.name} ${a.length} ${a === (cpuArray ??= a)})`);
    a[0] = 5;
    a[1] = 7;
    return 'ignored';
  },
  threadCpuUsage(a) {
    note(`threadCpuUsage(${a.constructor.name} ${a.length} ${a === (threadArray ??= a)})`);
    a[0] = 11;
    a[1] = 13;
  },
  memoryUsage(a) {
    note(`memoryUsage(${a.constructor.name} ${a.length} ${a === (memArray ??= a)})`);
    a.set([1, 2, 3, 4, 5]);
  },
  rss() { return 99; },
  resourceUsage(a) {
    note(`resourceUsage(${a.constructor.name} ${a.length} ${a === (resArray ??= a)})`);
    for (let i = 0; i < a.length; i++) a[i] = i * 10;
  },
  loadEnvFile(...args) { note(`loadEnvFile(${args.length} ${args.map(String).join(',')})`); },
  execve(...args) { note(`execve(${args.map((a) => JSON.stringify(a)).join(',')})`); },
  _rawDebug(...args) { note(`_rawDebug(${args.length} ${JSON.stringify(args[0])})`); },
};
const binding = new Proxy(fake, {
  get(target, key, receiver) {
    note(`get:${String(key)}`);
    return Reflect.get(target, key, receiver);
  },
});
const w = pt.wrapProcessMethods(binding);
flush('destructured');
print('wrapped keys', Object.keys(w).join(','));
for (const k of Object.keys(w)) print('w.' + k, shape(w[k]), Object.keys(w[k].prototype).length);
print('rss', w.memoryUsage.rss === fake.rss, 'fresh', pt.wrapProcessMethods(fake).cpuUsage !== w.cpuUsage,
  'not process', w.cpuUsage !== process.cpuUsage, w.exit !== process.exit);

t('_rawDebug', () => w._rawDebug('a %d %s', 1, { x: [1] }, 'extra'));
flush('  log');
t('_rawDebug none', () => w._rawDebug());
flush('  log');
t('_rawDebug this', () => w._rawDebug.call(null, 5));
flush('  log');

t('cpuUsage()', () => w.cpuUsage());
t('cpuUsage() again', () => w.cpuUsage());
t('cpuUsage(prev)', () => w.cpuUsage({ user: 1, system: 2 }));
t('cpuUsage(0)', () => w.cpuUsage(0));
t('cpuUsage("")', () => w.cpuUsage(''));
flush('  log');
const getters = () => ({
  get user() { note('user'); return 1; },
  get system() { note('system'); return 2; },
});
t('cpuUsage getters', () => w.cpuUsage(getters()));
flush('  log');
t('cpuUsage frames', () => w.cpuUsage({ get user() { print('  ', here()); return 0; }, system: 0 }));
t('cpuUsage frames system', () => w.cpuUsage({ user: 0, get system() { print('  ', here()); return 0; } }));
t('cpuUsage frames invalid', () => w.cpuUsage({ get user() { print('  ', here()); return -1; } }));
t('cpuUsage proxy', () => w.cpuUsage(new Proxy({ user: 1, system: 1 }, { get(o, k) { print('  proxy get', String(k)); return o[k]; } })));
t('cpuUsage binding throws', () => pt.wrapProcessMethods({ cpuUsage() { throw new Error('native'); } }).cpuUsage(), 2);
t('cpuUsage binding missing', () => pt.wrapProcessMethods({}).cpuUsage());
t('memoryUsage binding missing', () => pt.wrapProcessMethods({}).memoryUsage());
t('rss missing', () => pt.wrapProcessMethods({}).memoryUsage.rss);
t('wrap null', () => pt.wrapProcessMethods(null));
t('wrap 5', () => Object.keys(pt.wrapProcessMethods(5)).length);
t('cpuUsage user -1', () => w.cpuUsage({ user: -1, system: 0 }));
t('cpuUsage user x', () => w.cpuUsage({ user: 'x', system: 0 }));
t('cpuUsage user big', () => w.cpuUsage({ user: 2 ** 53, system: 0 }));
t('cpuUsage system -1', () => w.cpuUsage({ user: 0, system: -1 }));
t('cpuUsage system x', () => w.cpuUsage({ user: 0, system: 'x' }));
t('cpuUsage 5', () => w.cpuUsage(5));
t('cpuUsage fn', () => w.cpuUsage(() => {}));
t('cpuUsage array', () => w.cpuUsage([]));
t('cpuUsage NaN', () => w.cpuUsage({ user: NaN, system: 0 }));
flush('  log');
t('threadCpuUsage()', () => w.threadCpuUsage());
t('threadCpuUsage(prev)', () => w.threadCpuUsage({ user: 1, system: 3 }));
t('threadCpuUsage system x', () => w.threadCpuUsage({ user: 0, system: 'x' }));
t('threadCpuUsage 5', () => w.threadCpuUsage(5));
flush('  log');

t('memoryUsage()', () => w.memoryUsage());
t('memoryUsage this', () => w.memoryUsage.call(5));
t('memoryUsage.rss', () => w.memoryUsage.rss());
t('resourceUsage()', () => w.resourceUsage());
flush('  log');

t('loadEnvFile()', () => w.loadEnvFile());
t('loadEnvFile(undefined)', () => w.loadEnvFile(undefined));
t('loadEnvFile(null)', () => w.loadEnvFile(null));
t('loadEnvFile(path)', () => w.loadEnvFile('some.env'));
t('loadEnvFile(buffer)', () => w.loadEnvFile(Buffer.from('b.env')));
t('loadEnvFile(url)', () => w.loadEnvFile(new URL('file:///tmp/u.env')));
t('loadEnvFile(5)', () => w.loadEnvFile(5));
t('loadEnvFile(nul)', () => w.loadEnvFile('a\0b'));
t('loadEnvFile(http url)', () => w.loadEnvFile(new URL('http://x/y')));
flush('  log');

const sub = (m) => print('  published', JSON.stringify(m));
dc.subscribe('process.execve', sub);
t('execve 1', () => w.execve(1));
t('execve args 5', () => w.execve('/bin/x', 5));
t('execve args nul', () => w.execve('/bin/x', ['a', 'b\0']));
t('execve args number', () => w.execve('/bin/x', ['a', 1]));
t('execve env 5', () => w.execve('/bin/x', [], 5));
t('execve env value', () => w.execve('/bin/x', [], { A: 1 }));
t('execve env nul', () => w.execve('/bin/x', [], { 'A\0': 'b' }));
t('execve', () => w.execve('/bin/x', ['x', 'y'], { A: 'a', B: 'b' }));
t('execve no env', () => w.execve('/bin/x', []));
t('execve env getter', () => w.execve('/bin/x', [], { get A() { print('  ', here()); return 'v'; } }));
t('execve args getter', () => {
  const a = ['p', 'q'];
  Object.defineProperty(a, 1, { get() { print('  ', here()); return 'v'; } });
  return w.execve('/bin/x', a);
});
t('execve binding throws', () => pt.wrapProcessMethods({ execve() { throw new Error('native'); } }).execve('/x', []), 2);
dc.unsubscribe('process.execve', sub);
t('execve unsubscribed', () => w.execve('/bin/x', [], {}));
flush('  log');

// kill and exit read the global process: its _kill, exitCode, _exiting and reallyExit.
const { _kill, reallyExit } = process;
let killResult = 0;
const logKill = function (...args) { note(`_kill(${args.map(String).join(',')}) ${this === process}`); return killResult; };
process._kill = logKill;
t('kill(1)', () => w.kill(1));
t('kill(1, 0)', () => w.kill(1, 0));
t('kill(1, 9)', () => w.kill(1, 9));
t('kill(1, "SIGINT")', () => w.kill(1, 'SIGINT'));
t('kill(1, "")', () => w.kill(1, ''));
t('kill("1")', () => w.kill('1'));
t('kill(1.5)', () => w.kill(1.5));
t('kill("x")', () => w.kill('x'));
t('kill(1, "SIGNOPE")', () => w.kill(1, 'SIGNOPE'));
t('kill(1, 9.5)', () => w.kill(1, 9.5));
t('kill(1, {})', () => w.kill(1, {}));
t('kill(1, "toString")', () => w.kill(1, 'toString'));
killResult = -3;
t('kill ESRCH', () => w.kill(1, 'SIGTERM'));
killResult = 0;
t('kill pid valueOf', () => w.kill({ valueOf() { print('  ', here()); return 1; } }), 2);
t('kill sig valueOf', () => w.kill(1, { valueOf() { print('  ', here()); return 1; } }));
process._kill = function () { throw new Error('in _kill'); };
t('kill _kill throws', () => w.kill(1), 2);
delete process._kill;
t('kill no _kill', () => w.kill(1));
process._kill = logKill;
t('process.kill', () => process.kill(2, 'SIGHUP'));
flush('  log');
process._kill = _kill;

const exiting = process._exiting;
process._exiting = true;
process.reallyExit = function (code) { note(`reallyExit(${code}) ${this === process} ${arguments.length}`); };
t('exit()', () => w.exit());
t('exit(3)', () => w.exit(3));
print('  exitCode', process.exitCode);
t('exit(undefined)', () => w.exit(undefined));
print('  exitCode', process.exitCode);
t('exit("x")', () => w.exit('x'));
t('exit(0)', () => w.exit(0));
process.reallyExit = function () { throw new Error('in reallyExit'); };
t('exit reallyExit throws', () => w.exit(), 2);
flush('  log');
process.reallyExit = reallyExit;
process._exiting = exiting;
process.exitCode = undefined;

// buildAllowedFlags: a fresh frozen set, of a fresh class, each call.
const f1 = pt.buildAllowedFlags(), f2 = pt.buildAllowedFlags();
const C = f1.constructor;
print('flags', f1 !== f2, C !== f2.constructor, C !== process.allowedNodeEnvironmentFlags.constructor,
  f1.size === process.allowedNodeEnvironmentFlags.size, Object.isFrozen(f1), Object.isFrozen(C), Object.isFrozen(C.prototype));
print('class', shape(C), Object.getPrototypeOf(C) === Set, Object.getPrototypeOf(C.prototype) === Set.prototype);
print('proto', Reflect.ownKeys(C.prototype).map(String).join(','));
for (const k of Reflect.ownKeys(C.prototype)) {
  const d = Object.getOwnPropertyDescriptor(C.prototype, k);
  print(' ', String(k), d.get ? `get ${shape(d.get)}` : shape(d.value), d.writable, d.enumerable, d.configurable);
}
print('iter', C.prototype[Symbol.iterator] === C.prototype.values, C.prototype.keys === C.prototype.values);
print('own', Reflect.ownKeys(f1).map(String).join(','));
for (const k of ['--max-old-space-size', 'max-old-space-size', 'max_old_space_size', '--max_old_space_size=4',
  '-r', 'r', '--require', '--no-deprecation', 'no-deprecation', '--inspect', '--nope', 'nope', '', '-', '--']) {
  print('  has', JSON.stringify(k), f1.has(k));
}
print('  has 5', f1.has(5), f1.has(), f1.has({ toString() { return '--require'; } }));
t('add', () => f1.add('--x') === f1);
t('delete', () => f1.delete('--require'));
t('clear', () => f1.clear());
print('  size', f1.size === f2.size);
let n = 0;
f1.forEach(function (v, k, s) {
  if (n++ === 0) print('  forEach', v === k, s === f1, this === f2, arguments.length);
}, f2);
print('  forEach count', n === f1.size);
t('forEach throws', () => f1.forEach(() => { throw new Error('cb'); }), 2);
t('forEach not callable', () => f1.forEach(5));
const vals = [...f1.values()];
print('  values', vals.length === f1.size, [...f1].join() === vals.join(), [...f1.keys()].join() === vals.join(),
  [...f1.entries()][0][0] === vals[0]);
t('has other this', () => C.prototype.has.call({}, '--x'));
t('has other this plain', () => C.prototype.has.call({}, 'x'));
t('size other this', () => Object.getOwnPropertyDescriptor(C.prototype, 'size').get.call({}));
t('values other this', () => C.prototype.values.call({}));
t('Set has', () => Set.prototype.has.call(f1, '--require'));
t('new C', () => {
  const c = new C(['--a', 'b']);
  return [c.size, c.has('--a'), c.has('a'), c.has('--b'), Object.isFrozen(c), Reflect.ownKeys(c).length];
});
t('C()', () => C([]));

t('toggleTraceCategoryState(false)', () => pt.toggleTraceCategoryState(false));
t('toggleTraceCategoryState()', () => pt.toggleTraceCategoryState());

// process's own methods are the wrappers node's bootstrap made over the process_methods binding.
t('process.cpuUsage', () => process.cpuUsage({ user: -1 }));
t('process.cpuUsage system', () => process.cpuUsage({ user: 1, system: 'x' }));
t('process.threadCpuUsage', () => process.threadCpuUsage(5));
t('process.kill', () => process.kill('x'));
t('process.kill signal', () => process.kill(process.pid, 'SIGNOPE'));
t('process.execve', () => process.execve(1));
t('process.loadEnvFile', () => process.loadEnvFile('/nonexistent/.env'));
t('process.hrtime', () => process.hrtime([1]));
t('process.hrtime 5', () => process.hrtime(5));
t('process.ref', () => process.ref({ get ref() { throw new Error('g'); } }), 2);
t('process.hrtime getter', () => {
  const a = [0, 0];
  Object.defineProperty(a, 0, { get() { print('  ', here()); return 0; } });
  return process.hrtime(a).length;
});
t('process.cpuUsage getter', () => process.cpuUsage({ get user() { print('  ', here()); return 0; }, system: 0 }).user >= 0);
t('process.memoryUsage', () => Object.keys(process.memoryUsage()).join());
t('process.resourceUsage', () => Object.keys(process.resourceUsage()).join());
t('process.cpuUsage()', () => Object.keys(process.cpuUsage()).join());
for (const k of ['_rawDebug', 'cpuUsage', 'threadCpuUsage', 'resourceUsage', 'memoryUsage', 'kill', 'exit', 'execve',
  'loadEnvFile', 'hrtime', 'ref', 'unref']) {
  print('process.' + k, shape(process[k]));
}
