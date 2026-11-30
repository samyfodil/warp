package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// A Uint8Array's subarray in machine code is the generated kernel's after its first call in Go has armed
// the species protector: the calls after it hand nothing to the bytecode tier.
func TestTypedArraySubarrayStaysNative(t *testing.T) {
	src := `var out = ""; function f(a) { var n = 0; for (var i = 0; i < 40; i++) n += a.subarray(i % 8).length + a.subarray(1, 3)[0]; return n; }
		var a = new Uint8Array(16); for (var k = 0; k < 16; k++) a[k] = k; a.subarray(0);
		for (let i = 0; i < 3; i++) out = String(f(a));`
	if got := runToOut(t, src, false); got != "540" {
		t.Fatalf("bytecode %q", got)
	}
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpCall {
			n++
		}
	}
	got := runToOut(t, src, true)
	ZZBaselineStepHook = nil
	if got != "540" {
		t.Fatalf("native %q", got)
	}
	if n > 1 {
		t.Fatalf("%d calls handed off", n)
	}
}
