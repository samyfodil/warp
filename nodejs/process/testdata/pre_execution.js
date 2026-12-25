'use strict';
// internal/process/pre_execution: its exports, and what calling them again does once the process
// runs: markBootstrapComplete, loadPreloadModules and initializeFrozenIntrinsics without their
// options; setupUserModules' assertion that no user code ran yet; prepareMainThreadExecution's main
// entry and its steps (another 'warning' listener); prepareWorkerThreadExecution's steps up to its
// main-thread assertion (navigator exposed again); prepareShadowRealmExecution's. Under node it runs
// with --expose-internals; warp's test hands it the module.
const pe = globalThis.preExecutionModule ?? require('internal/process/pre_execution');
// The frames up to the first of this file's, with its path as <file>.
const frames = (stack) => {
  let out = '';
  for (const l of String(stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out += (out ? ' | ' : '') + f;
    if (f.includes('<file>')) break;
  }
  return out;
};
const shape = (v) => typeof v !== 'function' ? `${typeof v} ${String(v)}` :
  `fn ${JSON.stringify(v.name)} ${v.length} [${Reflect.ownKeys(v).map(String).join(' ')}]`;
const t = (label, f) => {
  try {
    print(label, '->', String(f()));
  } catch (e) {
    print(label, 'threw', e?.name, e?.code);
    print('  ', frames(e?.stack));
  }
};
const listeners = () => process.listenerCount('warning');

print('keys', Object.keys(pe).join(','));
for (const k of Object.keys(pe)) print(k, shape(pe[k]), 'prototype' in pe[k]);
print('warning listeners', listeners());
t('markBootstrapComplete', () => pe.markBootstrapComplete());
t('loadPreloadModules', () => pe.loadPreloadModules());
t('initializeFrozenIntrinsics', () => pe.initializeFrozenIntrinsics());
t('setupUserModules', () => pe.setupUserModules());
t('prepareMainThreadExecution', () => pe.prepareMainThreadExecution(true, false) === process.argv[1]);
t('prepareMainThreadExecution no expand', () => pe.prepareMainThreadExecution(false, false));
print('warning listeners', listeners());
process.exitCode = 3;
t('prepareWorkerThreadExecution', () => pe.prepareWorkerThreadExecution());
print('exitCode', process.exitCode, process._exiting);
print('warning listeners', listeners());
const nav = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
print('navigator', typeof nav.get, typeof nav.set, nav.enumerable, nav.configurable, typeof navigator,
  Object.getOwnPropertyDescriptor(globalThis, 'Navigator')?.enumerable);
t('prepareShadowRealmExecution', () => pe.prepareShadowRealmExecution());
print('warning listeners', listeners());
