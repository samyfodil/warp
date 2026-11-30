package runtime

// The cross-agent handoff half of the off-arena SharedArrayBuffer design (sabstore.go): a store
// created by one VM, adopted by a second via its handle, both VMs running JS over the same bytes
// concurrently, each under its own gcStress collector.
//
// Adoption via NewSharedArrayBufferFromHandle takes the receiving VM's one ref per handle and builds
// an ordinary ABShared cell over it, so post-sweep on each VM independently:
//
//	(a) every live ABShared cell's handle is in that VM's adopted set; else its store can be freed
//	    under a live cell, which the other agent observes as a cross-thread stale read
//	(b) every adopted handle has at least one live ABShared cell; else the store leaks
//
// Each VM collects its own arena at every safe point while the other mutates the shared store through
// real atomics, so a census that depended on the peer being quiescent fails here and nowhere else.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestSABAgentHandoffCensusInvariant: VM A creates a SharedArrayBuffer; VM B adopts it by handle
// (NewSharedArrayBufferFromHandle — the production receive path); both churn allocations and
// Atomics over it on separate goroutines under SetGCStress; post-sweep the invariant holds on both,
// the refcount is exactly one per VM, and the bytes each side wrote are visible to the other.
func TestSABAgentHandoffCensusInvariant(t *testing.T) {
	a := runSAB(t, `var s = new SharedArrayBuffer(64); var a32 = new Int32Array(s); a32.length`, false)
	defer a.Close()
	sVal, err := a.GetProperty(a.GlobalThis(), "s")
	if err != nil {
		t.Fatalf("vm A read global s: %v", err)
	}
	h, ok := a.SharedArrayBufferHandle(sVal)
	if !ok {
		t.Fatal("SharedArrayBufferHandle did not recognise vm A's SharedArrayBuffer")
	}
	if got := sabRefs(h); got != 1 {
		t.Fatalf("refs after creation = %d, want 1", got)
	}

	b := loadVM(t, mem.New(1<<22, 1<<16), `
		var b32 = new Int32Array(shared);
		for (var i = 0; i < 300; i++) { var junk = [i, {y: i}]; Atomics.add(b32, 0, 1); }
		Atomics.store(b32, 2, 42); "done"`)
	defer b.Close()
	if err := b.InstallBuiltins(); err != nil {
		t.Fatalf("vm B InstallBuiltins: %v", err)
	}
	sab, err := b.NewSharedArrayBufferFromHandle(h)
	if err != nil {
		t.Fatalf("vm B NewSharedArrayBufferFromHandle: %v", err)
	}
	if got := sabRefs(h); got != 2 {
		t.Fatalf("refs after adoption = %d, want 2", got)
	}
	if err := b.DefineGlobal("shared", sab); err != nil {
		t.Fatalf("vm B DefineGlobal: %v", err)
	}

	// concurrent phase: both VMs collect at every safe point
	a.mem.SetGCStress(true)
	b.mem.SetGCStress(true)
	errs := make(chan error, 2)
	go func() {
		_, aerr := a.EvalScript(`
			for (var i = 0; i < 300; i++) { var junk = {x: [i]}; Atomics.add(a32, 0, 1); }
			Atomics.store(a32, 1, 7); "done"`)
		errs <- aerr
	}()
	go func() {
		_, berr := b.Run()
		errs <- berr
	}()
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent phase: %v", err)
		}
	}
	a.mem.SetGCStress(false)
	b.mem.SetGCStress(false)

	forceCollect(a)
	forceCollect(b)
	checkSABInvariant(t, a, "vm A after concurrent churn")
	checkSABInvariant(t, b, "vm B after concurrent churn")
	if len(a.sabAdopted) != 1 || len(b.sabAdopted) != 1 {
		t.Fatalf("adopted: vm A %d, vm B %d — want 1 and 1", len(a.sabAdopted), len(b.sabAdopted))
	}
	if got := sabRefs(h); got != 2 {
		t.Fatalf("refs after churn = %d, want 2 (one per VM, however many cells)", got)
	}

	if got := evalNumber(t, a, `Atomics.load(a32, 0)`); got != 600 {
		t.Fatalf("counter = %v, want 600 (300 adds from each agent)", got)
	}
	if got := evalNumber(t, b, `Atomics.load(b32, 1)`); got != 7 { // A wrote it, B reads it
		t.Fatalf("vm B read %v at index 1, want vm A's 7", got)
	}
	if got := evalNumber(t, a, `Atomics.load(a32, 2)`); got != 42 { // B wrote it, A reads it
		t.Fatalf("vm A read %v at index 2, want vm B's 42", got)
	}

	for _, name := range []string{"shared", "b32"} {
		if err := b.putGlobal(name, value.Null, false); err != nil {
			t.Fatalf("vm B putGlobal(%s): %v", name, err)
		}
	}
	forceCollect(b)
	checkSABInvariant(t, b, "vm B after dropping the buffer")
	if len(b.sabAdopted) != 0 {
		t.Fatalf("vm B adopted = %d after dropping, want 0", len(b.sabAdopted))
	}
	if got := sabRefs(h); got != 1 {
		t.Fatalf("refs after vm B dropped = %d, want 1 (vm A still holds it)", got)
	}

	b.Close()
	a.Close()
	if got := sabRefs(h); got != 0 {
		t.Fatalf("refs after both VMs closed = %d, want 0", got)
	}
	if sabLookup(h) != nil {
		t.Fatalf("handle %d still resolves after its last release", h)
	}
}

// TestSABAdoptDeadHandleFails: a handle whose store is gone must fail to adopt, and leave no adoption
// behind, or reconcile would later release a ref the VM does not hold.
func TestSABAdoptDeadHandleFails(t *testing.T) {
	h, _ := sabAlloc(8, 8, false)
	sabRelease(h)
	v := loadVM(t, mem.New(1<<20, 1<<16), `1`)
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if _, err := v.NewSharedArrayBufferFromHandle(h); err == nil {
		t.Fatal("adopting a released handle succeeded — the cell would name a freed store")
	}
	if len(v.sabAdopted) != 0 {
		t.Fatalf("failed adoption left %d entries in the adopted set", len(v.sabAdopted))
	}
}

// evalNumber runs src on v and returns the numeric result.
func evalNumber(t *testing.T, v *VM, src string) float64 {
	t.Helper()
	res, err := v.EvalScript(src)
	if err != nil {
		t.Fatalf("eval(%q): %v", src, err)
	}
	return v.ToNumber(res)
}
