package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/warpfile"
)

// TestMarshalLoadsVerifiesOperands: marshal.loads of a code object whose container is intact but
// whose bytecode names a constant outside its pool raises ValueError instead of running it.
func TestMarshalLoadsVerifiesOperands(t *testing.T) {
	art, err := compiler.Compile("def f(a):\n    return a + 1\n", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{MaxStack: 1 << 20, Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	load := func(a *bytecode.Artifact) error {
		blob, err := warpfile.EncodeCode(a)
		if err != nil {
			t.Fatal(err)
		}
		w := &marshalW{r: r}
		w.sized('c', 0, string(blob))
		w.int32(1)
		w.int32(0)
		_, err = (&marshalR{r: r, in: string(w.out)}).value()
		return err
	}
	if err := load(art); err != nil {
		t.Fatalf("the code as compiled: %v", err)
	}
	bad := *art
	bad.Code = append([]byte(nil), art.Code...)
	bytecode.EncodeInto(bad.Code[art.Funcs[1].Entry:], bytecode.OpLoadConst, 0, 60000, 0)
	if err := load(&bad); err == nil || !strings.Contains(err.Error(), "bad marshal data") {
		t.Fatalf("marshal.loads of a constant outside the pool: err = %v, want bad marshal data", err)
	}
}
