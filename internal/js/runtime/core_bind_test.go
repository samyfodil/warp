//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreBindLazyMeta: a bind of a function whose length and name are deferred answers as any other,
// and the Go builtin makes only the first bind of each such function: it notes them for the kernel.
// A function given an own property meanwhile still defers them; one whose name was redefined does
// not.
//
// Ablate: drop noteBindMeta's write; every bind of a deferred function is Go's.
func TestCoreBindLazyMeta(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `var out = [];
function f(a, b, c) {}
var g = function () {};
var h = (x, ...r) => x;
var m = {meth(a) { return this.v + a; }, v: 2};
for (var i = 0; i < 5; i++) {
  var b1 = f.bind(null, 1), b2 = g.bind({}), b3 = h.bind(null, 1, 2), b4 = m.meth.bind(m);
  out.push(b1.name + ':' + b1.length, b2.name + ':' + b2.length, b3.name + ':' + b3.length, b4.name + ':' + b4(3));
}
var k = f.bind(null); out.push(k.name, k.length, Object.getPrototypeOf(k) === Function.prototype, k(1) === undefined);
f.foo = 1; var k2 = f.bind(null, 1, 2, 3, 4); out.push(k2.name + ':' + k2.length);
Object.defineProperty(g, 'name', {value: 'renamed'}); out.push(g.bind().name);
out.slice(16).join('|')`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "bound f:2|bound g:0|bound h:0|bound meth:5|bound f|3|true|true|bound f:0|bound renamed"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeFunctionPrototypeBind)]; n > 5 {
		t.Fatalf("%d binds left to Go, want one for each of f, g, h and meth and one for g renamed", n)
	}
}
