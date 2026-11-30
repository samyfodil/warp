//go:build (amd64 || arm64) && coreoracle

package runtime

import (
	"flag"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// jsCoreSelves are the receivers the oracle calls a core builtin of each holder on, as JavaScript
// expressions: each is evaluated fresh for each call. A holder without an entry takes undefined.
var jsCoreSelves = map[string][]string{
	"ArrayBuffer.prototype": {"new ArrayBuffer(8)", "new ArrayBuffer(0)", "new ArrayBuffer(4, {maxByteLength: 16})", "(__b = new ArrayBuffer(4, {maxByteLength: 16}), __b.resize(9), __b)",
		"(__b = new ArrayBuffer(8), __b.transfer(), __b)", "(__b = new ArrayBuffer(8, {maxByteLength: 8}), __b.transfer(), __b)", "new ArrayBuffer(8).transferToImmutable()",
		"new SharedArrayBuffer(8)", "new Uint8Array(4)", "ArrayBuffer.prototype", "{}", "undefined", "7", "Object.create(ArrayBuffer.prototype)"},
	"Symbol.prototype": {"Symbol('d')", "Symbol()", "Symbol('')", "Symbol('é😀x')", "Symbol('x'.repeat(40) + 'é'.repeat(30))", "Symbol('abcdefg')", "Symbol(1n)", "Symbol.iterator", "Symbol.for('r')", "Object(Symbol('b'))", "Object(Symbol())", "Symbol.prototype", "undefined",
		"'s'", "Object('s')", "{}", "7"},
	"Map.prototype": jsMapSelves, "Set.prototype": jsSetSelves, "WeakMap.prototype": jsWeakMapSelves, "WeakSet.prototype": jsWeakSetSelves,
	"Array": {"Array", "undefined", "null", "7", "Object", "(class S extends Array {})", "(function F() { this.q = 1 })", "(function G(n) { return Object.freeze([1]) })",
		"(function H(n) { return new Proxy([], {}) })", "(function K(n) { return {} })", "(function M(n) { return [1, 2, 3, 4, 5, 6] })", "(() => {})", "(function N(n) { return Object.defineProperty([], 'length', {writable: false}) })",
		"(function P(n) { return Object.preventExtensions(Array(n)) })", "(function Q(n) { return Object.freeze(Array(n)) })"},
	"Array.prototype": {"[]", "[1, 2, 3]", "[1, 2, 3, 2, 1]", "['a', 'b', 'a']", "['é', 'x', '😀', 'x']", "['abc', 'é😀', 7, true, null]", "[1.5, NaN, -0, 0, 2.5]", "[, 1, , 2]", "[1, , 3, , ]",
		"Object.setPrototypeOf([0, , 2], {1: 'p'})", "Object.defineProperty([1, 2, 3], 1, {get() { __log.push('g'); return 2 }})",
		"new Proxy([1, 2, 3], {})", "new Proxy([1, 2, 3], {get(t, k, r) { __log.push('G' + String(k)); return Reflect.get(t, k, r) }})",
		"{length: 3, 0: 'a', 1: 'b', 2: 'a'}", "{length: '2', 0: 1, 1: 2, 2: 3}", "{length: {valueOf() { __log.push('L'); return 2 }}, 0: 5, 1: 6}",
		"'aba'", "new String('aba')", "null", "undefined", "7", "Array(5)", "(__a = [1], __a[100] = 2, __a)", "(__a = [1, 2, 3], __a.length = 10, __a)",
		"Object.freeze([1, 2, 3])", "[1, 'a', null, undefined, true, {}, 1n]", "[1n, 2n, 3n]", "['x'.repeat(40) + 'y', 'ab', 'x'.repeat(40) + 'y']",
		"(x => [x + 'b', 'ab', x.repeat(100) + 'z'])('a')", "[1, 2, 3].map(x => x * 2)", "(__a = [1, 2, 3, 4], __a)", "(__a = [3, 2, 1], __a)",
		"new Uint8Array([1, 2, 3, 2])", "[NaN, NaN]", "[-0]", "[0]", "(__a = Array.from({length: 40}, (_, i) => i), __a)",
		"Object.defineProperty([1, 2, 3], 0, {value: 9, writable: false})", "[1, true, null, undefined, 'x', -5, 1234567, 9007199254740991, 1.5, 0, -0]",
		"['\\ud83d', '\\ude00', 'a\\ud83d', '\\ude00b']", "[[1, 2], [3], {toString() { __log.push('t'); return 'o' }}, 2]", "(__a = [1, 2], __a[2] = __a, __a)", "[-0, NaN, Infinity, 2 ** 53, 1e21]",
		"(x => [x + 'b', 7, x.repeat(100) + 'z'])('a')", "new (class S extends Array {})(1, 2, 3)", "Object.assign([1, 2, 3], {constructor: {[Symbol.species]: function(n) { return {length: 0} }}})",
		"(__a = [1, 2, 3], __a.constructor = undefined, __a)", "Object.defineProperty([1, 2], Symbol.isConcatSpreadable, {value: false})", "Object.assign([7, 8], {foo: 1})",
		"Object.assign([1, 2, 3], {[Symbol.isConcatSpreadable]: true})", "[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20]", "Array.from({length: 50}, (_, i) => i * 1.5)", "Array.from({length: 33}, (_, i) => 'e' + i)",
		"([,].indexOf(1), [, 1, , 2])", "([,].indexOf(1), Object.preventExtensions([, 1, , 2]))", "([,].indexOf(1), [1, , 3, , ])", "([,].indexOf(1), Array(5))",
		"([,].indexOf(1), [1.5, , 2.5])", "([,].indexOf(1), [[1], , [2, , 3]])", "([,].indexOf(1), ['a', , 'b'])", "Object.preventExtensions([, 1, , 2])", "(Array.prototype[Symbol.isConcatSpreadable] = false, [1, 2])", "[[], [[]]]", "[1, [2, [3, [4]]], , [5, , 6], 'x', [[]]]", "[[1, 2], [3], []]", "[[1, , 3], [, ,]]", "Object.assign([[1], 2], {foo: 1})",
		"[new (class S extends Array {})(1, 2), [3]]", "[new Proxy([9, 8], {}), [7]]", "[[Object.freeze([1])]]", "[[1.5, 2.5], [3.5]]", "(__a = [1], __a[1] = __a, __a)", "[true, false]", "[1, 2, 3].fill(0, 5)", "[, , ,]", "Object.seal([1, 2, 3])", "Object.preventExtensions([1, 2, 3])",
		"Object.defineProperty([1, 2, 3], 'length', {writable: false})", "[1, 2, 3].map(String)", "[1.5, 2.5].concat([3.5])", "Array(3).fill(7)", "{length: -5}", "{get length() { throw new Error('len') }}"},
	"String.prototype": {"''", "'abc'", "'Hello, World!'", "'héllo wörld'", "'a😀b😀'", "'\\ud800x'", "'x\\udc00'", "'\\ud83d' + '\\ude00'",
		"'  \\t\\n pad \\u00a0\\u2003\\ufeff'", "'x'.repeat(40) + 'é'", "'ab'.repeat(40) + 'cd'.repeat(40)", "'ab'.repeat(40) + 'é€'.repeat(40)",
		"new String('boxed')", "123", "null", "undefined", "true", "{toString() { __log.push('T'); return 'obj' }}",
		"{toString() { throw new RangeError('self') }}", "Symbol('s')", "'😀'", "' \\t\\u2028 '", "'\\u180ex\\u200b'",
		"'é' + 'x'.repeat(30)", "'ab😀'.repeat(3).slice(1)", "'\\udc00ab\\ud800'"},
	"Date.prototype": {"new Date(0)", "new Date(-1)", "new Date(8.64e15)", "new Date(-8.64e15)", "new Date(NaN)", "new Date(951782400000)",
		"new Date(253402300799999)", "new Date(253402300800000)", "new Date(3e15)", "new Date(-62167219200001)",
		"new Date(951868799999)", "new Date(-62198755200000)", "new Date(-62198755200001)", "new Date(1e12 + 123)", "new Date(-1e12 - 456)",
		"new Date(4107542400000)", "new Date(-2208988800001)", "new Date(-12622780800000)", "new Date(-86400000 * 146097 * 3 - 1)",
		"new Date(1732560000000)", "new Date(253402300799999)", "Date.prototype", "Object.create(Date.prototype)", "{}", "5", "null",
		"undefined", "new Boolean(true)"},
	"SharedArrayBuffer.prototype": {"new SharedArrayBuffer(8)", "new SharedArrayBuffer(0)", "new SharedArrayBuffer(4, {maxByteLength: 16})",
		"(__s = new SharedArrayBuffer(2, {maxByteLength: 8}), __s.grow(6), __s)", "new ArrayBuffer(8)", "new ArrayBuffer(4, {maxByteLength: 16})",
		"SharedArrayBuffer.prototype", "Object.create(SharedArrayBuffer.prototype)", "new Uint8Array(new SharedArrayBuffer(2))", "{}", "undefined", "7"},
	"%TypedArray%.prototype": {"new Int8Array([1, -2, 127, -128])", "new Uint8Array([0, 255, 7])", "new Uint8ClampedArray([300, -5, 1.5])", "new Int16Array([-1, 32767, -32768])",
		"new Uint16Array([65535, 1])", "new Int32Array([-1, 2147483647, -2147483648])", "new Uint32Array([4294967295, 0, 5])", "new Float32Array([1.5, NaN, -0, Infinity, 3.4e38, 1e-45])",
		"new Float64Array([NaN, -0, 5e-324, -Infinity, 0.1])", "(typeof Float16Array === 'function' ? new Float16Array([1.5, NaN, -0, 65504, 6e-8]) : new Uint8Array(1))",
		"new BigInt64Array([-1n, 2n ** 63n - 1n, -(2n ** 63n), 0n])", "new BigUint64Array([2n ** 64n - 1n, 0n, 5n])", "new Uint8Array(new ArrayBuffer(16), 4, 6)",
		"new Float64Array([1, -2, 2 ** 53 - 1, -(2 ** 52), 0, 1e15, 9])", "new Float32Array([16777216, -3, 0, 100])", "new Float64Array([2 ** 53, 1])",
		"(typeof Float16Array === 'function' ? new Float16Array([2048, -1, 0, 65504]) : new Uint8Array(1))", "new Int16Array(new ArrayBuffer(16), 2)",
		"new Uint32Array(new ArrayBuffer(8, {maxByteLength: 32}))", "new Uint32Array(new ArrayBuffer(8, {maxByteLength: 32}), 4)",
		"(__b = new ArrayBuffer(16, {maxByteLength: 32}), __t = new Uint16Array(__b, 4, 4), __b.resize(8), __t)", "(__b = new ArrayBuffer(16, {maxByteLength: 32}), __t = new Uint16Array(__b, 8), __b.resize(4), __t)",
		"(__b = new ArrayBuffer(16, {maxByteLength: 32}), __t = new Uint16Array(__b), __b.resize(7), __t)", "(__b = new ArrayBuffer(16), __t = new Float64Array(__b), __b.transfer(), __t)",
		"(__b = new ArrayBuffer(8, {maxByteLength: 16}), __t = new Int32Array(__b, 4), __t)", "(__b = new ArrayBuffer(12), __t = new Uint8Array(__b), __t.set([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]), __t)",
		"(__b = new ArrayBuffer(24), __t = new Uint16Array(__b, 2, 8), new Uint8Array(__b).set(Array.from({length: 24}, (_, i) => i + 1)), __t)", "new Int32Array(new SharedArrayBuffer(8))", "new Uint8Array(0)",
		"(ArrayBuffer.prototype.transferToImmutable ? new Uint8Array(new Uint8Array([1, 2]).buffer.transferToImmutable()) : new Uint8Array(1))",
		"new (class extends Uint8Array {})([1, 2, 3])", "(__t = new Uint8Array([1, 2, 3]), __t.constructor = Int8Array, __t)",
		"Object.setPrototypeOf(new Uint16Array([1, 2]), Int8Array.prototype)",
		"{}", "undefined", "[1, 2]", "new DataView(new ArrayBuffer(4))", "Uint8Array.prototype", "Object.create(Uint8Array.prototype)", "7"},
	"Uint8Array.prototype": {"new Uint8Array(0)", "new Uint8Array([0])", "new Uint8Array([255, 1])", "new Uint8Array([0xfb, 0xff, 0xbf])", "new Uint8Array([1, 2, 3, 4])",
		"new Uint8Array([104, 101, 108, 108, 111])", "Uint8Array.from({length: 300}, (_, i) => i * 7)", "new Uint8Array(new ArrayBuffer(16), 5, 7)",
		"(__b = new ArrayBuffer(8), __t = new Uint8Array(__b), __b.transfer(), __t)", "(__b = new ArrayBuffer(8, {maxByteLength: 16}), __t = new Uint8Array(__b, 4, 4), __b.resize(6), __t)",
		"new Uint8Array(new SharedArrayBuffer(4))", "new Int8Array([1])", "new Uint8ClampedArray([1])", "{}", "undefined", "[1, 2]"},
	"DataView.prototype": {"new DataView(new ArrayBuffer(16))", "new DataView(new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8, 0x80, 0xff, 0x7f, 0xfe, 0x12, 0x34, 0x56, 0x78]).buffer)",
		"new DataView(new Uint8Array([0, 0, 0xc0, 0x7f, 0, 0, 0x80, 0x7f, 1, 0, 0x80, 0xff, 0, 0x7c, 1, 0x7c, 0, 0xfe, 1, 0, 0, 0x80, 0xff, 0xff]).buffer)",
		"new DataView(new Float64Array([NaN, -0, 5e-324, -Infinity]).buffer)", "new DataView(new ArrayBuffer(16), 4, 6)", "new DataView(new ArrayBuffer(8, {maxByteLength: 16}), 2)",
		"(__b = new ArrayBuffer(8, {maxByteLength: 16}), __d = new DataView(__b, 2, 4), __b.resize(4), __d)", "(__b = new ArrayBuffer(8), __d = new DataView(__b), __b.transfer(), __d)", "(__b = new ArrayBuffer(8, {maxByteLength: 16}), __d = new DataView(__b, 6), __b.resize(4), __d)", "(__b = new ArrayBuffer(8, {maxByteLength: 16}), __d = new DataView(__b), __b.transfer(), __d)", "(__b = new ArrayBuffer(8), __d = new DataView(__b, 0, 0), __b.transfer(), __d)",
		"new DataView(new SharedArrayBuffer(8))", "new DataView(ArrayBuffer.prototype.transferToImmutable ? new ArrayBuffer(8).transferToImmutable() : new ArrayBuffer(8))", "{}", "undefined", "new Uint8Array(4)", "DataView.prototype"},
	"BigInt.prototype": {"0n", "1n", "-1n", "7n", "-255n", "2n**63n", "2n**64n - 1n", "2n**64n", "-(2n**64n)", "2n**71n + 5n", "10n**40n", "-(10n**40n) - 1n",
		"3n**200n", "-(7n**500n)", "2n**1000n - 1n", "Object(5n)", "Object(-(2n**80n))", "BigInt.prototype", "5", "'5'", "undefined", "null", "{}", "Symbol()"},
	"Boolean.prototype": {"true", "false", "new Boolean(true)", "new Boolean(false)", "Object(false)", "0", "1", "null", "undefined",
		"'true'", "{}", "new Number(1)", "Symbol()", "Object.create(Boolean.prototype)", "Boolean.prototype"},
	"Number.prototype": {"0", "-0", "1", "-1", "7", "255", "-255", "0.1", "-0.1", "0.5", "1.5", "0.3", "4.35", "1/3", "-2/3", "Math.PI", "-Math.E",
		"123456789.123", "1e21", "1e22", "123456789012345680000", "1e-6", "1e-7", "1.2345e-7", "5e-324", "2.2250738585072014e-308",
		"2.225073858507201e-308", "1.7976931348623157e308", "1e300", "2**31", "2**32", "2**52", "2**53", "2**53 + 2", "2**64", "2**-1074",
		"4.5e15", "0.000001234", "1.005", "NaN", "Infinity", "-Infinity", "new Number(42)", "new Number(-1.25)", "'str'", "{}", "true",
		"undefined", "null", "5e-7", "9.5", "99.99", "999999999999999900000", "0.000001"},
}

var jsMapSelves = []string{"new Map()",
	"new Map([[1, 'a'], [-0, 'z'], [NaN, 'n'], ['k', 'v'], ['héllo', 2], [2.5, 1], [true, 1], [null, 2], [undefined, 3], [300, 4], ['\\ud800', 5], ['1', 6], ['\\ud800\\udc00', 7]])",
	"new Map([[__K, 'obj'], [__S, 'sym'], [__R, 'reg'], [10n, 'big'], [-5n, 'neg'], [0n, 'zero'], [2n ** 70n, 'huge']])",
	"new Map(Array.from({length: 4}, (_, i) => [i, i]))",
	"(() => { const m = new Map(Array.from({length: 4}, (_, i) => [i, i])); m.delete(1); return m })()",
	"new Map(Array.from({length: 150}, (_, i) => [i % 2 ? i * 7 : 'k' + i, i]))",
	"new Map([['x'.repeat(30) + 'y'.repeat(30), 1], ['ke' + 'y', 2]])",
	"{}", "new Set([1])", "new WeakMap()", "Map.prototype", "Object.create(new Map())", "undefined", "1",
	"new (class extends Map {})([[1, 2], ['k', 3]])", "new Proxy(new Map([[1, 2]]), {})", "function () {}"}

var jsSetSelves = []string{"new Set()",
	"new Set([1, -0, NaN, 'k', 'héllo', 2.5, true, null, undefined, 300, '\\ud800', '1', '\\ud800\\udc00'])",
	"new Set([__K, __S, __R, 10n, -5n, 0n, 2n ** 70n])",
	"new Set(Array.from({length: 4}, (_, i) => i))",
	"(() => { const m = new Set(Array.from({length: 4}, (_, i) => i)); m.delete(1); return m })()",
	"new Set(Array.from({length: 150}, (_, i) => i % 2 ? i * 7 : 'k' + i))",
	"new Set(['x'.repeat(30) + 'y'.repeat(30), 'ke' + 'y'])",
	"{}", "new Map([[1, 1]])", "new WeakSet()", "Set.prototype", "Object.create(new Set())", "undefined", "1",
	"new (class extends Set {})([1, 'k'])", "new Proxy(new Set([1]), {})"}

var jsWeakMapSelves = []string{"new WeakMap()", "new WeakMap([[__K, 'obj'], [__S, 'sym']])",
	"new WeakMap(Array.from({length: 4}, (_, i) => [{}, i]))", "new WeakMap([[__K, 1], [__S, 2], [{}, 3], [Symbol('q'), 4]])",
	"{}", "new Map()", "new WeakSet()", "WeakMap.prototype", "undefined",
	"new (class extends WeakMap {})([[__K, 1]])", "new Proxy(new WeakMap(), {})"}

var jsWeakSetSelves = []string{"new WeakSet()", "new WeakSet([__K, __S])", "new WeakSet(Array.from({length: 4}, () => ({})))",
	"{}", "new Set()", "new WeakMap()", "WeakSet.prototype", "undefined"}

// jsCollArgs are the keys, and a value, of the collection methods: every kind of key, each equal to
// one the receivers hold, a rope, BigInts and symbols weak collections hold and do not.
var jsCollArgs = []string{"0", "-0", "1", "NaN", "2.5", "300", "'k'", "'ke' + 'y'", "'héllo'", "''", "'x'.repeat(30) + 'y'.repeat(30)", "__K", "{}",
	"__S", "__R", "Symbol('z')", "10n", "-5n", "0n", "2n ** 70n", "true", "null", "undefined", "'k' + 3",
	"'\\ud800'", "'\\ud800' + ''.padEnd(1, '\\udc00')", "'1'", "Object(Symbol('w'))", "-(2n ** 70n)"}

// jsCoreMethodSelves are receivers the oracle calls one method on, with that method's argument lists
// only (jsCoreMethodCalls).
var jsCoreMethodSelves = map[string][]string{
	"normalize": jsNormalizeSelves,
	"bind":      jsBindSelves,
}

// jsBindSelves are functions to bind: of each kind, their length and name redefined to every kind of
// value, deleted, redefined after others, behind a getter; bound, proxied, of other prototypes.
var jsBindSelves = []string{"function f(a, b, c) {}", "(a, b) => a", "class A { constructor(x) {} }", "(class B extends Array {})", "Math.max", "function () {}",
	"async function af(x) {}", "function* gf() {}", "Symbol", "Function.prototype", "function f(a) {}.bind(1, 2)", "new Proxy(function p(a) {}, {})",
	"Object.defineProperty(function g() {}, 'length', {value: 2.5})", "Object.defineProperty(function g() {}, 'length', {value: -3})",
	"Object.defineProperty(function g() {}, 'length', {value: -0})", "Object.defineProperty(function g() {}, 'length', {value: Infinity})",
	"Object.defineProperty(function g() {}, 'length', {value: 2 ** 31 - 1})", "Object.defineProperty(function g() {}, 'length', {value: 2 ** 31})",
	"Object.defineProperty(function g() {}, 'length', {value: NaN})", "Object.defineProperty(function g() {}, 'length', {value: '3'})",
	"Object.defineProperty(function g() {}, 'length', {get() { __log.push('l'); return 4 }})", "Object.defineProperty(function g() {}, 'name', {value: 42})",
	"Object.defineProperty(function g() {}, 'name', {value: 'é'})", "Object.defineProperty(function g() {}, 'name', {value: undefined})",
	"Object.defineProperty(function g() {}, 'name', {get() { __log.push('n'); return 'gn' }})",
	"Object.defineProperty(function g() {}, 'name', {value: String(12345).padStart(30, 'n') + __K.constructor.name})",
	"(() => { const f = function h() {}; delete f.length; return f })()", "(() => { const f = function h() {}; delete f.name; return f })()",
	"(() => { const f = function h(a, b) {}; delete f.name; f.x = 1; Object.defineProperty(f, 'name', {value: 'late'}); return f })()",
	"Object.setPrototypeOf(function q() {}, null)", "Object.setPrototypeOf(function q() {}, Array)", "Object.freeze(function fz(a) {})",
	"Object.preventExtensions(function pe(a) {})", "(() => { const f = (a) => a; delete f.name; return f })()",
	"(() => { const f = (a) => a; delete f.name; f.s = 'str'; return f })()", "(() => { const f = (a, b) => a; delete f.length; f.n = 3; return f })()",
	"(() => { const f = (a, b) => a; delete f.length; delete f.name; f.length = 'q'; f.name = 'r'; return f })()"}

// jsCoreArgs are the arguments the oracle passes, alone and in pairs, as JavaScript expressions.
var jsCoreArgs = []string{
	"0", "-0", "1", "-1", "0.5", "-0.5", "1.5", "-1.5", "2.5", "-2.5", "0.49999999999999994", "-0.49999999999999994",
	"4503599627370495.5", "4503599627370496", "-4503599627370497", "9007199254740991", "9007199254740992",
	"1e21", "-1e21", "1e300", "5e-324", "Infinity", "-Infinity", "NaN", "2**31", "2**32", "2**32 + 5", "-(2**32) - 5",
	"4294967295", "2147483648", "2147483647", "-2147483649", "3.7", "-3.7", "123456789012345678", "'5'", "'abc'", "''",
	"'  7 '", "true", "null", "undefined", "{valueOf() { __log.push('v'); return 3.5 }}",
	"{valueOf() { throw new TypeError('boom') }}", "Symbol('s')", "10n", "[]", "[7]",
	"{toString() { __log.push('t'); return '9' }}",
	"3.4028235677973366e38", "3.4028234663852886e38", "3.4028235677973362e38", "1e-45", "7e-46", "2**-150", "2**-149", "-(2**-149)",
	"1.0000001", "16777217", "16777219", "0.1", "1/3", "2", "9", "2**1023", "5e-324", "1e-310", "-9", "0.25", "1e-300", "1e300 * 10",
}

// jsCoreHolderCallsDataView are DataView offsets, values and orders: rounding edges of binary32 and
// binary16, BigInts past 64 bits, conversions in order.
// jsAtomicsCalls are typed array, index and value operands: every element type, shared and immutable
// buffers, detached and shrunk views, indexes in and past range or converted, values of each type,
// wrapping, huge, converted and of the wrong numeric type.
var jsAtomicsCalls = func() []string {
	tas := []string{"new Int8Array([1, -2, 127, -128])", "new Uint8Array([0, 255, 7, 9])", "new Int16Array([-1, 32767, -32768, 3])", "new Uint16Array([65535, 1, 2, 3])",
		"new Int32Array([-1, 2147483647, -2147483648, 5])", "new Uint32Array([4294967295, 0, 5, 6])", "new BigInt64Array([-1n, 2n ** 63n - 1n, -(2n ** 63n), 0n])",
		"new BigUint64Array([2n ** 64n - 1n, 0n, 5n, 6n])", "new Float64Array([1.5, 2, 3, 4])", "new Uint8ClampedArray(4)", "new Int32Array(new SharedArrayBuffer(16))",
		"(__b = new ArrayBuffer(16), __t = new Int32Array(__b), __b.transfer(), __t)", "(__b = new ArrayBuffer(16, {maxByteLength: 32}), __t = new Int16Array(__b, 2), __b.resize(6), __t)",
		"(ArrayBuffer.prototype.transferToImmutable ? new Int32Array(new Int32Array([4, 5, 6, 7]).buffer.transferToImmutable()) : new Int32Array(4))", "new Uint8Array(new ArrayBuffer(8), 3, 4)",
		"[1, 2]", "{}", "undefined"}
	idx := []string{"0", "1", "3", "4", "-1", "1.9", "NaN", "undefined", "'2'", "{valueOf() { __log.push('i'); return 1 }}", "2 ** 53", "Infinity"}
	vals := []string{"5", "-1", "300", "65537", "4294967297", "1e300", "-1e300", "2 ** 53 + 2", "1.9", "-1.9", "-0", "NaN", "Infinity", "undefined", "'7'", "true",
		"{valueOf() { __log.push('v'); return 3 }}", "5n", "-1n", "2n ** 64n + 3n", "-(2n ** 70n)", "{valueOf() { __log.push('b'); return 9n }}"}
	var calls []string
	for _, t := range tas {
		for _, i := range idx[:4] {
			for _, v := range vals {
				calls = append(calls, t+", "+i+", "+v, t+", "+i+", "+v+", "+vals[0], t+", "+i+", "+v+", "+v)
			}
		}
		for _, i := range idx[4:] {
			calls = append(calls, t+", "+i, t+", "+i+", 5", t+", "+i+", 5n", t+", "+i+", 1, 2", t+", "+i+", 1n, 2n")
		}
		calls = append(calls, t)
	}
	return calls
}()

var jsCoreHolderCallsDataView = []string{"0, 3.4028235677973366e38", "0, 3.4028234663852886e38", "0, 3.4028235677973362e38", "0, 1.401298464324817e-45",
	"0, 7.006492321624085e-46", "0, 7.006492321624087e-46", "0, 2.1019476964872256e-45", "0, 1.1754942106924411e-38", "0, 1.1754943508222875e-38",
	"0, 1.0000000596046448", "0, 1.0000001788139343", "0, 16777217", "0, -16777219", "0, 65504", "0, 65520", "0, 65519.99", "0, 5.960464477539063e-8",
	"0, 2.9802322387695312e-8", "0, 2.9802322387695313e-8", "0, 8.940696716308594e-8", "0, 6.097555160522461e-5", "0, 1.337", "0, -2.5e-310", "0, 1e-40",
	"0, 2**53 + 2, true", "1, 0x12345678, false", "1, 0x12345678, 1", "0, -(2**31) - 1", "0, 2**32 + 5", "0, 1e21", "0, -1e21", "0, 4294967296.5", "0, -0.5",
	"0, 2n**63n", "0, -(2n**63n) - 1n", "0, 2n**64n + 7n", "0, 2n**70n - 1n", "0, 255n, true", "2, -2n, false", "0, '0x10'", "0, true", "0, {valueOf() { __log.push('x'); return 9 }}",
	"{valueOf() { __log.push('i'); return 1 }}, {valueOf() { __log.push('x'); return 9 }}", "{valueOf() { throw new Error('i') }}, 1", "0, 1, {valueOf() { __log.push('e'); return 1 }}",
	"0, 1, 'x'", "0, 1, ''", "0, 1, 0n", "0, 1, null", "0, 1, NaN", "0, 1, Symbol()", "0, undefined", "1, 1, 1, 1", "2**53 - 1", "2**53, 1", "-0.5, 7", "Infinity, 1"}

// jsCoreHolderArgs replace jsCoreArgs for a holder whose methods want other arguments.
var jsCoreHolderArgs = map[string][]string{
	"Date.prototype":        {"0"},
	"ArrayBuffer.prototype": {"0"},
	"Symbol.prototype":      {"0"},
	"Boolean.prototype":     {"0"},
	"BigInt": {"0", "1", "2", "3", "7", "8", "9", "15", "16", "17", "63", "64", "65", "100", "200", "-1", "2 ** 53 - 1", "2 ** 53", "1.9", "-0.5", "NaN", "Infinity", "undefined", "'8'", "null", "true", "1n",
		"{valueOf() { __log.push('b'); return 4 }}", "0n", "5n", "-5n", "-4n", "-3n", "127n", "128n", "-128n", "-129n", "255n", "256n", "-256n", "2n ** 63n", "-(2n ** 63n)", "2n ** 64n - 1n", "-(2n ** 64n)",
		"2n ** 64n + 1n", "2n ** 200n + 12345n", "-(2n ** 200n) - 1n", "-(2n ** 200n)", "0x123456789abcdef0123456789n", "-0x80000000000000000000n", "'42'", "'-42'", "'x'", "{valueOf() { __log.push('x'); return 300n }}", "Symbol('s')"},
	"Uint8Array.prototype": {"undefined", "{}", "{alphabet: 'base64url'}", "{omitPadding: true}", "{alphabet: 'base64url', omitPadding: true}", "null", "5",
		"{get alphabet() { __log.push('a'); return 'base64' }}", "{alphabet: 'x'}"},
	"%TypedArray%.prototype": {"0", "1", "-1", "-4", "3", "100", "-100", "1.7", "-0", "NaN", "Infinity", "-Infinity", "'1'", "true", "null", "1n", "Symbol('s')",
		"255", "-128", "65535", "4294967295", "1.5", "0.1", "5e-324", "-1n", "0n", "5n", "2n ** 63n - 1n", "-(2n ** 63n)", "2n ** 64n - 1n", "2n ** 64n", "-(2n ** 63n) - 1n", "2n ** 63n", "undefined",
		"{valueOf() { __log.push('v'); return 2 }}", "{valueOf() { try { __b.transfer() } catch (e) {} return 0 }}", "{valueOf() { try { __b.resize(0) } catch (e) {} return 0 }}"},
	"DataView.prototype": {"0", "1", "3", "7", "-1", "8", "1.5", "NaN", "undefined", "true", "'2'", "-0", "-255", "65535", "1e300", "2**53", "1n", "-1n",
		"{valueOf() { __log.push('v'); return 1 }}", "Symbol()"},
	"BigInt.prototype": {"undefined", "2", "3", "8", "10", "16", "36", "1", "37", "0", "-1", "1.9", "NaN", "Infinity", "'16'", "null",
		"{valueOf() { __log.push('v'); return 7 }}", "{valueOf() { throw new TypeError('boom') }}", "Symbol('a')", "10n"},
	"Map.prototype":     jsCollArgs,
	"Set.prototype":     jsCollArgs,
	"WeakMap.prototype": jsCollArgs,
	"WeakSet.prototype": jsCollArgs,
	"Number.prototype": {"undefined", "0", "1", "2", "3", "5", "7", "8", "10", "16", "20", "36", "37", "100", "101", "-1", "1.9", "NaN", "Infinity",
		"'16'", "null", "{valueOf() { __log.push('v'); return 16 }}", "{valueOf() { throw new TypeError('boom') }}", "Symbol('a')", "10n", "true"},
	"Array": {"1", "'a'", "undefined", "{}", "[]"},
	"Array.prototype": {"0", "-0", "1", "-1", "2", "3", "10", "-10", "-3", "NaN", "Infinity", "-Infinity", "undefined", "null", "'a'", "'1'", "1.5", "-0.5",
		"{}", "'x'.repeat(40) + 'y'", "1n", "2n", "true", "NaN", "{valueOf() { __log.push('v'); return 1 }}", "{valueOf() { throw new TypeError('boom') }}",
		"Symbol('s')", "{valueOf() { __a.length = 1; return 0 }}", "{valueOf() { __a.push(7); return 1 }}", "'ab'", "2 ** 32", "2 ** 53"},
	"String.prototype": {"0", "-0", "1", "-1", "2", "3", "10", "-10", "100", "0.5", "-0.5", "NaN", "Infinity", "-Infinity", "2**31",
		"undefined", "null", "'2'", "'x'", "'😀'", "{valueOf() { __log.push('v'); return 2 }}", "{valueOf() { throw new TypeError('boom') }}",
		"Symbol('a')", "10n", "'o'", "'lo'", "'é'", "'\\ud83d'", "'\\ude00'", "''", "'a😀'", "'wörld'", "/x/", "'Hello, World!'",
		"2**53", "-(2**53)", "2**62", "2**64", "-(2**64)", "1e300", "-1e300", "1.9", "-1.9", "4294967297", "2**28", "[3]"},
}

// jsCoreHolderCalls are argument lists the oracle also passes to every core builtin of a holder: the
// calls pairs of jsCoreArgs do not reach.
var jsCoreHolderCalls = map[string][]string{
	"DataView.prototype": jsCoreHolderCallsDataView,
	"Atomics":            jsAtomicsCalls,
	"Array.prototype": {"1, 2, 3", "'a', {}", "1.5, 2", "undefined, null", "NaN, 0, -0", "9, 1, 5", "'x', -2, -1", "{}, 1, 99", "1, {valueOf() { __log.push('s'); return 1 }}, {valueOf() { __log.push('e'); return 3 }}",
		"1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20", "2 ** 31, -(2 ** 31)", "0.5, 7, 1e9", "'s', Symbol('x')",
		"...Array.from({length: 70}, (_, i) => i)", "1n, 2n, 3n"},
	"Math": {"1, 2, 3", "3, 1, 2, NaN", "-0, 0", "0, -0", "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60, 61, 62, 63, 64, 65, 66, 67, 68, 69, 70, -5, 71",
		"...Array.from({length: 200}, (_, i) => (i * 37) % 101)", "...Array.from({length: 130}, (_, i) => i), NaN",
		"{valueOf() { __log.push('a'); return 2 }}, {valueOf() { __log.push('b'); return NaN }}, {valueOf() { __log.push('c'); return 1 }}",
		"...Array(63).fill(1), -0", "...Array(64).fill(-0), 0", "...Array(64).fill(0), -0", "...Array(127).fill(-1), 0, -0",
		"...Array(128).fill(5), -Infinity", "NaN, ...Array(70).fill(1), {valueOf() { __log.push('z'); return 1 }}, {valueOf() { throw new TypeError('late') }}",
		"...Array(64).fill(2), {valueOf() { __log.push('w'); return -0 }}", "...Array(64).fill(undefined)", "...Array(65).fill(Infinity)"},
	"Number": {"1, 2", "5, 5, 5"},
	"String.prototype": {"7, '\\udc00x\\ud800'", "8, '\\udc00\\ud800'", "9, '\\udc00\\ud800'", "40, '\\udc00é😀\\ud800'", "41, 'é😀'",
		"6, '😀'", "7, '😀'", "6, '\\ud800'", "6, '\\udc00'", "5, 'abc'", "3, {toString() { __log.push('f'); return 'z' }}",
		"0, {toString() { __log.push('f'); return 'z' }}", "Infinity, ''", "Infinity, 'z'", "2**29, 'z'"},
}

// fdlibmCalls reach every branch of the Math functions fdlibm makes: the reductions of each range,
// the tiny and huge ends, the huge arguments of tan.
var fdlibmCalls = []string{"0", "-0", "1", "-1", "0.5", "-0.5", "2", "-2", "Infinity", "-Infinity", "NaN", "5e-324", "-5e-324",
	"2.2250738585072014e-308", "1e-300", "1e300", "-1e300", "1.7976931348623157e308", "Math.PI", "Math.PI / 2", "-Math.PI / 2", "Math.PI / 4",
	"3 * Math.PI / 4", "0.1", "1e-10", "2**-28", "2**-30", "2**-56", "0.35", "0.69", "0.97", "0.99", "1.01", "1.5", "2.5", "3", "10", "21.9", "22",
	"100", "709.78", "709.79", "710.47", "710.4758600739439", "-710.4758600739439", "711", "-745.2", "-746", "1e9", "2**20", "2**30", "102940.38", "823550", "1e22", "-1e100",
	"6381956970095103 * 2**797", "5.319372648326541e+255", "'2'", "{valueOf() { __log.push('v'); return 0.5 }}",
	"{valueOf() { throw new TypeError('boom') }}", "Symbol('s')", "10n", "undefined", "null", "true", ""}

var atan2Calls = []string{"0, 0", "-0, 0", "0, -0", "-0, -0", "1, 0", "-1, 0", "0, 1", "0, -1", "1, 1", "-1, -1", "1, -1", "Infinity, Infinity",
	"-Infinity, Infinity", "Infinity, -Infinity", "-Infinity, -Infinity", "1, Infinity", "1, -Infinity", "-1, -Infinity", "Infinity, 1",
	"-Infinity, 1", "NaN, 1", "1, NaN", "1e300, 1e-300", "1e-300, 1e300", "-1e-300, -1e300", "3, 4", "-3, 4", "0.5, -0.7", "2, 1",
	"'1', '2'", "{valueOf() { __log.push('y'); return 1 }}, {valueOf() { __log.push('x'); return 2 }}", "1"}

var powCalls = []string{"2, 10", "2, 0.5", "-8, 1/3", "-8, 3", "-8, 2", "-8, -3", "-0, -3", "-0, -2", "0, -1", "-0, 0.5", "-Infinity, 0.5",
	"Infinity, 0.5", "-Infinity, 3", "-Infinity, -3", "-Infinity, 2", "1, Infinity", "-1, -Infinity", "1, NaN", "NaN, 0", "NaN, -0", "0.5, Infinity",
	"2, -Infinity", "0.5, -Infinity", "1e-320, 0.5", "1e-320, 2", "5e-324, -1", "1e-310, 1.5", "0.5, 1070", "2.5, -800", "10, -310", "10, -323.5",
	"1.9999999999, 1023.9999", "2, 1023.5", "2, 1024", "1.5, 1750", "-1.5, 1751", "1.0000000014242687, 2219939.227924442", "1 + 2**-52, 2**60",
	"1 - 2**-53, 2**60", "1 + 2**-52, 1e-300", "1 - 2**-53, -1e-300", "3, 2**-70", "1894.7978726548608, 44.994795717948364",
	"10.105316204937935, 0.05733438720853279", "0.00012820437930986112, 0.5767931550639673", "1.9477246452477175, -50",
	"92943566.59487534, 25", "-0.0002861246568825887, -1", "0.4877498149871826, -1.8917315044984093", "-2, 2**53", "-2, 2**53 + 2",
	"-2, 1e300", "-0.5, 2**52 + 1", "'3', '4'", "{valueOf() { __log.push('x'); return 2 }}, {valueOf() { __log.push('y'); return 3 }}",
	"2", ""}

func init() {
	jsCoreSelves["%ArrayIteratorPrototype%"] = []string{"[1, 2, 3].values()", "[1, 2, 3].keys()", "[1, 2, 3].entries()", "['a', {}, null].entries()",
		"(__i = [1, 2, 3].values(), __i.next(), __i)", "(__i = [1, 2].values(), __i.next(), __i.next(), __i)", "(__i = [1, 2].values(), __i.next(), __i.next(), __i.next(), __i)",
		"(__i = [1, 2].entries(), __i.next(), __i.next(), __i)", "(__i = [1, 2].keys(), __i.next(), __i.next(), __i)", "[].values()", "[, 1].values()", "[, 'x'].entries()",
		"new (class { #a = [1, 2]; #b = 0; #c = 0 })", "'aa'.matchAll(/a/g)", "(function (a, b, c) { return arguments })([1], 0, 0)",
		"(__i = Array.prototype.values.call(Object.setPrototypeOf([0, , 2], {1: 'p'})), __i.next(), __i)", "(__i = Object.assign([0, , 2], {q: 1}).values(), __i.next(), __i)",
		"[1.5, -0, NaN].values()", "[1.5, 2].entries()", "(__a = [1, 2, 3], __a.length = 10, __i = __a.values(), __a.length = 2, __i.next(), __i.next(), __i)",
		"(__a = [1, 2, 3], __a.length = 10, __i = __a.entries(), __i.next(), __i.next(), __i.next(), __i)", "Object.defineProperty([1, 2], 0, {get() { __log.push('g'); return 5 }}).values()",
		"new Uint8Array([4, 5]).values()", "Array.prototype.values.call({length: 2, 0: 'a'})", "Array.prototype.values.call('ab')", "(__i = [1].values(), __i.foo = 1, __i)",
		"[1n, Symbol.iterator, 'é😀'].values()", "Object.create(Object.getPrototypeOf([].values()))", "'ab'[Symbol.iterator]()", "new Map([[1, 2]]).values()", "{}", "undefined", "7",
		"(__a = Array.from({length: 70}, (_, i) => i), __i = __a.values(), __a.length = 5, __i)", "new Proxy([1, 2], {}).values()"}
	jsCoreHolderArgs["%ArrayIteratorPrototype%"] = []string{"1"}
	jsCoreSelves["RegExp.prototype"] = []string{"/a/", "/a/g", "/a/dgimsuy", "/a/v", "/x/iy", "new RegExp('')", "new RegExp('/')", "/a\\/b/", "/[/]/", "new RegExp('a\\nb')",
		"new RegExp('a\\\\nb')", "new RegExp('\\r')", "new RegExp('\\u2028')", "new RegExp('\\u2029x')", "/é😀/u", "/\\u2028/", "/(?:)/", "new (class extends RegExp {})('q', 'gm')",
		"RegExp.prototype", "Object.create(RegExp.prototype)", "{}", "undefined", "'re'", "7", "new Proxy(/a/g, {})"}
	jsCoreHolderArgs["RegExp.prototype"] = []string{"1"}
	for _, c := range []string{"Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array", "Float32Array", "Float64Array", "Float16Array", "BigInt64Array", "BigUint64Array"} {
		jsCoreSelves[c] = []string{c, "undefined", "(class extends " + c + " {})"}
		jsCoreHolderArgs[c] = jsTACtorArgs
		jsCoreHolderCalls[c] = jsTACtorCalls
	}
	jsCoreSelves["%TypedArray%"] = []string{"Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array", "Float32Array", "Float64Array", "Float16Array", "BigInt64Array", "BigUint64Array", "undefined", "Object", "(class extends Uint8Array {})", "{}"}
	jsCoreHolderArgs["%TypedArray%"] = []string{"0", "1.5", "-0", "NaN", "300", "-129", "2**40", "70000", "4294967297", "1n", "-1n", "2n ** 64n + 3n", "'7'", "null", "undefined", "Symbol('s')", "{valueOf() { __log.push('v'); return 4 }}", "[1]", "true", "1e300", "Infinity", "0.1", "65504.5", "3.4e39", "-5e-324"}
	jsCoreMethodCalls["of"] = append(jsCoreMethodCalls["of"], "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20", "...Array.from({length: 300}, (_, i) => i * 1.5 - 7)", "1n, 2n, 3n", "1, 2n", "1n, 2", "1, undefined, 3")
	for _, fn := range []string{"log", "log1p", "log2", "log10", "exp", "expm1", "cbrt", "asin", "acos", "atan", "asinh", "acosh",
		"atanh", "sinh", "cosh", "tanh", "tan", "sin", "cos"} {
		jsCoreMethodCalls[fn] = fdlibmCalls
	}
	jsCoreMethodCalls["atan2"] = atan2Calls
	jsCoreMethodCalls["pow"] = powCalls
	jsCoreMethodCalls["f16round"] = []string{"65504", "65519.99", "65520", "-65520", "1e5", "5.960464477539063e-8", "2.9802322387695312e-8", "2.9802322387695313e-8", "-2.98e-8",
		"6.103515625e-5", "6.097555160522461e-5", "1.00048828125", "1.00146484375", "1.0009765625", "0.1", "-0", "NaN", "-Infinity", "1e-300", "5e-324", "'2.5'", "{valueOf() { __log.push('o'); return 1.5 }}"}
	jsCoreMethodCalls["escape"] = []string{"'abcXYZ019@*_+-./'", "' !\\u007f\\u0080\\u00ff\\u0100\\u07ff\\u0800\\uffff'", "'\\ud83d\\ude00x\\ud800y\\udfff'", "'é'.repeat(5000)",
		"'a%b'.repeat(3000)", "'%u00'", "12.5", "null", "{toString() { __log.push('s'); return 'q r' }}", "Symbol()"}
	jsCoreMethodCalls["unescape"] = []string{"'abc'", "'%41%42%4a%4A'", "'%u0041%U0041%u004a'", "'%'", "'%4'", "'%u004'", "'%uZZZZ%ZZ'", "'%u%41'", "'%e9%E9%ff%80%7f'",
		"'%ud83d%ude00'", "'%uD83D\\ude00'", "'\\ud83d%uDE00'", "'%ud83d%ud83d%ude00'", "'%ud800x%udc00'", "'%udc00%ud800'", "'%ud83d\\u{1dc00}'", "'é%41ü%u20ac'",
		"'%41'.repeat(5000)", "'%u20ac'.repeat(3000) + '%'", "escape('\\u{10ffff}\\uffff\\u0080 é')", "12", "undefined", "{toString() { __log.push('s'); return '%41' }}"}
	dateSetCalls := []string{"", "1", "1, 2", "1, 2, 3", "1, 2, 3, 4", "1, 2, 3, 4, 5", "-1", "1e9", "-1e9", "NaN", "Infinity", "-Infinity", "-0", "1.9", "-1.9",
		"2**40", "2**40 - 1", "-(2**40) + 1", "-(2**40)", "2**53", "1e300", "undefined", "null", "true", "false", "'5'", "Symbol()", "1n",
		"{valueOf() { __log.push('v'); return 3 }}", "1, {valueOf() { __log.push('w'); return 4 }}", "1, undefined", "1, NaN", "1, 2, NaN",
		"275760, 8, 13", "275760, 8, 14", "-271821, 3, 20", "-271821, 3, 19", "1e17, -12e17", "0, 12e17", "1970, -1", "2000, 1, 29", "1900, 1, 29",
		"2100, 13, 1", "-1, -13, -400", "1e8, 0", "99", "-400, 1, 29", "-401, 1, 29", "2**40 - 1, 0", "0, 2**40 - 1", "0, -(2**40) + 1", "0, 0, 1e15", "0, 0, -1e15",
		"24, 60, 60, 1000", "-1, -1, -1, -1", "1e15, 1e15", "2**31, 2**31, 2**31, 2**31", "0.5, -0.5", "1, 2, 3, {valueOf() { __log.push('l'); return 5 }}"}
	for _, m := range []string{"setUTCMilliseconds", "setUTCSeconds", "setUTCMinutes", "setUTCHours", "setUTCDate", "setUTCMonth", "setUTCFullYear"} {
		jsCoreMethodCalls[m] = dateSetCalls
	}
	jsCoreMethodCalls["setTime"] = []string{"", "0", "-0", "1.9", "-1.9", "8.64e15", "8.64e15 + 1", "-8.64e15", "-8.64e15 - 1", "NaN", "Infinity", "undefined",
		"null", "true", "'7'", "1e300", "2**31", "-(2**31) - 1", "{valueOf() { __log.push('v'); return 5 }}", "Symbol()"}
	jsCoreMethodCalls["UTC"] = []string{"", "2000", "99", "0", "-0.5", "-0", "99.9", "100", "-1", "2000, 0", "2000, 11, 31, 23, 59, 59, 999", "2000, 12", "2000, -1",
		"1970, 0, 1, 0, 0, 0, 0, 99", "NaN", "2000, NaN", "275760, 8, 13", "275760, 8, 13, 0, 0, 0, 1", "-271821, 3, 20", "-271821, 3, 19, 23, 59, 59, 999",
		"1e17, -12e17", "-1e17, 12e17", "2**40, 0", "2**40 - 1, 0", "2**53, 0", "1e300", "Infinity", "-Infinity, 0", "'2000'", "{valueOf() { __log.push('y'); return 2001 }}",
		"2000, 1, 29.9, -1.5, 61, 3601, -0.5", "2000, 0, 1, 1e20", "2000, 0, 1, 0, 0, 0, 1e300", "2000, 1e9", "true, null", "2000, 0, 1, 2**52", "1900, 1, 29",
		"2000, 0, 1, -1e15, 1e15", "undefined, 1", "2000, undefined", "1, 2, 3, 4, 5, 6, 7, 8, 9", "2000, 0, {valueOf() { __log.push('d'); return 2 }}, 1n",
		"1e6, -9e6", "1e6, -11e6", "1000000.5, -9e6", "999999.9, -9e6", "1e6, -1e7", "1e6, -10000000.5", "-1e6, 1e7", "-1e6, 10000000.5", "-1e6, 1e7 - 1",
		"-1e6, 0, 1, 8777000000", "-1e6, 0, 1, 8766000000", "-999999, 11, 31, 8766000000", "-1000000, 2, 1, 8777000000", "-600000, 1, 29, 5e9", "2000, 0, -1.5"}
	reflectObjs := []string{"{}", "{a: 1}", "Object.freeze({a: 1})", "Object.seal({a: 1})", "Object.preventExtensions({a: 1})", "Object.preventExtensions({get a() { return 1 }})",
		"Object.freeze({get a() { return 1 }, b: 2})", "Object.freeze([])", "Object.freeze([1])", "Object.seal([1])", "new Proxy({}, {})",
		"new Proxy({}, {isExtensible() { __log.push('t'); return true }, getPrototypeOf() { __log.push('p'); return null }})", "Object.freeze(function () {})",
		"Object.preventExtensions(Object.defineProperty({}, 'x', {value: 1}))", "Object.preventExtensions(Object.defineProperty({}, 'x', {value: 1, writable: true}))",
		"Object.preventExtensions(Object.defineProperty({}, 'x', {value: 1, configurable: true}))", "Object.freeze(new Uint8Array(0))", "Object.freeze(new Uint8Array(2).subarray(2))",
		"Object.freeze(Object.create(null))", "Object.preventExtensions({})", "class A {}", "class B extends Array {}", "Object.create(new Proxy({}, {}))",
		"Object.create(new Proxy(function () {}, {}))", "new Proxy(function () {}, {})", "(function () { var o = {a: 1, b: 2}; delete o.a; return Object.freeze(o) })()",
		"(function () { var o = {a: 1, b: 2}; Object.freeze(o); return Object.create(o) })()", "Object.freeze(Object.fromEntries(Array.from({length: 20}, (_, i) => ['k' + i, i])))",
		"globalThis", "Math", "Object.prototype", "Object.create(null)", "Object.freeze({[__S]: 1})", "(function () { return arguments })()",
		"Object.freeze((function () { return arguments })())", "new Error('e')", "Object.freeze(new Date(0))", "5", "'s'", "null", "undefined", "Symbol()", "1n", ""}
	for _, m := range []string{"isExtensible", "isFrozen", "isSealed", "getPrototypeOf"} {
		jsCoreMethodCalls[m] = reflectObjs
	}
	jsCoreMethodCalls["values"] = append(append([]string{}, reflectObjs...), "{a: 1, b: 's', c: null, d: {}, e: undefined, f: 2.5, [__S]: 2}", "{1: 'x', a: 2}",
		"{a: 1, get b() { __log.push('g'); return 2 }, c: 3}", "Object.defineProperty({a: 1, c: 3}, 'b', {value: 2, enumerable: false})",
		"(function (a) { a = 5; return arguments })(1)", "new (class { #x = 1; a = 2; b = 3 })()", "Object.create({p: 1}, {a: {value: 2, enumerable: true}})",
		"Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i]))", "{'': 1, 'x y': 2, 'ü': 3, ['a'.repeat(30)]: 4}",
		"(function () { var o = {a: 1, b: 2, c: 3}; delete o.b; return o })()", "{a: -0, b: NaN, c: 1n, d: __S}")
	for _, m := range []string{"entries", "getOwnPropertyNames", "getOwnPropertySymbols", "ownKeys"} {
		jsCoreMethodCalls[m] = jsCoreMethodCalls["values"]
	}
	jsCoreMethodCalls["for"] = []string{"'r'", "'a'", "'0'", "''", "1", "undefined", "__S", "'r'.repeat(1)", "{toString() { __log.push('t'); return 'r' }}",
		"(Array.from({length: 40}, (_, i) => Symbol.for('reg' + i)), 'reg39')", "'reg' + 7"}
	jsCoreMethodCalls["keyFor"] = []string{"__R", "__S", "Symbol.iterator", "Symbol.for('k')", "Symbol.for('0')", "Symbol.for(1)", "'x'", "undefined", "1", "{}", "Symbol()"}
	var lockObjs []string
	for _, o := range reflectObjs {
		if o != "globalThis" && o != "Math" && o != "Object.prototype" {
			lockObjs = append(lockObjs, o)
		}
	}
	lockObjs = append(lockObjs, "{a: 1, get b() { return 1 }, set c(v) {}, d: 's'}", "new (class { #x = 1; a = 2 })()", "(function (a) { return arguments })(1)",
		"{[__S]: 1, a: 2}", "(function () { var o = {a: 1, b: 2}; delete o.a; return o })()", "Object.defineProperty({a: 1}, 'b', {value: 2})",
		"Promise.prototype", "Object.create(Promise.prototype)", "Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i]))")
	for _, m := range []string{"freeze", "seal", "preventExtensions"} {
		jsCoreMethodCalls[m] = lockObjs
	}
	jsCoreSelves["Object.prototype"] = []string{"{}", "{a: 1, b: 2}", "Object.create(null)", "[]", "function f() {}", "'str'", "5", "null", "undefined", "true", "Symbol()",
		"new Proxy({a: 1}, {})", "Object.prototype", "Array.prototype", "Function.prototype", "Object.freeze({a: 1})", "(function () { var o = {a: 1, b: 2}; delete o.a; return o })()",
		"{get a() { return 1 }}", "{[__S]: 1}", "Object.defineProperty({}, 'h', {value: 1})", "Object.fromEntries(Array.from({length: 20}, (_, i) => ['k' + i, i]))", "globalThis",
		"{get a() { return 1 }, set b(v) {}, h: 2}", "Object.create({set a(v) {}, get b() { return 2 }})", "Object.create(Object.create({get h() { return 1 }, a: 3}))",
		"Object.defineProperty({}, 'a', {get: function () { return 1 }.bind(null), configurable: true})", "Object.create(function f() {})", "Object.create(new Proxy({}, {}))",
		"(function () { var o = Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i])); delete o.k19; Object.defineProperty(o, 'k19', {set(v) {}}); return o })()",
		"Object.create(Object.defineProperty(Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i])), 'a', {get() { return 1 }}))", "new Error('e')", "__L",
		"{a0: 0, a1: 1, a2: 2, a3: 3, a4: 4, a5: 5, a6: 6, a7: 7, a8: 8, get h() { return 1 }, set a(v) {}}", "Object.setPrototypeOf([1, 2], {get length() { return 1 }, get 0() { return 2 }})",
		"(function () { var o = Object.fromEntries(Array.from({length: 20}, (_, i) => ['k' + i, i])); Object.defineProperty(o, 'k19', {get() { return 1 }}); return o })()"}
	jsCoreHolderArgs["Object.prototype"] = []string{"'a'", "'b'", "__S", "'h'", "'length'", "0", "'k19'", "{}", "[]", "function f() {}", "Object.prototype", "Array.prototype",
		"Object.create(Object.create(Object.prototype))", "Object.create(null)", "Object.create(new Proxy({}, {}))", "undefined", "null", "'a' + 'b'", "Symbol.iterator",
		"{toString() { __log.push('k'); return 'a' }}", "{toString() { throw new TypeError('key') }}", "1n"}
	jsCoreMethodCalls["getOwnPropertyDescriptor"] = []string{"{a: 1}, 'a'", "{a: 1}, 'b'", "{a: 1, b: 'x', c: 3}, 'c'", "{a: undefined}, 'a'", "{a: 1}",
		"{get a() { __log.push('g'); return 1 }}, 'a'", "{set a(v) {}}, 'a'", "{get a() { return 1 }, set a(v) {}}, 'a'", "Object.freeze({a: 1, b: 2}), 'b'",
		"Object.defineProperty({}, 'x', {value: 2}), 'x'", "Object.defineProperty({}, 'x', {get: () => 1, enumerable: true}), 'x'", "{[__S]: 3}, __S", "{[__R]: 3}, __R",
		"{a: 1}, Symbol.iterator", "{1: 2}, '1'", "{1: 2}, 1", "{ab: 1}, 'a' + 'b'", "{ab: 1}, 'ab'.repeat(1)", "[1, 2], '0'", "[1], 'length'",
		"function f() {}, 'name'", "function f() {}, 'prototype'", "'abc', 0", "'abc', 'length'", "null, 'a'", "undefined, 'a'", "1, 'a'",
		"new Proxy({a: 1}, {}), 'a'", "globalThis, 'Array'", "Object.fromEntries(Array.from({length: 20}, (_, i) => ['k' + i, i])), 'k19'",
		"(function () { var o = {a: 1, b: 2}; delete o.a; return o })(), 'a'", "(function () { var o = {a: 1, b: 2}; delete o.a; return o })(), 'b'",
		"Object.defineProperty({}, 'g', {get: function () { return 1 }.bind(null), configurable: true}), 'g'", "Object.create({a: 1}), 'a'",
		"{a: 1}, {toString() { __log.push('k'); return 'a' }}", "{a: 1}, {toString() { throw new TypeError('key') }}", "{null: 1}, null", "{undefined: 1}, undefined",
		"{a: {b: 1}}, 'a'", "{a: 1.5, b: -0}, 'b'", "{a: 2n ** 70n}, 'a'", "Object.create(null, {x: {value: 1, writable: true}}), 'x'", "new Date(0), 'a'",
		"(function () { return arguments })(1, 2), '0'", "(function () { return arguments })(1, 2), 'length'", "Math, 'PI'", "JSON, Symbol.toStringTag", "__L, 'lazy'"}
	jsCoreMethodCalls["__lookupGetter__"] = []string{"'lazy'", "'0'", "'z'", "'k15'"}
	jsCoreMethodCalls["__lookupSetter__"] = jsCoreMethodCalls["__lookupGetter__"]
	big := "Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i]))"
	jsCoreMethodCalls["has"] = []string{"{a: 1}, 'a'", "{a: 1}, 'b'", "Object.create({a: 2}), 'a'", "Object.create(Object.create({a: 3})), 'a'",
		"{get a() { __log.push('g'); return 1 }}, 'a'", "Object.create({get a() { return this.b }}, {b: {value: 7}}), 'a'", "{get a() { return this }}, 'a', 5",
		"{a: 1}, 'a', {}", "{[__S]: 3}, __S", "{[__R]: 3}, __R", "{a: 1}, Symbol.iterator", "[1, 2], '0'", "[1, 2], 'length'", "Object.create([1, 2]), '1'",
		"function f() {}, 'prototype'", "function f() {}, 'name'", "'str', 'length'", "1, 'a'", "null, 'a'",
		"new Proxy({a: 1}, {get() { __log.push('p'); return 9 }, has() { __log.push('h'); return false }}), 'a'", "Object.create(new Proxy({a: 1}, {})), 'a'",
		big + ", 'k39'", "(function () { var o = " + big + "; delete o.k3; return o })(), 'k3'", "Object.create(" + big + "), 'k20'", "Object.create(" + big + "), 'zz'",
		"globalThis, 'Array'", "globalThis, 'zzz'", "Object.create(globalThis), 'Math'", "Math, 'PI'", "{a: 1}, 1", "{1: 2}, '1'",
		"{a: 1}, {toString() { __log.push('k'); return 'a' }}", "{a: 1}", "", "{a: undefined}, 'a'", "{ab: 1}, 'a' + 'b'", "new (class { #x = 1; y = 2 })(), 'y'",
		"__L, 'lazy'", "Object.create(__L), 'lazy'", "Object.create(null), 'a'", "{__proto__: null, a: 1}, 'a'", "new Uint8Array(2), '0'", "Object.create(new Uint8Array(2)), '5'",
		"Object.create(function f() {}), 'name'", "new Error('e'), 'message'", "new Error('e'), 'stack'", "{a: 1n, b: -0}, 'b'"}
	jsCoreMethodCalls["get"] = jsCoreMethodCalls["has"]
	jsCoreMethodSelves["toString"] = []string{"new Error('boom')", "new TypeError('bad')", "new Error()", "new RangeError('')", "{name: 'N'}", "{message: 'M'}", "{name: '', message: 'M'}",
		"{name: 'N', message: ''}", "{name: 'é', message: '☃'}", "Object.create({name: 'Up', message: 'down'})", "{name: undefined, message: undefined}", "{name: 5, message: 'm'}",
		"{get name() { return 'G' }}", "Object.assign(function f() {}, {message: 'fm'})", "{name: null, message: {}}", "Object.create(new Proxy({}, {}))", "new Map()", "new Set()", "Promise.resolve()", "JSON", "Math", "10n", "Object(10n)", "{[Symbol.toStringTag]: 'X'}",
		"Object.create({[Symbol.toStringTag]: 'Up'})", "{[Symbol.toStringTag]: 5}", "Object.assign(Object.create({[Symbol.toStringTag]: 'Up'}), {[Symbol.toStringTag]: null})",
		"{[Symbol.toStringTag]: 'é☃'}", "{[Symbol.toStringTag]: ''}", "new Date(0)", "/x/", "new Boolean(true)", "new Number(1)", "new String('s')", "Object(Symbol())",
		"(function () { return arguments })()", "(function () { 'use strict'; return arguments })()", "class {}", "new (class { get [Symbol.toStringTag]() { return 'G' } })()",
		"new Uint8Array(1)", "new Proxy([], {})", "[].values()", "new Map().entries()", "Object.assign(new Error('e'), {[Symbol.toStringTag]: 'E2'})", "Object.create(Error.prototype)",
		"new (class extends Array {})()", "1.5", "-0", "''", "Object.setPrototypeOf({}, new Proxy({}, {}))"}
	for _, m := range []string{"values", "keys", "entries"} {
		jsCoreMethodSelves[m] = []string{"[1, 2]", "[, 'h']", "{length: 2, 0: 'a'}", "'ab'", "5", "null", "undefined", "new Uint8Array([1, 2])", "new Float64Array([0.5])",
			"new Proxy([1], {})", "(function () { return arguments })(1, 2)", "Object.freeze([3])", "new Uint8Array(new SharedArrayBuffer(2))",
			"(() => { const b = new ArrayBuffer(2); const t = new Uint8Array(b); b.transfer(); return t })()", "Object.create(Uint8Array.prototype)"}
	}
	jsCoreMethodSelves["next"] = []string{"new Map([[1, 'a'], ['k', {}]]).entries()", "new Map([[1, 2]]).keys()", "new Map([[1, 2.5]]).values()", "new Map().entries()",
		"(() => { const m = new Map([[1, 1], [2, 2], [3, 3]]); const i = m.values(); m.delete(1); m.delete(2); return i })()",
		"(() => { const m = new Map([[1, 1]]); const i = m.values(); i.next(); return i })()", "(() => { const s = new Set([1]); const i = s.values(); s.clear(); return i })()",
		"new Set([1, 'x']).values()", "new Set([NaN]).entries()", "new Set().keys()", "[1].values()", "Object.create(Object.getPrototypeOf(new Map().keys()))", "{}", "null",
		"'a\\u00e9\\u20ac\\ud83d\\ude00'[Symbol.iterator]()", "''[Symbol.iterator]()", "'\\ud800x\\udc00'[Symbol.iterator]()",
		"(() => { const i = 'ab'[Symbol.iterator](); i.next(); i.next(); return i })()", "('a'.repeat(200) + 'b'.repeat(200))[Symbol.iterator]()",
		"Object.create(Object.getPrototypeOf(''[Symbol.iterator]()))"}
	jsCoreMethodSelves["@@iterator"] = []string{"'abc'", "''", "'\\ud83d\\ude00'", "'a'.repeat(300) + 'b'.repeat(300)", "5", "true", "null", "undefined",
		"new String('xy')", "{}", "[1, 2]", "Symbol()"}
	jsCoreMethodSelves["@@hasInstance"] = []string{"function F() {}", "class A {}", "class B extends Array {}", "Array", "Object", "Function", "function () {}.bind(null)",
		"(() => 1)", "async function af() {}", "function* g() {}", "Object.defineProperty(function f() {}, 'prototype', {value: 5})", "new Proxy(function p() {}, {})",
		"Math.max", "{}", "Object.setPrototypeOf(function q() {}, null)", "(() => { function F() {} F.prototype = Array.prototype; return F })()", "Error", "TypeError"}
	jsCoreMethodCalls["@@hasInstance"] = []string{"{}", "[]", "new Date(0)", "Object.create(null)", "new (class A {})()", "5", "null", "undefined", "function () {}",
		"new Proxy({}, {getPrototypeOf() { __log.push('gp'); return Array.prototype }})", "Object.create(new Proxy([], {}))", "new Error('e')", "new TypeError('t')",
		"Object.create(Object.create(Array.prototype))", "''", "class C extends Array {}", "new (class D extends Array {})()"}
	jsCoreMethodCalls["isError"] = []string{"new Error('e')", "new TypeError('t')", "new AggregateError([])", "Object.create(Error.prototype)", "Error.prototype", "{}", "[]",
		"new (class E extends Error {})()", "new Proxy(new Error('p'), {})", "Object.setPrototypeOf(new Error('s'), null)", "Object.defineProperty(new Error('d'), 'q', {value: 1})",
		"Object.assign(new RangeError('b'), Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i])))", "(() => { const o = {}; Error.captureStackTrace(o); return o })()",
		"(() => { const e = Object.assign(new Error('x'), Object.fromEntries(Array.from({length: 40}, (_, i) => ['k' + i, i]))); delete e.k0; return e })()",
		"function f() {}", "Error", "5", "'e'", "null", "undefined", "Symbol()", ""}
	jsCoreMethodCalls["isLockFree"] = []string{"1", "2", "3", "4", "8", "16", "0", "-0", "-4", "NaN", "4.5", "8.9", "Infinity", "'4'", "true", "null", "8n",
		"{valueOf() { __log.push('v'); return 8 }}"}
	jsCoreMethodCalls["isView"] = []string{"new Uint8Array(2)", "new Float64Array(new ArrayBuffer(16), 8)", "new DataView(new ArrayBuffer(4))", "new ArrayBuffer(4)",
		"new SharedArrayBuffer(4)", "{}", "[]", "Object.create(Uint8Array.prototype)", "new Proxy(new Uint8Array(2), {})", "7", "undefined", ""}
}

// jsCoreMethodCalls are argument lists the oracle passes to one method only: long padding, past the
// block a fill copies between polls.
var jsCoreMethodCalls = map[string][]string{
	"set": {"new Uint8Array([9, 8])", "new Uint8Array([9, 8]), 1", "new Uint8Array([9, 8]), 2", "new Uint8Array([9, 8]), 3", "new Int16Array([-1, 300, 70000])", "new Float64Array([NaN, 1.5, -0, 1e300])",
		"new Float32Array([1e38, -1e-40, NaN])", "new Float64Array(new BigUint64Array([0x7ff0000000000001n, 0xfff8000000000005n]).buffer)", "new BigInt64Array([-1n, 5n])", "new BigUint64Array([5n, 2n ** 64n - 1n])",
		"new Uint8ClampedArray([255, 0, 7])", "new Int8Array([-128, 127])", "new Uint32Array([4294967295])", "new Float64Array(0)", "new Uint8Array(0), 4", "new Uint8Array(100)",
		"new Uint8Array([1]), -1", "new Uint8Array([1]), 1.9", "new Uint8Array([1]), NaN", "new Uint8Array([1]), Infinity", "new Uint8Array([1]), 2 ** 53", "new Uint8Array([1]), {valueOf() { __log.push('o'); return 1 }}",
		"(__x = new Uint8Array(2), __x.buffer.transfer(), __x)", "new Uint8Array(new ArrayBuffer(8, {maxByteLength: 16}))", "new Int32Array(new SharedArrayBuffer(8))",
		"(() => { try { return new Uint16Array(__b, 0, 2) } catch (e) { return 1 } })()", "(() => { try { return new Uint8Array(__b, 1, 3) } catch (e) { return 1 } })()", "(() => { try { return new Uint8Array(__b, 0, 3) } catch (e) { return 1 } })(), 1", "(() => { try { return new Uint8Array(__b, 2, 9) } catch (e) { return 1 } })(), 1", "(() => { try { return new Uint8Array(__b, 3, 9) } catch (e) { return 1 } })()", "(() => { try { return new Uint16Array(__b, 0, 5) } catch (e) { return 1 } })(), 1", "(() => { try { return new Uint16Array(__b, 4, 5) } catch (e) { return 1 } })(), 1", "(() => { try { return new Int8Array(__b, 1, 4) } catch (e) { return 1 } })()", "(() => { try { return new Float64Array(__b, 0, 1) } catch (e) { return 1 } })()", "[1, 2]", "'12'", "undefined", "null", "7", "{length: 1, 0: 3}",
		"(typeof Float16Array === 'function' ? new Float16Array([1.5, NaN, 65504, 1e-7]) : new Uint8Array(1))"},
	"fill": {"7, 1, 3", "7, -3, -1", "7, 3, 1", "-1, 0, 100", "1.5, 1, 2", "300, -100, 100", "NaN, 0, 2", "-0, 1, 2", "0.5", "2.5", "254.5", "255.5", "-0.5", "1e300", "-Infinity",
		"65504.5", "1e-8", "3.4028235677973366e38", "5e-324", "2n ** 63n, 1, 2", "-(2n ** 63n) - 1n", "2n ** 64n + 7n", "1n, -1", "7, 1, {valueOf() { __log.push('e'); return 2 }}",
		"7, 0, {valueOf() { try { __b.resize(2) } catch (e) {} return 4 }}", "{valueOf() { __log.push('v'); return 3 }}, 1", "'5'", "undefined, 1", "null"},
	"bind": {"undefined", "null", "1", "-0", "'s'", "{}", "__S", "1, 2", "1, 2, 3", "1, 2, 3, 4", "1, {}, __S, 'x', 2n", "{valueOf() { __log.push('v'); return 1 }}, 2",
		"...Array.from({length: 64}, (_, i) => i)", "...Array.from({length: 65}, (_, i) => i)", "...Array.from({length: 66}, (_, i) => 'a' + i)"},
	"hypot": {"1e200, 1e200", "3, 4", "1e-200, 1e-200", "Infinity, NaN", "NaN, -Infinity", "0.1, 0.2, 0.3", "5e-324, 5e-324",
		"1.7976931348623157e308, 1.7976931348623157e308", "-3, '4'", "1, 1e-20, 1e-20, 1e-20", "...Array.from({length: 100}, (_, i) => i / 7)"},
	"is": {"'ab' + 'c', 'abc'", "'abc', 'ab' + 'c'", "10n, 10n", "10n, 11n", "-10n, 10n", "0n, -0n", "2n**70n, 2n**70n + 0n", "2n**70n, 2n**71n",
		"NaN, 0 / 0", "NaN, -NaN", "-0, 0", "0, -0", "-0, -0", "'é😀', 'é' + '😀'", "'\\ud83d' + '\\ude00', '😀'", "'\\ud83d', '\\ude00'",
		"Symbol.iterator, Symbol.iterator", "Symbol('a'), Symbol('a')", "1, 1.0", "'', ''", "2**53, 2**53 + 1", "'1', 1", "null, undefined",
		"undefined", "", "true, 1", "[].length, 0", "'x'.repeat(40), 'x'.repeat(39) + 'x'", "'x'.repeat(40), 'x'.repeat(39) + 'y'", "Math, Math",
		"new Float64Array(new Uint32Array([1, 0x7ff00000]).buffer)[0], NaN", "NaN, new DataView(new Uint32Array([5, 0xfff80000]).buffer).getFloat64(0, true)"},
	"parseFloat": {"'3.14'", "'  -2.5e3xyz'", "'.5'", "'-.5e-3'", "'5.'", "'.'", "'-'", "'+.e1'", "'1e'", "'1e+'", "'1e+5'", "'1E5'", "'Infinity'", "'-Infinity'",
		"'+Infinityx'", "'infinity'", "'Infinit'", "'0x10'", "'1_0'", "'0.0'", "'-0'", "'-0.0e5'", "'00012.5000'", "'1e400'", "'-1e400'", "'1e-400'", "'-1e-400'",
		"'5e-324'", "'2.4703282292062327e-324'", "'2.4703282292062328e-324'", "'1.7976931348623157e308'", "'1.7976931348623158e308'", "'1.7976931348623159e308'",
		"'179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497791'",
		"'9007199254740993'", "'9007199254740992.00000000000000000000000001'", "'0.1'", "'0.3'", "'123456789012345678901234567890'", "'1' + '0'.repeat(400)",
		"'0.' + '0'.repeat(400) + '1'", "'1' + '0'.repeat(1000) + 'e-1000'", "'0.' + '1'.repeat(900)", "'1.' + '0'.repeat(800) + '1'", "'1.' + '0'.repeat(766) + '1'",
		"'\\u00a0\\ufeff 7.5'", "'\\u2028-7e1'", "'é1'", "'1é'", "undefined", "null", "true", "{toString() { __log.push('s'); return '2.5' }}",
		"{toString() { throw new Error('t') }}", "Symbol('x')", "'1e1000000000'", "'1e-1000000000'", "'0e1000000000'", "'4.9406564584124654e-324'", "'2.2250738585072011e-308'",
		"'2.2250738585072014e-308'", "'8.98846567431158e307'", "'1.5'", "'2.5'", "'4503599627370497.5'", "'4503599627370496.5'", "'9007199254740993.5'"},
	"parseInt": {"'  42abc'", "'-0x1F'", "'0x', 16", "'0X1f', 16", "'0x1f', 10", "'1010', 2", "'zz', 36", "'ZZ', 36", "'9007199254740993'",
		"'123456789012345678901234567890'", "'1' + '0'.repeat(308)", "'1' + '0'.repeat(309)", "'1'.repeat(400)", "'0'.repeat(500) + '42'",
		"'f'.repeat(300), 16", "'1'.repeat(1030), 2", "'1'.repeat(1024), 2", "'1'.repeat(1025), 2", "'\\u00a0\\ufeff 12'", "'\\u3000\\u2028-7'",
		"'12', 37", "'12', 1", "'12', -(2**32) + 10", "'12', 2**32 + 16", "'zz', 2**32 + 36", "undefined, 36", "null, 36",
		"{toString() { __log.push('s'); return '7' }}, {valueOf() { __log.push('r'); return 8 }}", "'7', {valueOf() { throw new Error('r') }}",
		"'12', Symbol('x')", "1e21", "1e-7", "0.0000005", "'-'", "'+'", "'--5'", "'0x-5'", "'1e3'", "'9'.repeat(25), 10", "'7'.repeat(20), 8",
		"'z'.repeat(205), 36", "'z'.repeat(204), 36", "'1'.repeat(2000), 3", "'2'.repeat(700), 3", "'1'.repeat(30), 7", "'é5'", "'5é'",
		"String(2n**1024n - 2n**970n)", "String(2n**1024n - 2n**970n - 1n)", "String(2n**1024n - 2n**971n)", "String(2n**53n + 1n)",
		"String(2n**53n + 3n)", "String(2n**54n + 2n)", "String(2n**54n + 6n)", "String(2n**200n + 2n**147n)", "String(2n**200n + 2n**147n + 1n)",
		"'-' + String(2n**1024n)", "'-9007199254740993'", "'0x' + 'f'.repeat(14), 16", "'0x20000000000001', 16", "'0x20000000000003', 16"},
	"concat":             append(append([]string{}, jsConcatCalls...), arrayConcatCalls...),
	"flat":               {"0", "1", "2", "Infinity", "-1", "NaN", "undefined", "1.5", "'1'", "{valueOf() { __a.length = 0; return 1 }}", "{valueOf() { throw new Error('d') }}", "Symbol('d')"},
	"decodeURI":          jsURIDecodeCalls,
	"decodeURIComponent": jsURIDecodeCalls,
	"encodeURI":          jsURICalls,
	"encodeURIComponent": jsURICalls,
	"with": {"0, 9", "-1, 'x'", "2, undefined", "1", "", "3, 1", "-4, 1", "-3, {}", "1.7, 5", "-0.5, 5", "NaN, 5", "Infinity, 1", "'1', 7", "null, 7", "2**31, 1",
		"-(2**31), 1", "{valueOf() { __log.push('w'); return 1 }}, 7", "{valueOf() { __a.length = 0; return 0 }}, 7", "{valueOf() { throw new Error('w') }}, 1", "Symbol('w'), 1", "1, 1n", "0, NaN"},
	"copyWithin": {"0, 1", "1, 0", "0, 1, 2", "-1", "1, -2, -1", "2, 0, 100", "0", "", "NaN, 1", "Infinity, 0", "0, 3, 1", "1, 0, 3", "-100, -100", "0, undefined, 2",
		"{valueOf() { __log.push('t'); return 1 }}, 0", "0, {valueOf() { __a.length = 0; return 1 }}", "1.5, 0.5", "'1', 0", "Symbol('c')"},
	"toSpliced": {"", "1", "-1", "1, 1", "0, 0, 'x'", "1, 2, 7, 8, 9", "0, 100", "100, 0, 1", "-100, 1, {}", "1, -1, 2", "NaN, NaN", "Infinity, 1, 1n", "1, undefined, 2",
		"{valueOf() { __log.push('s'); return 1 }}, 1", "0, {valueOf() { __a.length = 0; return 1 }}", "'1', 1", "0, Symbol('n')", "1.9, 1.9, null, undefined"},
	"subarray": {"1", "1, 2", "-2", "0, -1", "1, 100", "2, 1", "-100, 100", "1, undefined", "undefined, 2", "NaN, Infinity", "", "0, 0", "3", "1.7, 3.2", "-1.5, -0.5", "'1', '3'", "null, 2", "2 ** 32, 1",
		"{valueOf() { __log.push('b'); return 1 }}, 2", "0, {valueOf() { __log.push('e'); return 2 }}", "{valueOf() { throw new Error('b') }}", "Symbol('s')", "1n", "undefined, undefined", "-0, 1", "Infinity", "-Infinity, Infinity"},
	"slice":       {"1", "1, 2", "-2", "0, -1", "1, 100", "2, 1", "{valueOf() { __a.length = 0; return 0 }}, 2", "0, {valueOf() { __a.push(9); return 2 }}", "-100, 100", "1, undefined", "undefined, 2", "NaN, Infinity"},
	"join":        {"'-'", "''", "undefined", "{toString() { __log.push('j'); return '+' }}", "'\\ud83d'", "'\\ude00'", "'é'", "', '", "'x'.repeat(40)", "{toString() { throw new Error('sep') }}", "null", "1", "Symbol('s')"},
	"of":          {"1, 2, 3", "", "'a'", "undefined, null", "{}, []", "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36"},
	"padStart":    jsPadCalls,
	"padEnd":      jsPadCalls,
	"startsWith":  jsSearchCalls,
	"endsWith":    jsSearchCalls,
	"includes":    jsSearchCalls,
	"indexOf":     jsSearchCalls,
	"lastIndexOf": jsSearchCalls,
	"split":       jsSplitCalls,
	"raw":         jsRawCalls,
	"normalize": {"'NFC'", "'NFD'", "'NFKC'", "'NFKD'", "undefined", "'nfc'", "'NFX'", "''", "5", "null", "Symbol('f')", "{toString() { __log.push('f'); return 'NFD' }}",
		"{toString() { throw new Error('form') }}", "'NFC', 'extra'", "new String('NFKC')", "'NFCx'", "'NF'"},
	"localeCompare":     jsCollateCalls,
	"toLocaleUpperCase": jsLocaleCaseCalls,
	"toLocaleLowerCase": jsLocaleCaseCalls,
	"anchor":            jsHTMLCalls,
	"fontcolor":         jsHTMLCalls,
	"fontsize":          jsHTMLCalls,
	"link":              jsHTMLCalls,
	"replace":           jsReplaceCalls,
	"replaceAll":        jsReplaceCalls,
	"fromCharCode": {"0xD83D, 0xDE00", "0xD800, 0xD800, 0xDC00", "0xDC00, 0xD800", "65, 0x7FF, 0x800, 0xFFFF, 0x10000, -1, 0x1D800, 0xDC00",
		"...Array.from({length: 100}, (_, i) => i * 661)", "0xD83D, {valueOf() { __log.push('v'); return 0xDE00 }}, 0xD800, 'x'"},
	"fromCodePoint": {"0x1F600, 0xD800, 0xDC00", "0xD800, 0x1DC00", "0xDBFF, 0x10FC00, 0xDC00", "0x10FFFF, 0x110000", "0xD83D, 0xDE00", "...Array.from({length: 100}, (_, i) => i * 11003)",
		"65, {valueOf() { __log.push('v'); return 66 }}, -1, {valueOf() { __log.push('w'); return 1 }}", "1e-7", "0x10FFFF + 0.5", "2**21", "'0x41', -0"},
}

// jsSearchCalls are needles past the length from which a search hashes, and halves of pairs at
// positions inside and after a pair.
var jsSearchCalls = []string{"'x'.repeat(33)", "'x'.repeat(33), 3", "'ab'.repeat(20)", "'ab'.repeat(20), 50", "'ab'.repeat(20) + 'cd'",
	"'cd'.repeat(17), -5", "'é€'.repeat(16)", "'b😀', 1", "'\\ude00b', 2", "'\\ude00b', 3", "'\\ud83d', 3", "'😀', 2", "'a😀b', 0",
	"'\\ude00', 5", "'\\ude00', NaN", "'\\ud83d', 4", "'\\ud83d', -1", "'b\\ud83d', 9", "{[Symbol.match]: false, toString() { return 'b' }}",
	"{get [Symbol.match]() { __log.push('m'); return undefined }, toString() { __log.push('s'); return 'c' }}"}

// jsSplitCalls are separators: an object's @@split (called, null, not callable, a getter), conversions
// in order, limits, the empty separator and halves of pairs.
var jsSplitCalls = []string{"','", "',', 2", "',', 0", "',', -1", "',', 2**32 + 1", "''", "'', 3", "undefined", "undefined, 0", "null",
	"'é'", "'\\ud83d'", "'\\ude00'", "'😀'", "'b😀'", "'\\ude00b'", "'a', 1", "/,/", "/(b)/, 2",
	"{[Symbol.split](s, l) { __log.push('S'); return [typeof s, l] }}, 4",
	"{[Symbol.split]: undefined, toString() { __log.push('t'); return 'b' }}",
	"{get [Symbol.split]() { __log.push('g'); return null }, toString() { __log.push('t'); return ',' }}, {valueOf() { __log.push('l'); return 2 }}",
	"{toString() { __log.push('s'); return 'o' }}, {valueOf() { __log.push('l'); return 3 }}", "{[Symbol.split]: 5}",
	"{toString() { throw new Error('sep') }}", "',', {valueOf() { throw new Error('lim') }}", "',', Symbol('l')"}

// jsReplaceCalls are search strings and replacements: templates, functions (their arguments and
// order), an object's @@replace, a RegExp (replaceAll's wants g), halves of pairs, conversions in order.
var jsReplaceCalls = []string{"'b', 'X'", "'', '-'", "'b', '[$&|$`|$\\'|$$|$1|$<n>|$]'", "'b', '$'", "'b', 'é$&😀'",
	"'b', (m, p, s) => { __log.push(m + p + s.length); return '<' + p + '>' }", "'', (m, p) => { __log.push(p); return p }",
	"'b', () => ({toString() { __log.push('r'); return 'R' }})", "'b', () => { throw new Error('fn') }",
	"/b/g, 'X'", "/b/, 'X'", "/(b)/g, '[$1]'", "{[Symbol.replace](s, r) { __log.push('S'); return typeof s + r }}, 'q'",
	"{[Symbol.replace]: null, toString() { __log.push('t'); return 'b' }}, {toString() { __log.push('u'); return 'U' }}",
	"{[Symbol.match]: true, flags: 'i', [Symbol.replace]() { return 'no' }}, 'z'", "{[Symbol.match]: true, flags: undefined}, 'z'",
	"'\\ud83d', 'H'", "'\\ude00', 'L'", "'b', '\\udc00'", "'\\ud83d', '\\ud800'", "'😀', '$`$\\''", "'b'",
	"{toString() { __log.push('s'); return 'b' }}, {toString() { __log.push('r'); return 'r' }}", "undefined, 'u'",
	"'b', {toString() { throw new Error('rep') }}", "{toString() { throw new Error('sv') }}, 'r'", "'x'.repeat(40), 'y'"}

// arrayConcatCalls are what concat of an array takes: plain arrays, array-likes that spread, and values
// that decide it themselves.
var arrayConcatCalls = []string{"[4, 5]", "[[6]]", "[, 1]", "[4], [5, 6], 7", "{length: 2, 0: 'x', 1: 'y', [Symbol.isConcatSpreadable]: true}", "{length: 2, 0: 'x', [Symbol.isConcatSpreadable]: false}",
	"Object.assign([7], {foo: 1})", "'s', 1, null, undefined", "[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20]", "Object.defineProperty([9], Symbol.isConcatSpreadable, {get() { __log.push('c'); return false }})",
	"new Proxy([1, 2], {})", "function() {}", "{length: 3, 0: 1, [Symbol.isConcatSpreadable]: true}", "Object.freeze([1]), Object.seal([2])", "new Uint8Array([1, 2])", "Array.from({length: 40}, (_, i) => 'q' + i)",
	"{length: {valueOf() { __log.push('L'); return 1 }}, 0: 'a', [Symbol.isConcatSpreadable]: true}"}

// jsConcatCalls are more arguments than the call buffer holds, conversions in order (one throwing
// part way), and lone halves meeting at each seam.
var jsConcatCalls = []string{"'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm'", "1, null, undefined, true, 2.5, -0, [1, 2], 'é'",
	"{toString() { __log.push(1); return '\\udc00' }}, '\\ud800', {toString() { __log.push(2); return '\\udc00x' }}",
	"{toString() { __log.push(1); return 'p' }}, {toString() { throw new Error('t') }}, {toString() { __log.push(3); return 'q' }}",
	"'\\udc00', '', '\\ud83d', '\\ude00', '😀\\ud800', '\\udc00\\ud800'", "Symbol('s')", "'x'.repeat(70000), 'é'.repeat(30000), '\\udc00'",
	"new String('w'), Object('\\ud800'), 7n"}

var jsPadCalls = []string{"200000, 'ab'", "200001, 'é😀'", "150000, '\\udc00x\\ud800'", "70000, 'x'.repeat(70000) + 'é'"}

var oracleHolder = flag.String("oracle-holder", "", "run the JavaScript core oracle for this holder only")

// TestJSCoreOracle runs each JavaScript core builtin's host function, its machine code (docs/80), and
// its Go body on the same fresh arguments, and wants the same answer, or the same exception, and the
// same conversions run in the same order. Run it with -tags coreoracle.
func TestJSCoreOracle(t *testing.T) {
	// Nothing collects between calls, so each run of a few hundred calls has a memory of its own.
	var vm *VM
	fresh := func() {
		vm = New(mem.New(64<<20, 1<<18), WithShapes())
		if err := vm.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		if _, err := vm.EvalScript("var __log = [], __K = {}, __S = Symbol('s'), __R = Symbol.for('r')"); err != nil {
			t.Fatal(err)
		}
		// __L.lazy is a lazy data property (an accessor until read), its descriptor a data property's.
		l, err := vm.EvalScript("var __L = {}; __L")
		if err != nil {
			t.Fatal(err)
		}
		if err := vm.SetLazyDataProperty(l, value.NewString(vm.mustKey("lazy")), func() (value.Value, error) { return value.Number(7), nil }, true); err != nil {
			t.Fatal(err)
		}
	}
	fresh()
	build := func(call string) (this value.Value, args []value.Value) {
		v, err := vm.EvalScript("__oracle = [(" + call + ")]; __oracle")
		if err != nil {
			t.Fatalf("%s: %v", call, err)
		}
		xs, err := vm.getMember(v.Ref(), "0")
		if err != nil {
			t.Fatal(err)
		}
		n, _ := vm.getMember(xs.Ref(), "length")
		this, _ = vm.getMember(xs.Ref(), "0")
		for i := 1; i < int(n.Number()); i++ {
			a, err := vm.getMember(xs.Ref(), fmt.Sprint(i))
			if err != nil {
				t.Fatal(err)
			}
			args = append(args, a)
		}
		return this, args
	}
	var describe func(v value.Value) string
	depth := 0
	describe = func(v value.Value) string {
		depth++
		defer func() { depth-- }()
		if depth > 4 {
			return "..."
		}
		switch {
		case v.IsString():
			n, _ := vm.toStringLength(v)
			return fmt.Sprintf("%q/%v", vm.toString(v), n)
		case v.IsNumber():
			return fmt.Sprintf("%v/%x", v.Number(), math.Float64bits(v.Number()))
		case v.IsSymbol():
			return "symbol"
		case v.IsBool():
			return fmt.Sprintf("bool %x", v.Payload)
		case v.IsBigInt():
			return vm.bigIntString(v) + "n"
		case v.IsMissing():
			return "tombstone"
		case v.IsObjectLike() && vm.typedArrayParts(v.Ref()) != 0:
			ta := vm.typedArrayParts(v.Ref())
			kind := vm.readU32(ta, value.TAKindOff)
			buf := vm.readU32(ta, value.TABufferOff)
			ab := vm.objInternal(buf)
			s := fmt.Sprintf("typed array kind %d proto %v own %d off %d len %d flags %d, buffer proto %v flags %d max %d",
				kind, vm.readU32(v.Ref(), value.ObjProtoOff) == vm.taProtos[kind], vm.readU32(v.Ref(), value.ObjCountOff),
				vm.readU32(ta, value.TAOffsetOff), vm.readU32(ta, value.TALengthOff), vm.readU32(ta, value.TAFlagsOff),
				vm.readU32(buf, value.ObjProtoOff) == vm.arrayBufferProto, vm.readU32(ab, value.ABFlagsOff), vm.readU32(ab, value.ABMaxByteLenOff))
			if _, detached := vm.taBufferCell(ta); !detached {
				s += fmt.Sprintf(" bytes %x", vm.abData(ab)[:vm.abByteLen(ab)])
			}
			return s
		case v.IsObjectLike():
			if ok, _ := vm.isArray(v); !ok {
				// The shape of an object of %Object.prototype% is a ref in this VM, which both outcomes
				// share: a kernel's object must take the one Go's appends reach. Another prototype is
				// the arguments' own, made for each outcome, with a tree of its own.
				ref := v.Ref()
				count := vm.readU32(ref, value.ObjCountOff)
				plain := vm.readU32(ref, value.ObjProtoOff) == vm.objectProto
				shape := fmt.Sprint(vm.heap.Shape(ref) != 0)
				if plain {
					shape = fmt.Sprint(vm.heap.Shape(ref))
				}
				var s strings.Builder
				fmt.Fprintf(&s, "object proto %v internal %v flags %x shape %s cap %d own %d:", plain,
					vm.objInternal(ref) != 0, vm.readU32(ref, value.ObjFlagsOff), shape, vm.directCap(ref), count)
				for i := range min(int(count), vm.directCap(ref)) {
					eOff := value.ObjEntriesOff + i*value.PropEntrySize
					flags := vm.readU32(ref, eOff+value.PropFlagsOff)
					val := "accessor"
					if flags&value.PropAccessor == 0 {
						val = describe(vm.heap.EntryRaw(ref, eOff))
					}
					fmt.Fprintf(&s, " %s/%x=%s", vm.keyName(vm.readU32(ref, eOff+value.PropNameOff)), flags, val)
				}
				if c := vm.objInternal(ref); c != 0 && vm.mem.Cell(mem.Ref(c)).Tag == value.TagBound {
					args := vm.readU32(c, value.BoundArgsOff)
					fmt.Fprintf(&s, " | bound %s this %s args %x/%d:", describe(value.NewFunction(vm.readU32(c, value.BoundTargetOff))),
						describe(vm.readBox(vm.readU32(c, value.BoundThisOff))), vm.mem.Cell(mem.Ref(args)).Aux, vm.readU32(args, value.ElemCapOff))
					for i := range vm.readU32(args, value.ElemLengthOff) {
						fmt.Fprintf(&s, " %s", describe(vm.elemAt(args, i)))
					}
				}
				return s.String()
			}
			n, _ := vm.getMember(v.Ref(), "length")
			parts := []string{}
			for i := range int(n.Number()) {
				e, _ := vm.getMember(v.Ref(), strconv.Itoa(i))
				parts = append(parts, describe(e))
			}
			return "[" + strings.Join(parts, ", ") + "]"
		}
		return vm.toString(v)
	}
	dumpTable := func(this value.Value) string {
		if !this.IsObjectLike() {
			return ""
		}
		cell := vm.objInternal(this.Ref())
		if cell == 0 {
			return ""
		}
		if tag := vm.mem.Cell(mem.Ref(cell)).Tag; tag < value.TagMapTable || tag > value.TagWeakSetTable {
			return ""
		}
		g := vm.geometry(cell)
		used := vm.readU32(cell, value.HTUsedOff)
		// An object's hash is its address, which differs from one run to the next: the layout of a
		// table with such a key is not compared.
		layout := true
		for i := range used {
			if k := vm.htKey(g.Ref, g.DataBase, g.Stride, i); k.IsObjectLike() || k.IsSymbol() {
				layout = false
			}
		}
		var s strings.Builder
		fmt.Fprintf(&s, " | table size %d used %d cap %d", vm.readU32(cell, value.HTSizeOff), used, g.DataCap)
		if layout {
			s.WriteString(" buckets")
			for b := range g.BucketCount {
				fmt.Fprintf(&s, " %d", int32(vm.htBucket(cell, b)))
			}
		}
		for i := range used {
			fmt.Fprintf(&s, " | %d: %s -> %s", i, describe(vm.htKey(g.Ref, g.DataBase, g.Stride, i)), describe(vm.htValue(g.Ref, g.DataBase, g.Stride, i)))
			if layout {
				fmt.Fprintf(&s, " next %d", int32(vm.htChain(g.Ref, g.ChainsBase, i)))
			}
		}
		return s.String()
	}
	ctor := false
	outcome := func(f HostFunc, call string) string {
		if _, err := vm.EvalScript("__log.length = 0"); err != nil {
			t.Fatal(err)
		}
		this, args := build(call)
		if ctor {
			saved := vm.hostNewTarget
			vm.hostNewTarget, this = this, value.Undefined
			defer func() { vm.hostNewTarget = saved }()
		}
		if this.IsObjectLike() && vm.arrayElements(this.Ref()) != 0 {
			vm.protoChainIndexed(this.Ref()) // so the machine code reads a hole as undefined where the chain allows it
		}
		v, err := f(vm, this, args)
		var s strings.Builder
		if err != nil {
			te, ok := err.(*ThrownError)
			if !ok {
				fmt.Fprintf(&s, "error %v", err)
			} else {
				name, _ := vm.getMember(te.Value.Ref(), "name")
				msg, _ := vm.getMember(te.Value.Ref(), "message")
				fmt.Fprintf(&s, "threw %s: %s", vm.toString(name), vm.toString(msg))
			}
		} else {
			fmt.Fprintf(&s, "answered %s", describe(v))
		}
		s.WriteString(dumpTable(this))
		log, err := vm.EvalScript("__log.join('')")
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&s, " | log %s", vm.toString(log))
		if this.IsObjectLike() {
			if ok, _ := vm.isArray(this); ok {
				fmt.Fprintf(&s, " | this %s", describe(this))
			}
			if dv := vm.dataViewParts(this.Ref()); dv != 0 {
				if ab, detached := vm.dvBufferCell(dv); !detached {
					fmt.Fprintf(&s, " | bytes %x", vm.abData(ab)[:vm.abByteLen(ab)])
				}
			}
			if ta := vm.typedArrayParts(this.Ref()); ta != 0 {
				if ab, detached := vm.taBufferCell(ta); !detached {
					fmt.Fprintf(&s, " | bytes %x", vm.abData(ab)[:vm.abByteLen(ab)])
				}
			}
		}
		for i, a := range args {
			if !a.IsObjectLike() {
				continue
			}
			if ok, _ := vm.isArray(a); !ok {
				fmt.Fprintf(&s, " | arg %d %s", i, describe(a))
			}
			if ta := vm.typedArrayParts(a.Ref()); ta != 0 {
				if ab, detached := vm.taBufferCell(ta); !detached {
					fmt.Fprintf(&s, " | arg %d bytes %x", i, vm.abData(ab)[:vm.abByteLen(ab)])
				}
			}
		}
		return s.String()
	}
	for key, fns := range jsCoreOracle {
		if *oracleHolder != "" && key[0] != *oracleHolder {
			continue
		}
		t.Run(key[0]+"."+key[1], func(t *testing.T) {
			ctor = key[1] == "" && strings.HasSuffix(key[0], "Array")
			selves := jsCoreSelves[key[0]]
			if selves == nil {
				selves = []string{"undefined"}
			}
			args := jsCoreArgs
			if xs, ok := jsCoreHolderArgs[key[0]]; ok {
				args = xs
			}
			check := func(self string, calls []string) {
				for n, c := range calls {
					if n%200 == 0 {
						fresh()
					}
					seed := [2]uint64{vm.mem.ReadUint64(mem.HdrMathRandom), vm.mem.ReadUint64(mem.HdrMathRandom + 8)}
					got := outcome(fns[0], c)
					vm.mem.WriteUint64(mem.HdrMathRandom, seed[0])
					vm.mem.WriteUint64(mem.HdrMathRandom+8, seed[1])
					want := outcome(fns[1], c)
					if got != want {
						t.Errorf("%s.%s%s:\n machine code %s\n Go           %s", key[0], key[1], c, got, want)
					}
				}
			}
			for _, self := range selves {
				calls := []string{"[" + self + "]"}
				for _, a := range args {
					calls = append(calls, "["+self+", "+a+"]")
					for _, b := range args {
						calls = append(calls, "["+self+", "+a+", "+b+"]")
					}
				}
				for _, c := range append(jsCoreHolderCalls[key[0]], jsCoreMethodCalls[key[1]]...) {
					calls = append(calls, "["+self+", "+c+"]")
				}
				check(self, calls)
			}
			for _, self := range jsCoreMethodSelves[key[1]] {
				calls := []string{"[" + self + "]"}
				for _, c := range jsCoreMethodCalls[key[1]] {
					calls = append(calls, "["+self+", "+c+"]")
				}
				check(self, calls)
			}
		})
	}
}

// jsHTMLCalls are attribute values: quotes, missing and undefined, conversions in order, a throwing
// conversion, long values, lone halves, and a value past the longest string.
var jsHTMLCalls = []string{"", "undefined", "'x'", "'a\"b\"\"c'", "'\"'", "1.5", "null", "Symbol('s')", "{toString() { __log.push('a'); return 'o\"' }}",
	"{toString() { throw new Error('attr') }}", "'é😀\"\\ud800'", "'\\udc00'", "'q'.repeat(70000) + '\"'", "'x', 'extra'"}

// jsRawCalls are templates: the substitutions fewer and more than the gaps, conversions in order (a
// segment, then the substitution after it), getters and throwing conversions, array-likes, lone halves
// meeting at a seam, and a template that is no object.
var jsRawCalls = []string{"{raw: ['a', 'b', 'c']}, 1, 2", "{raw: ['a', 'b', 'c']}, 1", "{raw: ['a', 'b', 'c']}", "{raw: ['a']}, 1, 2", "{raw: []}, 1",
	"{raw: ['a', 'b']}, 1, 2, 3", "{raw: 'xyz'}, '-', '+'", "{raw: {length: 2, 0: 'p', 1: 'q'}}, 'm'", "{raw: {length: 3, 0: 'p'}}, 'm'",
	"{raw: {length: '2', 0: 'é', 1: '😀'}}, '\"'", "{raw: ['\\ud83d', '\\ude00']}, ''", "{raw: ['\\udc00', '\\ud800', 'x']}, '\\ude00', '\\ud83d'",
	"{raw: ['a', 'b', 'c']}, {toString() { __log.push('s1'); return 'X' }}, {toString() { __log.push('s2'); return 'Y' }}",
	"{raw: [{toString() { __log.push('r0'); return 'a' }}, {toString() { __log.push('r1'); return 'b' }}, {toString() { __log.push('r2'); return 'c' }}]}, {toString() { __log.push('s0'); return '1' }}, {toString() { __log.push('s1'); return '2' }}",
	"{raw: ['a', 'b']}, {toString() { throw new Error('sub') }}", "{raw: ['a', {toString() { throw new Error('seg') }}]}, 1", "{raw: ['a', 'b']}, Symbol('s')",
	"{raw: [Symbol('s')]}", "{get raw() { __log.push('raw'); return ['a', 'b'] }}, 1", "{raw: {get length() { __log.push('len'); return 2 }, get 0() { __log.push('g0'); return 'x' }, get 1() { __log.push('g1'); return 'y' }}}, 1",
	"{raw: null}", "{raw: undefined}", "{}", "null", "undefined", "'str'", "5", "{raw: 3}", "{raw: {length: -1}}, 1", "{raw: {length: NaN}}", "{raw: {length: Infinity, get 70() { throw new Error('far') }}}",
	"{raw: Array(3).fill('x'.repeat(200000))}, 'y'.repeat(200000)",
	"{raw: Array.from({length: 40}, (_, i) => 's' + i)}, ...Array.from({length: 45}, (_, i) => i)"}

// jsCollateCalls are the operand and the locales and options a collator is made from: tailored
// languages, options that change the order, bad tags and options, getters and conversions in order.
var jsCollateCalls = []string{"'b'", "'B', 'en'", "'ä', 'de'", "'ä', 'sv'", "'z', 'sv'", "'a', 'A', {sensitivity: 'base'}", "'a', undefined, {numeric: true}",
	"'10', undefined, {numeric: true}", "'a', 'en-u-kn-true'", "'a', ['xx', 'de']", "'a', []", "'a', 'x'", "'a', 'en_US'", "'a', null", "'a', 5",
	"'é', undefined, {sensitivity: 'bogus'}", "'a', undefined, null", "'a', undefined, 5", "'a', undefined, {get sensitivity() { __log.push('o'); return 'base' }}",
	"{toString() { __log.push('t'); return 'x' }}, {toString() { __log.push('l'); return 'en' }}", "'😀'", "'\\ud800'", "'e\\u0301'", "'é'",
	"Symbol('s')", "'a', Symbol('s')", "'a', {length: 1, 0: 'de'}", "'a', 'de', {caseFirst: 'upper'}", "'', ''"}

// jsLocaleCaseCalls are locales: Turkish, Azeri and Lithuanian rules, lists, an empty list, bad tags,
// array-likes, getters and objects that convert.
var jsLocaleCaseCalls = []string{"'tr'", "'az'", "'lt'", "'en'", "'und'", "['tr', 'en']", "['en', 'tr']", "[]", "'x'", "'tr-TR-u-x-y'", "null", "5", "{length: 1, 0: 'tr'}",
	"{length: 1, get 0() { __log.push('g'); return 'lt' }}", "{toString() { __log.push('t'); return 'tr' }}", "['tr', 'tr']", "['i-klingon']", "'EN-us'", "Symbol('s')", "'el'", "'nl'", "'tr', 'extra'"}

// jsNormalizeSelves are strings that compose, decompose and reorder: accents in any order and number,
// Hangul in every shape, compatibility characters, singletons, composition exclusions, lone surrogate
// halves, joiners, long runs of marks (the insertion sort's limit and past it) and a long mixed text.
var jsNormalizeSelves = []string{"'e\\u0301'", "'\\u00e9'", "'a\\u0323\\u0301'", "'a\\u0301\\u0323'", "'\\u1e9b\\u0323'", "'\\u212b'", "'\\u2126'", "'\\u0958'", "'\\ufb01'",
	"'\\u00bd\\u2460\\uff21\\u3392'", "'\\ufdfa'", "'\\u1100\\u1161\\u11a8'", "'\\uac00\\u11a8'", "'\\uac01'", "'\\ud7a3'", "'\\u1100\\u1161\\u11a7'", "'\\u1100\\u11a8'",
	"'\\ud800\\u0301'", "'a\\udc00\\u0301'", "'\\ud83d\\ude00\\u0301'", "'e\\u034f\\u0301'", "'\\u0344'", "'\\u0f73\\u0f71'", "'\\u0e01\\u0e38\\u0e49'",
	"'a' + '\\u0301\\u0323'.repeat(16)", "'a' + '\\u0301\\u0323'.repeat(17)", "'a' + '\\u0323\\u0301\\u0302'.repeat(40)", "'a' + '\\u0301'.repeat(31)",
	"'\\u0301\\u0323'", "'x'.repeat(100) + '\\u00e9'", "'\\u{1d15e}\\u{1d157}\\u{1d165}'", "'\\u{2f800}'", "'\\u{1f600}\\u00c5\\u1e69'",
	"Array.from({length: 600}, (_, i) => String.fromCharCode(0x41 + i % 26, 0x300 + (i * 7) % 112, 0xac00 + (i * 389) % 11172, 0x1100 + i % 90, 0xfb00 + i % 50)).join('')"}

var jsURICalls = []string{"", "'abc'", "'a b&c=d/e?f#g'", "'-_.!~*\\'()'", "';/?:@&=+$,#'", "'\\\"%<>[\\\\]^`{|} '", "'é'", "'😀'", "'\\ud83d'", "'\\ude00'",
	"'a\\ud83d\\ude00b'", "'x\\ud800'", "'\\udfffx'", "'\\u0000\\u007f\\u0080\\u07ff\\u0800\\uffff'", "'x'.repeat(5000) + ' '", "'é'.repeat(3000)",
	"'ab' + 'cd'.repeat(30)", "1.5", "null", "undefined", "true", "{toString() { __log.push('s'); return 'a b' }}", "{toString() { throw new Error('t') }}",
	"Symbol('u')", "'http://x.com/a b?q=1&r=é#h'"}

var jsURIDecodeCalls = append(append([]string{}, jsURICalls...), "'%41%62'", "'%4a%4A'", "'%'", "'%4'", "'%G1'", "'a%'", "'%%41'", "'%3B%2f%3F%3A%40%26%3D%2B%24%2C%23'",
	"'%C3%A9'", "'%c3%a9x'", "'%E2%82%AC'", "'%F0%9F%98%80'", "'%C0%80'", "'%C1%BF'", "'%C2%7F'", "'%E0%9F%BF'", "'%E0%A0%80'", "'%ED%A0%80'", "'%ED%9F%BF'",
	"'%F0%8F%BF%BF'", "'%F4%90%80%80'", "'%F4%8F%BF%BF'", "'%F5%80%80%80'", "'%80'", "'%BF'", "'%C3'", "'%C3%'", "'%C3%A'", "'%C3%C3'", "'%E2%82'", "'%E2%82%4'",
	"'%FF'", "'é%41'", "'\\ud83d%41'", "'%41'.repeat(3000)", "'a'.repeat(5000) + '%41'", "'%e9'", "'x%25y'", "'%00'")

// jsTACtorArgs are what a typed array constructor is called with, alone and in pairs.
var jsTACtorArgs = []string{"0", "5", "-1", "1.5", "NaN", "'3'", "undefined", "null", "{}", "[1, 2, 3]", "1n", "2 ** 20 + 1", "2 ** 53",
	"new Uint8Array([1, 2, 3, 250])", "new Float64Array([1.5, NaN, -0, 1e300, -1e300, 70000.5])", "new BigInt64Array([1n, -2n, 2n ** 63n - 1n])", "new BigUint64Array([2n ** 64n - 1n, 5n])",
	"new Int16Array([-1, 300, 32767])", "new Float32Array([1.5, 7e38, NaN, 1e-45])", "new Uint8ClampedArray([300, -5, 1.5, 254.5])",
	"(typeof Float16Array === 'function' ? new Float16Array([1.5, 65504, 1e-7, NaN]) : new Uint8Array(1))",
	"new Float64Array(new BigUint64Array([0x7ff0000000000001n, 0xfff8000000000005n]).buffer)", "new ArrayBuffer(16)", "new ArrayBuffer(16, {maxByteLength: 32})", "new SharedArrayBuffer(8)",
	"(__b = new ArrayBuffer(8), __b.transfer(), __b)", "(__x = new Uint8Array(4), __x.buffer.transfer(), __x)",
	"(__b = new ArrayBuffer(16, {maxByteLength: 32}), __t = new Uint16Array(__b, 4, 4), __b.resize(8), __t)", "(__b = new ArrayBuffer(16, {maxByteLength: 32}), new Uint16Array(__b, 2))",
	"{valueOf() { __log.push('v'); return 3 }}", "{valueOf() { throw new Error('boom') }}"}

// jsTACtorCalls are buffers with offsets and lengths.
var jsTACtorCalls = []string{"new ArrayBuffer(16), 4", "new ArrayBuffer(16), 4, 2", "new ArrayBuffer(16), 3", "new ArrayBuffer(16), 0, 100", "new ArrayBuffer(16), 16", "new ArrayBuffer(16), 17",
	"new ArrayBuffer(16), 0, 4", "new ArrayBuffer(16, {maxByteLength: 32}), 8", "new ArrayBuffer(16, {maxByteLength: 32}), 8, 2", "new ArrayBuffer(16, {maxByteLength: 32}), 20", "new ArrayBuffer(16), undefined, 3",
	"new ArrayBuffer(15)", "new ArrayBuffer(15), 3", "new ArrayBuffer(16), -1", "new ArrayBuffer(16), 1.5", "new ArrayBuffer(16), 4, -1", "new ArrayBuffer(16), 8, 1e300", "new ArrayBuffer(16), 2, 3",
	"new ArrayBuffer(16), 0, {valueOf() { __log.push('l'); return 2 }}", "new ArrayBuffer(16), {valueOf() { __log.push('o'); return 4 }}", "new ArrayBuffer(16), 8, undefined", "new ArrayBuffer(24), 8, 2, 'extra'",
	"new ArrayBuffer(16), 4, 4", "new ArrayBuffer(16), 4, 5", "new ArrayBuffer(16), '8'", "new ArrayBuffer(16), 0, 16", "new ArrayBuffer(16), 0, 8", "new ArrayBuffer(16), 12, 1", "new ArrayBuffer(16), 8, NaN",
	"[1, 2], 3", "new Uint8Array(3), 1", "1, 2, 3"}
