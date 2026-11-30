//go:build amd64 || arm64

package runtime

// Inner-scan region summarization soundness canaries at PGO-on, N>2000, where the RELOWERED,
// hoisted-and-summarized clone runs. Each mutates the scanned object mid-loop through a path that
// MUST deopt the summarized region (own-prop shadow add, proto relink, slot move on the prototype,
// alternating receivers) and asserts bytecode == native.

import (
	"fmt"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

func TestZZHoistPartBCanaries(t *testing.T) {
	const N = 3000
	mid := N / 2
	half := N / 2
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"proto-baseline", fmt.Sprintf(`(function(){ var proto={p0:5}; var o=Object.create(proto); var s=0;
			for(var i=0;i<%d;i=i+1){ s=s+o.p0; } return s })()`, N), float64(N * 5)},
		{"proto-own-prop-gained", fmt.Sprintf(`(function(){ var proto={p0:1}; var o=Object.create(proto); var s=0;
			for(var i=0;i<%d;i=i+1){ if(i==%d){ o.p0=999; } s=s+o.p0; } return s })()`, N, mid),
			float64(mid*1 + (N-mid)*999)},
		{"proto-reassigned", fmt.Sprintf(`(function(){ var p1={p0:2}; var p2={p0:77}; var o=Object.create(p1); var s=0;
			for(var i=0;i<%d;i=i+1){ if(i==%d){ Object.setPrototypeOf(o,p2); } s=s+o.p0; } return s })()`, N, mid),
			float64(mid*2 + (N-mid)*77)},
		{"proto-slot-moved", fmt.Sprintf(`(function(){ var proto={p0:1,q0:2}; var o=Object.create(proto); var s=0;
			for(var i=0;i<%d;i=i+1){ if(i==%d){ delete proto.p0; proto.r0=3; proto.p0=555; } s=s+o.p0; } return s })()`, N, mid),
			float64(mid*1 + (N-mid)*555)},
		{"proto-alternating-receivers", fmt.Sprintf(`(function(){ var pa={p0:3}; var pb={q:0,p0:9};
			var a=Object.create(pa); var b=Object.create(pb); var s=0;
			for(var i=0;i<%d;i=i+1){ var o=(i&1)?a:b; s=s+o.p0; } return s })()`, N),
			float64(half*9 + half*3)}, // i=0 even → b(pb.p0=9); i=1 odd → a(pa.p0=3)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ast, err := parser.Parse("partb.js", tc.src)
			if err != nil {
				t.Fatal(err)
			}
			art, err := compiler.Compile(ast)
			if err != nil {
				t.Fatal(err)
			}

			runTier := func(opts ...Option) float64 {
				m := mem.New(1<<30, 1<<22)
				v := New(m, opts...)
				if err := v.LoadProgram(art); err != nil {
					t.Fatal(err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				ret, err := v.Run()
				if err != nil {
					t.Fatal(err)
				}
				if !ret.IsNumber() {
					t.Fatalf("%s: non-number %v", tc.name, ret)
				}
				return ret.Number()
			}
			bc := runTier()
			nat := runTier(WithNative())
			if bc != tc.want {
				t.Fatalf("%s: bytecode=%v want %v", tc.name, bc, tc.want)
			}
			if nat != tc.want {
				t.Fatalf("%s: native=%v want %v (bytecode agreed)", tc.name, nat, tc.want)
			}
		})
	}
}
