// The WebAssembly JS API against node: modules built here byte by byte (no text format at hand).
const log = (...a) => print(require('util').format(...a));
const err = (e) => `${e.constructor.name} ${e.message}`;
const attempt = (label, f) => { try { log(label, f()); } catch (e) { log(label, 'threw', err(e)); } };
const attemptAsync = async (label, f) => { try { log(label, await f()); } catch (e) { log(label, 'threw', err(e)); } };

// A tiny module builder.
const uleb = (n) => { const o = []; do { let b = n & 0x7f; n >>>= 7; if (n) b |= 0x80; o.push(b); } while (n); return o; };
const sleb = (n) => { n = BigInt(n); const o = []; for (;;) { const b = Number(n & 0x7fn); n >>= 7n; if ((n === 0n && !(b & 0x40)) || (n === -1n && (b & 0x40))) { o.push(b); return o; } o.push(b | 0x80); } };
const str = (s) => { const b = [...Buffer.from(s)]; return [...uleb(b.length), ...b]; };
const vec = (items) => [...uleb(items.length), ...items.flat()];
const sec = (id, body) => [id, ...uleb(body.length), ...body];
const T = { i32: 0x7f, i64: 0x7e, f32: 0x7d, f64: 0x7c, funcref: 0x70, externref: 0x6f };
function mod({ types = [], imports = [], funcs = [], tables = [], memories = [], globals = [], exports = [], start, elems = [], code = [], data = [], custom = [] }) {
  const b = [0, 0x61, 0x73, 0x6d, 1, 0, 0, 0];
  for (const c of custom) b.push(...sec(0, [...str(c[0]), ...c[1]]));
  if (types.length) b.push(...sec(1, vec(types.map(([p, r]) => [0x60, ...vec(p.map((x) => [x])), ...vec(r.map((x) => [x]))]))));
  if (imports.length) b.push(...sec(2, vec(imports.map(([m, n, desc]) => [...str(m), ...str(n), ...desc]))));
  if (funcs.length) b.push(...sec(3, vec(funcs.map((t) => uleb(t)))));
  if (tables.length) b.push(...sec(4, vec(tables)));
  if (memories.length) b.push(...sec(5, vec(memories)));
  if (globals.length) b.push(...sec(6, vec(globals)));
  if (exports.length) b.push(...sec(7, vec(exports.map(([n, k, i]) => [...str(n), k, ...uleb(i)]))));
  if (start !== undefined) b.push(...sec(8, uleb(start)));
  if (elems.length) b.push(...sec(9, vec(elems)));
  if (code.length) b.push(...sec(10, vec(code.map((body) => { const f = [0, ...body, 0x0b]; return [...uleb(f.length), ...f]; }))));
  if (data.length) b.push(...sec(11, vec(data)));
  return new Uint8Array(b);
}
const lim = (min, max) => (max === undefined ? [0, ...uleb(min)] : [1, ...uleb(min), ...uleb(max)]);
const W = WebAssembly;

// add(i32,i32), mul64(i64,i64), divs (traps), callImport, f32 round trip, memory "mem", global "g" (mut i32), table "tbl" (funcref)
const main = mod({
  types: [[[T.i32, T.i32], [T.i32]], [[T.i64, T.i64], [T.i64]], [[T.i32], [T.i32]], [[T.f32], [T.f32]], [[], []], [[T.f64, T.i64], [T.f64]]],
  imports: [['env', 'twice', [0, 2]], ['env', 'gimp', [3, T.i32, 0]], ['js', 'mix', [0, 5]]],
  funcs: [0, 1, 0, 2, 3, 4, 2, 2],
  tables: [[T.funcref, ...lim(2, 10)]],
  memories: [lim(1, 4)],
  globals: [[T.i32, 1, 0x41, ...sleb(7), 0x0b]],
  exports: [['add', 0, 2], ['mul64', 0, 3], ['divs', 0, 4], ['callTwice', 0, 5], ['f32id', 0, 6], ['nop', 0, 7], ['load', 0, 8], ['grow', 0, 9], ['mem', 2, 0], ['g', 3, 1], ['tbl', 1, 0], ['mix', 0, 1], ['addAgain', 0, 2]],
  elems: [[0, 0x41, 0, 0x0b, ...vec([uleb(2), uleb(5)])]],
  code: [
    [0x20, 0, 0x20, 1, 0x6a],
    [0x20, 0, 0x20, 1, 0x7e],
    [0x20, 0, 0x20, 1, 0x6d],
    [0x20, 0, 0x10, 0, 0x41, 1, 0x6a],
    [0x20, 0],
    [],
    [0x20, 0, 0x28, 2, 0],
    [0x20, 0, 0x40, 0],
  ],
  data: [[0, 0x41, 0, 0x0b, ...vec([[1], [2], [3], [4]])]],
  custom: [['meta', [9, 8, 7]], ['meta', [6]]],
});

(async () => {
  log('validate', W.validate(main), W.validate(main.slice(0, 20)), String(W), Object.prototype.toString.call(W));
  attempt('validate bad arg', () => W.validate('x'));
  const m = new W.Module(main);
  log('module', String(m), JSON.stringify(W.Module.exports(m)), JSON.stringify(W.Module.imports(m)));
  log('custom', W.Module.customSections(m, 'meta').map((b) => [...new Uint8Array(b)].join('.')), W.Module.customSections(m, 'none').length);
  attempt('module bytes', () => new W.Module(new Uint8Array([0, 1, 2, 3])).constructor.name);
  for (const b of [[], [0, 0x61], [0, 0x61, 0x73, 0x6d], [0, 0x61, 0x73, 0x6d, 2, 0, 0, 0]]) attempt('module header ' + b.length, () => new W.Module(new Uint8Array(b)));
  attempt('module no new', () => W.Module(main));
  attempt('module arg', () => new W.Module());
  attempt('instance no imports', () => new W.Instance(m));
  attempt('instance ns', () => new W.Instance(m, { env: 1 }));
  attempt('instance not callable', () => new W.Instance(m, { env: { twice: 1, gimp: 0 }, js: { mix() {} } }));
  attempt('instance i64 global', () => new W.Instance(m, { env: { twice: (x) => x * 2, gimp: 1n }, js: { mix() {} } }));
  const calls = [];
  const inst = new W.Instance(m, {
    env: { twice(x) { calls.push(x); return x * 2; }, gimp: 41 },
    js: { mix: (a, b) => { calls.push(typeof a, typeof b, b); return a + Number(b); } },
  });
  const e = inst.exports;
  log('exports', Object.keys(e).join(), Object.isFrozen(e), Object.getPrototypeOf(e), e.add === e.addAgain, e.add.name, e.add.length, e.mul64.length, typeof e.mem, String(e.mem), String(e.g), String(e.tbl));
  log('calls', e.add(2, 3), e.add(2 ** 31, 1), e.add('7', true), e.add(), e.mul64(3n, -4n), e.mul64(2n ** 63n, 2n), e.callTwice(5), e.f32id(1.1), e.nop(), e.mix(1.5, 2n), calls.join());
  attempt('i64 from number', () => e.mul64(1, 2));
  attempt('trap div', () => e.divs(1, 0));
  attempt('trap overflow', () => e.divs(-(2 ** 31), -1));
  attempt('trap oob', () => e.load(70000));
  const thrower = new W.Instance(m, { env: { twice() { throw new RangeError('from js'); }, gimp: 1 }, js: { mix() {} } });
  attempt('js throw through wasm', () => thrower.exports.callTwice(1));
  // memory
  const mem = e.mem; const b1 = mem.buffer;
  log('memory', b1.byteLength, b1 === mem.buffer, [...new Uint8Array(b1, 0, 4)].join(), e.load(0) >>> 0, b1.resizable);
  new Uint8Array(mem.buffer)[100] = 42; log('shared bytes', e.load(100));
  log('grow from js', mem.grow(1), b1.byteLength, b1.detached, mem.buffer.byteLength, mem.buffer === b1);
  const b2 = mem.buffer; log('grow from wasm', e.grow(1), b2.byteLength, b2.detached, mem.buffer.byteLength);
  attempt('grow past max', () => mem.grow(5));
  attempt('transfer', () => mem.buffer.transfer());
  // global
  log('global', e.g.value, e.g.valueOf()); e.g.value = 9; log('global set', e.g.value);
  const gi = new W.Global({ value: 'i64', mutable: true }, 5n); log('new global', gi.value, String(gi)); gi.value = -1n; log(gi.value);
  const gf = new W.Global({ value: 'f32' }, 1.1); log('f32 global', gf.value);
  attempt('immutable set', () => { gf.value = 2; });
  attempt('bad type', () => new W.Global({ value: 'x' }));
  const ge = new W.Global({ value: 'externref', mutable: true }, { k: 1 }); log('externref global', JSON.stringify(ge.value)); ge.value = 'str'; log(ge.value);
  const gx = new W.Global({ value: 'externref' }, { frozen: true }); log('immutable externref', JSON.stringify(gx.value));
  // table
  const tbl = e.tbl;
  log('table', tbl.length, tbl.get(0) === e.add, tbl.get(1) === e.callTwice, tbl.get(1)(4));
  log('table grow', tbl.grow(2, e.add), tbl.length, tbl.get(3) === e.add, tbl.get(2) === e.add);
  tbl.set(2, null); log('table set null', tbl.get(2));
  attempt('table set non-wasm', () => tbl.set(0, () => 1));
  attempt('table get oob', () => tbl.get(100));
  const et = new W.Table({ element: 'externref', initial: 2 }, 'init'); log('externref table', et.get(0), et.length, String(et));
  et.set(1, { a: 1 }); log(JSON.stringify(et.get(1)), et.grow(1), et.get(2));
  attempt('table bad element', () => new W.Table({ element: 'i32', initial: 1 }));
  // memory and global imports, instance exports as imports
  const shared = new W.Memory({ initial: 1, maximum: 2 });
  const user = mod({
    types: [[[T.i32], [T.i32]], [[T.i32, T.i32], [T.i32]]],
    imports: [['m', 'memory', [2, ...lim(1, 2)]], ['m', 'add', [0, 1]], ['m', 'g', [3, T.i32, 1]]],
    funcs: [0, 0],
    exports: [['load', 0, 1], ['sum', 0, 2], ['addRe', 0, 0]],
    code: [[0x20, 0, 0x28, 2, 0], [0x20, 0, 0x20, 0, 0x10, 0, 0x23, 0, 0x6a]],
  });
  const ui = new W.Instance(new W.Module(user), { m: { memory: shared, add: e.add, g: e.g } });
  new Uint32Array(shared.buffer)[0] = 123456;
  log('imports', ui.exports.load(0), ui.exports.sum(10), e.g.value, ui.exports.addRe === e.add);
  tbl.set(1, ui.exports.addRe); log('reexport in table', tbl.get(1) === e.add);
  attempt('memory import not memory', () => new W.Instance(new W.Module(user), { m: { memory: {}, add: e.add, g: e.g } }));
  attempt('global import mismatch', () => new W.Instance(new W.Module(user), { m: { memory: shared, add: e.add, g: gi } }));
  attempt('memory descriptor', () => new W.Memory({}));
  attempt('memory bounds', () => new W.Memory({ initial: 3, maximum: 2 }));
  // a start function and an imported start
  const started = [];
  const st = mod({ types: [[[], []]], imports: [['e', 'f', [0, 0]]], start: 0 });
  new W.Instance(new W.Module(st), { e: { f() { started.push('start ran'); } } });
  log('start', started.join());
  // async
  const c = await W.compile(main); log('compile', c instanceof W.Module);
  const r1 = await W.instantiate(main, { env: { twice: (x) => x, gimp: 0 }, js: { mix() { return 0; } } }); log('instantiate bytes', Object.keys(r1).join(), r1.instance.exports.add(1, 1));
  const r2 = await W.instantiate(c, { env: { twice: (x) => x, gimp: 0 }, js: { mix() { return 0; } } }); log('instantiate module', r2 instanceof W.Instance);
  await attemptAsync('compile bad', () => W.compile(new Uint8Array([1, 2, 3, 4])));
  await attemptAsync('compile arg', () => W.compile('x'));
  await attemptAsync('instantiate link', () => W.instantiate(main, {}));
  log('errors', new W.CompileError('c') instanceof Error, W.LinkError('l').name, String(new W.RuntimeError('r')), Object.getPrototypeOf(W.RuntimeError) === Error, W.CompileError.prototype.message === '');
  await attemptAsync('compileStreaming non-response', () => W.compileStreaming({}));
  await attemptAsync('compileStreaming mime', () => W.compileStreaming(new Response(main)));
  const ok = await W.compileStreaming(new Response(main, { headers: { 'Content-Type': 'application/wasm' } })); log('compileStreaming', ok instanceof W.Module);
})();
