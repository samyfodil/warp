package compiler

import (
	"strings"
	"testing"
)

// TestTDZLoadsRetracted: a scope entry's dead-zone load is dropped when every access to the binding
// follows its initializer, and kept when an access can see the hole or a box takes it.
func TestTDZLoadsRetracted(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want int
	}{
		{`function f(n) { let s = 0; for (let i = 0; i < n; i++) { const v = i * 2; s += v } return s }`, 0},
		{`function f() { x; let x = 1; return x }`, 1},
		{`function f() { typeof x; let x; }`, 1},
		{`function f() { x = 2; let x; }`, 1},
		{`function f(c) { switch (c) { case 1: let x = 1; case 2: return x } }`, 1},
		{`function f() { let x = 1; return () => x + 1 }`, 0}, // by value: the closure is born after the initializer
		{`function f() { let x = 1; const g = () => x; x = 2; return g }`, 1},
		{`function f() { function g() { return x } let x = 1; return g }`, 1},
	} {
		bc := tdzBC(t, tc.src)
		fn := bc[strings.Index(bc, "func f/"):]
		if got := strings.Count(fn, "LOADTDZ"); got != tc.want {
			t.Errorf("%s: %d LOADTDZ, want %d\n%s", tc.src, got, tc.want, fn)
		}
	}
}
