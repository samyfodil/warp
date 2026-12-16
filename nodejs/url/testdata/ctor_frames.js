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

// fileURLToPath's errors and the reads it makes, in its frame and its posix and win32 helpers'.
const { fileURLToPath } = require('url');
const thrower = (k) => ({ get [k]() { throw new Error(`${k} getter`); } });
const like = (o) => ({ href: 'file:///a', protocol: 'file:', hostname: '', pathname: '/a', ...o });
err('fileURLToPath number', () => fileURLToPath(1));
err('fileURLToPath scheme', () => fileURLToPath('http://a/'));
err('fileURLToPath invalid', () => fileURLToPath('x'));
err('fileURLToPath host', () => fileURLToPath('file://host/a'));
err('fileURLToPath encoded', () => fileURLToPath('file:///a%2fb'));
err('fileURLToPath bad escape', () => fileURLToPath('file:///a%E0'));
err('fileURLToPath windows getter', () => fileURLToPath('file:///a', thrower('windows')));
err('fileURLToPath win32 encoded', () => fileURLToPath('file:///C:/a%5cb', { windows: true }));
err('fileURLToPath win32 relative', () => fileURLToPath('file:///a', { windows: true }));
err('fileURLToPath win32 ok', () => fileURLToPath('file:///C:/a/b', { windows: true }));
err('fileURLToPath like', () => fileURLToPath(like({})));
for (const k of ['protocol', 'hostname', 'pathname']) {
  const o = like({});
  delete o[k];
  err(`fileURLToPath ${k} getter`, () => fileURLToPath(Object.defineProperty(o, k, Object.getOwnPropertyDescriptor(thrower(k), k))));
  const w = like({});
  delete w[k];
  err(`fileURLToPath win32 ${k} getter`, () => fileURLToPath(Object.defineProperty(w, k, Object.getOwnPropertyDescriptor(thrower(k), k)), { windows: true }));
}
