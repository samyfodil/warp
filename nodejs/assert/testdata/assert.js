'use strict';
// assert and assert/strict: the exports and their shapes, each assertion passing and failing, the
// AssertionError each throws (its message, generated or not, with node's diffs, its fields, the
// first frame: the caller's), throws / rejects / doesNotThrow / doesNotReject with every kind of
// expected value, ifError, match, fail's forms and its warning, ok's message read from the caller's
// source, AssertionError made directly, and CallTracker.
const assert = require('assert');
const strict = require('assert/strict');
const util = require('util');

const keyName = (k) => (typeof k === 'symbol' ? `[${k.description}]` : k);
const desc = (o, k) => {
  const d = Object.getOwnPropertyDescriptor(o, k);
  if (!d) return 'none';
  const flags = `${d.enumerable ? 'e' : '-'}${d.configurable ? 'c' : '-'}${'value' in d ? (d.writable ? 'w' : '-') : ''}`;
  if ('value' in d) {
    const v = d.value;
    if (typeof v === 'function') return `fn ${JSON.stringify(v.name)}/${v.length} ${flags}${'prototype' in v ? ' proto' : ''}`;
    if (v && typeof v === 'object') return `${v.constructor?.name} ${flags}`;
    return `${typeof v} ${flags}`;
  }
  return `accessor get=${d.get && JSON.stringify(d.get.name)} set=${d.set && JSON.stringify(d.set.name)} ${flags}`;
};
const shape = (label, o) => {
  print(label, typeof o, Reflect.ownKeys(o).map((k) => `${keyName(k)}: ${desc(o, k)}`).join('; '));
};

// The frames of an error above this file's first, and the first of this file's as line:column.
const frames = (e) => {
  const out = [];
  for (const l of String(e && e.stack).split('\n').map((s) => s.trim()).filter((s) => s.startsWith('at '))) {
    const m = /assert\.js:(\d+):(\d+)/.exec(l);
    if (m && !l.includes('node:')) {
      out.push(`here ${m[1]}:${m[2]}`);
      break;
    }
    if (l.includes('node:internal/modules/')) break;
    // A method called on assert or strict: node 23's V8 names the receiver Function, later V8s
    // (as warp's engine) by the function's name (ok, strict).
    out.push(l.slice(3).replace(/^(?:Function|ok|strict)\.(?=\w+ \(node:assert:)/, 'assert.'));
  }
  return out.join(' | ');
};
const fmt = (v) => (v instanceof Error ? `[${v.name}: ${v.message}]` : util.inspect(v, { depth: 1, breakLength: Infinity }));
const report = (label, e) => {
  if (e instanceof assert.AssertionError) {
    print(label, e.name, e.code, e.generatedMessage, e.operator, fmt(e.actual), fmt(e.expected));
    print(label, 'message', JSON.stringify(e.message.replace(/\n {4}at [^]*/, '\n    at ...')));
    print(label, 'frames', frames(e));
  } else {
    print(label, 'other', e && e.name, e && e.code, JSON.stringify(e && e.message), frames(e));
  }
};
const t = (label, fn) => {
  try {
    const v = fn();
    print(label, 'passed', v === undefined ? '' : fmt(v));
  } catch (e) {
    report(label, e);
  }
};

const warnings = [];
process.on('warning', (w) => warnings.push(`${w.name} ${w.code} ${w.message}`));

shape('assert', assert);
shape('strict', strict);
print('strict is', strict === assert.strict, strict.strict === strict, strict.ok === assert.ok,
      strict.equal === assert.strictEqual, strict.deepEqual === assert.deepStrictEqual,
      strict.notEqual === assert.notStrictEqual, strict.notDeepEqual === assert.notDeepStrictEqual);
shape('AssertionError', assert.AssertionError);
shape('AssertionError.prototype', assert.AssertionError.prototype);
print('AssertionError proto', Object.getPrototypeOf(assert.AssertionError) === Error,
      Object.getPrototypeOf(assert.AssertionError.prototype) === Error.prototype);

// ok and assert itself.
t('ok true', () => assert.ok(1));
t('ok none', () => assert.ok());
t('assert none', () => assert());
t('ok false', () => assert.ok(false));
t('ok zero msg', () => assert.ok(0, 'zero is falsy'));
t('ok msg error', () => assert.ok(null, new TypeError('own')));
t('assert expr', () => assert(typeof 1 === 'string'));
t('ok multiline', () => assert.ok(
  [1, 2].includes(3) &&
    true,
));
t('ok nested call', () => [0].forEach((x) => assert(x)));
t('ok template', () => assert.ok(`${''}`));
t('strict ok', () => strict(''));
t('ok control chars', () => assert.ok('\u0001'.length === 2));
t('ok via call', () => assert.ok.call(null, false));
t('ok via apply', () => Reflect.apply(assert.ok, null, [NaN]));
t('ok eval', () => eval('assert.ok(false)'));
t('ok new Function', () => new Function('assert', 'assert.ok(false)')(assert));

// equal and its relatives.
t('equal', () => assert.equal(1, '1'));
t('equal fail', () => assert.equal(1, 2));
t('equal NaN', () => assert.equal(NaN, NaN));
t('equal msg', () => assert.equal(1, 2, 'one is not two'));
t('equal err msg', () => assert.equal(1, 2, new RangeError('mine')));
t('equal args', () => assert.equal(1));
t('notEqual fail', () => assert.notEqual(1, '1'));
t('notEqual', () => assert.notEqual(1, 2));
t('strictEqual fail', () => assert.strictEqual(1, '1'));
t('strictEqual -0', () => assert.strictEqual(0, -0));
t('strictEqual NaN', () => assert.strictEqual(NaN, NaN));
t('strictEqual strings', () => assert.strictEqual('a\nb\nc\nd', 'a\nB\nc\nd'));
t('strictEqual long', () => assert.strictEqual('x'.repeat(600), 'x'.repeat(599) + 'y'));
t('strictEqual objects', () => assert.strictEqual({ a: 1 }, { a: 1 }));
t('strictEqual same inspect', () => assert.strictEqual([1], [1]));
t('strictEqual fns', () => assert.strictEqual(function f() {}, function f() {}));
t('strictEqual symbol', () => assert.strictEqual(Symbol('s'), Symbol('s')));
t('strictEqual types', () => assert.strictEqual(1n, 1));
t('notStrictEqual fail', () => assert.notStrictEqual('same', 'same'));
t('notStrictEqual objects', () => { const o = { a: [1, 2] }; assert.notStrictEqual(o, o); });
t('notStrictEqual multiline', () => { const s = 'a\nb'; assert.notStrictEqual(s, s); });
t('strict.equal', () => strict.equal(2, '2'));

// deepEqual, deepStrictEqual and the nots.
t('deepEqual loose', () => assert.deepEqual({ a: 1 }, { a: '1' }));
t('deepEqual fail', () => assert.deepEqual({ a: 1, b: [1, 2] }, { a: 1, b: [1, 3] }));
t('deepEqual proto', () => assert.deepEqual(Object.create(null), {}));
t('deepStrictEqual proto', () => assert.deepStrictEqual(Object.create(null), {}));
t('deepStrictEqual objects', () => assert.deepStrictEqual({ a: 1, b: { c: [1, 2, 3] } }, { a: 1, b: { c: [1, 2, 4] } }));
t('deepStrictEqual arrays', () => assert.deepStrictEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10], [1, 2, 3, 4, 5, 6, 7, 8, 9, 11]));
t('deepStrictEqual long arrays', () => assert.deepStrictEqual(Array.from({ length: 40 }, (_, i) => i),
                                                            Array.from({ length: 40 }, (_, i) => (i === 20 ? -1 : i))));
t('deepStrictEqual map', () => assert.deepStrictEqual(new Map([[1, 'a']]), new Map([[1, 'b']])));
t('deepStrictEqual set', () => assert.deepStrictEqual(new Set([1, 2]), new Set([1, 3])));
t('deepStrictEqual date', () => assert.deepStrictEqual(new Date(0), new Date(1)));
t('deepStrictEqual regexp', () => assert.deepStrictEqual(/a/g, /a/i));
t('deepStrictEqual error', () => assert.deepStrictEqual(new Error('a'), new Error('b')));
t('deepStrictEqual boxed', () => assert.deepStrictEqual(Object(1), Object(2)));
t('deepStrictEqual typed', () => assert.deepStrictEqual(new Uint8Array([1, 2]), new Uint8Array([1, 3])));
t('deepStrictEqual -0', () => assert.deepStrictEqual([0], [-0]));
t('deepStrictEqual same', () => assert.deepStrictEqual({ a: [1, { b: new Map([[{}, new Set([NaN])]]) }] },
                                                      { a: [1, { b: new Map([[{}, new Set([NaN])]]) }] }));
t('deepStrictEqual strings', () => assert.deepStrictEqual('abc', 'abd'));
t('deepStrictEqual undefined key', () => assert.deepStrictEqual({ a: undefined }, {}));
t('deepStrictEqual symbol key', () => assert.deepStrictEqual({ [Symbol.for('k')]: 1 }, { [Symbol.for('k')]: 2 }));
t('deepStrictEqual msg', () => assert.deepStrictEqual(1, 2, 'custom'));
t('deepStrictEqual identical inspect', () => assert.deepStrictEqual([1, 2], new Proxy([1, 2], {})));
t('deepStrictEqual nested long', () => {
  const mk = (x) => ({ list: Array.from({ length: 12 }, (_, i) => ({ id: i, name: `item ${i}`, tags: ['a', 'b'] })), x });
  assert.deepStrictEqual(mk(1), mk(2));
});
t('notDeepEqual fail', () => assert.notDeepEqual({ a: 1 }, { a: '1' }));
t('notDeepStrictEqual fail', () => assert.notDeepStrictEqual({ a: [1] }, { a: [1] }));
t('notDeepStrictEqual', () => assert.notDeepStrictEqual({ a: [1] }, { a: ['1'] }));
t('strict.deepEqual', () => strict.deepEqual({ a: 1 }, { a: '1' }));
t('partialDeepStrictEqual', () => assert.partialDeepStrictEqual({ a: 1, b: 2 }, { a: 1 }));
t('partialDeepStrictEqual fail', () => assert.partialDeepStrictEqual({ a: 1 }, { a: 2 }));

// throws and doesNotThrow.
class MyError extends Error {
  constructor(m) { super(m); this.name = 'MyError'; this.code = 'E_MINE'; }
}
const thrower = (e) => () => { throw e; };
t('throws none', () => assert.throws(() => {}));
t('throws none msg', () => assert.throws(() => {}, 'should throw'));
t('throws none class', () => assert.throws(() => {}, TypeError));
t('throws any', () => assert.throws(thrower(new Error('x'))));
t('throws class', () => assert.throws(thrower(new MyError('x')), MyError));
t('throws class mismatch', () => assert.throws(thrower(new Error('x')), MyError));
t('throws class mismatch msg', () => assert.throws(thrower(new Error('x')), TypeError, 'wanted a TypeError'));
t('throws regexp', () => assert.throws(thrower(new Error('boom')), /boo/));
t('throws regexp mismatch', () => assert.throws(thrower(new Error('boom')), /bang/));
t('throws regexp non-error', () => assert.throws(thrower('just a string'), /nope/));
t('throws validator', () => assert.throws(thrower(new Error('v')), (e) => e.message === 'v'));
t('throws validator false', () => assert.throws(thrower(new Error('v')), (e) => false));
t('throws validator arrow name', () => { const check = () => false; assert.throws(thrower(new Error('v')), check); });
t('throws object', () => assert.throws(thrower(new MyError('m')), { name: 'MyError', message: 'm', code: 'E_MINE' }));
t('throws object mismatch', () => assert.throws(thrower(new MyError('m')), { name: 'MyError', message: 'n', code: 'E_MINE' }));
t('throws object regexp', () => assert.throws(thrower(new MyError('message here')), { message: /here/, name: /Err/ }));
t('throws object regexp mismatch', () => assert.throws(thrower(new MyError('message here')), { message: /there/ }));
t('throws object missing key', () => assert.throws(thrower(new Error('m')), { nope: 1 }));
t('throws error instance', () => assert.throws(thrower(new TypeError('t')), new TypeError('t')));
t('throws error instance mismatch', () => assert.throws(thrower(new TypeError('t')), new RangeError('t')));
t('throws empty object', () => assert.throws(thrower(new Error('t')), {}));
t('throws non-object thrown', () => assert.throws(thrower(5), { message: 'x' }));
t('throws primitive thrown', () => assert.throws(thrower(undefined), Error));
t('throws bad fn', () => assert.throws('not a fn'));
t('throws bad expected', () => assert.throws(thrower(new Error()), 5));
t('throws same msg', () => assert.throws(thrower(new Error('dup')), 'dup'));
t('throws msg equal to error', () => assert.throws(thrower(new Error('foo')), 'foo'));
t('throws arrow class', () => assert.throws(thrower(new Error('x')), () => {}));
t('doesNotThrow', () => assert.doesNotThrow(() => 1));
t('doesNotThrow fail', () => assert.doesNotThrow(thrower(new Error('dnt'))));
t('doesNotThrow fail msg', () => assert.doesNotThrow(thrower(new Error('dnt')), 'nope'));
t('doesNotThrow class match', () => assert.doesNotThrow(thrower(new TypeError('dnt')), TypeError));
t('doesNotThrow class other', () => assert.doesNotThrow(thrower(new TypeError('dnt')), RangeError));
t('doesNotThrow regexp', () => assert.doesNotThrow(thrower(new Error('dnt')), /dnt/, 'with msg'));
t('doesNotThrow bad fn', () => assert.doesNotThrow(5));

// ifError, match, fail.
t('ifError null', () => assert.ifError(null));
t('ifError undefined', () => assert.ifError(undefined));
t('ifError error', () => assert.ifError(new Error('orig')));
t('ifError string', () => assert.ifError('str'));
t('ifError zero', () => assert.ifError(0));
t('ifError false', () => assert.ifError(false));
t('ifError object', () => assert.ifError({ message: 'm' }));
t('ifError stack', () => {
  const e = new Error('with stack');
  e.stack = 'Error: with stack\n    at origin (file.js:1:1)\n    at other (file.js:2:2)';
  assert.ifError(e);
});
t('ifError no message', () => assert.ifError(new Error()));
t('match', () => assert.match('abc', /b/));
t('match fail', () => assert.match('abc', /d/));
t('match msg', () => assert.match('abc', /d/, 'no d'));
t('match not string', () => assert.match(5, /5/));
t('match bad regexp', () => assert.match('5', '5'));
t('doesNotMatch', () => assert.doesNotMatch('abc', /d/));
t('doesNotMatch fail', () => assert.doesNotMatch('abc', /b/));
t('doesNotMatch not string', () => assert.doesNotMatch({}, /b/));
t('fail none', () => assert.fail());
t('fail msg', () => assert.fail('boom'));
t('fail error', () => assert.fail(new TypeError('as is')));
t('fail two', () => assert.fail(1, 2));
t('fail three', () => assert.fail(1, 2, undefined));
t('fail four', () => assert.fail(1, 2, 'msg', '>'));
t('fail five', () => {
  function outer() { assert.fail(1, 2, undefined, '>>', outer); }
  outer();
});
t('fail null', () => assert.fail(null));

// AssertionError made directly.
t('new AssertionError', () => {
  const e = new assert.AssertionError({ actual: 1, expected: 2, operator: 'strictEqual' });
  print('direct', e.name, e.code, e.generatedMessage, JSON.stringify(e.message), Object.keys(e).join());
  print('direct toString', JSON.stringify(e.toString()));
  print('direct inspect', JSON.stringify(util.inspect(e).split('\n')[0]));
  print('direct props', desc(e, 'message'), desc(e, 'name'), desc(e, 'code'), desc(e, 'generatedMessage'),
        desc(e, 'actual'), desc(e, 'stack'));
});
t('AssertionError message', () => {
  const e = new assert.AssertionError({ message: 'own', actual: 'a', expected: 'b', operator: 'x' });
  print('own', e.generatedMessage, JSON.stringify(e.message), e.operator);
});
t('AssertionError operators', () => {
  for (const operator of ['deepStrictEqual', 'strictEqual', 'notDeepStrictEqual', 'notStrictEqual', 'deepEqual',
                          'equal', 'notDeepEqual', 'notEqual', 'notIdentical', 'fail', '==', undefined]) {
    const e = new assert.AssertionError({ actual: { a: 1 }, expected: { a: 2 }, operator });
    print('operator', operator, JSON.stringify(e.message));
  }
});
t('AssertionError no options', () => new assert.AssertionError());
t('AssertionError bad options', () => new assert.AssertionError(5));
t('AssertionError call', () => assert.AssertionError({}));
t('AssertionError stackStartFn', () => {
  function start() { return new assert.AssertionError({ actual: 1, expected: 2, operator: 'strictEqual', stackStartFn: start }); }
  print('stackStartFn', frames(start()));
});
t('AssertionError limit 0', () => {
  const limit = Error.stackTraceLimit;
  Error.stackTraceLimit = 0;
  try {
    assert.strictEqual(1, 2);
  } catch (e) {
    print('limit 0', JSON.stringify(e.message), JSON.stringify(e.stack));
  } finally {
    Error.stackTraceLimit = limit;
  }
});
t('AssertionError subclass', () => {
  class Sub extends assert.AssertionError {}
  const e = new Sub({ actual: 1, expected: 2, operator: 'strictEqual' });
  print('subclass', e instanceof assert.AssertionError, e.name, JSON.stringify(e.message));
});

// A patched array iterator: the spreads of ok's, strict's, throws' and doesNotThrow's rest arguments
// go through it, and so do the loops over node's own arrays.
t('spread through a patched iterator', () => {
  const orig = Array.prototype[Symbol.iterator];
  const seen = [];
  Array.prototype[Symbol.iterator] = function () {
    seen.push(this.length);
    return orig.call(this);
  };
  try {
    assert.ok(1, 'm');
    strict(true);
    assert.throws(() => { throw new Error('x'); }, /x/);
    assert.throws(() => { throw new TypeError('y'); }, { name: 'TypeError', message: 'y' });
    assert.doesNotThrow(() => {});
    try {
      assert.ifError(new Error('e'));
    } catch (e) {
      seen.push(e.name);
    }
  } finally {
    Array.prototype[Symbol.iterator] = orig;
  }
  return seen.join();
});

// CallTracker.
t('CallTracker', () => {
  const tracker = new assert.CallTracker();
  shape('tracker', tracker);
  shape('CallTracker.prototype', Object.getPrototypeOf(tracker));
  function foo(a, b) { return a + b; }
  const twice = tracker.calls(foo, 2);
  const once = tracker.calls();
  print('wrapped', twice.name, twice.length, once.name, once.length, twice(1, 2));
  print('getCalls', JSON.stringify(tracker.getCalls(twice)));
  const rep = tracker.report();
  print('report', rep.length, JSON.stringify(rep.map((r) => ({ ...r, stack: typeof r.stack, actual: r.actual, expected: r.expected }))));
  try {
    tracker.verify();
  } catch (e) {
    report('verify', e);
  }
  twice(3, 4);
  once();
  tracker.verify();
  print('verified');
  tracker.reset(twice);
  print('after reset', JSON.stringify(tracker.getCalls(twice)));
  tracker.reset();
  try {
    tracker.verify();
  } catch (e) {
    report('verify all', e);
  }
  for (const [label, fn] of [['calls bad', () => tracker.calls(foo, 0)], ['calls str', () => tracker.calls('x')],
                             ['getCalls bad', () => tracker.getCalls(foo)], ['reset bad', () => tracker.reset(foo)],
                             ['calls exact', () => tracker.calls(foo, -1)]]) {
    try {
      fn();
      print(label, 'no throw');
    } catch (e) {
      report(label, e);
    }
  }
});

// rejects and doesNotReject, then the warnings.
const tasks = [
  ['rejects', () => assert.rejects(Promise.reject(new Error('r')), /r/)],
  ['rejects fn', () => assert.rejects(async () => { throw new TypeError('t'); }, TypeError)],
  ['rejects none', () => assert.rejects(Promise.resolve(1))],
  ['rejects none msg', () => assert.rejects(async () => {}, 'must reject')],
  ['rejects mismatch', () => assert.rejects(Promise.reject(new Error('r')), { message: 'x' })],
  ['rejects not promise', () => assert.rejects(() => 5)],
  ['rejects bad arg', () => assert.rejects(5)],
  ['rejects thenable', () => assert.rejects({ then(res, rej) { rej(new Error('thenable')); }, catch() {} }, /thenable/)],
  ['rejects sync throw', () => assert.rejects(() => { throw new Error('sync'); })],
  ['doesNotReject', () => assert.doesNotReject(Promise.resolve(2))],
  ['doesNotReject fail', () => assert.doesNotReject(Promise.reject(new Error('dnr')))],
  ['doesNotReject fn fail', () => assert.doesNotReject(async () => { throw new RangeError('dnr'); }, 'msg')],
  ['doesNotReject not promise', () => assert.doesNotReject(() => 1)],
  ['doesNotReject bad', () => assert.doesNotReject('x')],
];
(async () => {
  for (const [label, fn] of tasks) {
    try {
      const p = fn();
      print(label, 'returns', p instanceof Promise);
      const v = await p;
      print(label, 'resolved', fmt(v));
    } catch (e) {
      report(label, e);
    }
  }
  await new Promise((r) => setImmediate(r));
  print('warnings', JSON.stringify(warnings));
})();
