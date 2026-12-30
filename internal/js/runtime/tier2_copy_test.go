//go:build amd64 || arm64

package runtime

import "testing"

// A register copied from another (a MOV tier 2 makes no code for) stays readable after the other is
// written again: its value lives in the copy's slot from there on.
//
// Ablate: have copySlot find none; the function is declined.
func TestHotTierCopiedRegister(t *testing.T) {
	const src = `(function(){ const mk = [(i) => ({ v: i })][0];
		const f = [function(n) { let x = mk(100); const first = x; let s = 0; for (let i = 0; i < n; i++) { x = new mk.C(i); s += x.v; } return s + first.v + x.v; }][0];
		mk.C = function(i) { this.v = i; };
		let t = 0; for (let k = 0; k < 40; k++) t += f(50); return t; })()`
	want, _ := runStringTiers(t, src)
	for _, at := range [][2]uint32{{1, 0}, {2, 40}} {
		got, st := runHotRecorded(t, src, false, 0, at[0], at[1])
		if got != want {
			t.Fatalf("tier 2 (%d, %d) = %q, bytecode = %q (%+v)", at[0], at[1], got, want, st)
		}
		if st.Declined != 0 {
			t.Errorf("tier 2 (%d, %d) declined %d functions", at[0], at[1], st.Declined)
		}
	}
	if got, _ := runHotRecorded(t, src, true, 0, 2, 40); got != want {
		t.Fatalf("tier 2 gcstress = %q, bytecode = %q", got, want)
	}
}
