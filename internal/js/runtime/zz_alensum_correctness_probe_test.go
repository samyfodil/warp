//go:build arm64

package runtime

// End-to-end numeric correctness for x_alen_sum (the `.length`-bounded, outer-loop-nested shape)
// with the packed dense-read absolute-base fold firing on arm64. packed_dense_read_rewrite_test.go
// uses a constant bound, not `.length`, so this shape is not otherwise covered.

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"testing"
)

func TestZZAlenSumFoldCorrectness(t *testing.T) {
	src := shapeDiagSrcs["x_alen_sum"]
	ast, err := parser.Parse("alensum_correctness.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<24, 1<<20), WithNative())
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	const want = 36 * 125 // sum(1..8)=36, repeated 125 times
	for r := 0; r < 5; r++ {
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run %d: %v", r, err)
		}
		gotF := value.ToNumber(got)
		if gotF != want {
			t.Fatalf("run %d: got %v, want %v", r, gotF, want)
		}
	}
}
