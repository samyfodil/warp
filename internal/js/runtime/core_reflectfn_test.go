//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreReflectGetFunction: Reflect.get and Reflect.has of a function, as a Proxy of a builtin
// constructor forwards them, read its own properties and its chain's in the kernel. A function that
// still defers the property looked up (a closure's length or name, its prototype) is the Go
// builtin's, which makes it, as is an accessor.
//
// Ablate: make plainLevel send every level with an internal cell to other; every read of a function
// is Go's.
func TestCoreReflectGetFunction(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `var out = [];
var A = new Proxy(Array, {get(t, k, r) { return Reflect.get(t, k, r); }});
var arrow = (a, b) => a; arrow.foo = 7;
for (var i = 0; i < 5; i++) {
  out.push([A.isArray([]), typeof A.from, Reflect.get(Object, 'assign') === Object.assign,
    Reflect.get(arrow, 'foo'), Reflect.has(Array, 'isArray'), Reflect.has(arrow, 'call'),
    Reflect.get(Array, 'nope'), Reflect.get(Math.max, 'length')].join());
}
function f(a, b, c) {}
var g = function () {};
out.push(Reflect.get(f, 'length'), Reflect.get(arrow, 'name'), typeof Reflect.get(g, 'prototype'),
  Reflect.get(Array, Symbol.species) === Array);
out.slice(4).join('|')`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "true,function,true,7,true,true,,2|3|arrow|object|true"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeReflectGet)]; n > 4 {
		t.Fatalf("%d reads left to Go, want the four of a deferred property or an accessor", n)
	}
}
