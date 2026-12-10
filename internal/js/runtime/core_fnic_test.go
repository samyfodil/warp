//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreFunctionOwnIC: property reads on functions through the kernels' own inline cache (named and
// computed keys, monomorphic and polymorphic sites) answer as the bytecode tier does while the
// functions' entries move, turn into accessors, go away to the prototype, and while a callable proxy,
// a bound function, a class and a function with many properties pass the same sites.
//
// Ablate: drop fnrecv's accessor test in handGetProp; B's getter reads as its accessor cell.
func TestCoreFunctionOwnIC(t *testing.T) {
	const src = `var out = [];
function A() {} A.x = 1; A.y = 2;
function B() {} B.y = 20; B.x = 10;
class C { static x = 100; static y = 200; static m() { return 'm'; } }
var bound = function () {}.bind(null); bound.x = 1000;
var acc = function () {}; Object.defineProperty(acc, 'x', { get() { return 'g:' + (this === acc); }, configurable: true });
var prox = new Proxy(function () {}, { get(t, k) { return 'p:' + String(k); } });
var big = function () {}; for (var j = 0; j < 30; j++) big['k' + j] = j; big.x = 'big'; big.y = 'bigy';
var lazy = function (a, b) {};
var fns = [A, B, C, bound, acc, prox, big, lazy, A, A, A, big, big];
for (var i = 0; i < 400; i++) {
  if (i === 100) { delete A.x; A.z = 3; A.x = 'moved'; }
  if (i === 150) Object.defineProperty(B, 'x', { get() { return 'bget'; }, configurable: true });
  if (i === 200) { delete C.x; delete big.k3; }
  if (i === 250) Function.prototype.x = 'fp';
  if (i === 300) { Object.defineProperty(B, 'x', { value: 'bdata', writable: true, configurable: true }); delete Function.prototype.x; }
  if (i === 350) { delete big.x; big.x = 'again'; Object.defineProperty(A, 'y', { value: 'ro', writable: false }); }
  for (var f of fns) {
    var k = i % 3 ? 'x' : 'y';
    out.push(String(f.x), String(f.y), String(f[k]), String(f.length), String(f.name), String(f.k20));
  }
  out.push(C.m(), String(Object.keys === Object.keys), typeof Object.assign, typeof Array.isArray, typeof Promise.resolve);
}
var h = 0;
for (var s of out) for (var c = 0; c < s.length; c++) h = (h * 31 + s.charCodeAt(c)) | 0;
out.length + ':' + h + ':' + out.slice(-90, -80).join()`
	run := func(native bool) string {
		var v *VM
		if native {
			v = New(mem.New(1<<24, 1<<18), WithNative())
		} else {
			v = New(mem.New(1<<24, 1<<18))
		}
		if err := v.LoadProgram(compileProgram(t, src)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		return v.ToString(got)
	}
	want, got := run(false), run(true)
	if got != want {
		t.Fatalf("native: %q\nbytecode tier: %q", got, want)
	}
}
