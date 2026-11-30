package runtime

import (
	"bytes"
	goruntime "runtime"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestListAppendKernel: list.append from machine code is answered by its kernel, a full list grown
// there too (pyListReserve), counts the appended value one reference more as the interpreter does, and
// prints what the interpreter prints.
func TestListAppendKernel(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
import sys

class C:
    pass

def fill(xs, n):
    out = []
    for _ in range(n):
        for x in xs:
            out.append(x)
        out.append(C())
        out.append([1, 2])
        out.append(len(out))
    return out

xs = [1, "s", 2.5, None, True, (3, 4), {"a": 1}, C(), [5], 10**30]
before = [sys.getrefcount(x) for x in xs]
out = fill(xs, 30)
print(len(out), out[:12] == xs + out[10:12])
print([sys.getrefcount(x) - b for x, b in zip(xs, before)])
del out
print([sys.getrefcount(x) - b for x, b in zip(xs, before)])
acc = []
for i in range(100):
    acc.append(acc)
print(len(acc), acc[0] is acc, sys.getrefcount(acc) > 100)
`
	run := func(native bool) (string, *Runtime) {
		art, err := compiler.Compile(src, "listappend.py")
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
	for _, h := range r.NativeBuiltinHits() {
		if h.Name == "list.append" && h.Hits < 100 {
			t.Errorf("list.append: %d calls answered by its kernel, %d declined", h.Hits, h.Declines)
		}
	}
	if n := r.Stats.BuiltinHandoffs["append"]; n > 40 {
		t.Errorf("%d append calls handed off", n)
	}
}
