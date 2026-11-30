package value

import (
	"math"
	"testing"
)

// TestSmiLiftEquivNumber proves the ≡Number invariant at the value layer: a heap-resident
// KindSmi must behave IDENTICALLY to the KindNumber of the same value across every coercion
// helper. The test forces a Smi through each consumer.
func TestSmiLiftEquivNumber(t *testing.T) {
	for _, n := range []int32{0, 1, -1, 2, 42, -42, math.MaxInt32, math.MinInt32, 1 << 30, -(1 << 30)} {
		smi := Smi(n)
		num := Number(float64(n))

		if !smi.IsNumber() {
			t.Errorf("n=%d: Smi.IsNumber()=false, want true", n)
		}
		if smi.Number() != num.Number() {
			t.Errorf("n=%d: Smi.Number()=%v, Number.Number()=%v", n, smi.Number(), num.Number())
		}
		if ToNumber(smi) != ToNumber(num) {
			t.Errorf("n=%d: ToNumber(Smi)=%v, ToNumber(Number)=%v", n, ToNumber(smi), ToNumber(num))
		}
		if ToBoolean(smi) != ToBoolean(num) {
			t.Errorf("n=%d: ToBoolean(Smi)=%v, ToBoolean(Number)=%v", n, ToBoolean(smi), ToBoolean(num))
		}
		if smi.String() != num.String() {
			t.Errorf("n=%d: Smi.String()=%q, Number.String()=%q", n, smi.String(), num.String())
		}
	}

	// typeof: KindSmi masks to slot 15 in the 16-entry TypeofSlots table — must read "number",
	// not the default "undefined".
	if got := TypeofNameForKind(KindSmi); got != TypeNameNumber {
		t.Errorf("TypeofNameForKind(KindSmi)=%q, want %q", got, TypeNameNumber)
	}

	// ToBoolean must treat Smi(0) as falsy (the one non-obvious case).
	if ToBoolean(Smi(0)) {
		t.Error("ToBoolean(Smi(0))=true, want false")
	}
	if !ToBoolean(Smi(1)) {
		t.Error("ToBoolean(Smi(1))=false, want true")
	}
}
