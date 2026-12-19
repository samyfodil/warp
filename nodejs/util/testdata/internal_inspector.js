'use strict';
// internal/util/inspector: isUsingInspector's answer for an execArgv (kept per array, NODE_OPTIONS
// read too) and the RegExp statics its match leaves, getInspectPort's ports (process.debugPort plus
// an offset that grows, wrapped past 65535) and their validation, isInspectorMessage,
// installConsoleExtensions' require, and the frames of the errors they throw. Under node it runs
// with --expose-internals; warp's test hands it the module.
const m = globalThis.inspectorUtil ?? require('internal/util/inspector');
const path = require('path');
delete process.env.NODE_OPTIONS;
// The frames up to the first of this file's after a node frame, with its path as <file>.
const frames = (e) => {
  const out = [];
  let node = false;
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out.push(f);
    if (f.includes('node:')) node = true;
    else if (node && f.includes('<file>')) break;
  }
  return out.join(' | ');
};
const shape = (f) => typeof f === 'function' ?
  [typeof f, JSON.stringify(f.name), f.length, Object.hasOwn(f, 'prototype')].join(' ') : typeof f;
for (const k of Object.keys(m)) print('export', k, shape(m[k]));
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message, '|', frames(e));
  }
};
t('default', () => m.isUsingInspector());
t('inspect', () => m.isUsingInspector(['--inspect']));
print('statics', JSON.stringify([RegExp.lastMatch, RegExp.input, RegExp.leftContext, RegExp.rightContext]));
t('inspect-brk', () => m.isUsingInspector(['x', '--inspect-brk=0']));
t('debug-port', () => m.isUsingInspector(['--debug-port=1']));
t('none', () => m.isUsingInspector(['--expose-internals', 'x']));
print('statics after none', JSON.stringify([RegExp.lastMatch, RegExp.input]));
const kept = ['x'];
t('kept', () => [m.isUsingInspector(kept), (kept.push('--inspect'), m.isUsingInspector(kept)), m.isUsingInspector(kept.slice())].join());
t('array-like', () => m.isUsingInspector({ length: 1, 0: '--inspect' }));
t('to string', () => m.isUsingInspector([{ toString() { return '--inspect-port=1'; } }]));
t('throwing arg', () => m.isUsingInspector([{ toString: function argToString() { throw new Error('arg'); } }]));
t('string execArgv', () => m.isUsingInspector('--inspect'));
t('null execArgv', () => m.isUsingInspector(null));
process.env.NODE_OPTIONS = '--max-old-space-size=100 --inspect';
t('node options', () => m.isUsingInspector([]));
delete process.env.NODE_OPTIONS;
t('node options gone', () => m.isUsingInspector([]));
t('port fn', () => m.getInspectPort(() => 9300));
t('port fn string', () => m.getInspectPort(() => '9301'));
const base = process.debugPort;
t('port next', () => [m.getInspectPort(), m.getInspectPort(undefined), m.getInspectPort(null)].map((p) => p - base).join());
process.debugPort = 65534;
t('port wrap', () => [m.getInspectPort(), m.getInspectPort()].join());
process.debugPort = base;
t('port given', () => m.getInspectPort(1234));
t('port string', () => JSON.stringify(m.getInspectPort('1234')));
t('port bad', () => m.getInspectPort(70000));
t('port negative', () => m.getInspectPort(-1));
t('port object', () => m.getInspectPort({}));
t('port fn throws', () => m.getInspectPort(function thrower() { throw new Error('fn'); }));
t('port fn bad', () => m.getInspectPort(() => 'x'));
t('message', () => [m.isInspectorMessage('Debugger attached'), m.isInspectorMessage('x')].join());
const api = {};
t('console require', () => {
  m.installConsoleExtensions(api);
  const r = api.require;
  return [typeof r, r.name, r('path') === path, typeof r.resolve, typeof r.cache,
    r.resolve.paths('x')[0] === path.join(process.cwd(), 'node_modules'), Object.keys(api).join()].join();
});
const kept2 = api.require;
t('console require kept', () => (m.installConsoleExtensions(api), api.require === kept2));
t('console require present', () => { const o = { require: 1 }; m.installConsoleExtensions(o); return o.require; });
t('console null', () => m.installConsoleExtensions(null));
t('console frozen', () => m.installConsoleExtensions(Object.freeze({})));
