package runtime

import (
	"testing"
	"time"
)

// TestAttentionGCDueMatchesFullCheck: the attention word answers gcDue exactly as the full check
// (the stress option, the heap's pressure, generation 0 over its threshold) does, at every death
// point of programs that move the threshold, disable and enable collection, and free by count.
func TestAttentionGCDueMatchesFullCheck(t *testing.T) {
	defer func() { zzRCCheck = nil }()
	checks, due := 0, 0
	zzRCCheck = func(r *Runtime) {
		want := r.opts.GCStress || r.m.HeapPressure() || r.youngDue()
		checks++
		if want {
			due++
		}
		if got := r.gcDue(); got != want {
			t.Errorf("gcDue %v, full check %v (young %d, threshold %v, died %d, disabled %v)",
				got, want, r.youngCount(), r.gcs.threshold, r.gcs.died, r.gcDisabled)
		}
	}
	src := `
import gc
class A:
    def __del__(self):
        pass
keep = []
for round in range(6):
    gc.set_threshold(20 + 40 * round, 10, 10)
    for i in range(300):
        a = A()
        if i % 3 == 0:
            keep.append(a)
        if i % 100 == 50:
            gc.disable()
        if i % 100 == 80:
            gc.enable()
    gc.enable()
print(len(keep) > 0)
`
	out, err, _ := runThreaded(t, src, Options{}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if out != "True\n" || checks == 0 {
		t.Fatalf("output %q after %d checks", out, checks)
	}
}

// TestAttentionYoungCollectionFollowsThreshold: with collection disabled generation 0 only grows;
// enabled, the bit the birth mark raises makes the next safe point collect it.
func TestAttentionYoungCollectionFollowsThreshold(t *testing.T) {
	src := `
import gc
class A:
    pass
gc.set_threshold(100, 10, 10)
keep = []
gc.disable()
for i in range(1000):
    keep.append(A())
grown = gc.get_count()[0]
gc.enable()
for i in range(1000):
    keep.append(A())
print(grown >= 1000, gc.get_count()[0] < 300)
gc.set_threshold(0)
base = gc.get_count()[0]
for i in range(1000):
    keep.append(A())
print(gc.get_count()[0] >= base + 1000)
`
	out, err, _ := runThreaded(t, src, Options{}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if out != "True True\nTrue\n" {
		t.Fatalf("output %q", out)
	}
}

// TestAttentionGCStressCollectsAtBackEdges: the stress option collects at every back edge, so the
// attention word that gates the back edge's checks carries it. Under ZZ_INC=verify a back edge that
// steps a mark or a lazy sweep collects generation 0; one that only stepped the sweep failed this.
func TestAttentionGCStressCollectsAtBackEdges(t *testing.T) {
	src := `
import gc
n = [0]
def cb(phase, info):
    if phase == "start":
        n[0] += 1
gc.callbacks.append(cb)
i = 0
while i < 50:
    i += 1
gc.callbacks.remove(cb)
print(n[0] >= 50)
`
	for _, native := range []bool{false, true} {
		out, err, _ := runThreaded(t, src, Options{GCStress: true, NoNative: !native}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if out != "True\n" {
			t.Fatalf("native %v: output %q: a back edge under stress did not collect", native, out)
		}
	}
}
