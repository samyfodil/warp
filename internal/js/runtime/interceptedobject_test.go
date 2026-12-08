package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

type declineAll struct{}

func (declineAll) Get(_, _ value.Value) (value.Value, bool, error) {
	return value.Undefined, false, nil
}
func (declineAll) Set(_, _, _ value.Value, _, _ bool) (bool, error) { return false, nil }
func (declineAll) Query(_, _ value.Value) (uint32, bool, error)     { return 0, false, nil }
func (declineAll) Delete(_, _ value.Value) (bool, bool, error)      { return false, false, nil }
func (declineAll) Define(_, _, _ value.Value) (bool, error)         { return false, nil }
func (declineAll) Descriptor(_, _ value.Value) (value.Value, bool, error) {
	return value.Undefined, false, nil
}
func (declineAll) Keys(value.Value) ([]value.Value, error) { return nil, nil }

// TestInterceptedObjectsPruned: the collector's weak pass forgets an intercepted object that died, so
// its handler's cell can be reused without the new object answering to the old interceptor.
//
// Ablate: drop vm.pruneInterceptors() from finRegWeakPass — all 50 entries stay.
func TestInterceptedObjectsPruned(t *testing.T) {
	v := finRegVM(t, `var keep;`)
	for i := 0; i < 50; i++ {
		o, err := v.NewInterceptedObject(declineAll{}, nil, value.Null)
		if err != nil {
			t.Fatal(err)
		}
		if i == 7 {
			if err := v.setGlobal("keep", o); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(v.interceptors) != 50 {
		t.Fatalf("%d entries before the collection, want 50", len(v.interceptors))
	}
	forceCollect(v)
	if len(v.interceptors) != 1 {
		t.Fatalf("%d entries after the collection, want 1 (the object still reachable)", len(v.interceptors))
	}
	if got := finRegProbe(t, v, `keep.x = 1; keep.x + ":" + Object.keys(keep)`); got != "1:x" {
		t.Fatalf("the kept object answers %q, want 1:x", got)
	}
}
