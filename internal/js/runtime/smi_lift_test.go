package runtime

import (
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestSmiLiftEquivNumberVM proves the equivalence-to-Number invariant at the VM layer: a forced KindSmi
// must be indistinguishable from the KindNumber of the same value across the equality/hash/typeof
// consumers that back ===, Map/Set keys, and typeof, or Maps/Sets would silently corrupt.
func TestSmiLiftEquivNumberVM(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))

	for _, n := range []int32{0, 1, -1, 42, -42, math.MaxInt32, math.MinInt32, 1 << 30} {
		smi := value.Smi(n)
		num := value.Number(float64(n))

		if !vm.strictEquals(smi, num) {
			t.Errorf("n=%d: strictEquals(Smi, Number)=false, want true", n)
		}
		if !vm.strictEquals(smi, smi) {
			t.Errorf("n=%d: strictEquals(Smi, Smi)=false, want true", n)
		}

		if !vm.sameValueZero(smi, num) {
			t.Errorf("n=%d: sameValueZero(Smi, Number)=false, want true", n)
		}
		if vm.hashValue(smi) != vm.hashValue(num) {
			t.Errorf("n=%d: hashValue(Smi)=%#x != hashValue(Number)=%#x — Map/Set would corrupt",
				n, vm.hashValue(smi), vm.hashValue(num))
		}

		ts, err := vm.typeOf(smi)
		if err != nil {
			t.Fatalf("n=%d: typeOf(Smi): %v", n, err)
		}
		tn, err := vm.typeOf(num)
		if err != nil {
			t.Fatalf("n=%d: typeOf(Number): %v", n, err)
		}
		if !vm.strictEquals(ts, tn) {
			t.Errorf("n=%d: typeof(Smi) != typeof(Number)", n)
		}
	}
}
