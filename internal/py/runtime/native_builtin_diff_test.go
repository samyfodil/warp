package runtime

import (
	"bytes"
	"os"
	goruntime "runtime"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestNativeBuiltinDifferential: the builtin edge matrix (testdata/nativebuiltins_diff.py: classes
// with metaclass hooks, __getattr__, raising properties, str and list subclasses, wrong argument
// counts and types) prints the same from machine code as from the interpreter (TestPrograms holds it
// to CPython's .want).
func TestNativeBuiltinDifferential(t *testing.T) {
	src, err := os.ReadFile("testdata/nativebuiltins_diff.py")
	if err != nil {
		t.Fatal(err)
	}
	run := func(native bool) (string, *Runtime) {
		art, err := compiler.Compile(string(src), "nativebuiltins_diff.py")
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
	interp, _ := run(false)
	got, r := run(true)
	if got != interp {
		t.Fatalf("native output differs from the interpreter's")
	}
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	for _, h := range r.NativeBuiltinHits() {
		t.Logf("%s: %d", h.Name, h.Hits)
		if h.Hits == 0 {
			t.Errorf("%s: no call answered by its kernel", h.Name)
		}
	}
}
