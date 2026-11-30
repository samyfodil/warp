package runtime

import (
	"bytes"
	"os"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestFrameChunks runs recursion deeper than one frame stack holds: frames go on to stack chunks
// as CPython's data stack does, so the recursion limit, not the stack's size, ends it. The deep
// program is too slow for TestPrograms' gcstress leg; the small-stack runs switch chunks every few
// frames, interpreted with the collector at every call and back edge, and in machine code.
func TestFrameChunks(t *testing.T) {
	run := func(t *testing.T, file string, opts Options, native bool) {
		src, err := os.ReadFile("testdata/" + file + ".py")
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile("testdata/" + file + ".want")
		if err != nil {
			t.Fatal(err)
		}
		art, err := compiler.CompileWith(string(src), file+".py", testLoader)
		if err != nil {
			t.Fatal(err)
		}
		if native {
			defer SetNativeThresholdForTest(0)()
		}
		var out bytes.Buffer
		opts.Out, opts.Host, opts.NoNative = &out, hostos.Real(), !native
		if opts.GCStress {
			opts.Config.Flags.NoSite = 1
		}
		r, err := New(art, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("run: %v\n%s", err, out.String())
		}
		if out.String() != string(want) {
			t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
		}
	}
	defer SetNoNativeForTest(false)()
	for _, native := range []bool{false, true} {
		name := map[bool]string{false: "interp", true: "native"}[native]
		t.Run("deep/"+name, func(t *testing.T) {
			run(t, "deep/deepframes", Options{}, native)
		})
		t.Run("smallstack/"+name, func(t *testing.T) {
			run(t, "wf16_bigframes", Options{MaxStack: 64 << 10, GCStress: !native}, native)
		})
	}
}
