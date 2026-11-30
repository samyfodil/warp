package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// An object made at the ref of a collected one whose internal fields were read has its own fields
// (none): a sweep empties the fields cache.
func TestInternalFieldsCacheAfterSweep(t *testing.T) {
	v := New(mem.New(8<<20, 1<<16))
	hadFields := map[uint32]bool{}
	reused := 0
	for round := 0; round < 8; round++ {
		for i := 0; i < 64; i++ {
			o, err := v.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			if hadFields[o.Ref()] {
				reused++
			}
			if n := v.InternalFieldCount(o); n != 0 {
				t.Fatalf("round %d: a fresh object at %d has %d internal fields", round, o.Ref(), n)
			}
			if i%2 != 0 {
				delete(hadFields, o.Ref())
				continue
			}
			if err := v.SetInternalFieldCount(o, 2); err != nil {
				t.Fatal(err)
			}
			want := value.Number(float64(round*100 + i))
			if err := v.SetInternalField(o, 0, want); err != nil {
				t.Fatal(err)
			}
			if got, ok := v.GetInternalField(o, 0); !ok || got != want {
				t.Fatalf("round %d: field 0 = %v, %v", round, got, ok)
			}
			hadFields[o.Ref()] = true
		}
		v.collect()
	}
	if reused == 0 {
		t.Fatal("no collected object's ref was reused: the test shows nothing")
	}
}
