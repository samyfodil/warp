//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestSetPropChainArm: an append whose key is nowhere on the receiver's chain records that in the
// key's chain arm, and later appends of it take the arm with no walk; a setter or a read-only property
// given to a link by a define, a link given a new prototype with a setter, and a receiver with no
// prototype store what the bytecode tier stores.
func TestSetPropChainArm(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"constructor appends", `function P(i) { this.a = i; this.b = 2; } var r = 0;
			for (var i = 0; i < 60; i++) { var p = new P(i); r += p.a + p.b; } r`, 0},
		{"class appends", `class A { m() { return 1; } } class B extends A { constructor(i) { super(); this.x = i; } } var r = 0;
			for (var i = 0; i < 60; i++) r += new B(i).x; r`, 0},
		{"literal appends", `var r = 0; for (var i = 0; i < 60; i++) { var o = {}; o.x = i; o.y = 1; r += o.x + o.y; } r`, 0},
		{"setter defined on Object.prototype", `var log = []; function P(i) { this.a = i; this.b = 2; } var r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(Object.prototype, "b", {set(v) { log.push(v); }, configurable: true});
			var p = new P(i); r += p.a + (p.hasOwnProperty("b") ? 1 : 0); }
			delete Object.prototype.b; r + ":" + log.length`, 30},
		{"read-only on a middle link", `function P(i) { this.a = i; this.b = 2; } var r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(P.prototype, "b", {value: 5, writable: false});
			var p = new P(i); r += p.a + p.b; } r`, 30},
		{"a link's new prototype with a setter", `var log = []; var S = {set b(v) { log.push(v); }}; function P(i) { this.a = i; this.b = 2; } var r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) Object.setPrototypeOf(P.prototype, S); var p = new P(i); r += p.a; }
			r + ":" + log.length`, 30},
		{"no prototype", `var r = 0; for (var i = 0; i < 60; i++) { var o = Object.create(null); o.x = i; r += o.x; } r`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpSetProp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d SETPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
