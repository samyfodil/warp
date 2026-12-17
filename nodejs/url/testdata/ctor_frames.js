// The frames node's stack traces show for the errors URL's constructor throws, and for code its
// conversion of the arguments runs.
const keep = (l) => l.includes('node:internal/url');
const stack = (e) => String(e.stack).split('\n').slice(1).map((l) => l.trim()).map((l) => keep(l) ? l : 'user')
  .slice(0, 3).join(' | ');
const err = (label, f) => {
  try {
    print(label, 'ok', String(f()));
  } catch (e) {
    print(label, e.name, e.code, String(e.message).split('\n')[0], '|', stack(e));
  }
};

err('no args', () => new URL());
err('symbol input', () => new URL(Symbol('s')));
err('symbol base', () => new URL('x', Symbol('s')));
err('invalid', () => new URL('x'));
err('invalid with base', () => new URL('x', 'y'));
err('throwing toString', () => new URL({ toString() { throw new Error('boom'); } }));
err('throwing base toString', () => new URL('/a', { toString() { throw new Error('boom'); } }));
const seen = [];
err('toString frames', () => new URL({
  toString() {
    seen.push(stack(new Error()));
    return 'http://a/';
  },
}, {
  toString() {
    seen.push(stack(new Error()));
    return 'http://b/';
  },
}));
print(seen.join('\n'));
err('ok', () => new URL('/p?q', 'http://h'));

// fileURLToPath's errors and the reads it makes, in its frame and its posix and win32 helpers'. The
// posix cases say windows: false, so each OS takes the same helper; the host error names the OS.
const { fileURLToPath } = require('url');
const posix = { windows: false };
const thrower = (k) => ({ get [k]() { throw new Error(`${k} getter`); } });
const like = (o) => ({ href: 'file:///a', protocol: 'file:', hostname: '', pathname: '/a', ...o });
const os = (f) => () => {
  try {
    return f();
  } catch (e) {
    e.message = e.message.split(`empty on ${process.platform}`).join('empty on <platform>');
    throw e;
  }
};
err('fileURLToPath number', () => fileURLToPath(1));
err('fileURLToPath scheme', () => fileURLToPath('http://a/'));
err('fileURLToPath invalid', () => fileURLToPath('x'));
err('fileURLToPath host', os(() => fileURLToPath('file://host/a', posix)));
err('fileURLToPath encoded', () => fileURLToPath('file:///a%2fb', posix));
err('fileURLToPath bad escape', () => fileURLToPath('file:///a%E0', posix));
err('fileURLToPath windows getter', () => fileURLToPath('file:///a', thrower('windows')));
err('fileURLToPath win32 encoded', () => fileURLToPath('file:///C:/a%5cb', { windows: true }));
err('fileURLToPath win32 relative', () => fileURLToPath('file:///a', { windows: true }));
err('fileURLToPath win32 ok', () => fileURLToPath('file:///C:/a/b', { windows: true }));
err('fileURLToPath like', () => fileURLToPath(like({}), posix));
for (const k of ['protocol', 'hostname', 'pathname']) {
  for (const windows of [false, true]) {
    const o = like({});
    delete o[k];
    Object.defineProperty(o, k, Object.getOwnPropertyDescriptor(thrower(k), k));
    err(`fileURLToPath${windows ? ' win32' : ''} ${k} getter`, () => fileURLToPath(o, { windows }));
  }
}
