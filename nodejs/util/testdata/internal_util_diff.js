// internal/util/diff and internal/assert/myers_diff, node's lib/internal/util/diff.js and
// lib/internal/assert/myers_diff.js: util.diff over strings and string arrays, its validation errors
// and frames, myers_diff's exports called directly, and the diffs assert's messages print. Under node
// it runs with --expose-internals; warp's test hands it the modules.
const myers = globalThis.internalMyers ?? require('internal/assert/myers_diff');
const { diff } = globalThis.internalDiff ?? require('internal/util/diff');
const util = require('util');
const assert = require('assert');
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
const ops = (d) => d.map(([o, v]) => `${o}:${JSON.stringify(v)}`).join(' ');
const long = (n, f) => Array.from({ length: n }, (_, i) => f(i));

print('shape', shape(diff), shape(myers.myersDiff), shape(myers.printMyersDiff), shape(myers.printSimpleMyersDiff));
print('exports', Reflect.ownKeys(myers).join(','), Reflect.ownKeys(globalThis.internalDiff ?? require('internal/util/diff')).join(','));
print('util.diff', util.diff === diff, typeof util.diff);

show('equal str', () => ops(diff('abc', 'abc')));
show('equal arr', () => ops(diff(['a', 'b'], ['a', 'b'])));
show('empty arrs', () => ops(diff([], [])));
show('empty str', () => ops(diff('', '')));
show('str vs empty', () => ops(diff('abc', '')));
show('empty vs str', () => ops(diff('', 'abc')));
show('arr vs empty', () => ops(diff(['a', 'b'], [])));
show('empty vs arr', () => ops(diff([], ['a', 'b'])));
show('replace', () => ops(diff('abcdef', 'abXYef')));
show('insert run', () => ops(diff('abef', 'abcdef')));
show('delete run', () => ops(diff('abcdef', 'abef')));
show('arrays', () => ops(diff(['a', 'b', 'c', 'd'], ['a', 'x', 'c', 'y', 'd'])));
show('mixed str arr', () => ops(diff('abc', ['a', 'b', 'c'])));
show('unicode', () => ops(diff('héllo wörld ✓', 'hello world ✗')));
show('astral', () => ops(diff(['😀', 'b'], ['😀', 'c'])));
show('lines', () => ops(diff('a\nb\nc'.split('\n'), 'a\nB\nc\nd'.split('\n'))));
show('long arrays', () => {
  const a = long(300, (i) => `line ${i}`);
  const b = a.filter((_, i) => i % 7 !== 3).concat(['tail']);
  b.splice(100, 0, 'ins1', 'ins2');
  const d = diff(a, b);
  return d.length + ' ' + d.filter(([o]) => o).length + ' ' + ops(d.slice(0, 12)) + ' ' + ops(d.slice(-6));
});
show('long strings', () => {
  const a = 'abcdefghij'.repeat(120);
  const b = 'abcdeXghij'.repeat(60) + 'klmno'.repeat(30);
  const d = diff(a, b);
  return d.length + ' ' + d.filter(([o]) => o).length + ' ' + ops(d.slice(0, 8)) + ' ' + ops(d.slice(-8));
});
show('disjoint', () => ops(diff(['a', 'b', 'c'], ['x', 'y', 'z'])));

show('bad actual', () => diff(1, 'a'));
show('bad expected', () => diff('a', null));
show('bad actual undefined', () => diff(undefined, undefined === 1 ? 1 : 'a'));
show('bad array item', () => diff(['a', 1], ['a']));
show('bad array item expected', () => diff(['a'], ['a', {}, 'b']));
show('object vs str', () => diff({}, 'a'));
show('same objects', () => ops(diff(globalThis, globalThis)));
show('sparse array', () => diff(new Array(2), ['a']));
show('no args', () => diff());

show('myers str', () => ops(myers.myersDiff('abc', 'abd')));
show('myers arr', () => ops(myers.myersDiff(['a', 'b'], ['a', 'c'])));
show('myers empty', () => String(myers.myersDiff([], [])));
show('myers comma', () => ops(myers.myersDiff(['a,', 'b', 'c,'], ['a', 'b,', 'c,'], true)));
show('myers comma false', () => ops(myers.myersDiff(['a,', 'b'], ['a', 'b'], false)));
show('myers arraylike', () => ops(myers.myersDiff({ length: 2, 0: 'a', 1: 'b' }, { length: 2, 0: 'a', 1: 'c' })));
show('myers nums', () => ops(myers.myersDiff([1, 2, 3], [1, 3])));
show('myers null', () => myers.myersDiff(null, 'a'));
show('myers undef expected', () => myers.myersDiff('a'));
show('myers getters', () => {
  const log = [];
  const mk = (n, items) => new Proxy(items, { get: (t, k) => (log.push(`${n}.${String(k)}`), t[k]) });
  myers.myersDiff(mk('a', ['x', 'y']), mk('e', ['x', 'z']));
  return log.join(' ');
});
show('myers comma obj', () => myers.myersDiff([{ toString() { throw new Error('boom'); } }], ['a'], true));
show('myers comma sym', () => myers.myersDiff([Symbol('s')], ['a'], true));
show('myers endswith', () => myers.myersDiff([Symbol('s')], [Symbol('s')], true));

const d1 = myers.myersDiff(['a', 'b', 'c'], ['a', 'x', 'c', 'd']);
show('printSimple', () => JSON.stringify(myers.printSimpleMyersDiff(d1)));
show('printSimple empty', () => JSON.stringify(myers.printSimpleMyersDiff([])));
show('print', () => JSON.stringify(myers.printMyersDiff(d1)));
show('print partial', () => JSON.stringify(myers.printMyersDiff(d1, 'partialDeepStrictEqual')));
show('print empty', () => JSON.stringify(myers.printMyersDiff([])));
const mkd = (n, at) => {
  const a = long(n, (i) => `l${i}`);
  const b = a.slice();
  for (const i of at) b[i] = `X${i}`;
  return myers.myersDiff(a, b);
};
for (const n of [6, 7, 8, 9, 10, 12, 30]) {
  show(`print n=${n}`, () => JSON.stringify(myers.printMyersDiff(mkd(n, [n >> 1]))));
  show(`print ends n=${n}`, () => JSON.stringify(myers.printMyersDiff(mkd(n, [0, n - 1]))));
}
show('print null', () => myers.printMyersDiff(null));
show('printSimple null', () => myers.printSimpleMyersDiff(undefined));
show('print null elem', () => myers.printMyersDiff([null]));
show('print obj value', () => JSON.stringify(myers.printMyersDiff([[0, { toString() { return 'OBJ'; } }]])));
show('print throwing value', () => myers.printMyersDiff([[1, { toString() { throw new Error('tb'); } }]]));
show('print symbol value', () => myers.printSimpleMyersDiff([[0, Symbol('q')]]));

const msg = (f) => {
  try {
    f();
    return 'no throw';
  } catch (e) {
    return `${e.code} ${e.name}\n${e.message}`;
  }
};
show('assert strictEqual lines', () => msg(() => assert.strictEqual('a\nb\nc\nd', 'a\nB\nc\nd')));
show('assert strictEqual long', () => msg(() => assert.strictEqual(long(40, (i) => `line ${i}`).join('\n'), long(40, (i) => (i === 20 ? 'changed' : `line ${i}`)).join('\n'))));
show('assert strictEqual single', () => msg(() => assert.strictEqual('hello world', 'hello there')));
show('assert deepStrictEqual obj', () => msg(() => assert.deepStrictEqual({ a: 1, b: { c: [1, 2, 3] } }, { a: 1, b: { c: [1, 2, 4] } })));
show('assert deepStrictEqual arr', () => msg(() => assert.deepStrictEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12], [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 13])));
show('assert deepStrictEqual big', () => msg(() => assert.deepStrictEqual(long(30, (i) => ({ id: i })), long(30, (i) => ({ id: i === 15 ? -1 : i })))));
show('assert deepStrictEqual map', () => msg(() => assert.deepStrictEqual(new Map([[1, 2]]), new Map([[1, 3]]))));
show('assert deepStrictEqual types', () => msg(() => assert.deepStrictEqual([1, 2], { 0: 1, 1: 2, length: 2 })));
show('assert notDeepStrictEqual', () => msg(() => assert.notDeepStrictEqual({ a: 1 }, { a: 1 })));
show('assert partial', () => msg(() => assert.partialDeepStrictEqual?.({ a: 1, b: 2 }, { a: 1, b: 3 })));
show('assert equal', () => msg(() => assert.equal(1, 2)));

// Review findings: odd lengths, the throwing ArrayIsArray, [[Set]] versus literals, observable
// String.prototype.trimEnd, color reads, frame columns, ToPrimitive in comma mode.
const J = (v) => JSON.stringify(v);
show('myers length -1', () => J(myers.myersDiff({ length: -1 }, [])));
show('myers length Infinity', () => J(myers.myersDiff({ length: Infinity }, [])));
show('myers length NaN', () => J(myers.myersDiff({ length: NaN }, [])));
show('myers length 1.5', () => J(myers.myersDiff({ length: 1.5, 0: 'a', 1: 'b' }, ['a', 'b'])));
show('myers length 1.5 equal', () => J(myers.myersDiff({ length: 1.5, 0: 'a', 1: 'b' }, ['a', 'b', 'c'])));
show('myers length 2.5 and 0.5', () => J(myers.myersDiff({ length: 2.5, 0: 'a', 1: 'b' }, { length: 0.5, 0: 'a' })));
show('myers length 1.2 and 0.8', () => J(myers.myersDiff({ length: 1.2, 0: 'a' }, { length: 0.8, 0: 'b' })));
show('myers empty arrays', () => J(myers.myersDiff([], [])));
show('myers empty strings', () => J(myers.myersDiff('', '')));
{
  const revoked = Proxy.revocable([], {});
  revoked.revoke();
  show('diff revoked actual', () => diff(revoked.proxy, ['b']));
  show('diff revoked expected', () => diff(['b'], revoked.proxy));
  show('myers after revoked', () => J(myers.myersDiff([Symbol()], ['b'], true)));
}
{
  const log = [];
  Object.defineProperty(Object.prototype, 'message', { configurable: true, set(v) { log.push('set message'); } });
  show('print literal result', () => Object.keys(myers.printMyersDiff([[0, 'a']])).join() + ' ' + log.join());
  delete Object.prototype.message;
}
{
  const orig = String.prototype.trimEnd;
  const log = [];
  String.prototype.trimEnd = function () { log.push('trimEnd'); return 'TRIM'; };
  show('print trimEnd', () => J(myers.printMyersDiff([[0, 'a']]).message) + ' ' + log.join());
  String.prototype.trimEnd = function () { return { toString() { return 'OBJ'; } }; };
  show('print trimEnd object', () => J(myers.printMyersDiff([[0, 'a']]).message));
  String.prototype.trimEnd = function () { throw new Error('te'); };
  show('print trimEnd throws', () => myers.printMyersDiff([[0, 'a']]));
  String.prototype.trimEnd = orig;
}
{
  const colors = globalThis.internalColors ?? require('internal/util/colors');
  const real = {};
  for (const k of ['white', 'green', 'red', 'blue', 'gray', 'hasColors']) real[k] = Object.getOwnPropertyDescriptor(colors, k);
  const log = [];
  const watch = (k) => Object.defineProperty(colors, k, { configurable: true, get() { log.push(`c.${k}`); return real[k].value ?? real[k].get?.call(this); } });
  for (const k of ['white', 'green', 'red', 'blue', 'gray', 'hasColors']) watch(k);
  show('printSimple color reads', () => { log.length = 0; myers.printSimpleMyersDiff([[1, 'a'], [-1, 'b'], [0, 'c']]); return log.join(); });
  show('print color reads', () => { log.length = 0; myers.printMyersDiff([[1, 'a'], [-1, 'b'], [0, 'c']]); return log.join(); });
  show('print partial color reads', () => { log.length = 0; myers.printMyersDiff([[1, 'a']], 'partialDeepStrictEqual'); return log.join(); });
  for (const k of ['white', 'green', 'red', 'blue', 'gray', 'hasColors']) {
    Object.defineProperty(colors, k, { configurable: true, get() { throw new Error(`get ${k}`); } });
    show(`printSimple throwing ${k}`, () => myers.printSimpleMyersDiff([[1, 'a'], [-1, 'b'], [0, 'c']]));
    show(`print throwing ${k}`, () => myers.printMyersDiff([[1, 'a'], [-1, 'b'], [0, 'c']], 'partialDeepStrictEqual'));
    show(`print throwing ${k} 2`, () => myers.printMyersDiff(mkd(12, [3, 4, 5]), 'x'));
    watch(k);
  }
  for (const k of ['white', 'green', 'red', 'blue', 'gray', 'hasColors']) Object.defineProperty(colors, k, real[k]);
}
{
  const trap = (name) => new Proxy([[0, 'a'], [0, 'b'], [1, 'c']], { get(t, k, r) { if (k === name) throw new Error(`trap ${name}`); return Reflect.get(t, k, r); } });
  show('print diff.length', () => myers.printMyersDiff(trap('length')));
  show('print diff[1]', () => myers.printMyersDiff(trap('1')));
  show('print diff[0]', () => myers.printMyersDiff(trap('0')));
  const inner = (idx, key) => [[0, 'a'], [0, 'b'], [0, 'c']].map((p, i) => (i === idx ? new Proxy(p, { get(t, k, r) { if (k === key) throw new Error(`inner ${key}`); return Reflect.get(t, k, r); } }) : p));
  show('print pair [0]', () => myers.printMyersDiff(inner(1, '0')));
  show('print pair [1]', () => myers.printMyersDiff(inner(1, '1')));
  show('print prev pair [0]', () => myers.printMyersDiff(inner(2, '0')));
  show('printSimple pair [0]', () => myers.printSimpleMyersDiff(inner(1, '0')));
  show('printSimple pair [1]', () => myers.printSimpleMyersDiff(inner(1, '1')));
  const run = (n) => mkd(n, [n >> 1]).map((p, i) => p);
  for (const [n, back] of [[8, 1], [9, 2], [12, 1]]) {
    const d = mkd(n, [0]);
    show(`collapse n=${n} throwing [1]`, () => {
      const p = d.map((x) => new Proxy(x, { get(t, k, r) { if (k === '1') throw new Error('collapse'); return Reflect.get(t, k, r); } }));
      return myers.printMyersDiff(p);
    });
  }
  show('print null pair', () => myers.printMyersDiff([[0, 'a'], null, [0, 'c'], [0, 'd'], [0, 'e'], [0, 'f'], [0, 'g'], [0, 'h'], [1, 'z']]));
}
show('myers comma valueOf', () => J(myers.myersDiff([{ valueOf() { return 1; }, toString() { return 'x'; } }], ['1,'], true)));
show('myers comma toPrimitive', () => J(myers.myersDiff(['1,'], [{ [Symbol.toPrimitive](h) { return h === 'default' ? '1' : 'x'; } }], true)));
show('myers comma symbol', () => J(myers.myersDiff([Symbol()], ['b'], true)));
{
  const own = (self, k, v) => Object.defineProperty(self, k, { value: v, writable: true, configurable: true, enumerable: true });
  let n0 = 0;
  let n1 = 0;
  Object.defineProperty(Array.prototype, '0', { configurable: true, set(v) { n0++; own(this, '0', v); } });
  Object.defineProperty(Array.prototype, '1', { configurable: true, set(v) { n1++; own(this, '1', v); } });
  show('myers array prototype setters', () => J(myers.myersDiff('a', 'b')) + ` ${n0} ${n1}`);
  n0 = n1 = 0;
  show('myers array prototype setters eq', () => J(myers.myersDiff('ab', 'ab')) + ` ${n0} ${n1}`);
  n0 = n1 = 0;
  show('myers array prototype setters arrays', () => J(myers.myersDiff(['a', 'c'], ['a', 'b', 'c'])) + ` ${n0} ${n1}`);
  delete Array.prototype['0'];
  delete Array.prototype['1'];
}
