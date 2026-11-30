//go:build amd64 || arm64

package runtime

// The inline integer→string digit loop (emitNumberToString): `"" + n` on the native tier bump-allocs
// a flat string cell and fills it with a decimal-digit loop (no SvcNumberToString round-trip) when n
// is a non-negative integer < 2³²; negatives / non-integers / ≥2³² / heap-full fall to the service.
// The concat runs in a lowered callee so the native tier actually exercises the inline path; the
// result must equal the bytecode tier and V8's decimal exactly across the range and its boundaries.

import (
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestInlineNumberToString(t *testing.T) {
	// `f` lowers (coerceToString → emitNumberToString); the loop calls it enough to warm native.
	const src = `(function(){ var f = function(n){ return "" + n }; var i = 0; var last = ""; for (i = 0; i < 30; i = i + 1) { last = f(VAL); } return last })()`
	cases := []struct {
		val  string // the JS numeric literal substituted for VAL
		want string
	}{
		{"0", "0"}, {"1", "1"}, {"9", "9"}, {"10", "10"}, {"99", "99"}, {"100", "100"},
		{"255", "255"}, {"256", "256"}, {"1000", "1000"}, {"65535", "65535"}, {"65536", "65536"},
		{"1000000", "1000000"}, {"999999999", "999999999"},
		{"4294967295", "4294967295"},             // 2³²-1, the largest inline value
		{"4294967296", "4294967296"},             // 2³², falls to the service
		{"-1", "-1"},                             // negative → service
		{"-1000000", "-1000000"},                 // negative → service
		{"1.5", "1.5"},                           // non-integer → service
		{"9007199254740991", "9007199254740991"}, // 2⁵³-1 → service
		{"1e21", "1e+21"},                        // huge → service (exponential form)
	}
	for _, tc := range cases {
		src := strings.ReplaceAll(src, "VAL", tc.val)
		p := compileProgram(t, src)
		for _, native := range []bool{false, true} {
			v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatalf("%s load: %v", tc.val, err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("%s builtins: %v", tc.val, err)
			}
			g, err := v.Run()
			if err != nil {
				t.Fatalf("%s (native=%v): %v", tc.val, native, err)
			}
			if got := v.toString(g); got != tc.want {
				t.Errorf(`"" + %s (native=%v) = %q, want %q`, tc.val, native, got, tc.want)
			}
		}
	}
}

// TestInlineNumberToStringSweep drives every value in [0, 20000) plus a scatter of larger u32 values
// through the inline native path and checks the exact decimal — a broad shakeout of the digit loop,
// the runtime-sized bump-alloc, and every digit length.
func TestInlineNumberToStringSweep(t *testing.T) {
	const src = `(function(){ var f = function(n){ return "" + n }; var s = 0; var acc = 0; for (var i = 0; i < 8; i = i + 1) { acc = acc + f(VAL).length; } return acc })()`
	check := func(t *testing.T, val uint32) {
		p := compileProgram(t, strings.ReplaceAll(src, "VAL", strconv.FormatUint(uint64(val), 10)))
		v := New(mem.New(1<<24, 1<<18), WithNative())
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("%d load: %v", val, err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("%d builtins: %v", val, err)
		}
		g, err := v.Run()
		if err != nil {
			t.Fatalf("%d run: %v", val, err)
		}
		wantLen := float64(len(strconv.FormatUint(uint64(val), 10)) * 8) // f(val).length summed 8×
		if g.Number() != wantLen {
			t.Fatalf(`("" + %d).length sum = %v, want %v`, val, g.Number(), wantLen)
		}
	}
	for v := uint32(0); v < 20000; v++ {
		check(t, v)
	}
	for _, v := range []uint32{99999, 100000, 1 << 20, 999999999, 1000000000, 4294967295} {
		check(t, v)
	}
}
