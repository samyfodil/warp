//go:build arm64

package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"testing"
)

// TestPackedDenseReadRewriteIsCorrect verifies the MOST load-bearing assumption behind the
// packed-dense-read absolute-base fold's compile-layer half (hoist.go rewriting the packed
// clone's IAdd addend to dr.seamInternal, unconditionally whenever a certificate is built —
// independent of whether arm64's new codegen consumer ever actually fires, which today it does
// not, pending a register-allocator promotion extension). Runs the REAL, WithNative() production
// path end to end for a range of array sizes/index patterns and confirms the result is exactly
// what an unmodified reference computation gives.
func TestPackedDenseReadRewriteIsCorrect(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"dense_read_8", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var i=0;i<8;i=i+1){ s=s+a[i]; } return s; })()`, 36},
		{"dense_read_1000", `(function(){ var a=[]; for(var i=0;i<1000;i=i+1){ a[i]=i; } var s=0; for(var i=0;i<1000;i=i+1){ s=s+a[i]; } return s; })()`, 499500},
		{"dense_read_repeated_index", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+a[i]; } } return s; })()`, 36 * 125},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ast, err := parser.Parse("pdr_verify.js", tc.src)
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
			got, err := v.Run()
			if err != nil {
				t.Fatal(err)
			}
			gotF := value.ToNumber(got)
			if gotF != tc.want {
				t.Errorf("got %v, want %v", gotF, tc.want)
			}
		})
	}
}
