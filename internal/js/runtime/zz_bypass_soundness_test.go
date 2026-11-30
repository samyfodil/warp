//go:build amd64

package runtime

// Does the for-of guard re-entry bypass (enableForOfGuardBypass) miss an OWN @@iterator installed
// on the RECEIVER between entries of the same nest?
//
// That mutation changes neither the receiver's [[Prototype]] (G6) nor %ArrayIteratorPrototype%'s
// sticky flags (G7) — the two words the bypass's fast path re-reads — so it can only be caught by
// `armed` being disarmed. lower.go's chokepoint emits a disarm only for a service emitted AFTER the
// guard, and the assignment below sits EARLIER in the outer loop body while executing BETWEEN
// entries. If nothing disarms, the fast path iterates by index and ignores the own @@iterator.
//
// The bytecode tier is the oracle; native must agree with it.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestZZBypassOwnIteratorBetweenEntries(t *testing.T) {
	const src = `(function(){
		var a=[1,2,3]; var s=0;
		for (var k=0;k<3;k++){
			if (k===1) {
				a[Symbol.iterator] = function(){ var i=0; return { next:function(){ i++; return {done:i>1, value:100}; } }; };
			}
			for (const x of a) { s+=x; }
		}
		return s;
	})()`
	run := func(opts ...Option) float64 {
		p := compileProgram(t, src)
		v := New(mem.New(1<<25, 1<<19), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return got.Number()
	}
	bc := run()
	nat := run(WithNative())
	t.Logf("bytecode=%v native=%v", bc, nat)
	if bc != nat {
		t.Errorf("own @@iterator installed between entries: bytecode=%v native=%v — the bypass missed it", bc, nat)
	}
}
