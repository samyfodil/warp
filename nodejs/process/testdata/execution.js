'use strict';
// internal/process/execution: its exports and their identities with process's; tryGetCwd, also when
// process.cwd() throws; setUncaughtExceptionCaptureCallback's checks and frames and the capture
// callback in process._fatalException; readStdin over a stand-in stdin; evalScript as `node -e` runs
// a script (its module, globals, wrapper and frames) and a module (by syntax detection); and
// evalModuleEntryPoint. Under node it runs with --expose-internals; warp's test hands it the module.
const ex = globalThis.executionModule ?? require('internal/process/execution');
const path = require('path');
const { EventEmitter } = require('events');
// The frames up to the n-th of this file's (the first by default), with its path as <file>.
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
const t = (label, f, n) => {
  try {
    print(label, '->', String(f()));
  } catch (e) {
    print(label, 'threw', e?.name, e?.code, e?.message);
    print('  ', frames(e?.stack, n));
  }
};
const cwdURL = require('url').pathToFileURL(process.cwd()).href;
const clean = (s) => String(s).split(cwdURL).join('<cwdURL>').split(process.cwd()).join('<cwd>');

print('keys', Object.keys(ex).join(','));
for (const k of Object.keys(ex)) print(k, shape(ex[k]), 'prototype' in ex[k]);
print('same as process', ex.setUncaughtExceptionCaptureCallback === process.setUncaughtExceptionCaptureCallback,
  ex.hasUncaughtExceptionCaptureCallback === process.hasUncaughtExceptionCaptureCallback,
  ex.onGlobalUncaughtException === process._fatalException);

// tryGetCwd: process.cwd(), else the executable's directory.
t('tryGetCwd', () => ex.tryGetCwd() === process.cwd());
{
  const cwd = process.cwd;
  const dirname = path.dirname;
  process.cwd = function () { print('  cwd', this === process, here()); throw new Error('gone'); };
  path.dirname = function (p) { print('  dirname', p === process.execPath, here()); return dirname(p); };
  try {
    t('tryGetCwd cwd throws', () => ex.tryGetCwd() === dirname(process.execPath));
  } finally {
    process.cwd = cwd;
    path.dirname = dirname;
  }
}

// setUncaughtExceptionCaptureCallback.
t('has', () => ex.hasUncaughtExceptionCaptureCallback());
t('set 5', () => ex.setUncaughtExceptionCaptureCallback(5));
t('set undefined', () => ex.setUncaughtExceptionCaptureCallback());
const seen = [];
const capture = (e) => { seen.push(e.message); print('  capture', e.message, here()); };
t('set fn', () => ex.setUncaughtExceptionCaptureCallback(capture));
t('has set', () => process.hasUncaughtExceptionCaptureCallback());
t('set again', () => process.setUncaughtExceptionCaptureCallback(() => {}));
{
  const monitor = (e, type) => print('  monitor', e.message, type, here());
  process.on('uncaughtExceptionMonitor', monitor);
  t('_fatalException captured', () => process._fatalException(new Error('one'), false));
  t('_fatalException captured promise', () => process._fatalException(new Error('two'), true));
  process.off('uncaughtExceptionMonitor', monitor);
}
t('set null', () => ex.setUncaughtExceptionCaptureCallback(null));
t('has cleared', () => ex.hasUncaughtExceptionCaptureCallback());
{
  const listener = (e, type) => print('  uncaughtException', e.message, type, here());
  process.on('uncaughtException', listener);
  t('_fatalException listener', () => process._fatalException(new Error('three'), false));
  process.off('uncaughtException', listener);
}
t('capture throws', () => {
  ex.setUncaughtExceptionCaptureCallback(() => { throw new Error('inner'); });
  try {
    return process._fatalException(new Error('four'), false);
  } finally {
    ex.setUncaughtExceptionCaptureCallback(null);
  }
}, 2);

// readStdin over a stand-in process.stdin.
{
  const desc = Object.getOwnPropertyDescriptor(process, 'stdin');
  const fake = new EventEmitter();
  fake.setEncoding = function (enc) { print('  setEncoding', enc, this === fake, here()); };
  const on = fake.on;
  fake.on = function (name, fn) { print('  on', name, shape(fn), here()); return on.call(this, name, fn); };
  Object.defineProperty(process, 'stdin', { value: fake, configurable: true });
  try {
    t('readStdin', () => ex.readStdin((code) => print('  code', JSON.stringify(code), here())));
    fake.emit('data', 'ab');
    fake.emit('data', 'c');
    fake.emit('end');
    t('readStdin no setEncoding', () => {
      fake.setEncoding = 5;
      return ex.readStdin(() => {});
    });
  } finally {
    Object.defineProperty(process, 'stdin', desc);
  }
}

// evalScript: the script runs as [eval] with module, exports, __dirname, require and __filename on
// the global object, through a wrapper module.
const globals = ['module', 'exports', '__dirname', 'require', '__filename'];
const saved = globals.map((k) => Object.getOwnPropertyDescriptor(globalThis, k));
const restore = () => globals.forEach((k, i) => {
  if (saved[i]) Object.defineProperty(globalThis, k, saved[i]);
  else delete globalThis[k];
});
globalThis.report = (...a) => print(...a.map(clean));
globalThis.stackOf = (e) => clean(frames(e.stack));
t('evalScript', () => ex.evalScript('[eval]', `
  report('  module', module.id, module.filename, module.paths[0], module.loaded, module.parent);
  report('  exports', exports === module.exports, __dirname, __filename, typeof require, require.main);
  report('  this', this === globalThis, typeof globalThis.module);
  1 + 1;
`, false, false));
restore();
t('evalScript throws', () => ex.evalScript('[eval]', 'null.x', false, false), 2);
restore();
t('evalScript syntax', () => ex.evalScript('[eval]', 'let let = 1', false, false), 2);
restore();
t('evalScript named', () => ex.evalScript('[named]', 'report("  named", __filename, module.id)', false, false));
restore();
t('evalScript frames', () => ex.evalScript('[eval]', 'report("  frames", stackOf(new Error()))', false, false));
restore();
{
  const m = { tag: 'orig' };
  globalThis.module = m;
  t('evalScript origModule', () => ex.evalScript('[eval]', 'report("  inner", module.id)', false, false));
  print('  module after', globalThis.module === m);
  restore();
}
// Detection compiles the script without the CommonJS wrapper's parameters: declaring one of their
// names is no conflict, and the code stays a script.
t('evalScript wrapper name', () => ex.evalScript('[eval]', 'const __dirname = 1; report("  this", typeof this)', false, false));
restore();

// Modules: evalModuleEntryPoint, and evalScript of a script with module syntax.
t('evalModuleEntryPoint print', () => ex.evalModuleEntryPoint('1', true));
let p1, p2;
t('evalModuleEntryPoint', () => {
  p1 = ex.evalModuleEntryPoint('report("  esm", import.meta.url, typeof require); export const x = 1;', false);
  return p1 instanceof Promise;
});
t('evalScript module syntax', () => {
  p2 = ex.evalScript('[eval]', 'import "fs"; report("  esm2", import.meta.url);', false, false);
  return p2 instanceof Promise;
});
Promise.all([p1, p2]).then((v) => print('settled', v.map(String).join()), (e) => print('rejected', e.message));
