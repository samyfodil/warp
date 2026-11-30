package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// Array Iterator next, which the kernel answers on amd64 and arm64: an iterator that has answered
// done stays done when its array grows; the pair an entries step makes is marked as holding a
// non-number when its element is one; an iterator whose array entry is not private is the Go
// builtin's, which finds no iterator in it.
//
// Ablate in arrayIteratorNext (kbuild/defs/js_iter.go): drop the store of undefined into the array
// box when done, the holey mark of the pair, or the PropPrivate test of an entry.
func TestArrayIteratorNextKernel(t *testing.T) {
	v := newPollVM(t)
	defer v.Close()

	got, err := v.EvalScript(`var a = [1], i = a.values(); i.next(); i.next(); a.push(2); i.next().done`)
	if err != nil {
		t.Fatal(err)
	}
	if got != value.True {
		t.Errorf("a done iterator over a grown array: done = %v, want true", got)
	}

	for _, tc := range []struct {
		src   string
		holey bool
	}{{`[7, 'x'].entries().next().value`, false}, {`var e = [7, 'x'].entries(); e.next(); e.next().value`, true}} {
		pair, err := v.EvalScript(tc.src)
		if err != nil {
			t.Fatal(err)
		}
		elems := v.arrayElements(pair.Ref())
		if h := v.elemFmt(elems)&value.ElemFmtHoleyBit != 0; h != tc.holey {
			t.Errorf("%s: holey = %v, want %v", tc.src, h, tc.holey)
		}
	}

	it, err := v.EvalScript(`var it = [5].values(); it`)
	if err != nil {
		t.Fatal(err)
	}
	flags := value.ObjEntriesOff + value.PropFlagsOff
	v.writeU32(it.Ref(), flags, v.readU32(it.Ref(), flags)&^value.PropPrivate)
	_, err = v.EvalScript(`it.next()`)
	var thrown *ThrownError
	if !errors.As(err, &thrown) {
		t.Fatalf("next of an iterator whose array entry is public: err = %v, want a TypeError", err)
	}
}
