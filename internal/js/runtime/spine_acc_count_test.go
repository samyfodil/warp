package runtime

import "testing"

// TestSpineAccumulatorCountsEveryIncrement: two increments of the same accumulator in one block add twice
// per pass; the spine must not bound a pass by one increment and wrap the integer add on a native tier.
func TestSpineAccumulatorCountsEveryIncrement(t *testing.T) {
	rows := []struct{ name, src, want string }{
		{"one loop", `(function(){var s=0; for(var i=0;i<50000;i=i+1){ s=s+60000; s=s+60000; } return s; })()`, "6000000000"},
		{"nested", `(function(){var s=0; for(var k=0;k<1000;k=k+1){ for(var i=0;i<1000;i=i+1){ s=s+3000; s=s+3000; } } return s; })()`, "6000000000"},
		{"in range", `(function(){var s=0; for(var i=0;i<1000;i=i+1){ s=s+3; s=s+i; } return s; })()`, "502500"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			p := compileProgram(t, "String("+r.src+")")
			for _, tier := range []struct {
				name string
				opts []Option
			}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
				if got := runStrProgram(t, p, false, tier.opts...); got != r.want {
					t.Errorf("%s: got %q, want %q", tier.name, got, r.want)
				}
			}
		})
	}
}
