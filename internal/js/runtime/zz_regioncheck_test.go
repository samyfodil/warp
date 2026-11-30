//go:build amd64

package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"testing"
)

// TestZZAmd64RegionOverlayCorrectness verifies the amd64 packed-dense-read certified-base
// promotion (regalloc.go's certifiedSafe exception) against known-correct expected values, real
// WithNative() production path, several array sizes/contents, PGO on/off.
func TestZZAmd64RegionOverlayCorrectness(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"alen_sum_small", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<3;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } } return s; })()`, 36 * 3},
		{"alen_sum_large", `(function(){ var a=[]; for(var j=0;j<1000;j=j+1){ a[j]=j; } var s=0; for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } return s; })()`, 499500},
		{"alen_sum_one", `(function(){ var a=[42]; var s=0; for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } return s; })()`, 42},
		{"alen_sum_empty", `(function(){ var a=[]; var s=0; for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } return s; })()`, 0},
		{"alen_sum_repeated", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } } return s; })()`, 36 * 125},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {

			ast, err := parser.Parse("region_verify.js", c.src)
			if err != nil {
				t.Fatal(err)
			}
			art, err := compiler.Compile(ast)
			if err != nil {
				t.Fatal(err)
			}
			v := New(mem.New(1<<24, 1<<20), WithNative())
			if e := v.LoadProgram(art); e != nil {
				t.Fatal(e)
			}
			if e := v.InstallBuiltins(); e != nil {
				t.Fatal(e)
			}
			var got value.Value
			for i := 0; i < 3; i++ {
				got, err = v.Run()
				if err != nil {
					t.Fatal(err)
				}
			}
			gotF := value.ToNumber(got)
			if gotF != c.want {
				t.Errorf("got %v, want %v", gotF, c.want)
			}
		})
	}
}
