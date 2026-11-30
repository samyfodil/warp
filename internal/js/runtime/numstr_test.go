//go:build amd64 || arm64

package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"testing"
)

// String(n) across the integer fast path (256..2^53), negatives, cache boundary, and non-integers —
// both tiers must match the expected decimal exactly.
func TestNumToStringCorrect(t *testing.T) {
	cases := []struct{ src, want string }{
		{`String(256)`, "256"},
		{`String(999999)`, "999999"},
		// 8-10 digit values still < 2³² exercise the reciprocal /10 (x·0xCCCCCCCD)>>35 across the full
		// 64-bit product — a shiftT64 REX/width bug would only surface on these high-magnitude quotients.
		{`String(999999999)`, "999999999"},   // 9 digits
		{`String(1000000000)`, "1000000000"}, // 10 digits
		{`String(4294967295)`, "4294967295"}, // 2³²-1, the largest inline value
		{`String(4000000000)`, "4000000000"}, // > 2³¹ (unsigned-range upper half)
		{`String(2147483648)`, "2147483648"}, // 2³¹ exactly
		{`String(-1)`, "-1"},
		{`String(-1000000)`, "-1000000"},
		{`String(255)`, "255"}, // cache boundary (cached)
		{`String(0)`, "0"},
		{`String(9007199254740991)`, "9007199254740991"}, // 2^53-1, fast path
		{`String(9007199254740992)`, "9007199254740992"}, // 2^53, general path
		{`String(1.5)`, "1.5"},
		{`String(1e21)`, "1e+21"},
		{`String(-0)`, "0"},
		{`""+256`, "256"}, // lowered concat coercion path
	}
	for _, native := range []bool{false, true} {
		for _, tc := range cases {
			p := compileProgram(t, "("+tc.src+")")
			v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
			v.LoadProgram(p)
			v.InstallBuiltins()
			g, err := v.Run()
			if err != nil {
				t.Fatalf("%s (native=%v): %v", tc.src, native, err)
			}
			got := v.toString(g)
			if got != tc.want {
				t.Errorf("%s (native=%v) = %q, want %q", tc.src, native, got, tc.want)
			}
		}
	}
}
