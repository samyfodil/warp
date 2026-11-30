package runtime

import "testing"

// TestRunPrototype exercises the prototype mechanism: methods/properties inherited from a
// constructor's .prototype, own properties shadowing inherited ones, the .constructor back-link,
// multi-level prototype chains, and instanceof (walking the chain).
func TestRunPrototype(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"prototype method", "function Point(x) { this.x = x; } Point.prototype.getX = function () { return this.x; }; var p = new Point(5); p.getX()", 5},
		{"inherited property", "function A() {} A.prototype.v = 42; var a = new A(); a.v", 42},
		{"own shadows inherited", "function A() {} A.prototype.v = 1; var a = new A(); a.v = 9; a.v", 9},
		{"instanceof true", "function A() {} var a = new A(); var r = 0; if (a instanceof A) { r = 1; } r", 1},
		{"instanceof false", "function A() {} function B() {} var a = new A(); var r = 0; if (a instanceof B) { r = 1; } r", 0},
		{"constructor back-link", "function A() {} var a = new A(); var r = 0; if (a.constructor === A) { r = 1; } r", 1},
		{"multi-level chain", "function A() {} A.prototype.v = 5; function B() {} B.prototype = new A(); var b = new B(); b.v", 5},
		{"instanceof through chain", "function A() {} function B() {} B.prototype = new A(); var b = new B(); var r = 0; if (b instanceof A) { r = 1; } r", 1},
		{"method mutating this twice", "function Counter() { this.n = 0; } Counter.prototype.inc = function () { this.n = this.n + 1; return this.n; }; var c = new Counter(); c.inc(); c.inc()", 2},
	}
	runUserFunctionCases(t, cases)
}
