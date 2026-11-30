package runtime

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestDictKeysNative runs the dict key-table programs with every function in machine code from its
// first call, so the dict kernels build, store into, copy, merge, pop and clear their tables, and
// compares the output with CPython's, as the interpreter's is.
func TestDictKeysNative(t *testing.T) {
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	for _, name := range []string{"dictsizes", "dictclone", "dictiterstate", "dictmutlookup", "dicthotpaths", "dictmutmerge", "dictkernelgrow",
		"dictgrowpoints", "dictclearpaths", "dictkwgeometry", "dictwatchedglobals", "dictclonelost", "dictmergegeometry"} {
		src, err := os.ReadFile("testdata/" + name + ".py")
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile("testdata/" + name + ".want")
		if err != nil {
			t.Fatal(err)
		}
		for _, native := range []bool{false, true} {
			art, err := compiler.Compile(string(src), name+".py")
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: native})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Run(); err != nil {
				t.Fatalf("%s native %v: %v\n%s", name, native, err, out.String())
			}
			got, exp := strings.Split(out.String(), "\n"), strings.Split(string(want), "\n")
			for i := range max(len(got), len(exp)) {
				if i >= len(got) || i >= len(exp) || got[i] != exp[i] {
					t.Errorf("%s native %v: line %d\n got %q\nwant %q", name, native, i+1, got[min(i, len(got)-1)], exp[min(i, len(exp)-1)])
				}
			}
		}
	}
}
