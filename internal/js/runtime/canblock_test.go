package runtime

// AgentCanSuspend: an agent whose [[CanBlock]] is false cannot Atomics.wait at all.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// ── AgentCanSuspend ───────────────────────────────────────────────────────────────

// newCannotBlockAgent is New(…, WithCannotBlock()) with a program loaded.
func newCannotBlockAgent(t *testing.T, src string) *VM {
	t.Helper()
	v := loadVM(t, mem.New(1<<20, 1<<16), src)
	v.cannotBlock = true
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	return v
}

// TestAtomicsWaitCannotSuspend: on a [[CanBlock]]:false agent, Atomics.wait throws a TypeError, even
// for a zero timeout and for a value that does not match. The check is spec step 10, ahead of both
// the element comparison and the timeout branch.
func TestAtomicsWaitCannotSuspend(t *testing.T) {
	cases := []struct{ name, src string }{
		{"zero timeout", `var a=new Int32Array(new SharedArrayBuffer(4)); Atomics.wait(a,0,0,0)`},
		{"finite timeout", `var a=new Int32Array(new SharedArrayBuffer(4)); Atomics.wait(a,0,0,1000)`},
		{"infinite timeout", `var a=new Int32Array(new SharedArrayBuffer(4)); Atomics.wait(a,0,0)`},
		{"value not equal", `var a=new Int32Array(new SharedArrayBuffer(4)); Atomics.wait(a,0,9,0)`},
		{"bigint", `var a=new BigInt64Array(new SharedArrayBuffer(8)); Atomics.wait(a,0,0n,0)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := newCannotBlockAgent(t, `var kind="none"; try { `+c.src+`; kind="no-throw" } catch (e) { kind = e.constructor.name } kind`)
			defer v.Close()
			if got := v.ToString(runAgent(t, v, "cannot-suspend")); got != "TypeError" {
				t.Fatalf("Atomics.wait on a CanBlock:false agent gave %s, want TypeError", got)
			}
		})
	}
	// waitAsync is unaffected: it never suspends, so AgentCanSuspend does not apply to it.
	v := newCannotBlockAgent(t, `
		var a=new Int32Array(new SharedArrayBuffer(4));
		var r=Atomics.waitAsync(a,0,0); var n=Atomics.notify(a,0);
		r.async===true && n===1`)
	defer v.Close()
	if got := runAgent(t, v, "waitAsync on cannot-suspend"); got != value.True {
		t.Fatalf("Atomics.waitAsync on a CanBlock:false agent = %v, want true (it must not throw)", got)
	}
}

// TestWithCannotBlockOption checks the Option actually reaches the field the check reads.
func TestWithCannotBlockOption(t *testing.T) {
	if v := New(mem.New(1<<16, 1<<12)); v.cannotBlock {
		t.Fatal("a default VM must be a suspendable agent ([[CanBlock]] true)")
	}
	if v := New(mem.New(1<<16, 1<<12), WithCannotBlock()); !v.cannotBlock {
		t.Fatal("WithCannotBlock did not set [[CanBlock]] false")
	}
}
