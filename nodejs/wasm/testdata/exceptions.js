// WebAssembly.Tag, JSTag and Exception against node, recorded with --experimental-wasm-exnref (node 23's
// V8 has try_table and exnref behind it; node 24 ships them): tags made in JS, imported, exported and
// re-exported; wasm exceptions escaping to JS and JS ones crossing wasm, caught by tag, by catch_all and
// by JSTag, rethrown by reference, each escaping as the object it was.
const log = (...a) => print(require('util').format(...a));
const err = (e) => `${e.constructor.name} ${e.message}`;
const attempt = (label, f) => { try { log(label, f()); } catch (e) { log(label, 'threw', err(e)); } };

const uleb = (n) => { const o = []; do { let b = n & 0x7f; n >>>= 7; if (n) b |= 0x80; o.push(b); } while (n); return o; };
const str = (s) => { const b = [...Buffer.from(s)]; return [...uleb(b.length), ...b]; };
const vec = (items) => [...uleb(items.length), ...items.flat()];
const sec = (id, body) => [id, ...uleb(body.length), ...body];
const T = { i32: 0x7f, i64: 0x7e, f32: 0x7d, f64: 0x7c, externref: 0x6f, exnref: 0x69 };
function mod({ types = [], imports = [], funcs = [], tags = [], exports = [], code = [] }) {
  const b = [0, 0x61, 0x73, 0x6d, 1, 0, 0, 0];
  if (types.length) b.push(...sec(1, vec(types.map(([p, r]) => [0x60, ...vec(p.map((x) => [x])), ...vec(r.map((x) => [x]))]))));
  if (imports.length) b.push(...sec(2, vec(imports.map(([m, n, desc]) => [...str(m), ...str(n), ...desc]))));
  if (funcs.length) b.push(...sec(3, vec(funcs.map((t) => uleb(t)))));
  if (tags.length) b.push(...sec(13, vec(tags.map((t) => [0, ...uleb(t)]))));
  if (exports.length) b.push(...sec(7, vec(exports.map(([n, k, i]) => [...str(n), k, ...uleb(i)]))));
  if (code.length) b.push(...sec(10, vec(code.map((body) => { const f = [0, ...body, 0x0b]; return [...uleb(f.length), ...f]; }))));
  return new Uint8Array(b);
}
const W = WebAssembly;
const f64 = (x) => [0x44, ...new Uint8Array(new Float64Array([x]).buffer)];
const tryTable = (catches, body) => [0x1f, 0x40, ...vec(catches), ...body, 0x0b];

// Types: 0 (i32)->(), 1 ()->(), 2 ()->i32, 3 (externref)->(), 4 ()->externref, 5 (i32,f64)->().
// Imports: function 0 js.thrower, tag 0 js.jstag (externref), tag 1 js.itag (i32). Tags 2 own (i32)
// and 3 pair (i32, f64) are the module's.
const bytes = mod({
  types: [[[T.i32], []], [[], []], [[], [T.i32]], [[T.externref], []], [[], [T.externref]], [[T.i32, T.f64], []]],
  imports: [['js', 'thrower', [0, 1]], ['js', 'jstag', [4, 0, 3]], ['js', 'itag', [4, 0, 0]]],
  funcs: [0, 2, 2, 4, 1, 3, 0, 2],
  tags: [0, 5],
  exports: [['throwOwn', 0, 1], ['catchAll', 0, 2], ['catchTag', 0, 3], ['catchJS', 0, 4], ['rethrow', 0, 5], ['throwJS', 0, 6],
    ['throwPair', 0, 7], ['catchOwn', 0, 8], ['own', 4, 2], ['pair', 4, 3], ['itag', 4, 1], ['jstag', 4, 0]],
  code: [
    [0x20, 0, 0x08, 2],
    [0x02, 0x40, ...tryTable([[2, 0]], [0x10, 0]), 0x41, 0, 0x0f, 0x0b, 0x41, 1],
    [0x02, T.i32, ...tryTable([[0, 1, 0]], [0x10, 0]), 0x41, 0x7f, 0x0f, 0x0b],
    [0x02, T.externref, ...tryTable([[0, 0, 0]], [0x10, 0]), 0xd0, T.externref, 0x0f, 0x0b],
    [0x02, T.exnref, ...tryTable([[3, 0]], [0x10, 0]), 0x0f, 0x0b, 0x0a],
    [0x20, 0, 0x08, 0],
    [0x20, 0, ...f64(2.5), 0x08, 3],
    [0x02, T.i32, ...tryTable([[0, 2, 0]], [0x41, 42, 0x10, 1]), 0x41, 0x7f, 0x0f, 0x0b],
  ],
});

const keys = (o) => Object.getOwnPropertyNames(o).join();
log('Tag', keys(W.Tag), keys(W.Tag.prototype), Object.prototype.toString.call(W.Tag.prototype));
log('Exception', keys(W.Exception), keys(W.Exception.prototype), Object.prototype.toString.call(W.Exception.prototype),
  Object.getPrototypeOf(W.Exception.prototype) === Object.prototype, W.Exception.prototype.getArg.length, W.Exception.prototype.is.length);
log('JSTag', W.JSTag instanceof W.Tag, Object.prototype.toString.call(W.JSTag), keys(W.JSTag),
  JSON.stringify(Object.getOwnPropertyDescriptor(W, 'JSTag')));

attempt('Tag no new', () => W.Tag({ parameters: [] }));
attempt('Tag no arg', () => new W.Tag());
attempt('Tag number', () => new W.Tag(1));
attempt('Tag no parameters', () => new W.Tag({}));
attempt('Tag parameters 5', () => new W.Tag({ parameters: 5 }));
attempt('Tag bad type', () => new W.Tag({ parameters: ['x'] }));
attempt('Tag all types', () => String(new W.Tag({ parameters: ['i32', 'i64', 'f32', 'f64', 'externref', 'anyfunc', 'funcref'] })));
attempt('Tag v128', () => String(new W.Tag({ parameters: ['v128'] })));
attempt('Tag exnref', () => String(new W.Tag({ parameters: ['exnref'] })));
attempt('Tag iterable', () => String(new W.Tag({ parameters: new Set(['i32']) })));
for (const length of [1001, 1000, -1, 'x', 2.7, 2 ** 33]) attempt('Tag length ' + length, () => String(new W.Tag({ parameters: { length } })));
attempt('Tag array-like', () => String(new W.Tag({ parameters: { length: '2', 0: 'i32', 1: 'f64' } })));

const itag = new W.Tag({ parameters: ['i32'] });
const ltag = new W.Tag({ parameters: ['i64', 'externref'] });
attempt('Exception no new', () => W.Exception(itag, [1]));
attempt('Exception no arg', () => new W.Exception());
attempt('Exception not tag', () => new W.Exception({}, []));
attempt('Exception no payload', () => new W.Exception(itag));
attempt('Exception payload 5', () => new W.Exception(itag, 5));
attempt('Exception short', () => new W.Exception(itag, []));
attempt('Exception long', () => new W.Exception(itag, [1, 2]));
attempt('Exception JSTag', () => new W.Exception(W.JSTag, [1]));
attempt('Exception coerce', () => new W.Exception(itag, ['7']).getArg(itag, 0));
attempt('Exception i64 number', () => new W.Exception(ltag, [1, null]));
const lx = new W.Exception(ltag, [2n ** 63n, { k: 1 }]);
log('Exception i64', lx.getArg(ltag, 0), lx.getArg(ltag, 1));
const plain = new W.Exception(itag, [3]);
log('plain', 'stack' in plain, keys(plain), plain instanceof Error, Object.prototype.toString.call(plain), plain.is(itag), plain.is(ltag));
const traced = new W.Exception(itag, [3], { traceStack: true });
log('traced', keys(traced), typeof traced.stack, JSON.stringify(Object.getOwnPropertyDescriptor(traced, 'stack') && Object.keys(Object.getOwnPropertyDescriptor(traced, 'stack'))));
log('traced false', keys(new W.Exception(itag, [3], { traceStack: false })));
attempt('is not tag', () => plain.is({}));
attempt('getArg not tag', () => plain.getArg({}, 0));
attempt('getArg other tag', () => plain.getArg(ltag, 0));
attempt('getArg index', () => plain.getArg(itag, 1));
attempt('getArg index -1', () => plain.getArg(itag, -1));
attempt('getArg index str', () => plain.getArg(itag, '0'));
attempt('is receiver', () => W.Exception.prototype.is.call({}, itag));

const m = new W.Module(bytes);
log('module', JSON.stringify(W.Module.imports(m)), JSON.stringify(W.Module.exports(m)));
let throwing;
const thrower = () => { throw throwing; };
attempt('link not tag', () => new W.Instance(m, { js: { thrower, jstag: W.JSTag, itag: 5 } }));
attempt('link type', () => new W.Instance(m, { js: { thrower, jstag: W.JSTag, itag: ltag } }));
attempt('link jstag type', () => new W.Instance(m, { js: { thrower, jstag: itag, itag } }));
const e = new W.Instance(m, { js: { thrower, jstag: W.JSTag, itag } }).exports;
log('exports', Object.keys(e).join(), e.itag === itag, e.jstag === W.JSTag, e.own instanceof W.Tag, e.own === e.pair, String(e.own));

const caught = (f) => { try { f(); return 'returned'; } catch (x) { return x; } };
const own = caught(() => e.throwOwn(7));
log('throwOwn', own instanceof W.Exception, own.is(e.own), own.is(itag), own.getArg(e.own, 0), 'stack' in own, keys(own));
const pair = caught(() => e.throwPair(3));
log('throwPair', pair.getArg(e.pair, 0), pair.getArg(e.pair, 1));
attempt('pair other tag', () => pair.getArg(e.own, 0));
attempt('pair index', () => pair.getArg(e.pair, 2));
log('catchOwn', e.catchOwn());

const obj = { o: 1 };
const ix = new W.Exception(itag, [9]);
const ox = new W.Exception(e.own, [9]);
const outcome = (f, v) => {
  const is = (x) => (x === v ? 'it' : x !== null && typeof x === 'object' ? 'another' : String(x));
  try { return 'returned ' + is(f()); } catch (x) { return 'threw ' + is(x); }
};
for (const [label, v] of [['object', obj], ['string', 'str'], ['itag', ix], ['own', ox], ['wasm own', own]]) {
  throwing = v;
  log(label, outcome(() => e.catchAll(), v), outcome(() => e.catchTag(), v), outcome(() => e.catchJS(), v), outcome(() => e.rethrow(), v));
}
throwing = 5;
log('catchJS number', e.catchJS());
throwing = null;
log('catchJS null', e.catchJS());
throwing = undefined;
log('undefined', e.catchJS(), outcome(() => e.rethrow(), undefined));
log('throwJS', caught(() => e.throwJS(obj)) === obj, caught(() => e.throwJS(null)), caught(() => e.throwJS(undefined)));
throwing = own;
log('own back', caught(() => e.rethrow()) === own, caught(() => e.catchTag()) === own);

// The legacy instructions, which Emscripten emits for C++ exceptions: try, catch, catch_all,
// rethrow and delegate. Imports: function 0 js.thrower, tag 0 js.itag; tag 1 own is the module's.
const legacy = new W.Instance(new W.Module(mod({
  types: [[[T.i32], []], [[], [T.i32]], [[], []]],
  imports: [['js', 'thrower', [0, 2]], ['js', 'itag', [4, 0, 0]]],
  funcs: [1, 1, 2, 1, 1],
  tags: [0],
  exports: [['own', 0, 1], ['all', 0, 2], ['rethrow', 0, 3], ['delegate', 0, 4], ['itag', 0, 5]],
  code: [
    [0x06, T.i32, 0x41, 42, 0x08, 1, 0x07, 1, 0x0b],
    [0x06, T.i32, 0x10, 0, 0x41, 0, 0x19, 0x41, 7, 0x0b],
    [0x06, 0x40, 0x10, 0, 0x19, 0x09, 0, 0x0b],
    [0x06, T.i32, 0x06, T.i32, 0x41, 5, 0x08, 1, 0x18, 0, 0x07, 1, 0x41, 0xe4, 0, 0x6a, 0x0b],
    [0x06, T.i32, 0x10, 0, 0x41, 0, 0x07, 0, 0x0b],
  ],
})), { js: { thrower: () => { throw throwing; }, itag } }).exports;
log('legacy own', legacy.own(), 'delegate', legacy.delegate());
for (const [label, v] of [['object', obj], ['itag', ix], ['own', ox]]) {
  throwing = v;
  log('legacy', label, outcome(() => legacy.all(), v), outcome(() => legacy.rethrow(), v), outcome(() => legacy.itag(), v));
}
