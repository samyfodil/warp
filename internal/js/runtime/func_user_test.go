package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestRunUserFunction exercises JS function values end to end: declarations, expressions, argument binding, return, recursion.
func TestRunUserFunction(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"decl + args + return", "function add(a, b) { return a + b; } add(2, 3)", 5},
		{"call before decl (hoisted)", "var r = add(4, 5); function add(a, b) { return a + b; } r", 9},
		{"recursion", "function fact(n) { if (n < 2) { return 1; } return n * fact(n - 1); } fact(5)", 120},
		{"function expression", "var dbl = function (x) { return x * 2; }; dbl(21)", 42},
		{"missing arg is undefined", "function f(a, b) { if (b === undefined) { return a; } return b; } f(7)", 7},
		{"extra arg dropped", "function id(x) { return x; } id(11, 22, 33)", 11},
		{"mutual recursion", "function ev(n) { if (n === 0) { return 1; } return od(n - 1); } function od(n) { if (n === 0) { return 0; } return ev(n - 1); } ev(10)", 1},
		{"nested calls", "function inc(x) { return x + 1; } function twice(x) { return inc(inc(x)); } twice(5)", 7},
		{"void-ish call, completion survives", "function noop() {} var x = 9; noop(); x", 9},
		{"local in callee", "function f(n) { var t = n * n; return t + 1; } f(6)", 37},
	}
	runUserFunctionCases(t, cases)
}

// TestRunThisAndNew exercises `this` binding and the `new` operator.
func TestRunThisAndNew(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"constructor sets this", "function Point(x) { this.x = x; } var p = new Point(7); p.x", 7},
		{"constructor two props", "function Box(a, b) { this.a = a; this.b = b; } var box = new Box(3, 4); box.a + box.b", 7},
		{"method call binds receiver", "var o = { v: 5 }; o.get = function () { return this.v; }; o.get()", 5},
		{"plain sloppy call binds the global object as this", "function f() { if (typeof this === 'object' && this !== null) { return 1; } return 0; } f()", 1},
		{"new discards primitive return", "function C() { this.n = 9; return 42; } var c = new C(); c.n", 9},
		{"method on a constructed object", "function Counter() { this.c = 10; } var ct = new Counter(); ct.inc = function () { return this.c + 1; }; ct.inc()", 11},
	}
	runUserFunctionCases(t, cases)
}

// TestCallableObject verifies a function is an object that carries properties while staying callable.
func TestCallableObject(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"function carries a property", "function f() { return 1; } f.x = 5; f.x", 5},
		{"call and read property", "function f() { return 10; } f.tag = 7; f() + f.tag", 17},
		{"property on a function expression", "var g = function () { return 2; }; g.label = 99; g.label", 99},
		{"method stored on a function", "function f() {} f.add = function (a, b) { return a + b; }; f.add(2, 3)", 5},
	}
	runUserFunctionCases(t, cases)
}

func runUserFunctionCases(t *testing.T, cases []struct {
	name string
	src  string
	want float64
}) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}
