//go:build amd64 || arm64

package runtime

import "testing"

// A function compiled by the SSA tier ("b") after its recording body ran returns to its caller: the
// compile's base, the installed code with the recording body, keeps the baseline code's return and
// interrupt stubs (Tier2Code.RetStub, IntrStub). With them lost, a return jumped to offset 0, the
// function's entry, and ran the function again on its own result.
//
// Ablate: drop RetStub from the base tier2Queue builds from installed code; every case differs.
func TestHotTierRecordedReturns(t *testing.T) {
	cases := []string{
		`(function(){ function f(o, n){ let c = 0; for (let i = 0; i < n; i++) c = c + 1; return [c, n, typeof o]; } return f({ v: 2 }, 200); })()`,
		`(function(){ function f(o, n){ let c = 0; for (let i = 0; i < n; i++) { if (o.v !== 2) c = c + 1; } return [c, n]; } return f({ a: 7, v: 2 }, 300); })()`,
		`(function(){ function g(x){ return x * 2 - 1; } let s = 0; for (let i = 0; i < 400; i++) s += g(i); return s; })()`,
		`(function(){ function h(a){ let t = ""; for (let i = 0; i < a.length; i++) t += a[i]; return t.length; } const a = ["ab", "c", "def"]; let s = 0; for (let k = 0; k < 100; k++) s += h(a); return s; })()`,
	}
	for _, src := range cases {
		want, _ := runStringTiers(t, src)
		for _, at := range [][2]uint32{{2, 40}, {5, 120}} {
			got, st := runHotRecorded(t, src, false, 0, at[0], at[1])
			if got != want {
				t.Fatalf("%s: tier 2 (recording from %d to %d) = %q, bytecode = %q (%+v)", src, at[0], at[1], got, want, st)
			}
			if st.Installed == 0 || st.Recording == 0 {
				t.Fatalf("%s: no tier-2 code after a recording body: %+v", src, st)
			}
		}
	}
}
