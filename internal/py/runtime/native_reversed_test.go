package runtime

import (
	"bytes"
	"os"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestReversedListIter: a for loop over reversed(list) steps its iterator in machine code, the end, a
// list that shrank under it and the iterators it leaves to Go (a subclass's, another sequence's)
// included, and prints what the interpreter prints.
func TestReversedListIter(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	src, err := os.ReadFile("testdata/native_reversed.py")
	if err != nil {
		t.Fatal(err)
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	run := func(native bool) (string, *Runtime) {
		art, err := compiler.Compile(string(src), "native_reversed.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: native, CallStats: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String(), r
	}
	want, _ := run(false)
	got, r := run(true)
	if got != want {
		t.Fatalf("native output\n%s\nwant\n%s", got, want)
	}
	handed := 0
	for k, n := range r.Stats.OpHandoffs {
		if strings.HasPrefix(k, "op PYFORITER list_reverseiterator") {
			handed += n
		}
	}
	if handed > 30 {
		t.Errorf("%d for-loop steps of a reversed list handed off", handed)
	}
}
