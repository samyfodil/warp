// internal/util/colors, node's lib/internal/util/colors.js: its exports' shapes, shouldColorize over
// streams and FORCE_COLOR, refresh, and the frames of what is thrown through them. Under node it runs
// with --expose-internals; warp's test hands it the module.
const colors = globalThis.internalColors ?? require('internal/util/colors');
Error.stackTraceLimit = 50;
const frames = (e) => {
  const out = [];
  for (let l of String(e && e.stack).split('\n').map((s) => s.trim())) {
    if (!l.startsWith('at ')) continue;
    l = l.slice(3);
    if (/^(show|main) /.test(l)) break;
    out.push(l.includes('node:') ? l : (/^(?:async |new )?(\S+) \(/.exec(l) || [, '<anonymous>'])[1]);
  }
  return out.join(' | ');
};
const head = (e) => String(e && e.stack).split('\n')[0];
const str = (v) => (typeof v === 'string' ? JSON.stringify(v) : typeof v === 'symbol' ? v.toString() : String(v));
const show = (label, f) => {
  try {
    print(label, 'ok', str(f()));
  } catch (e) {
    print(label, head(e), '|', frames(e));
  }
};
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const v = (x) => (typeof x === 'function' ? 'fn:' + x.name : str(x));
  return Object.keys(d).map((x) => `${x}=${v(d[x])}`).join(',');
};
const isCtor = (f) => {
  try {
    Reflect.construct(String, [], f);
    return true;
  } catch {
    return false;
  }
};
const shape = (f) => `${typeof f} ${f.name} ${f.length} own:${Reflect.ownKeys(f).map(String).join('/')} ctor:${isCtor(f)}`;
const codes = () => ['blue', 'green', 'white', 'yellow', 'red', 'gray', 'clear', 'reset', 'hasColors']
  .map((k) => `${k}=${str(colors[k])}`).join(' ');

function main() {
  delete process.env.FORCE_COLOR;
  print('keys', Reflect.ownKeys(colors).map(String).join(','));
  for (const k of Reflect.ownKeys(colors)) {
    const v = colors[k];
    print('export', String(k), desc(colors, k), typeof v === 'function' ? shape(v) : str(v));
  }
  print('proto', Object.getPrototypeOf(colors) === Object.prototype, Object.isExtensible(colors));
  print('codes', codes());

  const depth = (d) => ({ isTTY: true, getColorDepth() { print('getColorDepth', this === undefined, arguments.length); return d; } });
  const streams = [
    ['undefined', undefined], ['null', null], ['empty', {}], ['isTTY 0', { isTTY: 0 }], ['isTTY empty', { isTTY: '' }],
    ['isTTY NaN', { isTTY: NaN }], ['isTTY null', { isTTY: null }], ['isTTY false', { isTTY: false }],
    ['isTTY yes', { isTTY: 'yes' }], ['isTTY true', { isTTY: true }], ['isTTY 1n', { isTTY: 1n }],
    ['depth not fn', { isTTY: true, getColorDepth: 5 }], ['depth null', { isTTY: true, getColorDepth: null }],
    ['depth 8', depth(8)], ['depth 2', depth(2)], ['depth 3', depth(3)], ['depth "3"', depth('3')],
    ['depth "x"', depth('x')], ['depth 2n', depth(2n)], ['depth 3n', depth(3n)], ['depth NaN', depth(NaN)],
    ['depth obj', depth({ valueOf() { print('depth valueOf'); return 4; } })],
    ['string', 'str'], ['number', 5], ['true', true], ['symbol', Symbol('s')], ['function', function f() {}],
    ['tty fn', Object.assign(function g() {}, { isTTY: 1 })],
  ];
  for (const [label, s] of streams) show(`should ${label}`, () => colors.shouldColorize(s));
  show('should no args', () => colors.shouldColorize());
  show('should this', () => colors.shouldColorize.call(null, { isTTY: true }));
  show('should getter isTTY', () => colors.shouldColorize({ get isTTY() { print('isTTY get'); return 1; } }));
  show('should getter depth', () => colors.shouldColorize({
    isTTY: true,
    get getColorDepth() { print('getColorDepth get'); return () => 9; },
  }));
  show('should isTTY throws', () => colors.shouldColorize({ get isTTY() { throw new Error('tty'); } }));
  show('should depth throws', () => colors.shouldColorize({ isTTY: true, getColorDepth() { throw new Error('depth'); } }));
  show('should depth getter throws', () => colors.shouldColorize({ isTTY: true, get getColorDepth() { throw new Error('dg'); } }));
  show('should depth symbol', () => colors.shouldColorize(depth(Symbol('d'))));
  show('should depth valueOf throws', () => colors.shouldColorize(depth({ valueOf() { throw new Error('vo'); } })));
  show('should proxy', () => colors.shouldColorize(new Proxy({}, {
    get(t, k) { print('proxy get', String(k)); return k === 'isTTY' ? true : undefined; },
  })));

  for (const fc of ['0', '1', '2', '3', '', 'true', 'false', 'x']) {
    process.env.FORCE_COLOR = fc;
    show(`force ${JSON.stringify(fc)}`, () => [colors.shouldColorize({ isTTY: false }), colors.shouldColorize(undefined)].join(','));
  }
  process.env.FORCE_COLOR = '3';
  show('force depth not called', () => colors.shouldColorize(depth(1)));
  delete process.env.FORCE_COLOR;
  show('force deleted', () => colors.shouldColorize(depth(1)));

  const real = colors.shouldColorize;
  colors.shouldColorize = function shouldColorize(s) {
    print('patched', s === process.stderr, this === colors, arguments.length);
    return 1;
  };
  show('refresh patched', () => colors.refresh());
  print('codes', codes());
  print('keys after', Reflect.ownKeys(colors).map(String).join(','));
  colors.shouldColorize = () => 0;
  show('refresh off', () => colors.refresh.call({ other: true }));
  print('codes', codes());
  colors.shouldColorize = 7;
  show('refresh not function', () => colors.refresh());
  colors.shouldColorize = () => { throw new Error('sc'); };
  show('refresh throws', () => colors.refresh());
  colors.shouldColorize = () => true;
  Object.defineProperty(colors, 'gray', { value: 'G', writable: false, configurable: true });
  show('refresh read only', () => colors.refresh());
  print('codes', codes());
  Object.defineProperty(colors, 'gray', { value: '', writable: true, configurable: true });
  Object.defineProperty(colors, 'hasColors', { set(v) { print('hasColors set', v); }, configurable: true });
  show('refresh setter', () => colors.refresh());
  Object.defineProperty(colors, 'hasColors', { value: false, writable: true, enumerable: true, configurable: true });
  colors.shouldColorize = real;
  const unbound = colors.refresh;
  show('refresh unbound', () => unbound());
  print('codes', codes());
  process.env.FORCE_COLOR = '1';
  show('refresh force 1', () => colors.refresh());
  print('codes', codes());
  process.env.FORCE_COLOR = '3';
  show('refresh force 3', () => colors.refresh());
  print('codes', codes());
  delete process.env.FORCE_COLOR;
  show('refresh back', () => colors.refresh());
  print('codes', codes());
  show('new shouldColorize', () => new colors.shouldColorize({}));
  show('new refresh', () => new colors.refresh());
}
main();
