package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// A Go caller iterating an array before any script has run steps the Array Iterator next kernel,
// whose results take their keys from the realm's words: the realm has them from InstallBuiltins on,
// so the done step reads as done.
//
// Ablate in installBuiltins: publish the realm's words without making the cell (publishRealmProtos).
func TestArrayIteratorNextBeforeAnyScript(t *testing.T) {
	v := newPollVM(t)
	defer v.Close()
	a, err := v.NewArrayFromValues([]value.Value{value.Number(1), value.Number(2)})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	err = v.ForOf(a, func(value.Value) error {
		if n++; n > 2 {
			return v.throwType("the iterator ran past its array")
		}
		return nil
	})
	if err != nil || n != 2 {
		t.Errorf("iterating [1, 2] from Go: %d steps, %v; want 2, nil", n, err)
	}
}
