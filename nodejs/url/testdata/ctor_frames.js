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
