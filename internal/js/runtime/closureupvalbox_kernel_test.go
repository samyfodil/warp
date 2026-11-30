//go:build arm64 || amd64

package runtime

import "testing"

// TestClosureUpvalBoxKernel: the closure splice's read of a callee's upvalue box answers in machine
// code (handClosureUpvalBox) as node runs the calls: counters of several closures of one function,
// a closure over a function value, another closure of the guarded shape handed in later (the guard
// fails, the call runs). The want is what node prints.
func TestClosureUpvalBoxKernel(t *testing.T) {
	src := `var out = ""; out = (function () { function mk(){ var c = 0; return function(){ c = c + 1; return c; }; }
function mk2(h){ var d = 10; return function(a){ d = d + h(a); return d; }; }
var f = mk(), g = mk(), h = mk2(function(x){ return x * 2; }), s = 0, u = 0;
for (var i = 0; i < 3000; i++) { s = s + f() + g() + f(); u = u + h(i); }
var late = mk(); late(); late();
var r = [s, u, f(), g(), late()];
function drive(fn, n) { var t = 0; for (var i = 0; i < n; i++) { t = t + fn(); } return t; }
r.push(drive(f, 2000), drive(late, 2000), drive(mk(), 2000));
return r.join(); })();`
	const want = "22504500,9000029000,6001,3001,3,14003000,2007000,2001000"
	if got := runToOut(t, src, false); got != want {
		t.Fatalf("bytecode %q\nnode %q", got, want)
	}
	got, census := runCensused(t, src)
	if got != want {
		t.Fatalf("baseline %q\nnode %q", got, want)
	}
	if n := census["CLOSUREUPVALBOX"]; n > 20 {
		t.Fatalf("%d CLOSUREUPVALBOX handed off, want at most 20", n)
	}
}
