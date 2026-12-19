'use strict';
// internal/navigator: the navigator global and its Navigator class: the getters' values, kept or
// read each time, their brand checks, the illegal constructor, getNavigatorPlatform's name for each
// platform and arch, and the frames of the errors they throw. Under node it runs with
// --expose-internals; warp's test hands it the module.
const m = globalThis.navigatorModule ?? require('internal/navigator');
const os = require('os');
// The frames up to the first of this file's, with its path as <file>.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    const f = l.slice(3).split(__filename).join('<file>');
    out.push(f);
    if (f.includes('<file>')) break;
  }
  return out.join(' | ');
};
const shape = (f) => typeof f === 'function' ?
  [typeof f, JSON.stringify(f.name), f.length, Object.hasOwn(f, 'prototype')].join(' ') : typeof f;
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message, '|', frames(e));
  }
};
for (const k of Object.keys(m)) print('export', k, shape(m[k]));
print('globals', m.navigator === navigator, m.Navigator === Navigator, navigator instanceof Navigator,
  Object.getPrototypeOf(navigator) === Navigator.prototype, Object.prototype.toString.call(navigator));
print('class', shape(Navigator), Reflect.ownKeys(Navigator).join(), Reflect.ownKeys(navigator).length);
for (const k of Reflect.ownKeys(Navigator.prototype)) {
  const d = Object.getOwnPropertyDescriptor(Navigator.prototype, k);
  print('proto', String(k), Object.keys(d).join(), d.enumerable, d.configurable, shape(d.get ?? d.value), shape(d.set));
}
const keys = [];
for (const k in navigator) keys.push(k);
print('for in', keys.join(), JSON.stringify(navigator), Object.keys(navigator).length);
t('hardwareConcurrency', () => [typeof navigator.hardwareConcurrency, navigator.hardwareConcurrency === os.availableParallelism()].join());
t('language', () => [navigator.language, navigator.language === navigator.language].join());
t('languages', () => [JSON.stringify(navigator.languages), Object.isFrozen(navigator.languages),
  navigator.languages === navigator.languages, Array.isArray(navigator.languages)].join());
t('userAgent', () => navigator.userAgent === `Node.js/${process.version.slice(1, process.version.indexOf('.'))}`);
t('platform', () => navigator.platform === m.getNavigatorPlatform(process.arch, process.platform));
const get = (k) => Object.getOwnPropertyDescriptor(Navigator.prototype, k).get;
for (const k of ['hardwareConcurrency', 'language', 'languages', 'userAgent', 'platform']) {
  t(`${k} on a plain object`, () => get(k).call({}));
}
t('languages on a plain object', () => get('languages').call({ language: 'x' }));
t('new', () => new Navigator());
t('new with arguments', () => new Navigator(Symbol('kInitialize')));
t('call', () => Navigator());
t('subclass', () => new (class extends Navigator {})());
for (const [arch, platform] of [['arm64', 'darwin'], ['x64', 'win32'], ['ia32', 'linux'], ['x64', 'linux'],
  ['arm64', 'linux'], ['ia32', 'freebsd'], ['x64', 'freebsd'], ['arm', 'freebsd'], ['ia32', 'openbsd'],
  ['x64', 'openbsd'], ['arm64', 'openbsd'], ['ia32', 'sunos'], ['x64', 'sunos'], ['ppc64', 'aix'],
  ['arm64', 'android'], ['x64', 'haiku'], [undefined, 'x'], [1, 'y']]) {
  t(`platform ${arch} ${platform}`, () => m.getNavigatorPlatform(arch, platform));
}
t('platform empty', () => m.getNavigatorPlatform('x64', ''));
t('platform number', () => m.getNavigatorPlatform('x64', 5));
t('platform symbol arch', () => m.getNavigatorPlatform(Symbol('a'), 'linux'));
t('platform symbol arch other', () => m.getNavigatorPlatform(Symbol('a'), 'plan9'));
