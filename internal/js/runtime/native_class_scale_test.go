//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func classWithPrivateFields(n int) string {
	var b strings.Builder
	b.WriteString("class C {\n")
	for i := range n / 2 {
		fmt.Fprintf(&b, "  #ࠀ%d;\n  #一%d = %d;\n", i, i, i)
	}
	b.WriteString("  static n() { return 1; }\n}\nC.n()\n")
	return b.String()
}

func nativeLoadAlloc(t *testing.T, src string) uint64 {
	t.Helper()
	p := compileProgram(t, src)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	v := New(mem.New(256<<20, 1<<20), WithNative())
	defer v.Close()
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// TestNativeClassFieldsScaleLinearly checks that loading a class of thousands of private fields as
// native code costs memory in proportion to its size: a quadratic cost grows 16x for 4x the fields.
// The test262 start-unicode class files are this shape.
func TestNativeClassFieldsScaleLinearly(t *testing.T) {
	small := nativeLoadAlloc(t, classWithPrivateFields(1000))
	large := nativeLoadAlloc(t, classWithPrivateFields(4000))
	t.Logf("1000 fields: %d KB, 4000 fields: %d KB", small>>10, large>>10)
	if large > 8*small {
		t.Errorf("4x the fields cost %.1fx the allocation: loading a class is superlinear", float64(large)/float64(small))
	}
	if large > 512<<20 {
		t.Errorf("4000 private fields allocate %d MB loading natively", large>>20)
	}
}
