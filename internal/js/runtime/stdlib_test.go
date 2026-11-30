package runtime

import (
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestRunStdlib exercises the built-in standard library installed by InstallBuiltins: Object
// (hasOwnProperty, keys), Array (isArray, the constructor), the Error hierarchy, and instanceof
// against the built-in constructors, including engine-thrown errors being real Error objects.
func TestRunStdlib(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"hasOwnProperty own", `var o = { x: 1 }; var r = 0; if (o.hasOwnProperty("x")) { r = 1; } r`, 1},
		{"hasOwnProperty inherited is false", `function A() {} A.prototype.v = 1; var a = new A(); var r = 1; if (a.hasOwnProperty("v")) { r = 9; } r`, 1},
		{"Object.keys length", `var o = { a: 1, b: 2, c: 3 }; Object.keys(o).length`, 3},
		{"Array.isArray true", `var r = 0; if (Array.isArray([1])) { r = 1; } r`, 1},
		{"Array.isArray false on object", `var r = 1; if (Array.isArray({})) { r = 9; } r`, 1},
		{"new Array(n) length", `new Array(5).length`, 5},
		{"new Array(elements)", `var a = new Array(10, 20, 30); a[1]`, 20},
		{"plain object instanceof Object", `var r = 0; if (({}) instanceof Object) { r = 1; } r`, 1},
		{"array instanceof Array", `var r = 0; if ([1] instanceof Array) { r = 1; } r`, 1},
		{"array instanceof Object", `var r = 0; if ([1] instanceof Object) { r = 1; } r`, 1},
		{"TypeError instanceof TypeError", `var e = new TypeError("x"); var r = 0; if (e instanceof TypeError) { r = 1; } r`, 1},
		{"TypeError instanceof Error", `var e = new TypeError("x"); var r = 0; if (e instanceof Error) { r = 1; } r`, 1},
		{"engine error is a real TypeError", `var r = 0; var u; try { u.x; } catch (e) { if (e instanceof TypeError) { r = 1; } } r`, 1},
		{"engine error has a message", `var r = 0; var u; try { u.x; } catch (e) { if (e.message) { r = 1; } } r`, 1},
		{"new Error keeps message", `var r = 0; var e = new Error("boom"); if (e.message === "boom") { r = 1; } r`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}

// TestParseIntFloat exercises the global parseInt/parseFloat number parsers: radix prefix detection,
// an explicit radix, leading sign+whitespace, ignored trailing junk, exponents, Infinity, and NaN.
func TestParseIntFloat(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"parseInt decimal+junk", `parseInt("42px")`, 42},
		{"parseInt 0x prefix", `parseInt("0x1F")`, 31},
		{"parseInt explicit radix 2", `parseInt("101", 2)`, 5},
		{"parseInt radix 16 no prefix", `parseInt("ff", 16)`, 255},
		{"parseInt sign+whitespace", `parseInt("   -10  ")`, -10},
		{"parseInt bad radix → NaN", `Number.isNaN(parseInt("5", 99)) ? 1 : 0`, 1},
		{"parseInt no digits → NaN", `Number.isNaN(parseInt("xyz")) ? 1 : 0`, 1},
		{"parseFloat decimal+junk", `parseFloat("3.14abc")`, 3.14},
		{"parseFloat leading dot + exp", `parseFloat(".5e2")`, 50},
		{"parseFloat -Infinity", `parseFloat("-Infinity")`, math.Inf(-1)},
		{"parseFloat no number → NaN", `Number.isNaN(parseFloat("abc")) ? 1 : 0`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}

// TestRunWrappers exercises the Number/String/Boolean wrappers, the static methods/constants, and
// primitive auto-boxing on property access (string .length/indexing/methods, number/bool methods).
func TestRunWrappers(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"string length", `"hello".length`, 5},
		{"string index", `"abc"[1] === "b" ? 1 : 0`, 1},
		{"string index out of range", `"abc"[9] === undefined ? 1 : 0`, 1},
		{"charAt", `"abc".charAt(2) === "c" ? 1 : 0`, 1},
		{"charCodeAt", `"A".charCodeAt(0)`, 65},
		{"indexOf found", `"hello".indexOf("ll")`, 2},
		{"indexOf not found", `"hello".indexOf("z")`, -1},
		{"slice", `"hello".slice(1, 3) === "el" ? 1 : 0`, 1},
		{"slice negative", `"hello".slice(-2) === "lo" ? 1 : 0`, 1},
		{"toUpperCase", `"abc".toUpperCase() === "ABC" ? 1 : 0`, 1},
		{"toLowerCase", `"ABC".toLowerCase() === "abc" ? 1 : 0`, 1},
		{"number toString base 10", `(42).toString() === "42" ? 1 : 0`, 1},
		{"number toString radix", `(255).toString(16) === "ff" ? 1 : 0`, 1},
		{"number valueOf on primitive", `(3.5).valueOf()`, 3.5},
		{"boxed Number valueOf", `new Number(7).valueOf()`, 7},
		{"Number.isNaN true", `Number.isNaN(Number.NaN) ? 1 : 0`, 1},
		{"Number.isNaN no coercion", `Number.isNaN("x") ? 9 : 1`, 1},
		{"Number.isInteger true", `Number.isInteger(5) ? 1 : 0`, 1},
		{"Number.isInteger false", `Number.isInteger(5.5) ? 9 : 1`, 1},
		{"Number.MAX_SAFE_INTEGER", `Number.MAX_SAFE_INTEGER`, 9007199254740991},
		{"boolean toString", `true.toString() === "true" ? 1 : 0`, 1},
		{"new Boolean valueOf", `new Boolean(0).valueOf() === false ? 1 : 0`, 1},
		{"global isNaN coerces", `isNaN("abc") ? 1 : 0`, 1},
		{"global isFinite", `isFinite(42) ? 1 : 0`, 1},
		{"new String instanceof String", `new String("x") instanceof String ? 1 : 0`, 1},
	}
	runStdlibCases(t, cases)
}

// TestRunMath exercises the Math namespace (functions and constants).
func TestRunMath(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"abs", `Math.abs(-5)`, 5},
		{"floor", `Math.floor(3.7)`, 3},
		{"ceil", `Math.ceil(3.2)`, 4},
		{"round half up", `Math.round(2.5)`, 3},
		{"round negative half toward +inf", `Math.round(-2.5)`, -2},
		{"trunc", `Math.trunc(4.7)`, 4},
		{"sign", `Math.sign(-3)`, -1},
		{"sqrt", `Math.sqrt(16)`, 4},
		{"pow", `Math.pow(2, 10)`, 1024},
		{"max", `Math.max(1, 5, 3)`, 5},
		{"min", `Math.min(1, 5, 3)`, 1},
		{"hypot", `Math.hypot(3, 4)`, 5},
		{"PI", `Math.PI > 3.14 && Math.PI < 3.15 ? 1 : 0`, 1},
		{"max of nothing is -Infinity", `Math.max() === -Infinity ? 1 : 0`, 1},
	}
	runStdlibCases(t, cases)
}

// TestRunCallbacks exercises the host→JS callback methods: Array iteration (forEach/map/filter/
// reduce/some/every/find/findIndex) and Function.prototype.call/apply.
func TestRunCallbacks(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// forEach's effect is observed through a thisArg object: the callback mutates `this`.
		{"forEach sums via thisArg", `var a = { s: 0 }; [1, 2, 3].forEach(function(x) { this.s = this.s + x; }, a); a.s`, 6},
		{"forEach index arg", `var a = { s: 0 }; [10, 20, 30].forEach(function(x, i) { this.s = this.s + i; }, a); a.s`, 3},
		{"forEach reads thisArg", `var a = { s: 0, n: 10 }; [1, 2].forEach(function(x) { this.s = this.s + this.n; }, a); a.s`, 20},
		{"map doubles", `[1, 2, 3].map(function(x) { return x * 2; })[2]`, 6},
		{"map index", `[10, 20].map(function(x, i) { return i; })[1]`, 1},
		{"filter evens", `[1, 2, 3, 4].filter(function(x) { return x % 2 === 0; }).length`, 2},
		{"reduce with init", `[1, 2, 3, 4].reduce(function(a, b) { return a + b; }, 0)`, 10},
		{"reduce no init", `[1, 2, 3].reduce(function(a, b) { return a + b; })`, 6},
		{"some true", `[1, 2, 3].some(function(x) { return x > 2; }) ? 1 : 0`, 1},
		{"some false", `[1, 2].some(function(x) { return x > 5; }) ? 9 : 1`, 1},
		{"every true", `[2, 4].every(function(x) { return x % 2 === 0; }) ? 1 : 0`, 1},
		{"every false", `[2, 3].every(function(x) { return x % 2 === 0; }) ? 9 : 1`, 1},
		{"find", `[1, 2, 3].find(function(x) { return x > 1; })`, 2},
		{"findIndex", `[1, 2, 3].findIndex(function(x) { return x === 3; })`, 2},
		{"chained filter+map", `[1, 2, 3, 4].filter(function(x) { return x > 1; }).map(function(x) { return x * x; })[0]`, 4},
		{"Function.call binds this+arg", `function f(a) { return this.v + a; } f.call({ v: 10 }, 5)`, 15},
		{"Function.call no thisArg", `function f() { return 42; } f.call()`, 42},
		{"Function.apply spreads array", `function f(a, b) { return a + b; } f.apply(null, [3, 4])`, 7},
	}
	runStdlibCases(t, cases)
}

// runStdlibCases runs each source with builtins installed and asserts the numeric result.
func runStdlibCases(t *testing.T, cases []struct {
	name string
	src  string
	want float64
}) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}

// TestRunArrayMethods exercises Array.prototype.push/pop/indexOf/join/slice/concat.
func TestRunArrayMethods(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"push returns new length", `[1, 2].push(3)`, 3},
		{"push appends", `var a = [1, 2]; a.push(3, 4); a[3]`, 4},
		{"push grows length", `var a = []; a.push(5); a.push(6); a.length`, 2},
		{"pop returns last", `[1, 2, 3].pop()`, 3},
		{"pop shrinks length", `var a = [1, 2, 3]; a.pop(); a.length`, 2},
		{"pop empty is undefined", `var a = []; a.pop() === undefined ? 1 : 0`, 1},
		{"indexOf found", `[10, 20, 30].indexOf(20)`, 1},
		{"indexOf not found", `[10, 20].indexOf(99)`, -1},
		{"indexOf from index", `[1, 2, 1].indexOf(1, 1)`, 2},
		{"join default comma", `[1, 2, 3].join() === "1,2,3" ? 1 : 0`, 1},
		{"join separator", `[1, 2, 3].join("-") === "1-2-3" ? 1 : 0`, 1},
		{"join skips nullish", `[1, null, 3].join() === "1,,3" ? 1 : 0`, 1},
		{"slice length", `[1, 2, 3, 4].slice(1, 3).length`, 2},
		{"slice content", `[1, 2, 3, 4].slice(1, 3)[0]`, 2},
		{"slice negative start", `[1, 2, 3, 4].slice(-2)[0]`, 3},
		{"slice no args copies", `[1, 2, 3].slice().length`, 3},
		{"concat arrays", `[1, 2].concat([3, 4]).length`, 4},
		{"concat flattens one level", `[1, 2].concat([3, 4], 5)[4]`, 5},
		{"concat non-array values", `[1].concat(2, 3).length`, 3},
		{"lastIndexOf found", `[1, 2, 1].lastIndexOf(1)`, 2},
		{"lastIndexOf from index", `[1, 2, 1].lastIndexOf(1, 1)`, 0},
		{"lastIndexOf not found", `[1, 2].lastIndexOf(9)`, -1},
		{"includes true", `[1, 2, 3].includes(2) ? 1 : 0`, 1},
		{"includes NaN (SameValueZero)", `[NaN].includes(NaN) ? 1 : 0`, 1},
		{"includes false", `[1, 2].includes(9) ? 1 : 0`, 0},
		{"at positive", `[10, 20, 30].at(1)`, 20},
		{"at negative", `[10, 20, 30].at(-1)`, 30},
		{"at out of range", `[1].at(5) === undefined ? 1 : 0`, 1},
		{"reduceRight order", `["a","b","c"].reduceRight(function(acc, x){ return acc + x; }, "") === "cba" ? 1 : 0`, 1},
		{"reduceRight no init", `[1, 2, 3].reduceRight(function(a, b){ return a - b; })`, 0},
		{"findLast", `[1, 2, 3, 4].findLast(function(x){ return x < 3; })`, 2},
		{"findLastIndex", `[1, 2, 3, 4].findLastIndex(function(x){ return x < 3; })`, 1},
		{"fill all", `var a = [1, 2, 3]; a.fill(0); a[0] + a[1] + a[2]`, 0},
		{"fill range", `var a = [1, 2, 3, 4]; a.fill(9, 1, 3); a[1] + a[2]`, 18},
		{"fill returns this", `var a = [1]; a.fill(0) === a ? 1 : 0`, 1},
		{"reverse in place", `var a = [1, 2, 3]; a.reverse(); a[0]`, 3},
		{"reverse returns this", `var a = [1, 2]; a.reverse() === a ? 1 : 0`, 1},
		{"reverse even length", `var a = [1, 2, 3, 4]; a.reverse(); a[0] * 10 + a[3]`, 41},
		{"toReversed new array", `var a = [1, 2, 3]; var b = a.toReversed(); b[0] * 10 + a[0]`, 31},
		{"flat default depth", `[1, [2, 3], 4].flat().length`, 4},
		{"flat depth 2", `[1, [2, [3]]].flat(2).length`, 3},
		{"flat depth 0 copies", `[1, [2]].flat(0).length`, 2},
		{"flatMap", `[1, 2].flatMap(function(x){ return [x, x * 10]; })[3]`, 20},
		{"toString joins", `[1, 2, 3].toString() === "1,2,3" ? 1 : 0`, 1},
		{"shift returns first", `[1, 2, 3].shift()`, 1},
		{"shift shrinks and shifts", `var a = [1, 2, 3]; a.shift(); a[0] * 10 + a.length`, 22},
		{"shift empty undefined", `[].shift() === undefined ? 1 : 0`, 1},
		{"unshift returns new length", `[3].unshift(1, 2)`, 3},
		{"unshift prepends", `var a = [3]; a.unshift(1, 2); a[0] * 100 + a[1] * 10 + a[2]`, 123},
		{"copyWithin", `var a = [1, 2, 3, 4, 5]; a.copyWithin(0, 3); a[0] * 10 + a[1]`, 45},
		{"copyWithin returns this", `var a = [1, 2]; a.copyWithin(0, 1) === a ? 1 : 0`, 1},
		{"with replaces", `[1, 2, 3].with(1, 9)[1]`, 9},
		{"with is immutable", `var a = [1, 2, 3]; a.with(1, 9); a[1]`, 2},
		{"with negative index", `[1, 2, 3].with(-1, 9)[2]`, 9},
		{"sort default", `[3, 1, 2].sort()[0]`, 1},
		{"sort comparator", `[3, 1, 2].sort(function(a, b){ return b - a; })[0]`, 3},
		{"sort default is lexicographic", `[10, 2, 1].sort()[0]`, 1},
		{"sort returns this", `var a = [2, 1]; a.sort() === a ? 1 : 0`, 1},
		{"toSorted new array", `var a = [3, 1, 2]; var b = a.toSorted(); b[0] * 10 + a[0]`, 13},
		{"splice removes", `var a = [1, 2, 3, 4]; a.splice(1, 2); a[0] * 10 + a[1]`, 14},
		{"splice returns removed", `[1, 2, 3, 4].splice(1, 2).length`, 2},
		{"splice inserts", `var a = [1, 4]; a.splice(1, 0, 2, 3); a[1] * 10 + a[2]`, 23},
		{"splice replace then length", `var a = [1, 2, 3]; a.splice(1, 1, 9, 8); a.length`, 4},
		{"toLocaleString joins", `[1, 2, 3].toLocaleString() === "1,2,3" ? 1 : 0`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}
