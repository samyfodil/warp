//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetPropOwnTwoWays: reads of a name alternating between receivers that hold it at two direct
// indices take the name's two own ways, and with three layouts, a way whose entry moved, was deleted
// or turned into an accessor, read what the bytecode tier reads.
func TestGetPropOwnTwoWays(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"two layouts", `function f(o) { return o.v; } var p = {v: 1}, q = {a: 0, b: 0, v: 2}, r = 0;
			for (var i = 0; i < 60; i++) r += f(i % 2 ? p : q); r`, 0},
		{"two sites", `function f(o) { return o.v; } function g(o) { return o.v; } var p = {v: 1}, q = {a: 0, v: 2}, r = 0;
			for (var i = 0; i < 60; i++) r += f(p) + g(q); r`, 0},
		{"three layouts", `function f(o) { return o.v; } var os = [{v: 1}, {a: 0, v: 2}, {a: 0, b: 0, v: 3}], r = 0;
			for (var i = 0; i < 90; i++) r += f(os[i % 3]); r`, 0},
		{"entry moved", `function f(o) { return o.v; } var p = {v: 1}, q = {a: 0, b: 0, v: 2}, r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) delete q.a; r += f(i % 2 ? p : q); } r`, 0},
		{"entry deleted", `function f(o) { return o.v; } var p = {v: 1}, q = {a: 0, b: 0, v: 2}, r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) delete q.v; var x = f(i % 2 ? p : q); r += x === undefined ? 100 : x; } r`, 0},
		{"turned accessor", `function f(o) { return o.v; } var p = {v: 1}, q = {a: 0, b: 0, v: 2}, r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(q, "v", {get() { return 7; }}); r += f(i % 2 ? p : q); } r`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetProp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d GETPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestGetPropOwnExtWay: a read of an own entry past the direct block (an extension cell's, a hash
// indexed object's) takes the second own way, and one whose entry moved, was deleted, turned into an
// accessor, or whose object shrank below the index reads what the bytecode tier reads.
func TestGetPropOwnExtWay(t *testing.T) {
	const big = `var o = {}; for (var k = 0; k < 12; k++) o["p" + k] = k; `
	const huge = `var h = {}; for (var k = 0; k < 40; k++) h["p" + k] = k; `
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"extension entry", big + `function f(o) { return o.p10; } var r = 0; for (var i = 0; i < 60; i++) r += f(o); r`, 0},
		{"with a direct one", big + `var q = {p10: 5}; function f(o) { return o.p10; } var r = 0;
			for (var i = 0; i < 60; i++) r += f(i % 2 ? o : q); r`, 0},
		{"hash indexed", huge + `function f(o) { return o.p37; } var r = 0; for (var i = 0; i < 60; i++) r += f(h); r`, 0},
		{"entry moved", big + `function f(o) { return o.p10; } var r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) delete o.p2; r += f(o); } r`, 0},
		{"entry deleted", huge + `function f(o) { return o.p37; } var r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) delete h.p37; var x = f(h); r += x === undefined ? 100 : x; } r`, 0},
		{"turned accessor", big + `function f(o) { return o.p10; } var r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(o, "p10", {get() { return 7; }}); r += f(o); } r`, 0},
		{"object shrank", big + `function f(o) { return o.p11; } var r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) { for (var k = 0; k < 11; k++) delete o["p" + k]; } r += f(o); } r`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetProp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d GETPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
