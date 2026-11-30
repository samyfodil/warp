// querystring, constants, punycode and assert, node's own modules.
const qs = require('querystring');
print(qs.stringify({ a: [1, 2], b: 'x y', c: 'ü&=' }), JSON.stringify(qs.parse('a=1&a=2&b=x%20y&c=%C3%BC%26%3D&d')));
print(qs.escape('a b+c'), qs.unescape('a%20b%2Bc'), qs.stringify({ x: 1 }, ';', ':'), JSON.stringify(qs.parse('x:1;y:2', ';', ':')));
const c = require('constants');
print(typeof c.O_RDONLY, typeof c.SIGINT, typeof c.ENOENT, Object.isFrozen(c));
const punycode = require('punycode');
print(punycode.encode('mañana'), punycode.decode('maana-pta'), punycode.toASCII('mañana.com'), punycode.toUnicode('xn--maana-pta.com'));
const assert = require('assert');
const strict = require('assert/strict');
const tries = [
  () => assert.strictEqual(1, 2),
  () => assert.deepStrictEqual({ a: [1, { b: 2 }] }, { a: [1, { b: 3 }] }),
  () => assert.ok(0, 'custom'),
  () => assert.throws(() => { throw new TypeError('t'); }, RangeError),
  () => assert.notDeepEqual([1], [1]),
  () => strict.equal(1, '1'),
  () => assert.match('abc', /x/),
  () => assert.rejects,
];
for (const t of tries) {
  try { t(); print('no throw'); } catch (e) { print(e.name, e.code, e.operator, String(e.message).split('\n')[0]); }
}
assert.deepEqual({ a: 1 }, { a: '1' });
assert.deepStrictEqual(new Map([[1, { x: 2 }]]), new Map([[1, { x: 2 }]]));
assert.deepStrictEqual(Buffer.from('ab'), Buffer.from('ab'));
assert.throws(() => { throw new Error('boom'); }, /boom/);
assert.rejects(Promise.reject(new Error('r')), /r/).then(() => print('rejects ok'));
print('equal', assert.equal === strict.equal, typeof assert.strict, assert.AssertionError.name);
