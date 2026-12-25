'use strict';
// tty without a terminal: isatty, ReadStream and WriteStream as node's constructor functions (their
// shapes, a call without new, the fd checks, a descriptor that is no terminal), their prototype
// methods on other receivers, and internal/tty's getColorDepth and hasColors: the env reads in
// their order, FORCE_COLOR's warning, and the errors, in node's frames.
const tty = require('tty');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { Socket } = require('net');

const frames = (stack) => stack.split('\n').slice(1)
  .filter((l) => l.includes('node:tty') || l.includes('node:internal/tty'))
  .map((l) => l.trim()).join(' | ');
const t = (label, f) => {
  try {
    print(label, 'ok', f());
  } catch (e) {
    print(label, e.name, e.code, e.message, '|', frames(e.stack));
  }
};
const shape = (F) => [F.name, F.length, Object.getOwnPropertyNames(F).join(','),
  Object.getPrototypeOf(F) === Socket, Object.getPrototypeOf(F.prototype) === Socket.prototype,
  ...Reflect.ownKeys(F.prototype).map((k) => {
    const d = Object.getOwnPropertyDescriptor(F.prototype, k);
    const v = d.value;
    return `${String(k)}:${typeof v === 'function' ? `${v.name}/${v.length}` : v}:${d.enumerable}:${d.writable}`;
  })].join(' ');
print(Object.keys(tty).join(','), tty.isatty.name, tty.isatty.length, typeof tty.isatty.prototype);
print(shape(tty.ReadStream));
print(shape(tty.WriteStream));
for (const fd of [-1, 1.5, 2 ** 31, 2 ** 31 - 1, '1', null, undefined, NaN, 1000, {}]) {
  print('isatty', String(fd), tty.isatty(fd));
}
for (const fd of [-1, 1.5, '1', 2 ** 31, null, undefined]) {
  t(`ReadStream ${String(fd)}`, () => new tty.ReadStream(fd));
  t(`WriteStream ${String(fd)}`, () => tty.WriteStream(fd));
}
for (const fd of [{ valueOf() { print('valueOf'); return 1; } }, 1n, Symbol('s'), { valueOf() { throw new Error('vo'); } }]) {
  t(`ReadStream ${typeof fd}`, () => new tty.ReadStream(fd));
  t(`WriteStream ${typeof fd}`, () => tty.WriteStream(fd));
}
t('ReadStream options', () => new tty.ReadStream(-1, { get x() { print('option read'); return 1; } }));
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'tty-'));
const fd = fs.openSync(path.join(dir, 'f'), 'w');
t('ReadStream file', () => tty.ReadStream(fd));
t('WriteStream file', () => new tty.WriteStream(fd));
fs.closeSync(fd);
fs.rmSync(dir, { recursive: true });

const R = tty.ReadStream.prototype;
const W = tty.WriteStream.prototype;
const ev = [];
const show = (x) => (x instanceof Error ? `${x.name}:${x.code}:${x.message}:${x.syscall}:${x.errno}` : String(x));
const fake = (extra) => ({
  emit(...a) {
    ev.push(a.map(show).join(' '));
    return true;
  },
  ...extra,
});
t('setRawMode ok', () => {
  const o = fake({ _handle: { setRawMode(f) { print('raw', f); return 0; } } });
  return R.setRawMode.call(o, 'yes') === o && o.isRaw;
});
t('setRawMode err', () => {
  const o = fake({ isRaw: 'before', _handle: { setRawMode() { return -22; } } });
  return R.setRawMode.call(o, 0) === o && o.isRaw;
});
t('setRawMode no handle', () => R.setRawMode.call(fake({}), 1).isRaw);
t('setRawMode throws', () => R.setRawMode.call(fake({ _handle: { setRawMode() { throw new Error('x'); } } }), 1));
t('setRawMode null', () => R.setRawMode.call(null, 1));
t('setRawMode no fn', () => R.setRawMode.call(fake({ _handle: {} }), 1));
t('setRawMode bad err', () => R.setRawMode.call(fake({ _handle: { setRawMode() { return 'bad'; } } }), 1));
print('events', ev.join(' / '));
ev.length = 0;
const sized = fake({ columns: 1, rows: 2, _handle: { getWindowSize(a) { a[0] = 3; a[1] = 4; return 0; } } });
W._refreshSize.call(sized);
W._refreshSize.call(sized);
print('refresh', sized.columns, sized.rows, ev.join(' / '));
ev.length = 0;
t('refresh err', () => W._refreshSize.call(fake({ columns: 7, _handle: { getWindowSize() { return -9; } } })));
t('refresh {}', () => W._refreshSize.call({}));
print('events', ev.join(' / '));
t('getWindowSize', () => W.getWindowSize.call({ columns: 5, rows: 6 }).join('x'));
const out = {
  write(s, cb) {
    print('write', JSON.stringify(s), typeof cb);
    if (cb) process.nextTick(cb);
    return true;
  },
};
t('cursorTo', () => W.cursorTo.call(out, 3, 4));
t('moveCursor', () => W.moveCursor.call(out, -1, 2, () => print('moved')));
t('clearLine', () => W.clearLine.call(out, 0));
t('clearScreenDown', () => W.clearScreenDown.call(out));
t('cursorTo bad', () => W.cursorTo.call(out, 'a'));
print('isTTY', W.isTTY, R.isTTY, W.getColorDepth === W.getColorDepth, typeof W.hasColors);

process.on('warning', (w) => print('warning', w.name, w.message));
const depth = (env) => W.getColorDepth.call(null, env);
for (const env of [{}, { FORCE_COLOR: '' }, { FORCE_COLOR: '1' }, { FORCE_COLOR: 'true' }, { FORCE_COLOR: '2' },
  { FORCE_COLOR: '3' }, { FORCE_COLOR: '4' }, { FORCE_COLOR: 0 }, { NO_COLOR: '' }, { NODE_DISABLE_COLORS: '1' },
  { TERM: 'dumb' }, { TMUX: '1' }, { CI: '1' }, { CI: '1', GITHUB_ACTIONS: '' }, { CI: '1', CI_NAME: 'codeship' },
  { TEAMCITY_VERSION: '9.1.0' }, { TEAMCITY_VERSION: '8.0' }, { TEAMCITY_VERSION: '10.0' },
  { TERM_PROGRAM: 'iTerm.app' }, { TERM_PROGRAM: 'iTerm.app', TERM_PROGRAM_VERSION: '3.1' },
  { TERM_PROGRAM: 'iTerm.app', TERM_PROGRAM_VERSION: '2.9' }, { TERM_PROGRAM: 'HyperTerm' },
  { TERM_PROGRAM: 'Apple_Terminal' }, { COLORTERM: 'truecolor' }, { COLORTERM: '24bit' },
  { TERM: 'xterm-256color' }, { TERM: 'Konsole' }, { TERM: 'rxvt-unicode-24bit' }, { TERM: 'xterm' },
  { TERM: 'SCREEN' }, { TERM: 'con132x25' }, { TERM: 'vt220' }, { TERM: 'Linux' }, { COLORTERM: 'x' },
  { TERM: 'constructor' }]) {
  print(JSON.stringify(env), depth(env));
}
const reads = [];
const spy = (o) => new Proxy(o, {
  get(target, k, r) {
    reads.push(`get ${String(k)}`);
    return Reflect.get(target, k, r);
  },
  has(target, k) {
    reads.push(`has ${String(k)}`);
    return k in target;
  },
});
for (const env of [{}, { CI: '1' }, { CI: '1', CI_NAME: 'x' }, { TERM: 'xterm' }, { TEAMCITY_VERSION: '9.1' },
  { FORCE_COLOR: '1', NO_COLOR: '', NODE_DISABLE_COLORS: '' }, { FORCE_COLOR: '2', NO_COLOR: '' }]) {
  reads.length = 0;
  const d = depth(spy(env));
  print(JSON.stringify(env), d, reads.join(','));
}
const some = Array.prototype.some;
Array.prototype.some = function(f) {
  print('some', this.length);
  return some.call(this, f);
};
print('patched some', depth({ CI: '1', TRAVIS: '' }));
Array.prototype.some = some;
t('env null', () => depth(null));
t('env throwing', () => depth({ get FORCE_COLOR() { throw new Error('env'); } }));

const has = (...a) => W.hasColors.call(null, ...a);
print(has(16, {}), has({ TERM: 'xterm' }), has(256, { TERM: 'xterm-256color' }), has(2 ** 24, { COLORTERM: 'truecolor' }));
for (const a of [[undefined, { FORCE_COLOR: '3' }], [0, {}], ['16', {}], [1.5, {}], [2 ** 53, {}], [null]]) {
  t(`hasColors ${JSON.stringify(a)}`, () => has(...a));
}

t('TERM toString', () => depth({ TERM: { toString() { print('TERM toString'); return 'xterm'; } } }));
t('TERM symbol', () => depth({ TERM: Symbol('t') }));
t('TEAMCITY throws', () => depth({ TEAMCITY_VERSION: { toString() { throw new Error('tc'); } } }));
t('TERM_PROGRAM_VERSION symbol', () => depth({ TERM_PROGRAM: 'iTerm.app', TERM_PROGRAM_VERSION: Symbol('v') }));
t('has throws', () => depth(new Proxy({}, {
  has(target, k) {
    if (k === 'TEAMCITY_VERSION') throw new Error('has');
    return k in target;
  },
})));
t('CI has throws', () => depth(new Proxy({ CI: 1 }, {
  has(target, k) {
    if (k === 'DRONE') throw new Error('drone');
    return k in target;
  },
})));
t('warning emit throws', () => {
  const emit = process.emitWarning;
  process.emitWarning = () => { throw new Error('emitWarning'); };
  try {
    return depth({ FORCE_COLOR: '3', NO_COLOR: '' });
  } finally {
    process.emitWarning = emit;
  }
});
Object.prototype.zzbig = 3n;
Object.prototype.zzobj = { valueOf() { print('zzobj valueOf'); return 4; } };
Object.defineProperty(Object.prototype, 'zzthrow', { get() { throw new Error('proto getter'); }, configurable: true });
Object.defineProperty(Object.prototype, 'zzthis', {
  get() {
    print('this keys', Object.keys(this).length, Object.getPrototypeOf(this) === Object.prototype);
    return 0;
  },
  configurable: true,
});
t('proto bigint', () => depth({ TERM: 'zzbig' }));
t('proto bigint has', () => has(16, { TERM: 'zzbig' }));
t('proto object has', () => has(16, { TERM: 'zzobj' }));
t('proto getter', () => depth({ TERM: 'ZZTHROW' }));
t('proto this', () => depth({ TERM: 'zzthis' }));
t('proto constructor has', () => has(2, { TERM: 'constructor' }));
for (const k of ['zzbig', 'zzobj', 'zzthrow', 'zzthis']) delete Object.prototype[k];
t('hasColors null env', () => has(16, null));
const platform = Object.getOwnPropertyDescriptor(process, 'platform');
const os2 = require('os');
const release = os2.release;
os2.release = () => {
  print('release called');
  return '10.0.14931.5';
};
Object.defineProperty(process, 'platform', { value: 'win32', configurable: true });
t('win32 first', () => depth({}));
os2.release = release;
t('win32 cached', () => depth({}));
Object.defineProperty(process, 'platform', platform);
t('process.env', () => typeof W.getColorDepth.call(null));
t('env string', () => depth('abc'));
t('env number', () => depth(5));
{
  const some = Array.prototype.some;
  Array.prototype.some = 5;
  t('some not a function', () => depth({ CI: '1' }));
  Array.prototype.some = some;
}
