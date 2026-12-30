//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/tier2"
)

// tier2DeoptPrograms keep guards of the second tier's property, upvalue and arithmetic code in hot
// loops, for their deoptimizations to land mid-loop with live values of every kind.
var tier2DeoptPrograms = []struct{ name, src string }{
	{"shapes", `(function(){ function P(x){ this.x = x; this.y = 1; } P.prototype.norm = function(){ return this.x * this.x + this.y; };
		function f(o){ let a = 0.5, b = 3; for (let i = 0; i < 40; i++) { o.y = (o.y + b) % 7; a += o.x + o.norm() + (o.x === 3 ? 1 : 0) + (o.z ? 1 : 0); b = (b + 1) | 0; } return a + b + o.y; }
		let t = 0; for (let i = 0; i < 100; i++) t += f(new P(i % 5)); return t; })()`},
	{"boxes", `(function(){ function mk(){ let c = 0, s = 0.5, last = "x"; return function(n){ let r = 0; for (let i = 0; i < n; i++) { c = c + 1; s = s + i; if (c % 3 === 0) s = -s; if (s) last = c; r += s + c; } return [r, last]; }; }
		const f = mk(); let t = []; for (let i = 0; i < 100; i++) t.push(f(30)); return t.join(); })()`},
	{"arith", `(function(){ function f(a, b, n){ let x = a, y = 1, z = 0; for (let i = 0; i < n; i++) { const m = x % (b + 1); y = -y; z += (-x) + m + x * b + i / 4 + (i & 3) + (x >>> 1); x = (x + i) | 0; } return [x, y, z]; }
		let t = []; for (let i = 0; i < 100; i++) t.push(f(i * 100000, i, 30)); return t.join(); })()`},
}

// Tier-2 code whose guards are forced to deoptimize (SetTier2DeoptStressForTest), every guard it runs
// or every seventh, computes what the bytecode tier does: the guards' write-backs and jumps into the
// baseline code run at many points of each program, and so do the compiles that make a guard's
// instruction generic after baseline.DeoptLimit of them.
//
// Ablate: have run's stub loop write back s.stores[1:] for a guard's stub; the sums differ.
func TestTier2DeoptStress(t *testing.T) {
	var programs []struct{ name, src string }
	programs = append(append(programs, hotArithCases...), tier2DeoptPrograms...)
	for _, n := range []uint32{1, 7} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			defer SetTier2DeoptStressForTest(n)()
			var deopts, reoptimized uint64
			count := func(st Tier2Stats) {
				reoptimized += st.Reoptimized
				for _, c := range st.Deopts {
					deopts += c
				}
			}
			for _, tc := range programs {
				want, _ := runStringTiers(t, tc.src)
				for _, leg := range []struct {
					kinds          tier2.KindSet
					calls, compile uint32
				}{{tier2.SeenInt32 | tier2.SeenDouble, 1, 0}, {0, 2, 40}} {
					got, st := runHotRecorded(t, tc.src, false, leg.kinds, leg.calls, leg.compile)
					if got != want {
						t.Errorf("%s (recording from %d to %d) = %q, bytecode = %q (%+v)", tc.name, leg.calls, leg.compile, got, want, st)
					}
					count(st)
				}
			}
			for _, p := range tier2InstallPrograms {
				want := evalStrTier(t, p.src)
				restore := SetTier2ForTest("b", 2)
				tier2Forced.hot = 40
				r := evalTier2VM(t, p.src)
				restore()
				if r.got != want {
					t.Errorf("%s = %q, bytecode = %q", p.name, r.got, want)
				}
				st, _ := r.vm.Tier2Stats()
				count(st)
			}
			t.Logf("%d deopts, %d reoptimized", deopts, reoptimized)
			if deopts == 0 || reoptimized == 0 {
				t.Fatalf("%d deopts, %d reoptimized: want forced deoptimizations and compiles after them", deopts, reoptimized)
			}
		})
	}
}

// A running loop whose activation deoptimizes moves back onto tier-2 code at a later back edge: after
// one forced deoptimization by the same OSR entry; after its accumulator overflows int32, which that
// entry's check then fails on, by the OSR entry of a compile with the accumulator's addition generic.
//
// Ablate: in run's stub loop, park a failed check as well (park := s.park || s.generic != nil); the
// overflowed loop stays in baseline code.
func TestHotTierReentryAfterDeopt(t *testing.T) {
	cases := []struct {
		name, src    string
		stress       uint32
		osr, reopted uint64
	}{
		{"forced", `(function(n){ let s = 0; for (let i = 0; i < n; i++) s = (s + i) & 1023; return s; })(200000)`, 300000, 2, 0},
		{"overflow", `(function(n){ let s = 0; for (let i = 0; i < n; i++) s += i; return s; })(3000000)`, 0, 3, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			defer SetTier2DeoptStressForTest(tc.stress)()
			got, st := runHotAt(t, tc.src, false, tier2.SeenInt32, 2)
			if got != want {
				t.Fatalf("tier 2 = %q, bytecode = %q (%+v)", got, want, st)
			}
			t.Logf("%+v", st)
			if st.OSR < tc.osr || st.Reoptimized < tc.reopted {
				t.Fatalf("%+v: want the loop back on tier-2 code", st)
			}
		})
	}
}
